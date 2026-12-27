package deploy

import (
	"context"
	"sort"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// Rendered-file states: how the live file stands against the rendering of
// the plan in force.
const (
	// RenderedInSync: the live file is what the plan renders.
	RenderedInSync = "in_sync"
	// RenderedHandEdited: the live file holds a hand edit; the next
	// deployment keeps it (or merges it into the new rendering).
	RenderedHandEdited = "hand_edited"
	// RenderedConflict: a hand edit and the rendering changed the same
	// lines; a deployment refuses until the file is fixed.
	RenderedConflict = "conflict"
	// RenderedPending: the rendering differs from the live file and no
	// hand edit explains it (the next deployment writes it).
	RenderedPending = "render_pending"
	// RenderedMissing: the file is rendered but not on the host.
	RenderedMissing = "missing"
	// RenderedRemoved: the file is on the host but no longer rendered.
	RenderedRemoved = "removed"
)

// RenderedFile is one file the plan in force renders, read only. Secret
// values are replaced by placeholders in both texts.
type RenderedFile struct {
	Path      string `json:"path" example:"/etc/bind/named.conf.options"`
	Component string `json:"component,omitempty" required:"false" doc:"The configuration-engine component the file belongs to (empty: a file the engine does not manage)" example:"dns"`
	Kind      string `json:"kind" enum:"dns,network" doc:"dns: a BIND file of the plan (named files, zone files, TSIG keys); network: a file of the host network (networkd, firewall, FRR, sysctl, hosts, resolved)"`
	Language  string `json:"language" example:"bind"`
	State     string `json:"state" enum:"in_sync,hand_edited,conflict,render_pending,missing,removed" doc:"The live file against the rendering"`
	// Drift is true for every state but in_sync.
	Drift          bool     `json:"drift"`
	RenderedSHA256 string   `json:"rendered_sha256" doc:"sha256 of the rendering as masked here"`
	LiveSHA256     string   `json:"live_sha256" required:"false" doc:"sha256 of the live file as masked here (empty: absent)"`
	LiveExists     bool     `json:"live_exists"`
	Size           int      `json:"size" doc:"Bytes of the rendering"`
	Rendered       *string  `json:"rendered,omitempty" required:"false" doc:"The rendering (secrets masked); absent with hashes_only, and for the TSIG keys file"`
	Live           *string  `json:"live,omitempty" required:"false" doc:"The live file (secrets masked); absent with hashes_only, and for the TSIG keys file"`
	Conflicts      []string `json:"conflicts,omitempty" required:"false"`
	Notes          []string `json:"notes,omitempty" required:"false"`
	// Edit says how the file can be changed: the draft of its component
	// ("component_draft", Advanced mode), the plan ("plan": change the
	// settings and deploy) or not at all by hand ("read_only").
	Edit string `json:"edit" enum:"component_draft,plan,read_only" doc:"How an admin changes this file"`
}

// RenderedView is the plan in force as files.
type RenderedView struct {
	// Deployed is false before the first deployment: there is no plan in
	// force and no files.
	Deployed bool           `json:"deployed"`
	Files    []RenderedFile `json:"files"`
}

// Rendered renders the plan in force (nothing is written) and sets each
// file against the live one. network are the host network files of the
// network service's preview of its current model (they are not part of the
// DNS plan); they are listed as they are.
func (p *Provisioner) Rendered(ctx context.Context, content bool, network []PreviewFile) (*RenderedView, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	return p.renderedFrom(ctx, st, content, network)
}

func (p *Provisioner) renderedFrom(ctx context.Context, st stored, content bool, network []PreviewFile) (*RenderedView, error) {
	out := &RenderedView{Files: []RenderedFile{}}
	if st.Applied == nil || !st.Deployed {
		return out, nil
	}
	out.Deployed = true
	pl, err := p.plan(ctx, clonePlan(*st.Applied), st, p.optionsFor(ctx, false))
	if err != nil {
		return nil, err
	}
	add := func(pf PreviewFile, kind string) {
		comp := componentOf(pf.Path, kind)
		rendered, live := pf.Modified, pf.Original
		// A kept or merged hand edit is in pf.Modified; the rendering
		// itself is what the merge recorded.
		if r, ok := pl.rendered[pf.Path]; ok && kind == "dns" {
			rendered = r
		}
		rf := RenderedFile{Path: pf.Path, Component: comp, Kind: kind, Language: pf.Language, Conflicts: pf.Conflicts, Notes: pf.Notes}
		rendered, _ = configengine.Mask(Component, pf.Path, rendered)
		live, _ = configengine.Mask(Component, pf.Path, live)
		rf.LiveExists = pf.Status != StatusNew
		rf.Size = len(rendered)
		switch {
		case pf.Secret:
			// The TSIG keys file: hashes only, never the text.
			rf.RenderedSHA256, rf.Size = pl.keysSHA, 0
			if r, ok := pl.out.Files[pf.Path]; ok {
				rf.Size = len(r)
			}
			rf.LiveSHA256 = pl.live[pf.Path].sha
		default:
			rf.RenderedSHA256 = sha(rendered)
			if rf.LiveExists {
				rf.LiveSHA256 = sha(live)
			}
		}
		rf.State = renderedState(pf)
		rf.Drift = rf.State != RenderedInSync
		switch {
		case comp != "":
			rf.Edit = "component_draft"
		default:
			rf.Edit = "plan"
		}
		if content && !pf.Secret {
			rf.Rendered, rf.Live = &rendered, &live
		}
		out.Files = append(out.Files, rf)
	}
	for _, f := range pl.preview.Files {
		add(f, "dns")
	}
	for _, f := range network {
		add(f, "network")
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Path < out.Files[j].Path })
	return out, nil
}

// componentOf is the configuration-engine component that manages a file:
// the BIND configuration files under /etc/bind (the TSIG keys file excluded;
// the zone files and the host network files come from the plan).
func componentOf(path, kind string) string {
	if kind == "dns" && strings.HasPrefix(path, "/etc/bind/") && !dnsplan.IsSecretFile(path) {
		return Component
	}
	return ""
}

// renderedState is the state of a previewed file.
func renderedState(pf PreviewFile) string {
	switch {
	case pf.Status == StatusNew:
		return RenderedMissing
	case pf.Status == StatusDelete:
		return RenderedRemoved
	case pf.Edits == EditsConflict:
		return RenderedConflict
	case pf.Edits == EditsKept || pf.Edits == EditsMerged:
		return RenderedHandEdited
	case pf.Status == StatusUnchanged:
		return RenderedInSync
	}
	return RenderedPending
}
