package sources

import (
	"crypto/x509"
	"slices"
	"strings"
	"testing"
	"time"
)

const fixtureL3 = "easyopen5gs-l3-dns-clients.json"

// nodeOf is a source's node as the API shows it.
func (r *rig) nodeOf(id, key string) SourceNode {
	r.t.Helper()
	src, err := r.svc.Get(r.ctx, id)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, n := range r.svc.ViewOf(r.ctx, src).Nodes {
		if n.Node == key || (key == "" && n.Node == "") {
			return n
		}
	}
	return SourceNode{}
}

// matchClients is the match-clients of the source's view in the plan in
// force.
func (r *rig) matchClients(view string) []string {
	r.dns.mu.Lock()
	defer r.dns.mu.Unlock()
	if r.dns.applied == nil {
		return nil
	}
	for _, v := range r.dns.applied.Views {
		if v.Name == view {
			return v.MatchClients
		}
	}
	return nil
}

func equal(a []string, b ...string) bool { return slices.Equal(a, b) }

// A two-node core: paired through node a, both nodes learned from the
// pairing's api_nodes (each with its own CA); the standby answers 503
// ha.standby and its role is read over its own pinned connection. After a
// switchover node b serves: its revision goes back (a full resync, the
// same records), its client addresses join a's in the view; then the
// same revision comes back with other records (a hash mismatch: resync,
// and the new records are deployed).
func TestHAStandbyAndFailover(t *testing.T) {
	r := newRig(t)
	p := newFakePair(t, fixtureL3)
	p.edit("b", 3, func(m map[string]any) { setClients(m, "198.51.100.21") })
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: p.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	v := r.svc.ViewOf(r.ctx, src)
	if !v.HA || len(v.Nodes) != 2 {
		t.Fatalf("nodes %+v", v.Nodes)
	}
	if a := v.Nodes[0]; a.Node != "a" || !a.Paired || !a.Answering || a.Role != "active" || a.PinState != PinVerified || a.URL != p.nodes["a"].base() {
		t.Errorf("node a %+v", a)
	}
	if b := v.Nodes[1]; b.Node != "b" || b.Paired || b.Answering || b.PinState != PinUnknown || b.URL != p.nodes["b"].base() {
		t.Errorf("node b %+v", b)
	}
	if pinA, _ := Pin([]byte(p.nodes["a"].ca.pem)); v.Nodes[0].Pin != pinA || v.Nodes[1].Pin == pinA {
		t.Errorf("each node pins its own CA: %s %s", v.Nodes[0].Pin, v.Nodes[1].Pin)
	}
	if got := r.dns.records(zone5GC, "nrf", "A"); !equal(got, "192.0.2.105") {
		t.Fatalf("nrf %v", got)
	}
	// The heartbeat asks the standby its role over its own pinned CA.
	eventually(t, "node b verified as the standby", func() bool {
		b := r.nodeOf(src.ID, "b")
		return b.PinState == PinVerified && b.Role == "standby" && b.LastAnswerAt != nil
	})
	if mc := r.matchClients("core-8d0c5a8e"); !slices.Contains(mc, "198.51.100.20") || slices.Contains(mc, "198.51.100.21") {
		t.Errorf("view before b answered %v", mc)
	}
	deploys := r.dns.deployCount()

	// Switchover: b serves, its replica at revision 2.
	p.edit("b", 2, nil)
	p.switchover("b")
	eventually(t, "the link follows node b", func() bool {
		return r.nodeOf(src.ID, "b").Answering && r.source(src.ID).Revision == 2
	})
	got := r.source(src.ID)
	if got.Resync == nil || !strings.Contains(got.Resync.Reason, "went back from 3 to 2") {
		t.Errorf("resync %+v", got.Resync)
	}
	eventually(t, "b's manifest accepted", func() bool { x := r.source(src.ID); return x.State == StateLinked && !held(x) })
	eventually(t, "both nodes' client addresses in the view", func() bool {
		mc := r.matchClients("core-8d0c5a8e")
		return slices.Contains(mc, "198.51.100.20") && slices.Contains(mc, "198.51.100.21")
	})
	if got := r.dns.records(zone5GC, "nrf", "A"); !equal(got, "192.0.2.105") {
		t.Errorf("nrf after the switchover %v", got)
	}
	eventually(t, "node a seen as the standby", func() bool { return r.nodeOf(src.ID, "a").Role == "standby" })

	// The same revision with other records: a full resync deploys them.
	p.edit("b", 2, func(m map[string]any) { setRecord(m, "nrf.5gc.mnc001.mcc001.3gppnetwork.org.", "192.0.2.205") })
	eventually(t, "b's new nrf served", func() bool { return equal(r.dns.records(zone5GC, "nrf", "A"), "192.0.2.205") })
	got = r.source(src.ID)
	if got.Resync == nil || !strings.Contains(got.Resync.Reason, "revision 2 came back with other records") {
		t.Errorf("resync %+v", got.Resync)
	}
	if r.dns.deployCount() <= deploys || !strings.Contains(r.dns.lastDeploy().Reason, "full resync") {
		t.Errorf("deploys %d reason %q", r.dns.deployCount(), r.dns.lastDeploy().Reason)
	}
	// A client address change on one node keeps the other's.
	p.edit("b", 3, func(m map[string]any) { setClients(m, "198.51.100.22") })
	eventually(t, "b's new address in the view, a's kept", func() bool {
		mc := r.matchClients("core-8d0c5a8e")
		return slices.Contains(mc, "198.51.100.20") && slices.Contains(mc, "198.51.100.22") && !slices.Contains(mc, "198.51.100.21")
	})
}

