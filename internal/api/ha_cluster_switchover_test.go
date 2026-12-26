package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/cluster"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
)

// readyStatus is node a, active, with node b a standby that can take over
// (published ahead of time so it stays fresh however slowly the test runs).
func readyStatus() ha.Status {
	return ha.Status{Node: "a", Role: ha.RoleActive, Term: 4, Updated: time.Now().Add(time.Hour),
		Peer: ha.PeerView{Node: "b", Role: ha.RoleStandby, Eligible: true, CaughtUp: true, Management: "192.0.2.11"}}
}

// swCtl is a paired node a whose controller publishes st and answers a
// switchover with answer (no socket when answer is "").
func swCtl(t *testing.T, st ha.Status, answer string) (hactl.Control, *[]string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hasw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	c := hactl.Control{NodePath: filepath.Join(dir, "node.yaml"), StatusPath: filepath.Join(dir, "status.json"), Socket: filepath.Join(dir, "c.sock")}
	if err := os.WriteFile(c.NodePath, []byte(haNodeYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(st)
	if err := os.WriteFile(c.StatusPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	calls := &[]string{}
	if answer == "" {
		return c, calls
	}
	ln, err := net.Listen("unix", c.Socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/switchover" {
			_, _ = w.Write([]byte(answer))
			return
		}
		_ = json.NewEncoder(w).Encode(st)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return c, calls
}

const startedAnswer = `{"accepted":true,"reason":"started"}`

// fakeCoreSwitch stands for the packet core over the link.
type fakeCoreSwitch struct {
	mu    sync.Mutex
	asked []string // pair/node/user/host
	res   *sources.SwitchoverResult
	err   error
}

func (f *fakeCoreSwitch) ClusterSwitchover(_ context.Context, pair, node, user, host string) (*sources.SwitchoverResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, pair+"/"+node+"/"+user+"/"+host)
	if f.err != nil {
		return nil, f.err
	}
	if f.res != nil {
		return f.res, nil
	}
	return &sources.SwitchoverResult{Accepted: true, Reason: "the core switched it"}, nil
}

type swEnv struct {
	api    humatest.TestAPI
	audits []audit.Entry
}

// swAPI is the operation for the user pat with perms (no principal when
// perms is nil); d's controller, core reader and core path as given.
func swAPI(t *testing.T, d Deps, perms []auth.Permission) *swEnv {
	t.Helper()
	_, api := humatest.New(t)
	if perms != nil {
		p := &auth.Principal{UserID: 1, Username: "pat", Permissions: map[auth.Permission]bool{}}
		for _, x := range perms {
			p.Permissions[x] = true
		}
		api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) { next(huma.WithValue(ctx, principalKey, p)) })
	}
	e := &swEnv{api: api}
	d.Log = slog.New(slog.DiscardHandler)
	s := &Server{api: api, d: d, onAudit: func(a audit.Entry) { e.audits = append(e.audits, a) }}
	s.registerClusterSwitchover()
	return e
}

