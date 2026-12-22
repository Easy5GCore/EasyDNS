package hasync

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

type memStore struct {
	st    State
	ok    bool
	saves int
}

func (m *memStore) Load(context.Context) (State, bool, error) { return m.st, m.ok, nil }

func (m *memStore) Save(_ context.Context, st State) error {
	m.st, m.ok = st, true
	m.saves++
	return nil
}

type fakePeer struct {
	reqs []hapeer.RenderRequest
	// answer makes the report of a request (nil: done with zones).
	answer func(req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error)
	zones  []hapeer.ZoneSerial
}

func (f *fakePeer) Render(_ context.Context, req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
	f.reqs = append(f.reqs, req)
	if f.answer != nil {
		return f.answer(req)
	}
	return &hapeer.RenderStatus{ID: req.ID, State: hapeer.StateDone, Version: req.Version, Zones: f.zones, Lines: []string{}}, false, nil
}

type fakeDNS struct {
	plan     *dnsplan.Plan
	last     *deploy.DeployRecord
	running  uint64
	promoted []dnsplan.Node
	promoteF func() (uint64, error)
}

func (f *fakeDNS) Applied(context.Context) (*dnsplan.Plan, bool) { return f.plan, f.plan != nil }
func (f *fakeDNS) LastVerified(context.Context) (*deploy.DeployRecord, error) {
	return f.last, nil
}
func (f *fakeDNS) Running() uint64 { return f.running }
func (f *fakeDNS) Promote(_ context.Context, n dnsplan.Node, _ audit.Actor) (uint64, error) {
	f.promoted = append(f.promoted, n)
	if f.promoteF != nil {
		return f.promoteF()
	}
	return 7, nil
}

type fakeSecrets struct {
	m    map[string]string
	desc map[string]string
}

func (f *fakeSecrets) Get(_ context.Context, name string) (string, error) {
	v, ok := f.m[name]
	if !ok {
		return "", secretstore.ErrNotFound
	}
	return v, nil
}

func (f *fakeSecrets) Put(_ context.Context, name, value, desc string) (bool, error) {
	f.m[name], f.desc[name] = value, desc
	return true, nil
}

// thisNode is node a; its peer b.
func thisNode() (hanode.Node, error) {
	return hanode.Node{ID: "a", Loopback: netip.MustParseAddr("192.0.2.11"), Link: netip.MustParseAddr("203.0.113.251"),
		Peer: hanode.Peer{ID: "b", Loopback: netip.MustParseAddr("192.0.2.12"), Link: netip.MustParseAddr("203.0.113.252")}}, nil
}

