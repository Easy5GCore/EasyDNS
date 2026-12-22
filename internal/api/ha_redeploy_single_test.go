package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// fakeDNS is the DNS provisioner of the HA redeploy.
type fakeDNS struct {
	applied, draft dnsplan.Plan
	pending        bool
	node           dnsplan.Node
	saved          []dnsplan.Plan
	deployed       []deploy.DeployRequest
}

func (f *fakeDNS) Applied(context.Context) (*dnsplan.Plan, bool) { p := f.applied; return &p, true }
func (f *fakeDNS) Node(context.Context) (dnsplan.Node, error)    { return f.node, nil }
func (f *fakeDNS) Load(context.Context) (*deploy.State, error) {
	return &deploy.State{Plan: f.draft, Applied: &f.applied, Deployed: true, Saved: true, Pending: f.pending}, nil
}
func (f *fakeDNS) SaveDraft(_ context.Context, pl dnsplan.Plan) (*deploy.State, error) {
	f.saved = append(f.saved, pl)
	return &deploy.State{Plan: pl}, nil
}
func (f *fakeDNS) Deploy(_ context.Context, req deploy.DeployRequest) (uint64, error) {
	f.deployed = append(f.deployed, req)
	return 7, nil
}

type fakeFormer struct {
	f   *agentapi.HAFormerNode
	err error
}

func (f fakeFormer) HAFormerNode(context.Context) (*agentapi.HAFormerNode, error) { return f.f, f.err }

func haPairPlan() dnsplan.Plan {
	p := dnsplan.Default()
	p.Server.Listeners = append(p.Server.Listeners,
		dnsplan.Listener{Node: dnsplan.NodeLoopback, Role: dnsplan.RoleBoth},
		dnsplan.Listener{Address: "192.0.2.30", Role: dnsplan.RoleAuth, Node: dnsplan.NodeFloating},
		dnsplan.Listener{Address: "198.51.100.22", Role: dnsplan.RoleAuth, Node: dnsplan.NodeB})
	p.Server.NameServers = []dnsplan.NameServer{{Name: "ns1.example.net.", Node: dnsplan.NodeA}, {Name: "ns2.example.net.", Node: dnsplan.NodeB}}
	return p
}

// After a dissolve the redeploy converts the pair's plan for the single
// node and deploys it as the plan in force, with the conversion noted.
func TestHARedeploySingleNode(t *testing.T) {
	former := fakeFormer{f: &agentapi.HAFormerNode{Kind: "dissolve", Self: agentapi.HAIdentity{ID: "a", Loopback: "203.0.113.11"}}}

	// The draft is the plan in force: it becomes the converted plan.
	f := &fakeDNS{applied: haPairPlan(), draft: haPairPlan()}
	r := haRedeployer{dns: f, former: former}
	if id, err := r.RedeployHA(context.Background(), "HA: the pair was dissolved"); err != nil || id != 7 {
		t.Fatal(id, err)
	}
	req := f.deployed[0]
	if req.Source != deploy.SourceHASingle || req.KeepDraft || deploy.HasPairParts(*req.Plan) ||
		!strings.Contains(req.Reason, "node a of the pair that ended") || !strings.Contains(req.Reason, "203.0.113.11") {
		t.Fatalf("request: %+v", req)
	}
	if !deploy.HasPairParts(f.applied) {
		t.Fatal("the plan in force was changed in place")
	}

	// A draft with changes of its own is converted and kept.
	f = &fakeDNS{applied: haPairPlan(), draft: haPairPlan(), pending: true}
	f.draft.Zones = append(f.draft.Zones, dnsplan.Zone{Name: "new.example.net", Type: dnsplan.ZonePrimary})
	r = haRedeployer{dns: f, former: former}
	if _, err := r.RedeployHA(context.Background(), "dissolve"); err != nil {
		t.Fatal(err)
	}
	if !f.deployed[0].KeepDraft || len(f.saved) != 1 || deploy.HasPairParts(f.saved[0]) || len(f.saved[0].Zones) != len(f.draft.Zones) {
		t.Fatalf("draft: keep %v saved %d", f.deployed[0].KeepDraft, len(f.saved))
	}

	// A node of a pair (adopt, join) deploys the plan as it is.
	f = &fakeDNS{applied: haPairPlan(), draft: haPairPlan(), node: dnsplan.Node{Self: "a", Role: dnsplan.NodeActive}}
	r = haRedeployer{dns: f, former: former}
	if _, err := r.RedeployHA(context.Background(), "adopt"); err != nil {
		t.Fatal(err)
	}
	if req := f.deployed[0]; req.Source != deploy.SourceDeploy || !req.KeepDraft || !deploy.HasPairParts(*req.Plan) {
		t.Fatalf("pair node: %+v", req)
	}

	// No former identity: the redeploy fails with the reason.
	f = &fakeDNS{applied: haPairPlan(), draft: haPairPlan()}
	r = haRedeployer{dns: f, former: fakeFormer{err: errors.New("no archive")}}
	if _, err := r.RedeployHA(context.Background(), "dissolve"); err == nil || !strings.Contains(err.Error(), "no archive") || len(f.deployed) != 0 {
		t.Fatalf("no identity: %v", err)
	}

	// A single node's own plan is deployed unchanged.
	f = &fakeDNS{applied: dnsplan.Default(), draft: dnsplan.Default()}
	r = haRedeployer{dns: f, former: former}
	if _, err := r.RedeployHA(context.Background(), "dissolve"); err != nil || f.deployed[0].Source != deploy.SourceDeploy {
		t.Fatalf("standalone plan: %v %+v", err, f.deployed)
	}
}
