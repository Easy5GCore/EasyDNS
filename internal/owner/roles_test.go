package owner_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/cluster"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

const fp = "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99"

// The role round trip: the PUT /owner body EasyManager sends is accepted and
// stored (role, addresses, health per node); a stale record is detectable;
// and the core's model with manager.nodes passes through Merge unchanged.
func TestManagerRolesRoundTrip(t *testing.T) {
	body := `{"name":"mgr","product":"easymanager","version":"1","caller_addresses":[],
	  "nodes":[{"name":"mgr-a","url":"https://203.0.113.5:8443","fingerprint":"` + fp + `","role":"standby","management":"203.0.113.5","transit":"198.51.100.5","loopback":"203.0.113.6","health":"ok"},
	           {"name":"mgr-b","url":"https://203.0.113.7:8443","fingerprint":"` + fp + `","role":"active","management":"203.0.113.7","transit":"198.51.100.7","loopback":"203.0.113.8","health":"failing"}]}`
	var u owner.Update
	if err := json.Unmarshal([]byte(body), &u); err != nil {
		t.Fatal(err)
	}
	rec, err := owner.CheckUpdate(u)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec.Nodes)
	var stored []owner.ManagerNode
	if err := json.Unmarshal(b, &stored); err != nil || len(stored) != 2 || stored[0].Role != "standby" || stored[1].Role != "active" ||
		stored[1].Health != "failing" || stored[1].Loopback != "203.0.113.8" {
		t.Fatalf("stored: %+v %v", stored, err)
	}
	u.Nodes[0].Health = "great"
	if _, err := owner.CheckUpdate(u); err == nil {
		t.Error("an unknown health is refused")
	}
	if !rec.Stale(rec.UpdatedAt.Add(owner.StaleAfter+time.Second)) || rec.Stale(rec.UpdatedAt.Add(owner.StaleAfter-time.Second)) {
		t.Error("stale after three resend intervals")
	}

	core := &cluster.Model{SchemaID: cluster.Schema, Manager: &cluster.Manager{Name: "mgr", Nodes: []cluster.ManagerNode{
		{ID: "a", Name: "mgr-a", Role: "standby", Health: "ok"}, {ID: "b", Name: "mgr-b", Role: "active", Health: "ok"}}}}
	raw, _ := json.Marshal(core)
	var in cluster.Model
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	m := cluster.Merge(&in, cluster.Unknown(cluster.KindDNS, "x"))
	if m.Manager == nil || len(m.Manager.Nodes) != 2 || m.Manager.Nodes[1].Role != "active" || m.Manager.Nodes[0].Role != "standby" {
		t.Fatalf("manager nodes lost: %+v", m.Manager)
	}
}