// pairPlan has a static zone (a primary on both nodes) and a signed one
// (the standby's secondary).
func pairPlan() *dnsplan.Plan {
	p := dnsplan.Default()
	p.Server.Listeners = append(p.Server.Listeners, dnsplan.Listener{Node: dnsplan.NodeLoopback, Role: dnsplan.RoleBoth})
	p.Server.NameServers = []dnsplan.NameServer{{Name: "ns1.example.net.", Node: dnsplan.NodeA}, {Name: "ns2.example.net.", Node: dnsplan.NodeB}}
	p.DNSSECPolicies = []dnsplan.DNSSECPolicy{{Name: "csk", Keys: []dnsplan.PolicyKey{{Role: "csk", Algorithm: "ecdsap256sha256"}}}}
	soa := &dnsplan.SOA{MName: "ns1.example.net.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 900, Expire: 1209600, Minimum: 300}
	p.Zones = []dnsplan.Zone{
		{Name: "example.net", Type: dnsplan.ZonePrimary, SOA: soa, Records: []dnsplan.RRSet{{Owner: "www", Type: "A", Data: []string{"192.0.2.80"}}}},
		{Name: "example.org", Type: dnsplan.ZonePrimary, SOA: soa, DNSSEC: &dnsplan.ZoneDNSSEC{Policy: "csk"},
			Records: []dnsplan.RRSet{{Owner: "@", Type: "A", Data: []string{"192.0.2.80"}}}},
	}
	return &p
}

type env struct {
	pair  *Pair
	store *memStore
	peer  *fakePeer
	dns   *fakeDNS
	now   time.Time
	lost  bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{store: &memStore{}, peer: &fakePeer{zones: []hapeer.ZoneSerial{{Zone: "example.net", Serial: 2026122201}, {Zone: "example.org", Serial: 0}}},
		dns: &fakeDNS{plan: pairPlan(), last: &deploy.DeployRecord{VersionID: 12, Status: deploy.DeployVerified, Zones: []dnsplan.ZoneFile{
			{Zone: "example.net", Path: dnsplan.ZoneDir + "/db.example.net", Serial: 2026122201},
			{Zone: "example.org", Path: dnsplan.ZoneDir + "/db.example.org", Serial: 2026122203},
		}}},
		now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	e.pair = &Pair{Store: e.store, Peer: e.peer, DNS: e.dns, Node: thisNode, Now: func() time.Time { return e.now },
		PeerLost: func(context.Context) bool { return e.lost },
		GTID:     func(context.Context) (string, error) { return "0-1-42\n", nil },
		RoleFile: filepath.Join(t.TempDir(), "bind-role.json")}
	return e
}

// TestAfterDeploy: the standby serves the version: not degraded, the
// version recorded, the GTID passed on; a signed zone (the standby's
// secondary) needs only to be there.
func TestAfterDeploy(t *testing.T) {
	e := newEnv(t)
	detail, err := e.pair.AfterDeploy(context.Background(), 12)
	if err != nil || !strings.Contains(detail, "serves version 12") {
		t.Fatalf("%q %v", detail, err)
	}
	if len(e.peer.reqs) != 1 || e.peer.reqs[0].GTID != "0-1-42" || e.peer.reqs[0].Version != 12 {
		t.Errorf("requests %+v", e.peer.reqs)
	}
	if st := e.store.st; st.Degraded || st.Version != 12 || st.StandbyNode != "b" || st.Last == nil {
		t.Errorf("state %+v", st)
	}
	ps, err := e.pair.PairState(context.Background())
	if err != nil || ps.Degraded || ps.ReasonCode != "" || ps.Version != 12 || len(ps.Zones) != 2 || ps.Standby == nil {
		t.Errorf("pair state %+v %v", ps, err)
	}
}

// TestAfterDeployDegraded: each way a standby does not follow degrades
// the pair with its code; the degraded state keeps its start time.
func TestAfterDeployDegraded(t *testing.T) {
	cases := []struct {
		name   string
		answer func(req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error)
		zones  []hapeer.ZoneSerial
		lost   bool
		code   string
		reason string
	}{
		{name: "unreachable", answer: func(hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
			return nil, false, errors.New("dial tcp: connection refused")
		}, code: hapeer.ReasonUnreachable, reason: "connection refused"},
		{name: "timeout", answer: func(req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
			return &hapeer.RenderStatus{ID: req.ID, State: hapeer.StateStarted}, true, nil
		}, code: hapeer.ReasonTimeout, reason: "in time"},
		{name: "failed", answer: func(req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
			return &hapeer.RenderStatus{ID: req.ID, State: hapeer.StateFailed, Error: "named-checkconf: unknown option"}, false, nil
		}, code: hapeer.ReasonRenderFailed, reason: "unknown option"},
		{name: "replication", answer: func(req hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
			return &hapeer.RenderStatus{ID: req.ID, State: hapeer.StateFailed, Error: "replication is behind: position 0-1-42 not reached within 60 s"}, false, nil
		}, code: hapeer.ReasonReplicationBehind, reason: "0-1-42"},
		{name: "serial", zones: []hapeer.ZoneSerial{{Zone: "example.net", Serial: 2026122101}, {Zone: "example.org", Serial: 1}},
			code: hapeer.ReasonSerialMismatch, reason: "example.net has serial 2026122101, this node 2026122201"},
		{name: "missing", zones: []hapeer.ZoneSerial{{Zone: "example.net", Serial: 2026122201}},
			code: hapeer.ReasonSerialMismatch, reason: "example.org is missing"},
		{name: "lost", lost: true, code: hapeer.ReasonPeerLost, reason: "neither path"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.peer.answer, e.lost = c.answer, c.lost
			if c.zones != nil {
				e.peer.zones = c.zones
			}
			_, err := e.pair.AfterDeploy(context.Background(), 12)
			if err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("got %v", err)
			}
			st := e.store.st
			if !st.Degraded || st.ReasonCode != c.code || st.Since == nil || st.Version != 0 {
				t.Errorf("state %+v", st)
			}
			if c.lost && len(e.peer.reqs) != 0 {
				t.Error("a lost peer was asked")
			}
			since := *st.Since
			e.now = e.now.Add(time.Minute)
			_, _ = e.pair.AfterDeploy(context.Background(), 12)
			if !e.store.st.Since.Equal(since) {
				t.Error("the degraded state's start moved")
			}
			ps, _ := e.pair.PairState(context.Background())
			if !ps.Degraded || ps.ReasonCode != c.code || ps.Reason == "" {
				t.Errorf("pair state %+v", ps)
			}
		})
	}
}

