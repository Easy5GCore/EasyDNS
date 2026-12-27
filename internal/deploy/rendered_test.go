package deploy

import (
	"context"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

func TestRenderedStates(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)

	// Nothing deployed: no files.
	v, err := e.p.Rendered(ctx, true, nil)
	if err != nil || v.Deployed || len(v.Files) != 0 {
		t.Fatalf("undeployed: %+v %v", v, err)
	}

	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	if _, j := e.deploy(t); j.Status != "succeeded" {
		t.Fatalf("deploy: %s %s", j.Status, j.Error)
	}

	// The deployed files are on the host: in sync, texts present.
	net := []PreviewFile{
		{Path: "/etc/frr/frr.conf", Status: StatusNew, Modified: "router ospf\n", Language: "plaintext"},
		{Path: "/etc/frr/daemons", Status: StatusUnchanged, Original: "ospfd=yes\n", Modified: "ospfd=yes\n", Language: "plaintext"},
		{Path: "/etc/systemd/network/10-old.network", Status: StatusDelete, Original: "[Match]\n", Language: "plaintext"},
	}
	v, err = e.p.Rendered(ctx, true, net)
	if err != nil || !v.Deployed || len(v.Files) == 0 {
		t.Fatalf("rendered: %+v %v", v, err)
	}
	got := map[string]RenderedFile{}
	for _, f := range v.Files {
		got[f.Path] = f
		if f.Kind == "dns" && f.State != RenderedInSync {
			t.Errorf("%s: %s, want in_sync", f.Path, f.State)
		}
	}
	opts := got[dnsplan.OptionsPath]
	if opts.Component != "dns" || opts.Edit != "component_draft" || opts.Rendered == nil || opts.Live == nil || opts.RenderedSHA256 != opts.LiveSHA256 || !opts.LiveExists {
		t.Errorf("options: %+v", opts)
	}
	if z := got[zoneFile]; z.Component != "" || z.Edit != "plan" || z.State != RenderedInSync {
		t.Errorf("zone: %+v", z)
	}
	if f := got["/etc/frr/frr.conf"]; f.State != RenderedMissing || f.Kind != "network" || f.Edit != "plan" {
		t.Errorf("frr.conf: %+v", f)
	}
	if f := got["/etc/frr/daemons"]; f.State != RenderedInSync {
		t.Errorf("daemons: %+v", f)
	}
	if f := got["/etc/systemd/network/10-old.network"]; f.State != RenderedRemoved {
		t.Errorf("old: %+v", f)
	}

	// hashes_only leaves the texts out.
	v, err = e.p.Rendered(ctx, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Files {
		if f.Rendered != nil || f.Live != nil {
			t.Errorf("%s: content=false still returned text", f.Path)
		}
	}

	// A hand edit that stays: hand_edited, and the rendering is the pure
	// rendering, not the live text.
	e.agent.files[dnsplan.OptionsPath] += "// note from the administrator\n"
	v, err = e.p.Rendered(ctx, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Files {
		if f.Path != dnsplan.OptionsPath {
			continue
		}
		if f.State != RenderedHandEdited || !f.Drift || strings.Contains(*f.Rendered, "note from the administrator") || !strings.Contains(*f.Live, "note from the administrator") {
			t.Errorf("hand edit: %+v", f)
		}
	}

	// Every file gone: all missing.
	e.agent.files = map[string]string{}
	v, err = e.p.Rendered(ctx, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Files {
		if f.State != RenderedMissing || f.LiveExists || f.RenderedSHA256 == "" {
			t.Errorf("%s: %+v", f.Path, f)
		}
	}
}

func TestRenderedState(t *testing.T) {
	for _, c := range []struct {
		pf   PreviewFile
		want string
	}{
		{PreviewFile{Status: StatusNew}, RenderedMissing},
		{PreviewFile{Status: StatusDelete}, RenderedRemoved},
		{PreviewFile{Status: StatusUnchanged}, RenderedInSync},
		{PreviewFile{Status: StatusUnchanged, Edits: EditsKept}, RenderedHandEdited},
		{PreviewFile{Status: StatusChanged, Edits: EditsMerged}, RenderedHandEdited},
		{PreviewFile{Status: StatusChanged, Edits: EditsConflict}, RenderedConflict},
		{PreviewFile{Status: StatusChanged}, RenderedPending},
		{PreviewFile{Status: StatusChanged, Edits: EditsReplaced}, RenderedPending},
	} {
		if got := renderedState(c.pf); got != c.want {
			t.Errorf("%+v: %s, want %s", c.pf, got, c.want)
		}
	}
}
