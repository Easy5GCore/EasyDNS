package dnsplan

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNodeCheck(t *testing.T) {
	if err := (Node{}).Check(); err != nil {
		t.Errorf("the zero node is a valid standalone node: %v", err)
	}
	for _, n := range []Node{nodeAActive, nodeBStandby} {
		if err := n.Check(); err != nil {
			t.Errorf("%+v: %v", n, err)
		}
	}
	bad := []struct {
		name string
		n    func() Node
		want string
	}{
		{"standalone with addresses", func() Node { return Node{Loopback: loopA} }, "standalone"},
		{"self", func() Node { n := nodeAActive; n.Self = "c"; return n }, "self is a or b"},
		{"role", func() Node { n := nodeAActive; n.Role = "primary"; return n }, "role is active or standby"},
		{"missing link", func() Node { n := nodeAActive; n.Link = netip.Addr{}; return n }, "link is missing"},
		{"shared address", func() Node { n := nodeAActive; n.PeerLoopback = n.Loopback; return n }, "both 192.0.2.11"},
		{"unspecified", func() Node { n := nodeAActive; n.PeerLink = netip.MustParseAddr("0.0.0.0"); return n }, "not a node address"},
		{"key name", func() Node { n := nodeAActive; n.Key.Name = "Bad Key"; return n }, "HA key name"},
		{"key algorithm", func() Node { n := nodeAActive; n.Key.Algorithm = "hmac-sha3"; return n }, "HA key algorithm"},
	}
	for _, c := range bad {
		if err := c.n().Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestListenersFor(t *testing.T) {
	p := pairPlan()
	if got := ListenersFor(p, Node{}); !reflect.DeepEqual(got, p.Server.Listeners) {
		t.Errorf("standalone: %+v", got)
	}
	// The plan was made on node a: its loopback as a both-nodes listener.
	p.Server.Listeners = append(p.Server.Listeners, Listener{Address: "192.0.2.11", Port: 5353, Role: RoleAuth})
	addrs := func(ls []Listener) []string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Address+"/"+l.Node)
		}
		return out
	}
	a := addrs(ListenersFor(p, nodeAActive))
	b := addrs(ListenersFor(p, nodeBStandby))
	wantA := []string{"127.0.0.1/", "::1/", "192.0.2.11/loopback", "192.0.2.30/floating", "192.0.2.31/floating", "2001:db8::a53/a", "192.0.2.11/", "203.0.113.251/a"}
	wantB := []string{"127.0.0.1/", "::1/", "192.0.2.12/loopback", "192.0.2.30/floating", "192.0.2.31/floating", "192.0.2.12/", "203.0.113.252/b"}
	if !slices.Equal(a, wantA) {
		t.Errorf("node a: %q\nwant %q", a, wantA)
	}
	if !slices.Equal(b, wantB) {
		t.Errorf("node b: %q\nwant %q", b, wantB)
	}
	// A listener the node already has (its HA link, a duplicate) is kept once.
	p.Server.Listeners = append(p.Server.Listeners, Listener{Node: NodeLoopback, Role: RoleAuth})
	if got := ListenersFor(p, nodeAActive); len(got) != len(wantA) {
		t.Errorf("duplicates kept: %q", addrs(got))
	}
	if f := Floating(p); len(f) != 2 || f[0].Address != "192.0.2.30" || f[1].Address != "192.0.2.31" {
		t.Errorf("Floating: %+v", f)
	}
}

