package deploy

import (
	"context"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/textmerge"
)

// editOutcome is what a deployment does with one /etc/bind file the
// administrator may have edited (in Advanced, or by hand).
type editOutcome struct {
	status    string // "" (no edits involved), kept, merged, conflict, overwrite
	conflicts []string
	notes     []string
	// content is what the deployment writes.
	content string
}

// mergeEdits keeps the administrator's own edits of an /etc/bind file, as
// the siblings do: when the live file differs from what the last
// deployment wrote (the dns component's last base revision), those changes
// are merged into the new rendering. A file whose rendering didn't change
// keeps the administrator's version as it is. Overlapping changes are a
// conflict unless overwrite. Without a base (the first deployment) the
// rendering replaces the file.
func (p *Provisioner) mergeEdits(ctx context.Context, path, rendered, live string, exists, overwrite bool) (editOutcome, error) {
	o := editOutcome{content: rendered}
	if !exists || live == rendered || p.engine == nil {
		return o, nil
	}
	base, hasBase, err := p.engine.LastBase(ctx, Component, path)
	if err != nil {
		return o, err
	}
	if !hasBase || live == base {
		return o, nil // no edits: the rendering replaces the file
	}
	switch {
	case overwrite:
		o.status = EditsOverwrite
	case rendered == base:
		o.status, o.content = EditsKept, live
	default:
		merged, conflicts := textmerge.Merge3(base, live, rendered)
		switch {
		case len(conflicts) == 0:
			o.status, o.content = EditsMerged, merged
		case textmerge.SameIgnoringComments(live, rendered):
			// Both sides hold the same settings; only comments or blank
			// lines differ. The rendering's wording wins.
			o.status = EditsMerged
			o.notes = append(o.notes, "Your version of "+path+" has the same settings as the new rendering and differs only in comments or blank lines: the new rendering's comments are used.")
		default:
			m, dropped, ok := textmerge.MergeKeepingComments(base, live, rendered)
			if !ok {
				o.status, o.conflicts = EditsConflict, conflicts
				break
			}
			o.status, o.content = EditsMerged, m
			if len(dropped) > 0 {
				o.notes = append(o.notes, "Your comments in "+path+" could not stay where they were, because the line changed: "+strings.Join(dropped, " | "))
			}
		}
	}
	return o, nil
}
