package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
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
	for _, n := range []string{"not_paired", "agent", "certificate", "network", "network_confirmed", "transit_adjacency"} {
		if _, ok := got[n]; !ok {
			t.Errorf("no %s check: %+v", n, b.Checks)
		}
	}
	if b.Ready || !got["not_paired"] || got["agent"] || b.Paired || b.OSPF.UpstreamRID != "198.51.100.1" {
		t.Errorf("single node without services: %+v", b)
	}
	if r := api.Get("/ha/prerequisites?upstream_rid=2001:db8::1"); r.Code != http.StatusUnprocessableEntity {
		t.Errorf("IPv6 router ID: %d", r.Code)
	}
	// A node of a pair is not ready for another pairing.
	var calls []string
	paired := haAPI(t, haFixture(t, ha.RoleActive, &calls), &au, auth.PermHARead)
	if r := paired.Get("/ha/prerequisites"); r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &b) != nil || !b.Paired || b.Ready || b.Node != "a" {
		t.Errorf("paired: %d %s", r.Code, r.Body)
	}
	if r := haAPI(t, single, &au).Get("/ha/prerequisites"); r.Code != http.StatusForbidden {
		t.Errorf("without ha.read: %d", r.Code)
	}
}