func TestSingleWriter(t *testing.T) {
	base := func() (*Plan, *Zone) {
		p := minimalPlan()
		return &p, &p.Zones[0]
	}
	cases := []struct {
		name   string
		mutate func(p *Plan, z *Zone)
		want   bool
	}{
		{"static", func(p *Plan, z *Zone) {}, false},
		{"policy none", func(p *Plan, z *Zone) { z.DNSSEC = &ZoneDNSSEC{Policy: "none"} }, false},
		{"signed", func(p *Plan, z *Zone) { z.DNSSEC = &ZoneDNSSEC{Policy: "default"} }, true},
		{"insecure is still managed", func(p *Plan, z *Zone) { z.DNSSEC = &ZoneDNSSEC{Policy: "insecure"} }, true},
		{"allow-update none", func(p *Plan, z *Zone) { z.AllowUpdate = []string{"none"} }, false},
		{"allow-update", func(p *Plan, z *Zone) { z.AllowUpdate = []string{"key ddns"} }, true},
		{"update-policy", func(p *Plan, z *Zone) { z.Extra = []Option{{Name: "update-policy", Value: "local"}} }, true},
		{"server policy", func(p *Plan, z *Zone) { p.Server.Extra = []Option{{Name: "dnssec-policy", Value: `"default"`}} }, true},
		{"server policy, zone none", func(p *Plan, z *Zone) {
			p.Server.Extra = []Option{{Name: "dnssec-policy", Value: "default"}}
			z.DNSSEC = &ZoneDNSSEC{Policy: "none"}
		}, false},
		{"server allow-update none", func(p *Plan, z *Zone) { p.Server.Extra = []Option{{Name: "allow-update", Value: "{ none; }"}} }, false},
		{"view allow-update", func(p *Plan, z *Zone) {
			p.Views = []View{{Name: "a"}, {Name: "b", Extra: []Option{{Name: "allow-update", Value: "{ 192.0.2.1; }"}}}}
			z.Views = []string{"a", "b"}
		}, true},
		{"secondary", func(p *Plan, z *Zone) {
			*z = Zone{Name: "example.net", Type: ZoneSecondary, Primaries: []Remote{{Address: "192.0.2.1"}}}
		}, false},
		{"signed secondary", func(p *Plan, z *Zone) {
			*z = Zone{Name: "example.net", Type: ZoneSecondary, Primaries: []Remote{{Address: "192.0.2.1"}}, DNSSEC: &ZoneDNSSEC{Policy: "default", InlineSigning: "yes"}}
		}, true},
		{"forward", func(p *Plan, z *Zone) {
			p.Server.Extra = []Option{{Name: "dnssec-policy", Value: "default"}}
			*z = Zone{Name: "example.net", Type: ZoneForward, Forwarders: []Remote{{Address: "192.0.2.1"}}}
		}, false},
	}
	for _, c := range cases {
		p, z := base()
		c.mutate(p, z)
		if got := singleWriter(p, z); got != c.want {
			t.Errorf("%s: singleWriter = %v", c.name, got)
		}
	}
}

