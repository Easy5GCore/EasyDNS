package deploy

import (
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

type noCatalog struct{}

func (noCatalog) Option(string, string) (dnsplan.OptionSpec, bool) {
	return dnsplan.OptionSpec{}, false
}

// pairProblems are the problems a standalone server has with a pair's
// listeners and name servers.
func pairProblems(pl dnsplan.Plan) []dnsplan.Problem {
	var out []dnsplan.Problem
	for _, p := range dnsplan.Validate(pl, noCatalog{}) {
		if strings.HasPrefix(p.Field, "server.listeners") || strings.HasPrefix(p.Field, "server.name_servers") {
			out = append(out, p)
		}
	}
	return out
}

func TestSingleNodePlan(t *testing.T) {
	pl := pairTestPlan()
	pl.Server.Listeners = append(pl.Server.Listeners,
		dnsplan.Listener{Address: "198.51.100.21", Role: dnsplan.RoleAuth, Node: dnsplan.NodeA},
		dnsplan.Listener{Address: "198.51.100.22", Role: dnsplan.RoleAuth, Node: dnsplan.NodeB})
	if !HasPairParts(pl) || len(pairProblems(pl)) == 0 {
		t.Fatal("a pair's plan validates on a standalone server")
	}
	before := len(pl.Server.Listeners)

	for _, c := range []struct {
		self, loop, keeps, drops string
	}{
		{dnsplan.NodeA, pairLoopA.String(), "198.51.100.21", "198.51.100.22"},
		{dnsplan.NodeB, pairLoopB.String(), "198.51.100.22", "198.51.100.21"},
	} {
		out, notes := SingleNodePlan(pl, c.self, c.loop)
		if HasPairParts(out) || len(out.Server.NameServers) != 0 {
			t.Fatalf("node %s: pair parts left: %+v", c.self, out.Server)
		}
		if ps := pairProblems(out); len(ps) != 0 {
			t.Fatalf("node %s: %+v", c.self, ps)
		}
		got := map[string]dnsplan.Listener{}
		for _, l := range out.Server.Listeners {
			got[l.Address] = l
		}
		if l, ok := got[c.loop]; !ok || l.Node != "" || l.Role != dnsplan.RoleBoth {
			t.Errorf("node %s: the loopback listener: %+v", c.self, out.Server.Listeners)
		}
		if l, ok := got["192.0.2.30"]; !ok || l.Node != dnsplan.NodeFloating {
			t.Errorf("node %s: the floating listener: %+v", c.self, out.Server.Listeners)
		}
		if l, ok := got[c.keeps]; !ok || l.Node != "" {
			t.Errorf("node %s: its own listener: %+v", c.self, out.Server.Listeners)
		}
		if _, ok := got[c.drops]; ok {
			t.Errorf("node %s: the other node's listener stayed", c.self)
		}
		if len(out.Server.Listeners) != before-1 {
			t.Errorf("node %s: %d listeners", c.self, len(out.Server.Listeners))
		}
		all := strings.Join(notes, "; ")
		for _, w := range []string{"node loopback listener is " + c.loop, c.drops + " of node", "2 name server(s) were removed"} {
			if !strings.Contains(all, w) {
				t.Errorf("node %s: notes %q lack %q", c.self, all, w)
			}
		}
	}
	// The input is not changed.
	if !HasPairParts(pl) || len(pl.Server.Listeners) != before {
		t.Fatal("SingleNodePlan changed its input")
	}

	// A loopback that repeats a listener of both nodes is not doubled.
	dup := pairTestPlan()
	dup.Server.Listeners = append(dup.Server.Listeners, dnsplan.Listener{Address: pairLoopA.String(), Role: dnsplan.RoleBoth})
	out, notes := SingleNodePlan(dup, dnsplan.NodeA, pairLoopA.String())
	n := 0
	for _, l := range out.Server.Listeners {
		if l.Address == pairLoopA.String() {
			n++
		}
	}
	if n != 1 || !strings.Contains(strings.Join(notes, ";"), "repeated") {
		t.Fatalf("duplicate: %d %v", n, notes)
	}
	// A standalone plan has no pair parts.
	if HasPairParts(dnsplan.Default()) {
		t.Fatal("the default plan has pair parts")
	}
}
