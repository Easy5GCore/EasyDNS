package deploy

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
)

// The pair: node loopbacks 192.0.2.11 (a) and 192.0.2.12 (b), pair link
// 203.0.113.251 (a) and 203.0.113.252 (b), the floating 192.0.2.30.
var (
	pairLoopA, pairLoopB = netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("192.0.2.12")
	pairLinkA, pairLinkB = netip.MustParseAddr("203.0.113.251"), netip.MustParseAddr("203.0.113.252")
)

func pairNode(self, role string) dnsplan.Node {
	if self == dnsplan.NodeA {
		return dnsplan.Node{Self: self, Role: role, Loopback: pairLoopA, PeerLoopback: pairLoopB, Link: pairLinkA, PeerLink: pairLinkB}
	}
	return dnsplan.Node{Self: self, Role: role, Loopback: pairLoopB, PeerLoopback: pairLoopA, Link: pairLinkB, PeerLink: pairLinkA}
}

const (
	pairStatic  = dnsplan.ZoneDir + "/db.example.net"
	pairSigned  = dnsplan.ZoneDir + "/db.example.org"
	pairDynamic = dnsplan.ZoneDir + "/db.dyn.example.net"
)

// pairTestPlan is a pair's plan: a static zone (a primary on both nodes), a
// signed and a dynamic zone (the active node's; secondaries on the
// standby), on each node's loopback and a floating address.
func pairTestPlan() dnsplan.Plan {
	p := dnsplan.Default()
	s := &p.Server
	s.Listeners = append(s.Listeners,
		dnsplan.Listener{Node: dnsplan.NodeLoopback, Role: dnsplan.RoleBoth},
		dnsplan.Listener{Address: "192.0.2.30", Port: 53, Role: dnsplan.RoleAuth, Service: "dns-auth", Node: dnsplan.NodeFloating})
	s.NameServers = []dnsplan.NameServer{{Name: "ns1.example.net.", Node: dnsplan.NodeA}, {Name: "ns2.example.net.", Node: dnsplan.NodeB}}
	s.Keys = []dnsplan.TSIGKey{{Name: "ddns", Algorithm: "hmac-sha256", SecretRef: "dns.tsig.ddns"}}
	p.DNSSECPolicies = []dnsplan.DNSSECPolicy{{Name: "csk", Keys: []dnsplan.PolicyKey{{Role: "csk", Algorithm: "ecdsap256sha256"}}}}
	p.Zones = []dnsplan.Zone{
		{Name: "example.net", Type: dnsplan.ZonePrimary, SOA: soa(), Records: []dnsplan.RRSet{
			{Owner: "www", Type: "A", Data: []string{"192.0.2.80"}},
		}},
		{Name: "example.org", Type: dnsplan.ZonePrimary, SOA: soa(), DNSSEC: &dnsplan.ZoneDNSSEC{Policy: "csk"}, Records: []dnsplan.RRSet{
			{Owner: "@", Type: "A", Data: []string{"192.0.2.80"}},
		}},
		{Name: "dyn.example.net", Type: dnsplan.ZonePrimary, SOA: soa(), AllowUpdate: []string{"key ddns"}, Records: []dnsplan.RRSet{
			{Owner: "printer", Type: "A", Data: []string{"192.0.2.150"}},
		}},
	}
	return p
}

// fakePair is the pair deploy (hasync).
type fakePair struct {
	versions []uint64
	err      error
}

func (f *fakePair) AfterDeploy(_ context.Context, version uint64) (string, error) {
	f.versions = append(f.versions, version)
	if f.err != nil {
		return "", f.err
	}
	return fmt.Sprintf("the standby node b serves version %d", version), nil
}

