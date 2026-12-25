package sources

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// ---------------------------------------------------------------- the core

// fakeCore is EasyOpen5GS's side of the link, as feat/easydns serves it:
// hello, pair (peer kind easydns), heartbeat, status, token rotate,
// unpair and GET /link/dns with its ETag, 304 and long poll.
type fakeCore struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	instance   string
	code       string
	tokens     map[string]bool
	manifest   map[string]any
	rev        int64
	changed    chan struct{}
	revoked    bool
	down       bool
	heartbeats int
	polls      []poll
	peer       Peer
	unpaired   bool
	usedTokens map[string]bool
	// cluster is the optional cluster field of GET /link/dns's 200 answer.
	cluster map[string]any
	// switches are the bodies of POST /link/cluster-switchover with the
	// token each came with; switchAnswer is its answer (nil: accepted).
	switches     []map[string]any
	switchTokens []string
	switchAnswer func() (int, map[string]any)
}

type poll struct {
	ifNoneMatch string
	wait        string
	status      int
}

func newFakeCore(t *testing.T, fixture string, edit func(m map[string]any)) *fakeCore {
	t.Helper()
	raw, err := os.ReadFile("../telecom/testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(m)
	}
	c := &fakeCore{t: t, instance: m["instance_id"].(string), code: "K7QF-9MZD-2WXC-HT4N-PV8R-6JLA", tokens: map[string]bool{},
		manifest: m, rev: 3, changed: make(chan struct{}), usedTokens: map[string]bool{}}
	c.srv = httptest.NewTLSServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *fakeCore) caPEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.srv.Certificate().Raw}))
}

func (c *fakeCore) host() string { u, _ := url.Parse(c.srv.URL); return u.Host }

func (c *fakeCore) link() string {
	pin, _ := Pin([]byte(c.caPEM()))
	return "eo5glink://" + c.host() + "?v=1&code=" + c.code + "&pin=" + pin + "&exp=" + time.Now().Add(15*time.Minute).UTC().Format(time.RFC3339) + "&kind=easydns"
}

func (c *fakeCore) etag() string {
	b, _ := json.Marshal(c.manifest["zones"])
	return fmt.Sprintf(`"d%d-%08x"`, c.rev, crc32.ChecksumIEEE(b))
}

// bump changes the manifest (a core deployment) and wakes the long polls.
func (c *fakeCore) bump(edit func(m map[string]any)) {
	c.mu.Lock()
	edit(c.manifest)
	c.rev++
	close(c.changed)
	c.changed = make(chan struct{})
	c.mu.Unlock()
}

func (c *fakeCore) set(f func()) { c.mu.Lock(); f(); c.mu.Unlock() }

func problemJSON(w http.ResponseWriter, status int, code, detail, linkState string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "code": code, "detail": detail, "link_state": linkState})
}

