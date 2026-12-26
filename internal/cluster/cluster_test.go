package cluster

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func noNulls(t *testing.T, m *Model) {
	t.Helper()
	b, _ := json.Marshal(m)
	for _, f := range []string{`"floating":null`, `"nodes":null`, `"pairs":null`} {
		if bytes.Contains(b, []byte(f)) {
			t.Errorf("%s in %s", f, b)
		}
	}
	if len(m.Pairs) != 4 {
		t.Fatalf("%d pairs", len(m.Pairs))
	}
	for i, k := range Kinds {
		if m.Pairs[i].Kind != k {
			t.Errorf("pair %d is %s, want %s", i, m.Pairs[i].Kind, k)
		}
	}
}

func pairLocal() Local {
	return Local{Now: t0, Paired: true, Self: "a", SelfRole: "active", PeerRole: "standby",
		PeerSeenLink: t0.Add(-2 * time.Second), PeerSeenMgmt: t0.Add(-time.Second), LinkUp: Bool(true),
		Auth: []string{"192.0.2.53"}, Recursive: []string{"192.0.2.54"},
		Nodes: []LocalNode{
			{ID: "a", Hostname: "dns-a.example.net", Management: "192.0.2.10", Transit: "198.51.100.10", Loopback: "198.51.100.110", Link: "192.0.2.110", NSName: "ns1.example.net.", Version: "v1"},
			{ID: "b", Hostname: "dns-b.example.net", Management: "192.0.2.11", Transit: "198.51.100.11", Loopback: "198.51.100.111", Link: "192.0.2.111", NSName: "ns2.example.net."},
		}}
}

func TestLocalPair(t *testing.T) {
	p := pairLocal().Pair()
	if p.Kind != KindDNS || p.Product != "EasyDNS" || p.Name != "dns-a.example.net" || p.Source != "local" || !p.Paired || p.State != "ok" ||
		p.Active != "a" || p.At == nil || !p.At.Equal(t0) || p.Reason != "" {
		t.Fatalf("%+v", p)
	}
	if len(p.Floating) != 2 || p.Floating[0] != (Address{Address: "192.0.2.53", Purpose: "dns-auth", Holder: "a"}) || p.Floating[1].Purpose != "dns-recursive" {
		t.Errorf("floating %+v", p.Floating)
	}
	a, b := p.Nodes[0], p.Nodes[1]
	if a.Role != "active" || a.Answering == nil || !*a.Answering || a.NSName != "ns1.example.net." || a.Loopback != "198.51.100.110" || a.Link != "192.0.2.110" {
		t.Errorf("a %+v", a)
	}
	if b.Role != "standby" || b.Answering == nil || !*b.Answering || b.NSName != "ns2.example.net." || b.LastHeard == nil || !b.LastHeard.Equal(t0.Add(-time.Second)) {
		t.Errorf("b %+v", b)
	}
	if h := p.Health; h == nil || !*h.HeartbeatUp || !*h.LinkUp || h.LastPulse == nil {
		t.Errorf("health %+v", p.Health)
	}

	// The peer is lost: degraded, not answering, role unknown.
	l := pairLocal()
	l.PeerLost = true
	p = l.Pair()
	if p.State != "degraded" || p.Nodes[1].Answering == nil || *p.Nodes[1].Answering || p.Nodes[1].Role != "unknown" || p.Nodes[1].Detail == "" || *p.Health.HeartbeatUp {
		t.Errorf("lost: %+v", p)
	}
	// No node is active; the pair's own verdict is kept in the reason.
	l = pairLocal()
	l.SelfRole, l.PeerRole = "promoting", "standby"
	p = l.Pair()
	if p.State != "degraded" || p.Active != "" || p.Floating[0].Holder != "" {
		t.Errorf("no active: %+v", p)
	}
	l = pairLocal()
	l.Degraded, l.Reason = true, "the standby is behind"
	if p = l.Pair(); p.State != "degraded" || !p.Degraded || p.Reason != "the standby is behind" {
		t.Errorf("degraded: %+v", p)
	}
	// This node is the standby of a pair whose active node it hears.
	l = pairLocal()
	l.Self, l.SelfRole, l.PeerRole = "b", "standby", "active"
	if p = l.Pair(); p.Active != "a" || p.State != "ok" {
		t.Errorf("standby view: %+v", p)
	}
}