// newNodeEnv is a node of a pair on the shared (replicated) store.
func newNodeEnv(t *testing.T, store *memStore, secrets *fakeSecrets, node *dnsplan.Node, pair PairSync) *env {
	t.Helper()
	e := &env{store: store, agent: newFakeAgent(), secrets: secrets, jobs: &fakeJobs{}, engine: &fakeEngine{},
		now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	e.p = New(Options{Store: store, Agent: e.agent, Secrets: secrets, Jobs: e.jobs, Engine: e.engine, Now: func() time.Time { return e.now },
		Node: func(context.Context) (dnsplan.Node, error) { return *node, nil }, Pair: pair, RoleFile: filepath.Join(t.TempDir(), "bind-role.json")})
	e.p.verifyWait = 1
	return e
}

func pairSecrets() *fakeSecrets {
	s := newFakeSecrets()
	s.m["dns.tsig.ddns"] = "c2VjcmV0LWRkbnMtMDEyMzQ1Njc4OWFiY2RlZg=="
	s.m[dnsplan.HAKeySecretRef] = "aGEtcGFpci1rZXktMDEyMzQ1Njc4OWFiY2RlZmdo"
	return s
}

func role(t *testing.T, e *env) hapeer.BindRole {
	t.Helper()
	r, ok, err := hapeer.ReadBindRole(e.p.roleFile)
	if err != nil || !ok {
		t.Fatalf("bind-role.json: %v %v", ok, err)
	}
	return r
}

func lastDeploy(t *testing.T, s *memStore) DeployRecord {
	t.Helper()
	ds, err := s.Deploys(context.Background(), 1)
	if err != nil || len(ds) == 0 {
		t.Fatalf("deploys: %v", err)
	}
	return ds[0]
}

func zoneSerial(d DeployRecord, path string) uint32 {
	for _, z := range d.Zones {
		if z.Path == path {
			return z.Serial
		}
	}
	return 0
}

// TestPairDeployOnActive: a deployment on the active node renders its
// view (the HA key masked in the stage), records named's role and brings
// the standby along; a standby that does not follow degrades the pair
// without failing the deployment.
func TestPairDeployOnActive(t *testing.T) {
	ctx := context.Background()
	store, secrets := &memStore{}, pairSecrets()
	nodeA := pairNode(dnsplan.NodeA, dnsplan.NodeActive)
	pair := &fakePair{}
	a := newNodeEnv(t, store, secrets, &nodeA, pair)
	if _, err := a.p.SaveDraft(ctx, pairTestPlan()); err != nil {
		t.Fatal(err)
	}
	_, j := a.deploy(t)
	if j.Status != jobs.StatusSucceeded {
		t.Fatalf("deploy: %s %s", j.Status, j.Error)
	}
	d := lastDeploy(t, store)
	if len(pair.versions) != 1 || pair.versions[0] != d.VersionID || d.VersionID == 0 {
		t.Fatalf("pair step: %v (version %d)", pair.versions, d.VersionID)
	}
	if r := role(t, a); r.Role != dnsplan.NodeActive || r.Version != d.VersionID || r.Error != "" {
		t.Errorf("role %+v", r)
	}
	for _, p := range []string{pairStatic, pairSigned, pairDynamic} {
		if a.agent.files[p] == "" {
			t.Errorf("the active node does not serve %s", p)
		}
	}
	for _, st := range a.agent.staged {
		for _, f := range st.Files {
			if strings.Contains(f.Content, secrets.m[dnsplan.HAKeySecretRef]) {
				t.Errorf("%s carries the HA key unmasked", f.Path)
			}
		}
	}
	if !strings.Contains(a.agent.files[dnsplan.KeysPath], secrets.m[dnsplan.HAKeySecretRef]) {
		t.Error("keys.conf lacks the HA key")
	}
	if !slices.Contains(a.jobs.details, "the standby node b serves version "+fmt.Sprint(d.VersionID)) {
		t.Errorf("details %q", a.jobs.details)
	}
	// The standby does not follow: the deployment stands, the pair is degraded.
	pair.err = errors.New("the standby can't be reached over the pair link")
	st, _ := a.p.Load(ctx)
	pl := st.Plan
	pl.Zones[0].Records = append(pl.Zones[0].Records, dnsplan.RRSet{Owner: "ftp", Type: "A", Data: []string{"192.0.2.81"}})
	if _, err := a.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	if _, j := a.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("degraded deploy: %s %s", j.Status, j.Error)
	}
	if !slices.ContainsFunc(a.jobs.details, func(s string) bool { return strings.HasPrefix(s, "the pair is degraded: the standby can't be reached") }) {
		t.Errorf("details %q", a.jobs.details)
	}
	if d2 := lastDeploy(t, store); d2.Status != DeployVerified || len(pair.versions) != 2 || pair.versions[1] != d2.VersionID {
		t.Errorf("second deploy %+v, pair %v", d2.Status, pair.versions)
	}
	// Missing HA key: the plan does not validate on a pair.
	delete(secrets.m, dnsplan.HAKeySecretRef)
	pv, err := a.p.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(pv.Problems, func(p dnsplan.Problem) bool {
		return strings.Contains(p.Message, "ha.tsig") && p.Severity == dnsplan.SeverityError
	}) {
		t.Errorf("no problem for the missing HA key: %+v", pv.Problems)
	}
}