func (c *fakeCore) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	down := c.down
	c.mu.Unlock()
	if down {
		// The core is unreachable: the connection drops.
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api/v1")
	switch {
	case p == "/link/hello" && r.Method == http.MethodGet:
		pin, _ := Pin([]byte(c.caPEM()))
		_ = json.NewEncoder(w).Encode(map[string]any{"product": "EasyOpen5GS", "instance_id": c.instance, "link_api": []int{1},
			"pairing_open": true, "linked_kinds": []string{}, "tls": map[string]any{"mode": "appliance_ca", "ca_pem": c.caPEM(), "pin": pin}})
		return
	case p == "/link/pair" && r.Method == http.MethodPost:
		var in struct {
			Code string `json:"code"`
			Peer Peer   `json:"peer"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		c.mu.Lock()
		defer c.mu.Unlock()
		if in.Code != c.code || in.Peer.Kind != "easydns" {
			problemJSON(w, 401, "link.code_invalid", "the pairing code is wrong", "")
			return
		}
		c.code = "spent"
		c.peer = in.Peer
		tok := fmt.Sprintf("eo5g_test_%d", len(c.tokens)+1)
		c.tokens[tok] = true
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"link_id": "lnk_test", "token": tok, "token_prefix": "test", "scopes": []string{"link.peer", "dns.read"},
			"allowed_sources": []string{"127.0.0.1/32"}, "core_manifest": map[string]any{"instance_id": c.instance, "product": map[string]any{"name": "EasyOpen5GS", "version": "1.0.0"}}})
		return
	}
	// Everything else takes the link token.
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	c.mu.Lock()
	ok, revoked := c.tokens[tok], c.revoked
	if ok {
		c.usedTokens[tok] = true
	}
	c.mu.Unlock()
	if revoked {
		problemJSON(w, 401, "link.token_revoked", "the link was removed on the core", "unlinked")
		return
	}
	if !ok {
		problemJSON(w, 401, "unauthorized", "unknown token", "")
		return
	}
	status := func() map[string]any {
		return map[string]any{"link_state": "linked", "link_id": "lnk_test", "peer_kind": "easydns", "dns_revision": c.rev, "dns_etag": c.etag(),
			"server_time": time.Now().UTC(), "core_status": map[string]any{"deployed": true}, "checks": []any{}}
	}
	switch {
	case p == "/link/heartbeat" && r.Method == http.MethodPost:
		var in struct {
			Status map[string]any `json:"status"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		c.mu.Lock()
		c.heartbeats++
		out := status()
		c.mu.Unlock()
		if in.Status["product"] != "EasyDNS" {
			c.t.Errorf("heartbeat status %v", in.Status)
		}
		_ = json.NewEncoder(w).Encode(out)
	case p == "/link/status" && r.Method == http.MethodGet:
		c.mu.Lock()
		out := status()
		c.mu.Unlock()
		_ = json.NewEncoder(w).Encode(out)
	case p == "/link/token/rotate" && r.Method == http.MethodPost:
		c.mu.Lock()
		nt := fmt.Sprintf("eo5g_test_%d", len(c.tokens)+1)
		c.tokens[nt] = true
		c.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"token": nt, "token_prefix": "test", "old_valid_until": time.Now().Add(10 * time.Minute).UTC()})
	case p == "/link/unpair" && r.Method == http.MethodPost:
		c.mu.Lock()
		c.unpaired, c.revoked = true, true
		c.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"state": "unlinked"})
	case p == "/link/dns" && r.Method == http.MethodGet:
		inm := r.Header.Get("If-None-Match")
		wait := r.URL.Query().Get("wait")
		c.mu.Lock()
		cur, ch := c.etag(), c.changed
		c.mu.Unlock()
		if inm == cur && wait != "" && wait != "0" {
			var secs int
			_, _ = fmt.Sscanf(wait, "%d", &secs)
			select {
			case <-ch:
			case <-time.After(time.Duration(secs) * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		c.mu.Lock()
		cur = c.etag()
		st := http.StatusOK
		if inm == cur {
			st = http.StatusNotModified
		}
		c.polls = append(c.polls, poll{ifNoneMatch: inm, wait: wait, status: st})
		c.manifest["revision"] = c.rev
		out := make(map[string]any, len(c.manifest)+1)
		for k, v := range c.manifest {
			out[k] = v
		}
		if c.cluster != nil {
			out["cluster"] = c.cluster
		}
		body, _ := json.Marshal(out)
		c.mu.Unlock()
		w.Header().Set("ETag", cur)
		w.WriteHeader(st)
		if st == http.StatusOK {
			_, _ = w.Write(body)
		}
	case p == "/link/cluster-switchover" && r.Method == http.MethodPost:
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		c.mu.Lock()
		c.switches, c.switchTokens = append(c.switches, in), append(c.switchTokens, tok)
		ans := c.switchAnswer
		c.mu.Unlock()
		st, out := http.StatusOK, map[string]any{"accepted": true, "reason": "started"}
		if ans != nil {
			st, out = ans()
		}
		if st >= 400 {
			w.Header().Set("Content-Type", "application/problem+json")
		}
		w.WriteHeader(st)
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

// setRecord changes the rdata of a record in the manifest.
func setRecord(m map[string]any, name, rdata string) {
	for _, z := range m["zones"].([]any) {
		for _, r := range z.(map[string]any)["records"].([]any) {
			rec := r.(map[string]any)
			if rec["name"] == name {
				rec["rdata"] = rdata
			}
		}
	}
}

// addRecord adds an A record (rule nf.address) to a manifest zone.
func addRecord(m map[string]any, zone, name, rdata string) {
	for _, z := range m["zones"].([]any) {
		zm := z.(map[string]any)
		if zm["name"] == zone {
			zm["records"] = append(zm["records"].([]any), map[string]any{"name": name, "type": "A", "ttl": 300, "rdata": rdata,
				"rule": "nf.address", "reason": "test", "scope": "global"})
		}
	}
}

// ---------------------------------------------------------------- EasyDNS

type memStore struct {
	mu       sync.Mutex
	rows     map[string]Source
	settings map[string]json.RawMessage
}

func newMemStore() *memStore {
	return &memStore{rows: map[string]Source{}, settings: map[string]json.RawMessage{}}
}

func copySource(s Source) *Source {
	b, _ := json.Marshal(s)
	var out Source
	_ = json.Unmarshal(b, &out)
	return &out
}

func (m *memStore) List(context.Context) ([]*Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Source{}
	for _, s := range m.rows {
		out = append(out, copySource(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PairedAt.Before(out[j].PairedAt) })
	return out, nil
}

func (m *memStore) Get(_ context.Context, id string) (*Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.rows[id]
	if !ok {
		return nil, ErrNotFound
	}
	return copySource(s), nil
}

func (m *memStore) Put(_ context.Context, s *Source) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[s.ID] = *copySource(*s)
	return nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}

func (m *memStore) Setting(_ context.Context, name string) (json.RawMessage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.settings[name]
	return v, ok, nil
}

func (m *memStore) PutSetting(_ context.Context, name string, v json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[name] = v
	return nil
}

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Put(_ context.Context, name, value, _ string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return true, nil
}

func (s *memSecrets) Get(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", secretstore.ErrNotFound
	}
	return v, nil
}

func (s *memSecrets) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[name]; !ok {
		return secretstore.ErrNotFound
	}
	delete(s.m, name)
	return nil
}

// fakeDNS is the provisioner: a deployment validates the plan (with the
// telecom checks) and is in force at once.
type fakeDNS struct {
	mu      sync.Mutex
	draft   dnsplan.Plan
	saved   bool
	applied *dnsplan.Plan
	deploys []deploy.DeployRequest
	checks  func(context.Context, dnsplan.Plan) []dnsplan.Problem
	hook    func(context.Context, dnsplan.Plan) dnsplan.Plan
}

func cloneP(p dnsplan.Plan) dnsplan.Plan {
	b, _ := json.Marshal(p)
	var out dnsplan.Plan
	_ = json.Unmarshal(b, &out)
	return out
}

func (f *fakeDNS) Load(context.Context) (*deploy.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := &deploy.State{Plan: cloneP(f.draft), Saved: f.saved}
	if f.applied != nil {
		a := cloneP(*f.applied)
		st.Applied, st.Deployed = &a, true
	}
	return st, nil
}

func (f *fakeDNS) SaveDraft(ctx context.Context, pl dnsplan.Plan) (*deploy.State, error) {
	f.mu.Lock()
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		pl = hook(ctx, pl)
	}
	f.mu.Lock()
	f.draft, f.saved = cloneP(pl), true
	f.mu.Unlock()
	return f.Load(context.Background())
}

