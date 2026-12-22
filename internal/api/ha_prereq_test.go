package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/version"
)

func TestHAPrerequisites(t *testing.T) {
	var au []audit.Entry
	single := hactl.Control{NodePath: filepath.Join(t.TempDir(), "node.yaml")}
	api := haAPI(t, single, &au, auth.PermHARead)
	r := api.Get("/ha/prerequisites?upstream_rid=198.51.100.1")
	var b HAPrerequisitesBody
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &b) != nil {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	// Every check is reported, by name; without an agent, a certificate or
	// the network service the node is not ready.
	got := map[string]bool{}
	for _, c := range b.Checks {
		got[c.Name] = c.OK
	}
	for _, n := range []string{"not_paired", "agent", "certificate", "network", "network_confirmed", "transit_adjacency", "transit_interface", "version"} {
		if _, ok := got[n]; !ok {
			t.Errorf("no %s check: %+v", n, b.Checks)
		}
	}
	if b.ReadyToPair || b.ReadyToJoin || !got["not_paired"] || got["agent"] || b.Paired || b.OSPF.UpstreamRID != "198.51.100.1" {
		t.Errorf("single node without services: %+v", b)
	}
	if r := api.Get("/ha/prerequisites?upstream_rid=2001:db8::1"); r.Code != http.StatusUnprocessableEntity {
		t.Errorf("IPv6 router ID: %d", r.Code)
	}
	// A node of a pair is not ready for another pairing.
	var calls []string
	paired := haAPI(t, haFixture(t, ha.RoleActive, &calls), &au, auth.PermHARead)
	if r := paired.Get("/ha/prerequisites"); r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &b) != nil || !b.Paired || b.ReadyToPair || b.ReadyToJoin || b.Node != "a" {
		t.Errorf("paired: %d %s", r.Code, r.Body)
	}
	if r := haAPI(t, single, &au).Get("/ha/prerequisites"); r.Code != http.StatusForbidden {
		t.Errorf("without ha.read: %d", r.Code)
	}
}

// A fresh node b has no network model: it is ready to join (the join brings
// its transit address up and replicates the model), not to make a pair.
func TestHAPrerequisitesJoinWithoutNetwork(t *testing.T) {
	s := &Server{}
	base := func() HAPrerequisitesBody {
		return HAPrerequisitesBody{Management: "192.0.2.11",
			Interfaces: []agentapi.HAHostLink{{Name: "lo", Addresses: []string{"127.0.0.1"}}, {Name: "eth0", Addresses: []string{"192.0.2.11"}}, {Name: "eth1", Addresses: []string{}}},
			Checks: []HAPrerequisite{{Name: "not_paired", OK: true}, {Name: "agent", OK: true}, {Name: "certificate", OK: true}, {Name: "version", OK: true},
				{Name: "network", OK: false}, {Name: "network_confirmed", OK: true}, {Name: "transit_adjacency", OK: false}}}
	}
	check := func(b HAPrerequisitesBody, name string) HAPrerequisite {
		for _, c := range b.Checks {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("no %s", name)
		return HAPrerequisite{}
	}

	b := base()
	s.prereqTransit(&b, "", true)
	b = s.prereqReady(b)
	if !b.ReadyToJoin || b.ReadyToPair {
		t.Fatalf("fresh node b: join %v pair %v %+v", b.ReadyToJoin, b.ReadyToPair, b.Checks)
	}
	if c := check(b, "transit_interface"); !c.OK || !strings.Contains(c.Detail, "eth1") || strings.Contains(c.Detail, "eth0") {
		t.Errorf("candidates: %+v", c)
	}
	if c := check(b, "network"); len(c.NeededFor) != 1 || c.NeededFor[0] != "pair" {
		t.Errorf("network needed for %v", c.NeededFor)
	}
	if c := check(b, "transit_interface"); len(c.NeededFor) != 1 || c.NeededFor[0] != "join" {
		t.Errorf("transit_interface needed for %v", c.NeededFor)
	}
	if c := check(b, "version"); len(c.NeededFor) != 2 {
		t.Errorf("version needed for %v", c.NeededFor)
	}

	// Node a's transit interface named: this host must have it.
	b = base()
	s.prereqTransit(&b, "eth2", true)
	if b = s.prereqReady(b); b.ReadyToJoin || check(b, "transit_interface").OK {
		t.Errorf("missing eth2: %+v", check(b, "transit_interface"))
	}
	b = base()
	s.prereqTransit(&b, "eth1", true)
	if b = s.prereqReady(b); !b.ReadyToJoin {
		t.Errorf("eth1: %+v", check(b, "transit_interface"))
	}
	// Only the management interface: no transit link.
	b = base()
	b.Interfaces = b.Interfaces[:2]
	s.prereqTransit(&b, "", true)
	if b = s.prereqReady(b); b.ReadyToJoin {
		t.Errorf("no transit candidate: %+v", check(b, "transit_interface"))
	}
	// A pending network change blocks both.
	b = base()
	b.Checks[5].OK = false
	s.prereqTransit(&b, "", true)
	if b = s.prereqReady(b); b.ReadyToJoin || b.ReadyToPair {
		t.Error("a pending network change")
	}
}

func TestHAPrerequisitesVersion(t *testing.T) {
	var au []audit.Entry
	api := haAPI(t, hactl.Control{NodePath: filepath.Join(t.TempDir(), "node.yaml")}, &au, auth.PermHARead)
	for q, ok := range map[string]bool{"": true, "?version=" + version.Version: true, "?version=0.0.1-other": false} {
		var b HAPrerequisitesBody
		if r := api.Get("/ha/prerequisites" + q); r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &b) != nil {
			t.Fatalf("%s: %d", q, r.Code)
		}
		for _, c := range b.Checks {
			if c.Name == "version" && c.OK != ok {
				t.Errorf("%q: %+v", q, c)
			}
		}
	}
}