// deployedPair deploys the pair plan on node a and renders node b's
// standby view, b's /etc/bind files carrying a hand edit first.
func deployedPair(t *testing.T) (a, b *env, nodeB *dnsplan.Node, store *memStore) {
	t.Helper()
	ctx := context.Background()
	store, secrets := &memStore{}, pairSecrets()
	nodeA := pairNode(dnsplan.NodeA, dnsplan.NodeActive)
	a = newNodeEnv(t, store, secrets, &nodeA, nil)
	if _, err := a.p.SaveDraft(ctx, pairTestPlan()); err != nil {
		t.Fatal(err)
	}
	if _, j := a.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("deploy: %s %s", j.Status, j.Error)
	}
	nb := pairNode(dnsplan.NodeB, dnsplan.NodeStandby)
	nodeB = &nb
	b = newNodeEnv(t, store, secrets, nodeB, nil)
	b.engine.base = map[string]string{dnsplan.LocalPath: "// stock\n"}
	b.agent.files[dnsplan.LocalPath] = "// stock\nzone \"hand.example\" { type primary; file \"x\"; };\n"
	return a, b, nodeB, store
}

// TestNodeRenderStandby: the standby render replaces /etc/bind whole with
// this node's view (no merge with what was there), serves the static zone
// as node a does, holds the signed and dynamic zones as secondaries
// (transferred again), records nothing in the database and records the
// standby role.
func TestNodeRenderStandby(t *testing.T) {
	ctx := context.Background()
	a, b, nodeB, store := deployedPair(t)
	deploys := len(store.deploys)
	rep, err := b.p.RenderNode(ctx, NodeRequest{Node: *nodeB, Retransfer: true})
	if err != nil {
		t.Fatalf("render: %v (%q)", err, rep.Lines)
	}
	if strings.Contains(b.agent.files[dnsplan.LocalPath], "hand.example") || !strings.Contains(b.agent.files[dnsplan.LocalPath], dnsplan.StandbyDir) {
		t.Errorf("named.conf.local was merged, not replaced:\n%s", b.agent.files[dnsplan.LocalPath])
	}
	if b.agent.files[pairStatic] != a.agent.files[pairStatic] {
		t.Error("the static zone differs between the nodes")
	}
	for _, p := range []string{pairSigned, pairDynamic} {
		if _, ok := b.agent.files[p]; ok {
			t.Errorf("the standby holds %s as a primary", p)
		}
	}
	if !slices.Contains(b.agent.calls, "retransfer example.org") || !slices.Contains(b.agent.calls, "retransfer dyn.example.net") {
		t.Errorf("calls %q", b.agent.calls)
	}
	secs := 0
	for _, z := range rep.Zones {
		if z.Secondary {
			secs++
		}
	}
	if !rep.Deployed || rep.Version == 0 || secs != 2 || len(rep.Zones) != 3 {
		t.Errorf("report %+v", rep)
	}
	if len(store.deploys) != deploys {
		t.Error("the standby render wrote to the database")
	}
	if r := role(t, b); r.Role != dnsplan.NodeStandby || r.Version != rep.Version {
		t.Errorf("role %+v", r)
	}
	// A failed render keeps the role named serves and says why.
	b.agent.failVerify = true
	b.agent.files[pairStatic] = "changed\n"
	if _, err := b.p.RenderNode(ctx, NodeRequest{Node: *nodeB}); err == nil {
		t.Fatal("a failed verification went unnoticed")
	}
	if r := role(t, b); r.Role != dnsplan.NodeStandby || r.Error == "" {
		t.Errorf("role after a failure %+v", r)
	}
	if b.agent.files[pairStatic] != "changed\n" {
		t.Error("the previous files were not put back")
	}
}

