package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/cluster"
	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
)

type fakeCluster struct {
	m   *cluster.Model
	err error
	at  time.Time // zero: now (a live read)
}

func (f fakeCluster) Cluster(context.Context) (*cluster.Model, time.Time, error) {
	if f.at.IsZero() {
		return f.m, time.Now(), f.err
	}
	return f.m, f.at, f.err
}

func coreModel() *cluster.Model {
	return &cluster.Model{SchemaID: cluster.Schema, At: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Reporter: "a", Pairs: []cluster.Pair{
		{Kind: cluster.KindCore, Product: "EasyOpen5GS", State: "ok", Source: "local", Paired: true, Floating: []cluster.Address{}, Nodes: []cluster.Node{{ID: "a", Role: "active"}}},
		cluster.Absent(cluster.KindIMS, "EasyIMS"),
		cluster.Absent(cluster.KindEPDG, "EasyCore-ePDG"),
		{Kind: cluster.KindDNS, Product: "EasyDNS", State: "unknown", Source: "owner"},
	}}
}

func getCluster(t *testing.T, c Deps, perms ...auth.Permission) (int, cluster.Model) {
	t.Helper()
	_, api := humatest.New(t)
	p := &auth.Principal{UserID: 1, Username: "pat", Permissions: map[auth.Permission]bool{}}
	for _, x := range perms {
		p.Permissions[x] = true
	}
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) { next(huma.WithValue(ctx, principalKey, p)) })
	c.Log = slog.New(slog.DiscardHandler)
	s := &Server{api: api, d: c}
	s.registerHACluster()
	rec := api.Get("/ha/cluster")
	var m cluster.Model
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func TestClusterActiveNode(t *testing.T) {
	var calls []string
	ctl := haFixture(t, ha.RoleActive, &calls)
	d := Deps{HA: ctl, Cluster: fakeCluster{m: coreModel()}}
	if code, _ := getCluster(t, d); code != http.StatusForbidden {
		t.Errorf("no permission: %d", code)
	}
	if code, _ := getCluster(t, d, auth.PermHAWrite); code != http.StatusForbidden {
		t.Errorf("without ha.read: %d", code)
	}
	code, m := getCluster(t, d, auth.PermHARead)
	if code != http.StatusOK || len(m.Pairs) != 4 || m.Reporter != "a" || m.SchemaID != cluster.Schema {
		t.Fatalf("%d %+v", code, m)
	}
	own := m.Pairs[3]
	if own.Kind != cluster.KindDNS || own.Source != "local" || !own.Paired || own.Active != "a" || own.Name != "dns-a" || len(own.Nodes) != 2 ||
		own.Nodes[0].Loopback != "198.51.100.110" || own.Nodes[0].Transit != "198.51.100.10" || own.Nodes[1].Link != "192.0.2.111" {
		t.Errorf("own pair %+v", own)
	}
	if m.Pairs[0].Source != "local" || m.Pairs[0].Product != "EasyOpen5GS" {
		t.Errorf("core pair %+v", m.Pairs[0])
	}
}

func TestClusterFallbacks(t *testing.T) {
	var calls []string
	ctl := haFixture(t, ha.RoleActive, &calls)
	for name, d := range map[string]Deps{
		"standalone": {HA: ctl},
		"no source":  {HA: ctl, Cluster: fakeCluster{err: sources.ErrNoSource}},
		"older core": {HA: ctl, Cluster: fakeCluster{err: sources.ErrNoCluster}},
		"failed":     {HA: ctl, Cluster: fakeCluster{err: errors.New("connection refused")}},
	} {
		code, m := getCluster(t, d, auth.PermHARead)
		if code != http.StatusOK || len(m.Pairs) != 4 || m.Reporter != "" || m.SchemaID != cluster.Schema {
			t.Fatalf("%s: %d %+v", name, code, m)
		}
		for _, p := range m.Pairs[:3] {
			if p.State != "unknown" || p.Source != "none" || p.Reason == "" || p.Floating == nil || p.Nodes == nil {
				t.Errorf("%s: %+v", name, p)
			}
		}
		if m.Pairs[3].Source != "local" {
			t.Errorf("%s: dns %+v", name, m.Pairs[3])
		}
	}
	_, m := getCluster(t, Deps{HA: ctl}, auth.PermHARead)
	if m.Pairs[0].Reason != "this EasyDNS is not linked to a packet core" {
		t.Errorf("reason %q", m.Pairs[0].Reason)
	}
	_, m = getCluster(t, Deps{HA: ctl, Cluster: fakeCluster{err: errors.New("connection refused")}}, auth.PermHARead)
	if m.Pairs[1].Reason != "the core's cluster view could not be read: connection refused" {
		t.Errorf("reason %q", m.Pairs[1].Reason)
	}
}

func TestClusterSingleNode(t *testing.T) {
	e, _ := endpointFixture(t, "0.0.0.0:8443", false)
	code, m := getCluster(t, Deps{HA: e.HA, Cluster: fakeCluster{m: coreModel()}}, auth.PermHARead)
	own := m.Pairs[3]
	if code != http.StatusOK || own.Paired || own.State != "ok" || own.Active != "a" || len(own.Nodes) != 1 || own.Nodes[0].Role != "single" {
		t.Errorf("%d %+v", code, own)
	}
}

