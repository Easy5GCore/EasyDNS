package hadns

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
)

func writeRole(t *testing.T, path string, r hapeer.BindRole) {
	t.Helper()
	if err := hapeer.WriteBindRole(path, r); err != nil {
		t.Fatal(err)
	}
}

// TestRoleHookActive: the active role is met once named serves the active
// view; otherwise the hook says why and starts nothing.
func TestRoleHookActive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bind-role.json")
	starts := 0
	h := &RoleHook{Path: path, Start: func(context.Context) error { starts++; return nil }}
	ctx := context.Background()
	if err := h.ApplyRole(ctx, true); err == nil || !strings.Contains(err.Error(), "not recorded") {
		t.Errorf("no role file: %v", err)
	}
	writeRole(t, path, hapeer.BindRole{Role: dnsplan.NodeStandby, Error: "named-checkconf failed"})
	if err := h.ApplyRole(ctx, true); err == nil || !strings.Contains(err.Error(), "standby view") || !strings.Contains(err.Error(), "named-checkconf failed") {
		t.Errorf("standby view: %v", err)
	}
	writeRole(t, path, hapeer.BindRole{Role: dnsplan.NodeActive, Version: 3})
	if err := h.ApplyRole(ctx, true); err != nil {
		t.Errorf("active view: %v", err)
	}
	if starts != 0 {
		t.Errorf("the active role started %d standby renders", starts)
	}
}

// TestRoleHookStandby: a standby whose named does not serve the standby
// view starts the standby render (once per gap, a longer one after a
// failed render) and says it is pending; serving it is met.
func TestRoleHookStandby(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bind-role.json")
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	starts := 0
	var startErr error
	h := &RoleHook{Path: path, Now: func() time.Time { return now }, Start: func(context.Context) error { starts++; return startErr }}
	ctx := context.Background()
	writeRole(t, path, hapeer.BindRole{Role: dnsplan.NodeActive, Version: 3})
	if err := h.ApplyRole(ctx, false); err == nil || !strings.Contains(err.Error(), "pending") || starts != 1 {
		t.Fatalf("first: %v, %d starts", err, starts)
	}
	now = now.Add(10 * time.Second)
	if err := h.ApplyRole(ctx, false); err == nil || starts != 1 {
		t.Errorf("within the gap: %v, %d starts", err, starts)
	}
	now = now.Add(25 * time.Second)
	if _ = h.ApplyRole(ctx, false); starts != 2 {
		t.Errorf("after the gap: %d starts", starts)
	}
	// After a failed render: every 2 minutes.
	writeRole(t, path, hapeer.BindRole{Role: dnsplan.NodeActive, Error: "named does not answer"})
	now = now.Add(time.Minute)
	if err := h.ApplyRole(ctx, false); starts != 2 || err == nil || !strings.Contains(err.Error(), "named does not answer") {
		t.Errorf("failed render, within its gap: %v, %d starts", err, starts)
	}
	now = now.Add(time.Minute)
	startErr = errors.New("unit not found")
	if err := h.ApplyRole(ctx, false); starts != 3 || err == nil || !strings.Contains(err.Error(), "unit not found") {
		t.Errorf("failed start: %v, %d starts", err, starts)
	}
	if ok, why := h.ServesStandby(); ok || !strings.Contains(why, "active view") {
		t.Errorf("serves standby: %v %q", ok, why)
	}
	writeRole(t, path, hapeer.BindRole{Role: dnsplan.NodeStandby, Version: 3})
	now = now.Add(time.Hour)
	if err := h.ApplyRole(ctx, false); err != nil || starts != 3 {
		t.Errorf("standby view: %v, %d starts", err, starts)
	}
	if ok, why := h.ServesStandby(); !ok {
		t.Errorf("serves standby: %q", why)
	}
	h2 := &RoleHook{Path: filepath.Join(t.TempDir(), "none.json")}
	if ok, why := h2.ServesStandby(); ok || !strings.Contains(why, "not rendered") {
		t.Errorf("no role file: %v %q", ok, why)
	}
}

type fakeRenderer struct {
	reqs []deploy.NodeRequest
	rep  *deploy.NodeReport
	err  error
}

func (f *fakeRenderer) RenderNode(_ context.Context, req deploy.NodeRequest) (*deploy.NodeReport, error) {
	f.reqs = append(f.reqs, req)
	return f.rep, f.err
}

// TestRenderStandbyRetransfers: the secondaries transfer again only when
// named did not serve the standby view before (a role change), and the
// report carries the zones and serials.
func TestRenderStandbyRetransfers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bind-role.json")
	node := dnsplan.Node{Self: dnsplan.NodeB, Role: dnsplan.NodeStandby}
	f := &fakeRenderer{rep: &deploy.NodeReport{Lines: []string{"DNS: ok"}, Zones: []deploy.NodeZone{
		{Zone: "example.net", Serial: 2026122201}, {Zone: "example.org", Serial: 2026122105, Secondary: true}}}}
	ctx := context.Background()
	for i, prev := range []string{"", dnsplan.NodeActive, dnsplan.NodeStandby} {
		if prev != "" {
			writeRole(t, path, hapeer.BindRole{Role: prev})
		}
		out, err := renderStandby(ctx, f, node, path, &Report{})
		if err != nil {
			t.Fatal(err)
		}
		if want := prev != dnsplan.NodeStandby; f.reqs[i].Retransfer != want || f.reqs[i].Node != node {
			t.Errorf("after %q: retransfer %v", prev, f.reqs[i].Retransfer)
		}
		if len(out.Zones) != 2 || out.Zones[1].Serial != 2026122105 || len(out.Lines) != 1 {
			t.Errorf("report %+v", out)
		}
	}
	f.err = errors.New("BIND refuses")
	if _, err := renderStandby(ctx, f, node, path, &Report{}); err == nil {
		t.Error("a failed render went unnoticed")
	}
}