func (e *swEnv) post(body map[string]any) (int, map[string]any) {
	rec := e.api.Post("/ha/cluster/switchover", body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out == nil {
		out = map[string]any{}
	}
	out["_raw"] = rec.Body.String()
	return rec.Code, out
}

var writer = []auth.Permission{auth.PermHAWrite}

// A user of an EasyDNS no core owns switches its pair here: the target
// checks first, the controller's switchover, the audit entry.
func TestClusterSwitchoverLocal(t *testing.T) {
	ctl, calls := swCtl(t, readyStatus(), startedAnswer)
	cs := &fakeCoreSwitch{}
	e := swAPI(t, Deps{HA: ctl, CoreSwitch: cs}, writer)
	st, out := e.post(map[string]any{"pair": "dns", "node": "b", "origin": map[string]any{"product": "EasyIMS", "host": "spoof", "user": "mallory"}})
	if st != http.StatusOK || out["accepted"] != true || out["reason"] != "started" {
		t.Fatalf("%d %v", st, out["_raw"])
	}
	if len(*calls) != 1 || (*calls)[0] != "POST /switchover" || len(cs.asked) != 0 {
		t.Errorf("calls %v, core %v", *calls, cs.asked)
	}
	a := e.audits[0]
	if a.Action != "ha.cluster_switchover" || a.TargetType != "ha" || a.TargetID != "dns/b" || a.Result != "success" {
		t.Errorf("audit %+v", a)
	}
	host, _ := os.Hostname()
	if a.Details["hop"] != "local" || a.Details["user"] != "pat" || a.Details["origin"] != "EasyDNS "+host || a.Details["accepted"] != true ||
		a.Details["pair"] != "dns" || a.Details["node"] != "b" || a.Details["reason"] != "started" {
		t.Errorf("details %v (a user's origin is ignored)", a.Details)
	}
	// The node already active: accepted false, nothing switched.
	st, out = e.post(map[string]any{"pair": "dns", "node": "a"})
	if st != http.StatusOK || out["accepted"] != false || out["reason"] != "already active" || len(*calls) != 1 {
		t.Errorf("already active: %d %v %v", st, out["_raw"], *calls)
	}
}

func TestClusterSwitchoverTargetChecks(t *testing.T) {
	with := func(f func(*ha.Status)) ha.Status { s := readyStatus(); f(&s); return s }
	for name, c := range map[string]struct {
		st     ha.Status
		answer string
		status int
		detail string
	}{
		"peer lost":      {with(func(s *ha.Status) { s.Peer.Lost = true }), startedAnswer, 409, "Node B is not heard by the active node"},
		"peer not ready": {with(func(s *ha.Status) { s.Peer.Role = ha.RoleActive }), startedAnswer, 409, "Node B is active, not standby"},
		"peer unknown":   {with(func(s *ha.Status) { s.Peer.Role = "" }), startedAnswer, 409, "Node B is unknown, not standby"},
		"not eligible":   {with(func(s *ha.Status) { s.Peer.Eligible = false }), startedAnswer, 409, "not eligible to take over"},
		"not caught up":  {with(func(s *ha.Status) { s.Peer.CaughtUp = false }), startedAnswer, 409, "has not caught up"},
		"action running": {with(func(s *ha.Status) { s.Action = &ha.ActionStatus{Kind: "reseed"} }), startedAnswer, 409, "an action is in progress on the active node (reseed)"},
		"this standby":   {with(func(s *ha.Status) { s.Role = ha.RoleStandby }), startedAnswer, 503, "not active"},
		"stale status":   {with(func(s *ha.Status) { s.Updated = time.Now().Add(-time.Hour) }), startedAnswer, 503, "not publishing its status"},
		"refused":        {readyStatus(), `{"accepted":false,"reason":"peer not caught up"}`, 409, "the HA controller refused: peer not caught up"},
		"no controller":  {readyStatus(), "", 503, "not running"},
	} {
		ctl, calls := swCtl(t, c.st, c.answer)
		e := swAPI(t, Deps{HA: ctl}, writer)
		st, out := e.post(map[string]any{"pair": "dns", "node": "b"})
		if st != c.status || out["code"] != "ha.cluster_switchover" || !strings.Contains(out["detail"].(string), c.detail) {
			t.Errorf("%s: %d %v", name, st, out["_raw"])
		}
		if c.answer == startedAnswer && c.status == 409 && len(*calls) != 0 {
			t.Errorf("%s: the controller was asked: %v", name, *calls)
		}
		if len(e.audits) != 1 || e.audits[0].Result != "failure" || e.audits[0].Error == "" {
			t.Errorf("%s: audit %+v", name, e.audits)
		}
	}
	// A single node: nothing to switch.
	single, _ := endpointFixture(t, "0.0.0.0:8443", false)
	st, out := swAPI(t, Deps{HA: single.HA}, writer).post(map[string]any{"pair": "dns", "node": "b"})
	if st != http.StatusConflict || out["code"] != "ha.cluster_switchover" || !strings.Contains(out["detail"].(string), "single node") {
		t.Errorf("single: %d %v", st, out["_raw"])
	}
}

// Every other pair goes to the packet core with the signed-in user and this
// host; the core's answer maps back.
func TestClusterSwitchoverForward(t *testing.T) {
	ctl, calls := swCtl(t, readyStatus(), startedAnswer)
	cs := &fakeCoreSwitch{}
	e := swAPI(t, Deps{HA: ctl, CoreSwitch: cs}, writer)
	host, _ := os.Hostname()
	for _, pair := range []string{"core", "ims", "epdg"} {
		st, out := e.post(map[string]any{"pair": pair, "node": "b", "origin": map[string]any{"product": "EasyOpen5GS", "host": "x", "user": "mallory"}})
		if st != http.StatusOK || out["accepted"] != true || out["reason"] != "the core switched it" {
			t.Fatalf("%s: %d %v", pair, st, out["_raw"])
		}
	}
	if len(cs.asked) != 3 || cs.asked[1] != "ims/b/pat/"+host || len(*calls) != 0 {
		t.Errorf("asked %v, controller %v", cs.asked, *calls)
	}
	if d := e.audits[1].Details; d["hop"] != "core link" || d["user"] != "pat" || d["origin"] != "EasyDNS "+host || e.audits[1].TargetID != "ims/b" {
		t.Errorf("audit %v", d)
	}
	// The core's answer: 200 accepted false passes through.
	cs.res = &sources.SwitchoverResult{Accepted: false, Reason: "already active"}
	if st, out := e.post(map[string]any{"pair": "core", "node": "a"}); st != 200 || out["accepted"] != false || out["reason"] != "already active" {
		t.Errorf("already active: %d %v", st, out["_raw"])
	}
	cs.res = nil
	for name, c := range map[string]struct {
		err    error
		status int
		detail string
	}{
		"refused":   {&sources.Error{Status: 409, Code: "ha.cluster_switchover", Detail: "Node B is active, not standby"}, 409, "the packet core refused: Node B is active, not standby"},
		"forbidden": {&sources.Error{Status: 403, Code: "link.scope", Detail: "missing scope"}, 403, "the packet core refused: missing scope"},
		"core 503":  {&sources.Error{Status: 503, Code: "ha.cluster_switchover", Detail: "not active"}, 502, "the packet core answered 503"},
		"core 500":  {&sources.Error{Status: 500, Detail: "boom"}, 502, "the packet core answered 500"},
		"transport": {errors.New("dial tcp: connection refused"), 502, "could not be reached"},
		"no source": {sources.ErrNoSource, 409, "not linked to a packet core"},
	} {
		cs.err = c.err
		st, out := e.post(map[string]any{"pair": "ims", "node": "b"})
		if st != c.status || out["code"] != "ha.cluster_switchover" || !strings.Contains(out["detail"].(string), c.detail) {
			t.Errorf("%s: %d %v", name, st, out["_raw"])
		}
		if a := e.audits[len(e.audits)-1]; a.Result != "failure" || a.Details["hop"] != "core link" {
			t.Errorf("%s: audit %+v", name, a)
		}
	}
	// No path to a core at all.
	st, out := swAPI(t, Deps{HA: ctl}, writer).post(map[string]any{"pair": "epdg", "node": "b"})
	if st != http.StatusConflict || out["code"] != "ha.cluster_switchover" {
		t.Errorf("no core: %d %v", st, out["_raw"])
	}
}

// ha.write is checked here, where the request starts, before anything moves.
func TestClusterSwitchoverNeedsHAWrite(t *testing.T) {
	ctl, calls := swCtl(t, readyStatus(), startedAnswer)
	cs := &fakeCoreSwitch{}
	for name, perms := range map[string][]auth.Permission{"ha.read": {auth.PermHARead}, "none": {}} {
		for _, pair := range []string{"dns", "ims"} {
			if st, _ := swAPI(t, Deps{HA: ctl, CoreSwitch: cs}, perms).post(map[string]any{"pair": pair, "node": "b"}); st != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, pair, st)
			}
		}
	}
	if st, _ := swAPI(t, Deps{HA: ctl, CoreSwitch: cs}, nil).post(map[string]any{"pair": "dns", "node": "b"}); st != http.StatusUnauthorized {
		t.Errorf("signed out: %d", st)
	}
	if len(*calls) != 0 || len(cs.asked) != 0 {
		t.Errorf("moved: %v %v", *calls, cs.asked)
	}
	// The body is checked.
	e := swAPI(t, Deps{HA: ctl, CoreSwitch: cs}, writer)
	for _, b := range []map[string]any{{"pair": "smf", "node": "b"}, {"pair": "dns", "node": "c"}, {"pair": "dns"}} {
		if st, _ := e.post(b); st != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", b, st)
		}
	}
}