// A switchover in the middle of a long poll: node a's API restarts and
// cuts the poll; the same GET goes to node b at once (well before the
// poll's wait ends), whose replica is at a lower revision with other
// records: a full resync deploys them. Node b was learned from api_nodes
// in GET /link/dns once the active node knew its peer.
func TestHASwitchoverMidLongPoll(t *testing.T) {
	r := newRigWith(t, func(o *Options) { o.Wait = 20 })
	p := newFakePair(t, fixtureL3)
	p.peerKnown, p.dnsNodes = false, true
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: p.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if v := r.svc.ViewOf(r.ctx, src); !v.HA || len(v.Nodes) != 1 || v.Nodes[0].Node != "a" {
		t.Fatalf("nodes before a knows its peer %+v", v.Nodes)
	}
	// a reads b's record: its manifests list both nodes.
	p.mu.Lock()
	p.peerKnown = true
	p.mu.Unlock()
	p.edit("a", 9, nil)
	eventually(t, "node b learned from /link/dns", func() bool { return r.nodeOf(src.ID, "b").URL == p.nodes["b"].base() })
	eventually(t, "a long poll waits on node a", func() bool { return p.get(func() int { return p.polling["a"] }) > 0 })

	p.edit("b", 4, func(m map[string]any) { setRecord(m, "nrf.5gc.mnc001.mcc001.3gppnetwork.org.", "192.0.2.205") })
	start := time.Now()
	p.switchover("b")
	eventually(t, "b's records served", func() bool { return equal(r.dns.records(zone5GC, "nrf", "A"), "192.0.2.205") })
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the failover took %v (the poll's wait is 20s)", d)
	}
	got := r.source(src.ID)
	if got.Resync == nil || !strings.Contains(got.Resync.Reason, "went back from 9 to 4") || got.ActiveNode != "b" {
		t.Errorf("resync %+v active %s", got.Resync, got.ActiveNode)
	}
	if a := r.nodeOf(src.ID, "a"); a.LastError == "" && a.Role != "standby" {
		t.Errorf("node a %+v", a)
	}
}

// A node whose certificate doesn't chain to the CA the pair vouched for
// is refused: nothing is sent to it (no token), its pin state says so,
// and its replica is never taken; the source stays reachable through the
// other node and is not marked trust_failed while one node verifies.
func TestHANodeWithWrongCAIsRefused(t *testing.T) {
	r := newRig(t)
	p := newFakePair(t, fixtureL3)
	p.vouch["b"] = newFakeCA(t, "someone else's CA").pem
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: p.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "node b refused", func() bool {
		b := r.nodeOf(src.ID, "b")
		return b.PinState == PinMismatch && strings.Contains(b.LastError, "refused")
	})
	// b becomes active with other records: they are never taken.
	p.edit("b", 7, func(m map[string]any) { setRecord(m, "nrf.5gc.mnc001.mcc001.3gppnetwork.org.", "192.0.2.205") })
	p.switchover("b")
	eventually(t, "the source unreachable", func() bool { return r.source(src.ID).State == StateUnreachable })
	time.Sleep(300 * time.Millisecond)
	if got := r.dns.records(zone5GC, "nrf", "A"); !equal(got, "192.0.2.105") {
		t.Errorf("nrf %v: the refused node's records were taken", got)
	}
	if n := p.get(func() int { return p.tokenCalls["b"] }); n != 0 {
		t.Errorf("the token reached the refused node %d times", n)
	}
	if st := r.source(src.ID).State; st == StateTrustFailed {
		t.Errorf("state %s", st)
	}
	// a is active again: back to linked.
	p.switchover("a")
	eventually(t, "linked again through node a", func() bool { return r.source(src.ID).State == StateLinked })
}

// A single core (no api_nodes, as feat/easydns serves it) is one node:
// the address paired with.
func TestSingleCoreIsOneNode(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, fixtureL3, nil)
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a heartbeat", func() bool { return r.source(src.ID).LastHeartbeatAt != nil })
	v := r.svc.ViewOf(r.ctx, r.source(src.ID))
	if v.HA || len(v.Nodes) != 1 || v.Nodes[0].Node != "" || !v.Nodes[0].Paired || !v.Nodes[0].Answering || v.Nodes[0].Role != "" ||
		v.Nodes[0].PinState != PinVerified || !slices.Contains(v.Nodes[0].ClientAddresses, "198.51.100.20") {
		t.Errorf("nodes %+v", v.Nodes)
	}
}

func TestClassify(t *testing.T) {
	standby := &Error{Status: 503, Code: "ha.standby"}
	revoked := &Error{Status: 401, Code: "link.token_revoked", LinkState: "unlinked"}
	var tlsErr error = x509.UnknownAuthorityError{}
	cases := []struct {
		err  error
		want string
	}{
		{NodeErrors{{Node: "a", Err: standby}, {Node: "b", Err: tlsErr}}, StateUnreachable},
		{NodeErrors{{Node: "a", Err: tlsErr}, {Node: "b", Err: tlsErr}}, StateTrustFailed},
		{tlsErr, StateTrustFailed},
		{NodeErrors{{Node: "a", Err: standby}, {Node: "b", Err: revoked}}, StateUnlinked},
		{NodeErrors{{Node: "a", Err: standby}, {Node: "b", Err: standby}}, StateUnreachable},
		{&Error{Status: 403, Code: "forbidden"}, StateError},
	}
	for i, c := range cases {
		if got := classify(c.err); got != c.want {
			t.Errorf("%d: %v: %s, want %s", i, c.err, got, c.want)
		}
	}
}