// TestPromotion: node b takes the active role over: the signed zone is
// renumbered above its standby copy's serial, the dynamic zone served from
// its copy (with its serial), their stale companions dropped; the takeover
// is a verified deployment of the same version (source ha-promotion) that
// the next deployment continues from, the files become the history's
// base, and the role says active.
func TestPromotion(t *testing.T) {
	ctx := context.Background()
	_, b, nodeB, store := deployedPair(t)
	if _, err := b.p.RenderNode(ctx, NodeRequest{Node: *nodeB}); err != nil {
		t.Fatal(err)
	}
	before := lastDeploy(t, store)
	signedCopy := zoneSerial(before, pairSigned) + 7
	dynSerial := zoneSerial(before, pairDynamic) + 3
	dynText := fmt.Sprintf("dyn.example.net. 300 IN SOA ns1.example.net. hostmaster.example.net. %d 3600 900 1209600 300\n"+
		"printer.dyn.example.net. 300 IN A 192.0.2.150\nlaptop.dyn.example.net. 300 IN A 192.0.2.151\n", dynSerial)
	b.agent.copies = map[string]agentapi.BindZoneCopy{
		"example.org":     {Serial: signedCopy, Text: "(signed copy)"},
		"dyn.example.net": {Serial: dynSerial, Text: dynText},
	}
	nodeB.Role = dnsplan.NodeActive
	id, err := b.p.Promote(ctx, *nodeB, audit.Actor{Type: "system", Name: "high availability"})
	if err != nil || id == 0 {
		t.Fatalf("promote: %d %v", id, err)
	}
	if j := b.wait(t, id); j.Status != jobs.StatusSucceeded || j.Kind != JobHAPromotion {
		t.Fatalf("promotion: %s %s %s", j.Kind, j.Status, j.Error)
	}
	d := lastDeploy(t, store)
	if d.Source != SourceHAPromotion || d.Status != DeployVerified || d.VersionID != before.VersionID {
		t.Fatalf("takeover row %+v", d)
	}
	if s := zoneSerial(d, pairSigned); s <= signedCopy {
		t.Errorf("signed serial %d, its copy %d", s, signedCopy)
	}
	if s := zoneSerial(d, pairDynamic); s != dynSerial || b.agent.files[pairDynamic] != dynText {
		t.Errorf("dynamic serial %d (want %d), file %q", s, dynSerial, b.agent.files[pairDynamic])
	}
	if zoneSerial(d, pairStatic) != zoneSerial(before, pairStatic) {
		t.Error("the static zone was renumbered")
	}
	staged := b.agent.staged[len(b.agent.staged)-1]
	if !slices.Equal(staged.Fresh, []string{pairDynamic, pairSigned}) {
		t.Errorf("fresh %q", staged.Fresh)
	}
	if r := role(t, b); r.Role != dnsplan.NodeActive || r.Version != before.VersionID || r.Error != "" {
		t.Errorf("role %+v", r)
	}
	if base := b.engine.base[dnsplan.LocalPath]; base != b.agent.files[dnsplan.LocalPath] {
		t.Error("named.conf.local is not the history's base after the takeover")
	}
	if b.p.Running() != 0 {
		t.Error("the deployment slot is still held")
	}
	// The next deployment on node b continues from the takeover's serials.
	st, _ := b.p.Load(ctx)
	pl := st.Plan
	pl.Zones[1].Records = append(pl.Zones[1].Records, dnsplan.RRSet{Owner: "www", Type: "A", Data: []string{"192.0.2.81"}})
	if _, err := b.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	if _, j := b.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("deploy after the takeover: %s %s", j.Status, j.Error)
	}
	if next := lastDeploy(t, store); zoneSerial(next, pairSigned) <= zoneSerial(d, pairSigned) {
		t.Errorf("signed serial went from %d to %d", zoneSerial(d, pairSigned), zoneSerial(next, pairSigned))
	}
}

// TestPromotionOfALivePrimary: a takeover on a node that already serves
// the zones as their primary (it was active; the role file is missing
// after an upgrade) leaves them as they are, even with stale standby
// copies left from an earlier standby spell: no copy replaces the dynamic
// zone, the signed zone is not renumbered, nothing is dropped as stale.
func TestPromotionOfALivePrimary(t *testing.T) {
	ctx := context.Background()
	a, _, _, store := deployedPair(t)
	before := lastDeploy(t, store)
	dynFile := a.agent.files[pairDynamic]
	stale := fmt.Sprintf("dyn.example.net. 300 IN SOA ns1.example.net. hostmaster.example.net. %d 3600 900 1209600 300\n", zoneSerial(before, pairDynamic)-5)
	a.agent.copies = map[string]agentapi.BindZoneCopy{
		"example.org":     {Serial: zoneSerial(before, pairSigned) + 40, Text: "(stale signed copy)"},
		"dyn.example.net": {Serial: zoneSerial(before, pairDynamic) - 5, Text: stale},
	}
	nodeA := pairNode(dnsplan.NodeA, dnsplan.NodeActive)
	id, err := a.p.Promote(ctx, nodeA, audit.Actor{Type: "system", Name: "high availability"})
	if err != nil || id == 0 {
		t.Fatalf("promote: %d %v", id, err)
	}
	if j := a.wait(t, id); j.Status != jobs.StatusSucceeded {
		t.Fatalf("promotion: %s %s", j.Status, j.Error)
	}
	staged := a.agent.staged[len(a.agent.staged)-1]
	if len(staged.Fresh) != 0 {
		t.Errorf("fresh %q", staged.Fresh)
	}
	// The dynamic zone's journal may hold updates: named serves a serial
	// above its file's, which the verification accepts.
	for _, z := range staged.Zones {
		if z.Path == pairDynamic && !z.Signed {
			t.Errorf("the dynamic zone must be allowed a higher serial: %+v", z)
		}
	}
	if a.agent.files[pairDynamic] != dynFile {
		t.Errorf("the dynamic zone was replaced: %q", a.agent.files[pairDynamic])
	}
	d := lastDeploy(t, store)
	if zoneSerial(d, pairSigned) != zoneSerial(before, pairSigned) || zoneSerial(d, pairDynamic) != zoneSerial(before, pairDynamic) {
		t.Errorf("serials %d %d, were %d %d", zoneSerial(d, pairSigned), zoneSerial(d, pairDynamic), zoneSerial(before, pairSigned), zoneSerial(before, pairDynamic))
	}
	if r := role(t, a); r.Role != dnsplan.NodeActive || r.Error != "" {
		t.Errorf("role %+v", r)
	}
}