func TestPairRecords(t *testing.T) {
	p := pairPlan()
	z := exampleNet() // NS ns1, ns2 and their own A/AAAA records
	pairRecords(&p, nodeBStandby, &z)
	got := map[string][]string{}
	for _, s := range z.Records {
		got[s.Owner+" "+s.Type] = append(got[s.Owner+" "+s.Type], s.Data...)
	}
	want := map[string][]string{
		"@ NS":      {"ns1.example.net.", "ns2.example.net."},
		"ns1 A":     {"192.0.2.11"},
		"ns2 A":     {"192.0.2.12"},
		"www A":     {"192.0.2.80", "192.0.2.81"},
		"mail A":    {"192.0.2.25"},
		"ftp CNAME": {"www.example.net."},
		"@ MX":      {"10 mail.example.net."},
		"@ TXT":     {`"v=spf1 mx -all"`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("records:\n got %q\nwant %q", got, want)
	}
	if z.SOA.MName != "ns1.example.net." || exampleNet().SOA == z.SOA {
		t.Errorf("SOA: %+v", z.SOA)
	}
	// A zone without its own NS gets the pair's; names outside it get no glue.
	org := Zone{Name: "example.org", Type: ZonePrimary, SOA: soa("example.org"), Records: []RRSet{set("@", "A", "192.0.2.1")}}
	pairRecords(&p, nodeAActive, &org)
	if len(org.Records) != 2 || org.Records[1].Type != "NS" || len(org.Records[1].Data) != 2 {
		t.Errorf("example.org: %+v", org.Records)
	}
	// Host-local apex NS: the pair's names join it; the views without one
	// get their own set.
	v := Zone{Name: "example.org", Type: ZonePrimary, SOA: soa("example.org"), Views: []string{"in", "out"},
		Records: []RRSet{hostLocal(set("@", "NS", "ns.example.org."), "in"), set("ns", "A", "192.0.2.1")}}
	pairRecords(&p, nodeAActive, &v)
	if len(v.Records) != 3 || len(v.Records[0].Data) != 3 || !slices.Equal(v.Records[2].Views, []string{"out"}) {
		t.Errorf("host-local: %+v", v.Records)
	}
	// The input plan is never written through.
	if q := pairPlan(); !reflect.DeepEqual(q, p) {
		t.Error("pairRecords changed the plan")
	}
}

// TestPairNodes: both nodes render the static zones byte for byte the same
// (files and serials); a promoted node b renders what node a rendered as
// active, the HA link addresses swapped; the key directory is one path.
func TestPairNodes(t *testing.T) {
	for _, make := range []func() Plan{pairPlan, pairViewsPlan} {
		p := make()
		render := func(n Node) *Output {
			out, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: n})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		a, b := render(nodeAActive), render(nodeBStandby)
		for _, zf := range b.Zones {
			if a.Files[zf.Path] != b.Files[zf.Path] || !slices.Contains(a.Zones, zf) {
				t.Errorf("%s differs between the nodes", zf.Path)
			}
		}
		held := map[string]bool{}
		for _, z := range append(slices.Clone(b.Zones), b.Secondaries...) {
			held[z.Zone+"/"+z.View] = true
		}
		for _, z := range a.Zones {
			if !held[z.Zone+"/"+z.View] {
				t.Errorf("the standby does not hold %s/%s", z.Zone, z.View)
			}
		}
		if len(a.Secondaries) != 0 {
			t.Errorf("the active holds secondaries of itself: %+v", a.Secondaries)
		}
		for _, s := range b.Secondaries {
			if !strings.HasPrefix(s.Path, StandbyDir+"/") || b.Files[s.Path] != "" {
				t.Errorf("secondary %+v", s)
			}
		}
		promoted := nodeBStandby
		promoted.Role = NodeActive
		pb := render(promoted)
		if !reflect.DeepEqual(pb.Zones, a.Zones) {
			t.Errorf("a promoted node b serves other zone files than node a:\n%+v\n%+v", pb.Zones, a.Zones)
		}
		for path, content := range a.Files {
			if path == OptionsPath || path == LocalPath {
				swap := strings.NewReplacer(linkA.String(), linkB.String(), linkB.String(), linkA.String(), loopA.String(), loopB.String(), "2001:db8::a53; ", "")
				content = swap.Replace(content)
			}
			if pb.Files[path] != content {
				t.Errorf("promoted node b: %s:\n%s", path, firstDiff(content, pb.Files[path]))
			}
		}
		if !strings.Contains(b.Files[OptionsPath], `key-directory "`+KeyDir+`";`) {
			t.Error("the standby's key directory moved")
		}
	}
}

// TestPairSecrets: the internal key's secret is in keys.conf only.
func TestPairSecrets(t *testing.T) {
	for _, n := range []Node{nodeAActive, nodeBStandby} {
		out, err := Render(pairViewsPlan(), RenderInput{Secrets: testSecrets, Now: fixedNow, Node: n})
		if err != nil {
			t.Fatal(err)
		}
		for path, c := range out.Files {
			if strings.Contains(c, testSecrets[HAKeySecretRef]) != (path == KeysPath) {
				t.Errorf("%s: the HA secret leaks or is missing", path)
			}
		}
	}
	_, err := Render(pairPlan(), RenderInput{Secrets: fakeSecrets{"tsig/ddns-update": testSecrets["tsig/ddns-update"]}, Now: fixedNow, Node: nodeAActive})
	if err == nil || !strings.Contains(err.Error(), "easydns-ha") || strings.Contains(err.Error(), testSecrets[HAKeySecretRef]) {
		t.Errorf("missing HA secret: %v", err)
	}
}

func TestRenderRefusesBadNode(t *testing.T) {
	n := nodeAActive
	n.Link = netip.Addr{}
	if _, err := Render(pairPlan(), RenderInput{Secrets: testSecrets, Now: fixedNow, Node: n}); err == nil || !strings.Contains(err.Error(), "link is missing") {
		t.Errorf("got %v", err)
	}
	if _, err := Render(pairPlan(), RenderInput{Secrets: testSecrets, Now: fixedNow}); err == nil || !strings.Contains(err.Error(), "not part of an HA pair") {
		t.Errorf("a pair plan on a standalone node: %v", err)
	}
}