// The standby has no sign-in: the switchover is refused there.
func TestClusterSwitchoverOnStandby(t *testing.T) {
	ctl, _ := swCtl(t, readyStatus(), startedAnswer)
	rr := httptest.NewRecorder()
	NewServer(Deps{HA: ctl}).StandbyHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/ha/cluster/switchover", strings.NewReader(`{"pair":"dns","node":"b"}`)))
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusServiceUnavailable || out["code"] != "ha.cluster_switchover" || !strings.Contains(out["detail"].(string), "sign in on the active node") {
		t.Errorf("%d %s", rr.Code, rr.Body)
	}
}

// coreVerdicts is the core's model with the core's own switch verdicts.
func coreVerdicts() *cluster.Model {
	m := coreModel()
	m.Pairs[0].Switch = cluster.CanSwitch()
	m.Pairs[1].Switch = cluster.NoSwitch(cluster.SwitchAbsent)
	m.Pairs[2].Switch = cluster.NoSwitch(cluster.SwitchAbsent)
	m.Pairs[3].Switch = cluster.NoSwitch("Owner Link Down")
	return m
}

func switches(m cluster.Model) []cluster.Switch {
	out := make([]cluster.Switch, len(m.Pairs))
	for i, p := range m.Pairs {
		out[i] = p.Switch
	}
	return out
}