// TestDynamicZoneServedSerial: a deployment that rewrites a dynamic zone
// whose journal took updates (named serves a serial above the file's)
// numbers the new file above the served serial, never below it: the
// standby, its secondary, would not transfer a lower one.
func TestDynamicZoneServedSerial(t *testing.T) {
	ctx := context.Background()
	a, _, _, store := deployedPair(t)
	before := lastDeploy(t, store)
	served := zoneSerial(before, pairDynamic) + 40
	a.agent.served = map[string]uint32{"dyn.example.net": served}
	st, _ := a.p.Load(ctx)
	pl := st.Plan
	pl.Zones[2].Records = append(pl.Zones[2].Records, dnsplan.RRSet{Owner: "scanner", Type: "A", Data: []string{"192.0.2.152"}})
	if _, err := a.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	if _, j := a.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("deploy: %s %s", j.Status, j.Error)
	}
	if s := zoneSerial(lastDeploy(t, store), pairDynamic); int32(s-served) <= 0 {
		t.Errorf("dynamic serial %d, named served %d", s, served)
	}
}

// TestDemotionSeedsTheStandbyCopies: node a, active so far, renders the
// standby view (a switchover): the signed and the dynamic zone it served
// as their primary get their standby copies from its own data (signed:
// the signed copy); a later standby render, already serving them as
// secondaries, seeds nothing.
func TestDemotionSeedsTheStandbyCopies(t *testing.T) {
	ctx := context.Background()
	a, _, _, _ := deployedPair(t)
	nodeA := pairNode(dnsplan.NodeA, dnsplan.NodeStandby)
	if _, err := a.p.RenderNode(ctx, NodeRequest{Node: nodeA, Retransfer: true}); err != nil {
		t.Fatal(err)
	}
	staged := a.agent.staged[len(a.agent.staged)-1]
	want := map[string]bool{"example.org": true, "dyn.example.net": false}
	if len(staged.Seed) != len(want) {
		t.Fatalf("seed %+v", staged.Seed)
	}
	for _, sd := range staged.Seed {
		if signed, ok := want[sd.Zone]; !ok || sd.Signed != signed || sd.From != dnsplan.ZoneDir+"/db."+sd.Zone {
			t.Errorf("seed %+v", sd)
		}
	}
	if _, err := a.p.RenderNode(ctx, NodeRequest{Node: nodeA}); err != nil {
		t.Fatal(err)
	}
	if staged := a.agent.staged[len(a.agent.staged)-1]; len(staged.Seed) != 0 {
		t.Errorf("a standby render seeded %+v", staged.Seed)
	}
}

// TestPromotionWithoutPlan: nothing deployed yet, the role is recorded at
// once and no job runs.
func TestPromotionWithoutPlan(t *testing.T) {
	nodeB := pairNode(dnsplan.NodeB, dnsplan.NodeActive)
	b := newNodeEnv(t, &memStore{}, pairSecrets(), &nodeB, nil)
	id, err := b.p.Promote(context.Background(), nodeB, audit.Actor{Type: "system"})
	if err != nil || id != 0 {
		t.Fatalf("promote: %d %v", id, err)
	}
	if r := role(t, b); r.Role != dnsplan.NodeActive {
		t.Errorf("role %+v", r)
	}
}