// TestPairActiveInheritance: an active node's single-writer zone keeps
// what it inherits (allow-query, allow-transfer, notify, also-notify from
// the view or the server) beside the internal key and the standby.
func TestPairActiveInheritance(t *testing.T) {
	p := pairPlan()
	p.Server.AllowTransfer = []string{"198.51.100.9"}
	p.Server.AlsoNotify = []Remote{{Address: "198.51.100.9"}}
	p.Zones[3].Notify, p.Zones[3].AlsoNotify = "", nil
	out, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: nodeAActive})
	if err != nil {
		t.Fatal(err)
	}
	local := out.Files[LocalPath]
	for _, want := range []string{
		`allow-transfer { key "easydns-ha"; 198.51.100.9; };`,
		`also-notify { 198.51.100.9; 203.0.113.252 key "easydns-ha"; };`,
	} {
		if !strings.Contains(local, want) {
			t.Errorf("missing %s in\n%s", want, local)
		}
	}
	if spliceList("port 53 { 192.0.2.1; }", `key "k"`) != `port 53 { key "k"; 192.0.2.1; }` {
		t.Error("spliceList")
	}
}

// TestValidatePair mutates the pair's plan and expects one problem at a
// path, for a node of the pair (or standalone).
func TestValidatePair(t *testing.T) {
	cases := []struct {
		name   string
		node   Node
		mutate func(p *Plan)
		field  string
		sev    string
		msg    string
	}{
		{"node a listener standalone", Node{}, func(p *Plan) {}, "server.listeners[5].node", SeverityError, "not part of an HA pair"},
		{"loopback listener standalone", Node{}, func(p *Plan) {}, "server.listeners[2].node", SeverityError, "no node loopback"},
		{"name servers standalone", Node{}, func(p *Plan) {}, "server.name_servers", SeverityError, "not part of an HA pair"},
		{"loopback listener with address", nodeAActive, func(p *Plan) { p.Server.Listeners[2].Address = "192.0.2.11" }, "server.listeners[2].address", SeverityError, "takes no address"},
		{"loopback listener with service", nodeAActive, func(p *Plan) { p.Server.Listeners[2].Service = "dns-auth" }, "server.listeners[2].service", SeverityError, "not a service address"},
		{"listener node", nodeAActive, func(p *Plan) { p.Server.Listeners[0].Node = "c" }, "server.listeners[0].node", SeverityError, "a, b, floating or loopback"},
		{"two loopback listeners", nodeAActive, func(p *Plan) {
			p.Server.Listeners = append(p.Server.Listeners, Listener{Node: NodeLoopback, Role: RoleAuth})
		}, "server.listeners[6].address", SeverityError, "listed twice"},
		{"listener on the HA link", nodeBStandby, func(p *Plan) { p.Server.Listeners[0].Address = "203.0.113.251" }, "server.listeners[0].address", SeverityError, "HA link address"},
		{"floating loopback", nodeAActive, func(p *Plan) { p.Server.Listeners[3].Address = "192.0.2.12" }, "server.listeners[3].node", SeverityError, "node b's loopback: it never floats"},
		{"node a listener on node b's loopback", nodeBStandby, func(p *Plan) { p.Server.Listeners[5].Address = "192.0.2.12" }, "server.listeners[5].address", SeverityError, "node b's loopback, not node a's"},
		{"node b answers on its link only", nodeAActive, func(p *Plan) {
			p.Server.Listeners = []Listener{{Address: "192.0.2.30", Role: RoleBoth, Node: NodeFloating}, {Address: "192.0.2.11", Role: RoleBoth, Node: NodeA}}
		}, "server.listeners", SeverityWarning, "Node b has no listener"},
		{"no name servers", nodeAActive, func(p *Plan) {
			p.Server.NameServers = nil
			p.Zones[2].Records = append(p.Zones[2].Records, set("@", "NS", "ns.example.org."))
			p.Zones[4].Records[0].Data = []string{"ns.example.org."}
			p.Zones[0].Records[0].Data = []string{"ns.example.org."}
			p.Zones[3].Records = append(p.Zones[3].Records, set("@", "NS", "ns.example.org."))
		}, "server.name_servers", SeverityWarning, "Name the pair's name servers"},
		{"NS only floating", nodeAActive, func(p *Plan) {
			p.Server.NameServers = nil
			p.Zones[2].Records = append(p.Zones[2].Records, set("@", "NS", "ns.example.org."))
			p.Zones[2].Records[1].Data = []string{"192.0.2.30"}
		}, "zones[2].records[2]", SeverityError, "floating addresses only"},
		{"no NS needed with name servers", nodeAActive, func(p *Plan) {}, "", "", ""},
		{"name server node", nodeAActive, func(p *Plan) { p.Server.NameServers[1].Node = "c" }, "server.name_servers[1].node", SeverityError, "a or b"},
		{"name server not fully qualified", nodeAActive, func(p *Plan) { p.Server.NameServers[0].Name = "ns1.example.net" }, "server.name_servers[0].name", SeverityError, "fully qualified"},
		{"name server not a host name", nodeAActive, func(p *Plan) { p.Server.NameServers[0].Name = "_ns1.example.net." }, "server.name_servers[0].name", SeverityError, "check-names"},
		{"name server twice", nodeAActive, func(p *Plan) { p.Server.NameServers[1].Node = NodeA; p.Server.NameServers[1].Name = "NS1.example.net." }, "server.name_servers[1].name", SeverityError, "listed twice"},
		{"no node b name server", nodeAActive, func(p *Plan) { p.Server.NameServers = p.Server.NameServers[:1] }, "server.name_servers", SeverityWarning, "node b"},
		{"name server at an apex", nodeAActive, func(p *Plan) { p.Server.NameServers[1].Name = "example.org." }, "server.name_servers[1].name", SeverityError, "apex of zone example.org"},
		{"name server outside the plan", nodeAActive, func(p *Plan) { p.Server.NameServers[1].Name = "ns2.example.com." }, "server.name_servers[1].name", SeverityWarning, "no primary zone"},
		{"own address of a name server", nodeAActive, func(p *Plan) { p.Zones[0].Records = append(p.Zones[0].Records, set("ns2", "A", "192.0.2.30")) }, "zones[0].records[5]", SeverityWarning, "replaces this set"},
		{"name server is a CNAME", nodeAActive, func(p *Plan) {
			p.Zones[0].Records = append(p.Zones[0].Records, set("ns1", "CNAME", "www.example.net."))
		}, "zones[0].records[5]", SeverityError, "can't be a CNAME"},
		{"reserved key", nodeAActive, func(p *Plan) { p.Server.Keys[0].Name = "easydns-ha-internal" }, "server.keys[0].name", SeverityError, "reserved"},
		{"reserved key standalone", Node{}, func(p *Plan) { p.Server.Keys[0].Name = "easydns-ha" }, "server.keys[0].name", SeverityError, "reserved"},
		{"interface scan off", nodeAActive, func(p *Plan) { p.Server.Extra = []Option{{Name: "automatic-interface-scan", Value: "no"}} }, "server.extra[0]", SeverityWarning, "floating addresses"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := pairPlan()
			if ps := ValidateNode(p, testCatalog, nodeAActive); len(ps) > 0 {
				t.Fatalf("base plan has problems: %+v", ps)
			}
			c.mutate(&p)
			ps := ValidateNode(p, testCatalog, c.node)
			if c.field == "" {
				if len(ps) > 0 {
					t.Errorf("problems: %+v", ps)
				}
				return
			}
			for _, pr := range ps {
				if pr.Field == c.field && pr.Severity == c.sev && strings.Contains(pr.Message, c.msg) {
					return
				}
			}
			t.Errorf("no %s at %s containing %q; got:", c.sev, c.field, c.msg)
			for _, pr := range ps {
				t.Logf("  %s %s: %s", pr.Severity, pr.Field, pr.Message)
			}
		})
	}
}