// GET /ha/cluster says per pair whether this node can switch it.
func TestClusterSwitchAvailability(t *testing.T) {
	ctl, _ := swCtl(t, readyStatus(), startedAnswer)
	can, no := cluster.CanSwitch(), cluster.NoSwitch
	m := coreVerdicts()
	m.Pairs[1] = cluster.Pair{Kind: cluster.KindIMS, Product: "EasyIMS", State: "ok", Paired: true, Floating: []cluster.Address{}, Nodes: []cluster.Node{},
		Switch: cluster.NoSwitch("EasyIMS Not Answering")}
	older := coreModel() // a core that sets no switch
	older.Pairs[1] = m.Pairs[1]
	older.Pairs[1].Switch = cluster.Switch{}
	stale := readyStatus()
	stale.Updated = time.Now().Add(-time.Hour)
	staleCtl, _ := swCtl(t, stale, startedAnswer)
	standby := readyStatus()
	standby.Role = ha.RoleStandby
	standbyCtl, _ := swCtl(t, standby, startedAnswer)
	single, _ := endpointFixture(t, "0.0.0.0:8443", false)
	for name, c := range map[string]struct {
		d    Deps
		want []cluster.Switch
	}{
		// Live: the core's verdicts; this EasyDNS pair (unowned) its own.
		"live": {Deps{HA: ctl, Cluster: fakeCluster{m: m}}, []cluster.Switch{can, no("EasyIMS Not Answering"), no(cluster.SwitchAbsent), can}},
		"older core": {Deps{HA: ctl, Cluster: fakeCluster{m: older}},
			[]cluster.Switch{no("Packet Core Too Old To Switch"), no("Packet Core Too Old To Switch"), no(cluster.SwitchAbsent), can}},
		"kept view": {Deps{HA: ctl, Cluster: fakeCluster{m: m, at: time.Now().Add(-10 * time.Minute)}},
			[]cluster.Switch{no("Packet Core Not Answering"), no("Packet Core Not Answering"), no(cluster.SwitchAbsent), can}},
		"no source": {Deps{HA: ctl, Cluster: fakeCluster{err: sources.ErrNoSource}},
			[]cluster.Switch{no("Packet Core Not Linked"), no("Packet Core Not Linked"), no("Packet Core Not Linked"), can}},
		"no reader": {Deps{HA: ctl}, []cluster.Switch{no("Packet Core Not Linked"), no("Packet Core Not Linked"), no("Packet Core Not Linked"), can}},
		"failed": {Deps{HA: ctl, Cluster: fakeCluster{err: errors.New("refused")}},
			[]cluster.Switch{no("Packet Core Not Answering"), no("Packet Core Not Answering"), no("Packet Core Not Answering"), can}},
		"stale controller": {Deps{HA: staleCtl, Cluster: fakeCluster{m: m}}, []cluster.Switch{can, no("EasyIMS Not Answering"), no(cluster.SwitchAbsent), no("HA Controller Not Answering")}},
		"not active":       {Deps{HA: standbyCtl, Cluster: fakeCluster{m: m}}, []cluster.Switch{can, no("EasyIMS Not Answering"), no(cluster.SwitchAbsent), no(cluster.SwitchStandby)}},
		"single":           {Deps{HA: single.HA, Cluster: fakeCluster{m: m}}, []cluster.Switch{can, no("EasyIMS Not Answering"), no(cluster.SwitchAbsent), no(cluster.SwitchSingle)}},
	} {
		code, got := getCluster(t, c.d, auth.PermHARead)
		if code != http.StatusOK || len(got.Pairs) != 4 {
			t.Fatalf("%s: %d", name, code)
		}
		for i, w := range c.want {
			if g := switches(got)[i]; g != w {
				t.Errorf("%s: %s: %+v, want %+v", name, got.Pairs[i].Kind, g, w)
			}
		}
	}
	// The standby: nothing is switched from it.
	rr := httptest.NewRecorder()
	NewServer(Deps{HA: standbyCtl}).StandbyHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/ha/cluster", nil))
	var sm cluster.Model
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &sm) != nil || len(sm.Pairs) != 4 {
		t.Fatalf("standby: %d %s", rr.Code, rr.Body)
	}
	for _, p := range sm.Pairs {
		if p.Switch != no(cluster.SwitchStandby) {
			t.Errorf("standby %s: %+v", p.Kind, p.Switch)
		}
	}
	// Every pair carries a switch on the wire.
	if !strings.Contains(rr.Body.String(), `"switch":{"available":false,"reason":"Standby Node: Use The Active Node"}`) {
		t.Errorf("wire %s", rr.Body)
	}
}