func TestClusterReportAndStandby(t *testing.T) {
	var calls []string
	ctl := haFixture(t, ha.RoleActive, &calls)
	e, key := endpointFixture(t, "0.0.0.0:8443", true)
	e.HA = ctl
	_, api := humatest.New(t)
	s := &Server{api: api, d: Deps{HA: ctl, Endpoints: e, Cluster: fakeCluster{m: coreModel()}, Log: slog.New(slog.DiscardHandler)}}
	s.registerHACluster()
	rec := api.Get("/ha/cluster-report") // public: no sign-in
	var sg haendpoint.Signed
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sg) != nil || haendpoint.VerifyClusterReport(key, sg) != nil {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	if haendpoint.VerifyReport(key, sg) == nil {
		t.Error("a cluster report verifies as another kind of report")
	}
	var m cluster.Model
	if json.Unmarshal(sg.Report, &m) != nil || len(m.Pairs) != 4 || m.Pairs[3].Source != "local" {
		t.Errorf("report body %s", sg.Report)
	}
	// A single node: 404.
	single, _ := endpointFixture(t, "0.0.0.0:8443", false)
	_, api2 := humatest.New(t)
	(&Server{api: api2, d: Deps{HA: single.HA, Endpoints: single}}).registerHACluster()
	if rec := api2.Get("/ha/cluster-report"); rec.Code != http.StatusNotFound {
		t.Errorf("single node: %d", rec.Code)
	}
	// The standby with no way to the active node: its own pair, the rest unknown.
	ss := NewServer(Deps{HA: single.HA})
	rr := httptest.NewRecorder()
	ss.StandbyHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/ha/cluster", nil))
	var sm cluster.Model
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &sm) != nil || len(sm.Pairs) != 4 || sm.Pairs[0].State != "unknown" || sm.Pairs[3].Source != "local" {
		t.Errorf("standby: %d %s", rr.Code, rr.Body)
	}
}

func TestClusterFillsPeerFromItsNodeReport(t *testing.T) {
	var calls []string
	ctl := haFixture(t, ha.RoleActive, &calls)
	e, key := endpointFixture(t, "0.0.0.0:8443", true)
	e.HA = ctl
	var asked string
	e.FetchNode = func(_ context.Context, base string, k []byte, out *haendpoint.NodeReport) error {
		asked = base
		if string(k) != string(key) {
			t.Error("not the pair-derived key")
		}
		*out = haendpoint.NodeReport{Node: "b", Version: "9.9.9", LinkUp: true}
		return nil
	}
	_, api := humatest.New(t)
	s := &Server{api: api, d: Deps{HA: ctl, Endpoints: e, Cluster: fakeCluster{m: coreModel()}, Log: slog.New(slog.DiscardHandler)}}
	dns := s.clusterModel(context.Background()).Pairs[3]
	var peer *cluster.Node
	for i := range dns.Nodes {
		if dns.Nodes[i].ID == "b" {
			peer = &dns.Nodes[i]
		}
	}
	if peer == nil || peer.Version != "9.9.9" {
		t.Fatalf("peer %+v", peer)
	}
	if dns.Health == nil || dns.Health.LinkUp == nil || !*dns.Health.LinkUp {
		t.Errorf("link %+v", dns.Health)
	}
	if asked == "" {
		t.Error("the peer was not asked")
	}

	// The peer cannot be read: version stays empty, the link is this node's own view.
	e.FetchNode = func(context.Context, string, []byte, *haendpoint.NodeReport) error { return errors.New("down") }
	dns = s.clusterModel(context.Background()).Pairs[3]
	for _, n := range dns.Nodes {
		if n.ID == "b" && n.Version != "" {
			t.Errorf("version from nowhere: %q", n.Version)
		}
	}
	if dns.Health == nil || dns.Health.LinkUp == nil || *dns.Health.LinkUp {
		t.Errorf("link %+v", dns.Health)
	}
}

func TestNodeReportServed(t *testing.T) {
	var calls []string
	ctl := haFixture(t, ha.RoleActive, &calls)
	e, key := endpointFixture(t, "0.0.0.0:8443", true)
	e.HA = ctl
	_, api := humatest.New(t)
	s := &Server{api: api, d: Deps{HA: ctl, Endpoints: e, Log: slog.New(slog.DiscardHandler)}}
	s.registerHACluster()
	rec := api.Get("/ha/node-report")
	var sg haendpoint.Signed
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sg) != nil || haendpoint.VerifyNodeReport(key, sg) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if haendpoint.VerifyClusterReport(key, sg) == nil {
		t.Error("a node report verifies as a cluster report")
	}
	var r haendpoint.NodeReport
	if json.Unmarshal(sg.Report, &r) != nil || r.Node == "" || r.Version == "" {
		t.Errorf("body %s", sg.Report)
	}
	// The standby serves it too; a single node answers 404.
	rr := httptest.NewRecorder()
	NewServer(Deps{HA: ctl, Endpoints: e}).StandbyHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/ha/node-report", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("standby: %d %s", rr.Code, rr.Body)
	}
	single, _ := endpointFixture(t, "0.0.0.0:8443", false)
	rr = httptest.NewRecorder()
	NewServer(Deps{HA: single.HA, Endpoints: single}).StandbyHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/ha/node-report", nil))
	if rr.Code != http.StatusNotFound {
		t.Errorf("single: %d", rr.Code)
	}
}