func (f *fakeDNS) Deploy(ctx context.Context, req deploy.DeployRequest) (uint64, error) {
	f.mu.Lock()
	checks := f.checks
	f.mu.Unlock()
	ps := dnsplan.Validate(*req.Plan, nil)
	if checks != nil {
		ps = append(ps, checks(ctx, *req.Plan)...)
	}
	if dnsplan.HasErrors(ps) {
		return 0, &deploy.ProblemsError{Problems: ps}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	a := cloneP(*req.Plan)
	f.applied = &a
	f.deploys = append(f.deploys, req)
	return uint64(len(f.deploys)), nil
}

func (f *fakeDNS) Running() uint64 { return 0 }

func (f *fakeDNS) deployCount() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.deploys) }

func (f *fakeDNS) lastDeploy() deploy.DeployRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deploys[len(f.deploys)-1]
}

// records are the data of a set in the plan in force ("" zone: none).
func (f *fakeDNS) records(zone, owner, typ string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.applied == nil {
		return nil
	}
	for _, z := range f.applied.Zones {
		if z.Name != zone {
			continue
		}
		var out []string
		for _, s := range z.Records {
			if s.Owner == owner && s.Type == typ {
				out = append(out, s.Data...)
			}
		}
		return out
	}
	return nil
}

// rig is EasyDNS with a deployed standalone plan.
type rig struct {
	t       *testing.T
	svc     *Service
	dns     *fakeDNS
	store   *memStore
	secrets *memSecrets
	ctx     context.Context
}

func newRig(t *testing.T) *rig { t.Helper(); return newRigWith(t, nil) }

// newRigWith is newRig with its options changed by edit.
func newRigWith(t *testing.T, edit func(o *Options)) *rig {
	t.Helper()
	pl := dnsplan.Default()
	pl.Server.Listeners = append(pl.Server.Listeners, dnsplan.Listener{Address: "198.51.100.53", Port: 53, Role: dnsplan.RoleAuth})
	a := cloneP(pl)
	dns := &fakeDNS{draft: pl, saved: true, applied: &a}
	r := &rig{t: t, dns: dns, store: newMemStore(), secrets: &memSecrets{m: map[string]string{}}}
	r.svc = New(Options{Store: r.store, Secrets: r.secrets, DNS: dns, PeerName: "dns1.example.net", Version: "test",
		Heartbeat: 100 * time.Millisecond, Reconcile: time.Hour, Wait: 1, Backoff: 20 * time.Millisecond, BusyRetry: 20 * time.Millisecond,
		JobPoll: 10 * time.Millisecond})
	if edit != nil {
		edit(&r.svc.o)
	}
	dns.checks, dns.hook = r.svc.Checks, r.svc.DraftHook
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.ctx = ctx
	if err := r.svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return r
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *rig) source(id string) *Source {
	s, err := r.store.Get(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}