// The owning core switches this EasyDNS pair with its owner token and the
// origin of the request (audited); it asks for no other pair here. While a
// core owns the node, a local administrator's request goes to the core,
// and GET /ha/cluster shows the core's verdict for the dns pair.
func TestClusterSwitchoverOwner(t *testing.T) {
	ctl, calls := swCtl(t, readyStatus(), startedAnswer)
	cs := &fakeCoreSwitch{}
	m := coreVerdicts()
	e := newOwnerEnvWith(t, nil, func(d *Deps) { d.HA, d.CoreSwitch, d.Cluster = ctl, cs, fakeCluster{m: m} })
	// Standalone: the administrator's dns request is local.
	if st, out := e.call("POST", "/ha/cluster/switchover", e.admin, map[string]any{"pair": "dns", "node": "b"}); st != 200 || out["accepted"] != true {
		t.Fatalf("standalone: %d %v", st, out["_raw"])
	}
	if st, out := e.call("GET", "/ha/cluster", e.admin, nil); st != 200 || !strings.Contains(out["_raw"].(string), `"kind":"dns"`) ||
		!switchOf(t, out, "dns").Available {
		t.Errorf("standalone cluster: %d %v", st, out["_raw"])
	}
	res, err := e.claim(e.makeCode(), e.ownerOf())
	if err != nil {
		t.Fatal(err)
	}
	origin := map[string]any{"product": "EasyIMS", "host": "ims-a", "user": "alice", "via": "EasyOpen5GS core-a"}
	st, out := e.call("POST", "/ha/cluster/switchover", res.Token, map[string]any{"pair": "dns", "node": "b", "origin": origin})
	if st != 200 || out["accepted"] != true || out["reason"] != "started" {
		t.Fatalf("owner: %d %v", st, out["_raw"])
	}
	if len(*calls) != 2 || len(cs.asked) != 0 {
		t.Errorf("controller %v core %v", *calls, cs.asked)
	}
	au := e.audits("ha.cluster_switchover")
	if len(au) != 2 {
		t.Fatalf("audits %v", au)
	}
	if a := au[1]; a["actor_type"] != "token" || a["hop"] != "owner" || a["user"] != "alice" || a["origin"] != "EasyIMS ims-a" ||
		a["via"] != "EasyOpen5GS core-a" || a["accepted"] != true || a["result"] != "success" {
		t.Errorf("owner audit %v", a)
	}
	if a := au[0]; a["hop"] != "local" || a["user"] != "admin" || a["actor_type"] != "token" {
		t.Errorf("standalone audit %v", a)
	}
	// The owner's word for another pair is not taken here.
	st, out = e.call("POST", "/ha/cluster/switchover", res.Token, map[string]any{"pair": "ims", "node": "b", "origin": origin})
	wantProblem(t, "owner ims", st, out, http.StatusUnprocessableEntity, "ha.cluster_switchover")
	if len(cs.asked) != 0 {
		t.Errorf("the owner's request was passed on: %v", cs.asked)
	}
	// The administrator, now that a core owns the pair: to the core.
	host, _ := os.Hostname()
	if st, out := e.call("POST", "/ha/cluster/switchover", e.admin, map[string]any{"pair": "dns", "node": "b"}); st != 200 || out["accepted"] != true {
		t.Fatalf("owned admin: %d %v", st, out["_raw"])
	}
	if len(cs.asked) != 1 || cs.asked[0] != "dns/b/admin/"+host || len(*calls) != 2 {
		t.Errorf("asked %v controller %v", cs.asked, *calls)
	}
	if a := e.audits("ha.cluster_switchover"); a[len(a)-1]["hop"] != "core link" {
		t.Errorf("audit %v", a[len(a)-1])
	}
	// GET /ha/cluster: the dns pair's switch is the core's verdict.
	_, out = e.call("GET", "/ha/cluster", e.admin, nil)
	if sw := switchOf(t, out, "dns"); sw.Available || sw.Reason != "Owner Link Down" {
		t.Errorf("owned dns switch %+v", sw)
	}
	if sw := switchOf(t, out, "core"); !sw.Available {
		t.Errorf("core switch %+v", sw)
	}
}