func TestLocalPairSingle(t *testing.T) {
	p := Local{Now: t0, Self: "a", Nodes: []LocalNode{{ID: "a", Hostname: "dns.example.net", Version: "v1"}}, Auth: []string{"192.0.2.53"}}.Pair()
	if p.Paired || p.State != "ok" || p.Active != "a" || len(p.Nodes) != 1 || p.Nodes[0].Role != "single" || p.Health != nil || p.Name != "dns.example.net" ||
		p.Nodes[0].Answering == nil || !*p.Nodes[0].Answering || len(p.Floating) != 1 || p.Floating[0].Holder != "a" {
		t.Errorf("%+v", p)
	}
}

func TestMergeReplacesOwnPairAndKeepsOrder(t *testing.T) {
	core := &Model{SchemaID: Schema, At: t0.Add(-time.Hour), Reporter: "b", Pairs: []Pair{
		{Kind: KindDNS, Product: "EasyDNS", State: "unknown", Source: "owner"},
		{Kind: KindCore, Product: "EasyOpen5GS", State: "ok", Source: "local"},
		{Kind: KindEPDG, Product: "EasyCore-ePDG", State: "ok", Source: "poll"},
	}, BGP: []BGPSession{{From: BGPEnd{Pair: KindCore, Node: "b"}, To: BGPEnd{Pair: KindDNS, Node: "a"}, State: "Established"}}}
	local := pairLocal().Pair()
	m := Merge(core, local)
	noNulls(t, m)
	if len(m.BGP) != 1 || m.BGP[0].To.Pair != KindDNS {
		t.Errorf("the core's BGP sessions are kept: %+v", m.BGP)
	}
	if m.At != core.At || m.Reporter != "b" || m.SchemaID != Schema {
		t.Errorf("header %+v", m)
	}
	if m.Pairs[3].Source != "local" || m.Pairs[3].State != "ok" || m.Pairs[0].Source != "local" || m.Pairs[2].Source != "poll" {
		t.Errorf("pairs %+v", m.Pairs)
	}
	if m.Pairs[1].Kind != KindIMS || m.Pairs[1].State != "unknown" || m.Pairs[1].Reason == "" {
		t.Errorf("a missing pair: %+v", m.Pairs[1])
	}
	if core.Pairs[0].Source != "owner" || len(core.Pairs) != 3 {
		t.Error("the input was changed")
	}
	// Appended when missing.
	m = Merge(&Model{SchemaID: Schema, At: t0}, local)
	noNulls(t, m)
	if m.Pairs[3].Source != "local" {
		t.Errorf("%+v", m.Pairs[3])
	}
}

func TestFallback(t *testing.T) {
	local := Local{Now: t0, Self: "a", Nodes: []LocalNode{{ID: "a", Hostname: "dns.example.net"}}}.Pair()
	m := Fallback(local, "this EasyDNS is not linked to a packet core", t0)
	noNulls(t, m)
	if m.SchemaID != "easycore.cluster/v1" || m.Reporter != "" || !m.At.Equal(t0) {
		t.Errorf("header %+v", m)
	}
	want := map[string]string{KindCore: "EasyOpen5GS", KindIMS: "EasyIMS", KindEPDG: "EasyCore-ePDG"}
	for _, p := range m.Pairs[:3] {
		if p.Product != want[p.Kind] || p.State != "unknown" || p.Source != "none" || p.Reason == "" || len(p.Floating) != 0 || len(p.Nodes) != 0 {
			t.Errorf("%+v", p)
		}
	}
	if m.Pairs[3].Source != "local" || m.Pairs[3].State != "ok" {
		t.Errorf("dns %+v", m.Pairs[3])
	}
	b, _ := json.Marshal(m)
	var back Model
	if err := json.Unmarshal(b, &back); err != nil || len(back.Pairs) != 4 {
		t.Errorf("round trip: %v", err)
	}
}

func TestMergeKeepsTheCoresManager(t *testing.T) {
	seen := t0.Add(-time.Minute)
	core := &Model{SchemaID: Schema, At: t0, Reporter: "a", Pairs: []Pair{{Kind: KindCore, Product: "EasyOpen5GS", State: "ok", Source: "local"}},
		Manager: &Manager{Name: "EASYMANAGER-00101", Version: "v0.1.0", Management: "192.0.2.50", URL: "https://192.0.2.50:8443", Health: "ok", SeenAt: &seen}}
	m := Merge(core, pairLocal().Pair())
	if m.Manager == nil || m.Manager.Name != "EASYMANAGER-00101" || m.Manager.Health != "ok" {
		t.Fatalf("the core's EasyManager is passed through: %+v", m.Manager)
	}
	if Merge(&Model{SchemaID: Schema, At: t0}, pairLocal().Pair()).Manager != nil {
		t.Error("no EasyManager when the core reports none")
	}
}