// TestCatchUp: the loop asks the standby when it is behind, never asked,
// or degraded (after the retry time); not while a deployment runs or
// when it serves the version; a lost peer is recorded without asking.
func TestCatchUp(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if err := hapeer.WriteBindRole(e.pair.RoleFile, hapeer.BindRole{Role: dnsplan.NodeActive}); err != nil {
		t.Fatal(err)
	}
	e.dns.running = 3
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 0 {
		t.Fatal("asked while a deployment runs")
	}
	e.dns.running = 0
	e.pair.tick(ctx) // never asked
	if len(e.peer.reqs) != 1 || e.store.st.Version != 12 {
		t.Fatalf("never asked: %d requests, %+v", len(e.peer.reqs), e.store.st)
	}
	e.pair.tick(ctx) // up to date
	if len(e.peer.reqs) != 1 {
		t.Error("asked though the standby serves the version")
	}
	e.dns.last.VersionID = 13 // behind
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 2 || e.store.st.Version != 13 {
		t.Errorf("behind: %d requests", len(e.peer.reqs))
	}
	// Degraded: asked again after the retry time only.
	e.dns.last.VersionID = 14
	e.peer.answer = func(hapeer.RenderRequest) (*hapeer.RenderStatus, bool, error) {
		return nil, false, errors.New("refused")
	}
	e.pair.tick(ctx)
	if !e.store.st.Degraded || len(e.peer.reqs) != 3 {
		t.Fatalf("degraded: %+v", e.store.st)
	}
	e.now = e.now.Add(30 * time.Second)
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 3 {
		t.Error("asked again before the retry time")
	}
	e.peer.answer = nil
	e.now = e.now.Add(31 * time.Second)
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 4 || e.store.st.Degraded {
		t.Errorf("after the retry time: %d requests, %+v", len(e.peer.reqs), e.store.st)
	}
	// The peer lost: degraded at once, without asking, once.
	e.lost = true
	saves := e.store.saves
	e.pair.tick(ctx)
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 4 || e.store.st.ReasonCode != hapeer.ReasonPeerLost || e.store.saves != saves+1 {
		t.Errorf("lost: %d requests, %d saves, %+v", len(e.peer.reqs), e.store.saves-saves, e.store.st)
	}
	// Heard again: asked at once.
	e.lost = false
	e.pair.tick(ctx)
	if len(e.peer.reqs) != 5 || e.store.st.Degraded {
		t.Errorf("heard again: %d requests, %+v", len(e.peer.reqs), e.store.st)
	}
}

// TestTakeOver: the API's start on a node that became active takes the
// DNS side over unless named serves the active view or the pairing's
// redeploy is pending; a failed takeover is tried again after its retry
// time.
func TestTakeOver(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.pair.Start(ctx)
	if len(e.dns.promoted) != 1 || e.dns.promoted[0].Role != dnsplan.NodeActive || e.dns.promoted[0].Self != "a" ||
		e.dns.promoted[0].PeerLink != netip.MustParseAddr("203.0.113.252") {
		t.Fatalf("promoted %+v", e.dns.promoted)
	}
	e.pair.tick(ctx) // the role file still says standby: within the retry time
	if len(e.dns.promoted) != 1 {
		t.Error("promoted again at once")
	}
	e.now = e.now.Add(6 * time.Minute)
	e.pair.tick(ctx)
	if len(e.dns.promoted) != 2 {
		t.Error("a failed takeover was not tried again")
	}
	if err := hapeer.WriteBindRole(e.pair.RoleFile, hapeer.BindRole{Role: dnsplan.NodeActive}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(6 * time.Minute)
	e.pair.tick(ctx)
	e.pair.Start(ctx)
	if len(e.dns.promoted) != 2 {
		t.Error("promoted though named serves the active view")
	}
	// The pairing's redeploy is pending: it deploys the active view.
	e2 := newEnv(t)
	e2.pair.RedeployFile = filepath.Join(t.TempDir(), "redeploy.json")
	if err := os.WriteFile(e2.pair.RedeployFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	e2.pair.Start(ctx)
	if len(e2.dns.promoted) != 0 {
		t.Error("promoted though the pairing's redeploy is pending")
	}
}

// TestEnsureKey: the pair's internal TSIG key is created once (32 random
// bytes, base64) with its description.
func TestEnsureKey(t *testing.T) {
	ctx := context.Background()
	s := &fakeSecrets{m: map[string]string{}, desc: map[string]string{}}
	created, err := EnsureKey(ctx, s)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	v := s.m[dnsplan.HAKeySecretRef]
	if b, err := base64.StdEncoding.DecodeString(v); err != nil || len(b) != 32 {
		t.Errorf("key of %d bytes: %v", len(b), err)
	}
	if s.desc[dnsplan.HAKeySecretRef] != KeyDescription {
		t.Errorf("description %q", s.desc[dnsplan.HAKeySecretRef])
	}
	if created, err := EnsureKey(ctx, s); err != nil || created || s.m[dnsplan.HAKeySecretRef] != v {
		t.Errorf("second call: %v %v", created, err)
	}
}