func switchOf(t *testing.T, out map[string]any, kind string) cluster.Switch {
	t.Helper()
	var m cluster.Model
	if err := json.Unmarshal([]byte(out["_raw"].(string)), &m); err != nil {
		t.Fatal(err)
	}
	for _, p := range m.Pairs {
		if p.Kind == kind {
			return p.Switch
		}
	}
	t.Fatalf("no %s pair", kind)
	return cluster.Switch{}
}

// EasyManager owns the node, the core is the delegate: Make Active works for the manager (owner) and for the core
// (delegate, with the origin of the request), pair dns only; an administrator's request goes to the core, which is
// the hub; every other HA write stays refused for the delegate.
func TestClusterSwitchoverDelegateAndManager(t *testing.T) {
	ctl, calls := swCtl(t, readyStatus(), startedAnswer)
	cs := &fakeCoreSwitch{}
	e := newOwnerEnvWith(t, nil, func(d *Deps) { d.HA, d.CoreSwitch, d.Cluster = ctl, cs, fakeCluster{m: coreVerdicts()} })
	core, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := e.claimAsManager(e.transferCode(core.Token))
	if err != nil {
		t.Fatal(err)
	}
	origin := map[string]any{"product": "EasyIMS", "host": "ims-a", "user": "alice", "via": "EasyOpen5GS core-a"}
	// the delegate (the core): switches the dns pair, with the audited origin
	st, out := e.call("POST", "/ha/cluster/switchover", core.Token, map[string]any{"pair": "dns", "node": "b", "origin": origin})
	if st != 200 || out["accepted"] != true {
		t.Fatalf("delegate: %d %v", st, out["_raw"])
	}
	au := e.audits("ha.cluster_switchover")
	if a := au[len(au)-1]; a["hop"] != "delegate" || a["user"] != "alice" || a["origin"] != "EasyIMS ims-a" || a["result"] != "success" {
		t.Errorf("delegate audit %v", a)
	}
	// the delegate asks for no other pair here
	st, out = e.call("POST", "/ha/cluster/switchover", core.Token, map[string]any{"pair": "ims", "node": "b", "origin": origin})
	wantProblem(t, "delegate ims", st, out, http.StatusUnprocessableEntity, "ha.cluster_switchover")
	// the manager (owner)
	st, out = e.call("POST", "/ha/cluster/switchover", mgr.Token, map[string]any{"pair": "dns", "node": "b"})
	if st != 200 || out["accepted"] != true {
		t.Fatalf("manager: %d %v", st, out["_raw"])
	}
	au = e.audits("ha.cluster_switchover")
	if a := au[len(au)-1]; a["hop"] != "owner" {
		t.Errorf("manager audit %v", a)
	}
	if len(cs.asked) != 0 || len(*calls) < 2 {
		t.Errorf("owner and delegate are not passed on: %v, controller %v", cs.asked, *calls)
	}
	// plain POST /ha/switchover (older cores): the delegate may, an administrator may not
	if st, out := e.call("POST", "/ha/switchover", core.Token, nil); st != 200 {
		t.Errorf("delegate plain switchover: %d %v", st, out["_raw"])
	}
	st, out = e.call("POST", "/ha/switchover", e.admin, nil)
	wantProblem(t, "admin plain switchover", st, out, http.StatusConflict, "managed_by_easymanager")
	// every other HA write stays the owner's
	st, out = e.call("POST", "/ha/maintenance", core.Token, map[string]any{"on": true})
	wantProblem(t, "delegate maintenance", st, out, http.StatusConflict, "managed_by_easymanager")
}
