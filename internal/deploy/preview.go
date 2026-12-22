package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/aymanbagabas/go-udiff"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
)

// File statuses in a preview.
const (
	StatusNew       = "new"
	StatusChanged   = "changed"
	StatusUnchanged = "unchanged"
	StatusDelete    = "delete"
)

// Edit outcomes: what happens to changes made to a live file since the
// last deployment wrote it.
const (
	// EditsKept: the new rendering doesn't change the file; the edits stay.
	EditsKept = "kept"
	// EditsMerged: merged into the new rendering (/etc/bind files).
	EditsMerged = "merged"
	// EditsConflict: both changed the same lines; the deployment refuses
	// until the file is fixed or listed in overwrite.
	EditsConflict = "conflict"
	// EditsOverwrite: replaced by the rendering, as asked.
	EditsOverwrite = "overwrite"
	// EditsReplaced: a zone file changed outside EasyDNS (by hand, or by
	// named for a zone taking dynamic updates): the rendering replaces it.
	EditsReplaced = "replaced"
)

// Reload modes: how named takes a deployment.
const (
	ReloadStart    = "start"
	ReloadFull     = "full"
	ReloadReconfig = "reconfig"
	ReloadZones    = "zones"
	ReloadNone     = "none"
)

// PreviewFile is one file a deployment writes or removes, with the live
// file for the diff. keys.conf (Secret) shows its status only.
type PreviewFile struct {
	Path   string `json:"path" example:"/etc/bind/named.conf.options"`
	Status string `json:"status" enum:"new,changed,unchanged,delete"`
	// Secret marks keys.conf: written, never shown (original, modified and
	// diff stay empty).
	Secret   bool   `json:"secret,omitempty" required:"false" doc:"keys.conf (TSIG secrets): only its status is shown, never its content"`
	Original string `json:"original" doc:"The live file (secrets masked); empty when it doesn't exist"`
	Modified string `json:"modified" doc:"What the deployment writes; empty for a file it removes"`
	Diff     string `json:"diff" doc:"Unified diff of original to modified"`
	Added    int    `json:"added" doc:"Lines added"`
	Removed  int    `json:"removed" doc:"Lines removed"`
	Language string `json:"language"`
	// Edits is what happens to changes made to the live file since the
	// last deployment wrote it.
	Edits     string   `json:"edits,omitempty" required:"false" enum:"kept,merged,conflict,overwrite,replaced" doc:"What happens to changes made to the live file since the last deployment: kept, merged (into the new rendering), conflict (fix the file or list it in overwrite), overwrite (replaced, as asked), replaced (a zone file changed outside EasyDNS: the rendering replaces it)"`
	Conflicts []string `json:"conflicts,omitempty" required:"false" doc:"The conflicting places (line ranges) when edits is conflict"`
	Notes     []string `json:"notes,omitempty" required:"false"`
}

// SerialBump is a zone whose serial a deployment changes.
type SerialBump struct {
	Zone string `json:"zone" example:"example.net"`
	View string `json:"view,omitempty" required:"false"`
	Path string `json:"path"`
	// From is the deployed serial (0: the zone file is new).
	From uint32 `json:"from" example:"2026122101"`
	To   uint32 `json:"to" example:"2026122102"`
}

// ListenerChange is an address named starts or stops answering on, or
// whose role changes.
type ListenerChange struct {
	Address    string `json:"address" example:"192.0.2.53"`
	Port       int    `json:"port" example:"53"`
	Status     string `json:"status" enum:"added,removed,changed"`
	Role       string `json:"role" enum:"auth,recursive,both"`
	RoleBefore string `json:"role_before,omitempty" required:"false"`
	Service    string `json:"service,omitempty" required:"false"`
}

// Preview is what deploying a plan would do.
type Preview struct {
	Files []PreviewFile `json:"files"`
	// Zones are the per-zone record changes against the plan in force.
	Zones []ZoneDiff `json:"zones"`
	// Serials are the serial bumps.
	Serials []SerialBump `json:"serials"`
	// Listeners are the listener changes against the plan in force.
	Listeners []ListenerChange `json:"listeners"`
	// Reload is how named takes the change.
	Reload      string `json:"reload" enum:"start,full,reconfig,zones,none" doc:"How named takes the deployment: start (the first deployment: named is enabled and started), full (rndc reload: server options changed), reconfig (rndc reconfig: zones added or removed, then rndc reload of each changed zone), zones (rndc reload of each changed zone), none"`
	NamedActive bool   `json:"named_active"`
	// Checks are BIND's checks of the staged configuration.
	Checks   []agentapi.BindCheck `json:"checks"`
	Problems []dnsplan.Problem    `json:"problems"`
	// Expect identifies exactly this preview.
	Expect string `json:"expect" doc:"Hash of the plan in force, the target and this preview: pass it to POST /dns/plan/deploy to deploy exactly what was previewed (409 dns.stale otherwise)" example:"2f6d0c4e9a1b7c33"`
}

// liveFile is a file as it is on disk.
type liveFile struct {
	content string
	sha     string
	exists  bool
}

// plan is a computed deployment: the preview plus what the job needs.
type plan struct {
	target  dnsplan.Plan
	applied *dnsplan.Plan
	out     *dnsplan.Output
	// files are what the stage receives (merged content; keys.conf with
	// secret placeholders) and secrets the placeholders' values.
	files   []agentapi.BindFile
	secrets map[string]string
	keysSHA string
	live    map[string]liveFile
	// rendered is each /etc/bind file's rendering before the
	// administrator's edits were merged in: the next merge's base.
	rendered map[string]string
	zones    []agentapi.BindZone
	remove   []string
	prior    *DeployRecord
	preview  *Preview
	// stage is the validated stage (when check was asked and BIND accepted
	// it): the caller consumes or discards it.
	stage string
	// node is the node the plan was rendered for (zero: standalone).
	node dnsplan.Node
	// fresh are zone files taken over from elsewhere (a promotion).
	fresh []string
	// seed are the zones a demotion's standby copies are made of from this
	// node's own primary data (seedsFor).
	seed []agentapi.BindSeed
	// replace: the /etc/bind files are the rendering whole (their base is
	// recorded even when unchanged).
	replace bool
}

// planOptions say how plan renders.
type planOptions struct {
	// check has BIND check the staged result.
	check bool
	// overwrite lists /etc/bind files whose conflicting edits the
	// rendering replaces.
	overwrite []string
	// node is the node rendering; nodeErr is why it could not be read
	// (a problem then).
	node    dnsplan.Node
	nodeErr error
	// replace: every /etc/bind file becomes the rendering (no merge): a
	// node render, or a node whose files are its standby rendering.
	replace bool
	// takeover is a promotion's take-over of the standby copies.
	takeover *takeover
}

// takeover is how a promoted node takes over the zones only one node of
// a pair may write, by their file path in ZoneDir: a signed zone gets a
// serial above its copy's (floor; it is left out of Prior, so it is
// renumbered), a dynamic zone's file is its copy (the updates made on the
// old active node stay) with the copy's serial.
type takeover struct {
	floor   map[string]uint32
	dynamic map[string]agentapi.BindZoneCopy
	// paths are every taken-over zone file (fresh: their stale journal and
	// signed copies are removed).
	paths []string
}

// seedsFor are the zones of a standby render this node serves as their
// primary now (its named.conf.local names their zone file, not their
// standby copy): a demotion. Their standby copies are made from this
// node's own data on apply, so named serves the current data until the
// active node's next transfer, not a copy left from an earlier standby
// spell (the active node's standby refuses transfers).
func (p *Provisioner) seedsFor(ctx context.Context, target dnsplan.Plan, out *dnsplan.Output) ([]agentapi.BindSeed, error) {
	live, err := p.agent.ReadFile(ctx, dnsplan.LocalPath)
	if err != nil {
		return nil, fmt.Errorf("this node's %s: %w", dnsplan.LocalPath, err)
	}
	if !live.Exists {
		return nil, nil
	}
	var seed []agentapi.BindSeed
	for _, s := range out.Secondaries {
		z := findZone(target, s.Zone)
		if z == nil || z.Type != dnsplan.ZonePrimary {
			continue
		}
		from := dnsplan.ZoneDir + "/" + path.Base(s.Path)
		if strings.Contains(live.Content, `"`+s.Path+`"`) || !strings.Contains(live.Content, `"`+from+`"`) {
			continue
		}
		seed = append(seed, agentapi.BindSeed{Zone: s.Zone, View: s.View, From: from,
			// A single-writer zone that takes no updates is there because
			// it is signed.
			Signed: signedZone(z) || !dynamicIn(target, z, s.View)})
	}
	return seed, nil
}

// servedFloors raises floor to the serial named serves now for each
// dynamic zone out rewrites: its journal holds the updates since its file,
// so it serves above the file's serial, and the new file must not go below
// it (a secondary, the standby of a pair among them, never transfers a
// lower serial). A taken-over zone is left to the takeover. It reports
// whether a floor changed (the plan is rendered again). named not running,
// or not holding the zone yet: nothing changes.
func (p *Provisioner) servedFloors(ctx context.Context, target dnsplan.Plan, out *dnsplan.Output, floor map[string]uint32, tk *takeover) bool {
	var zones []agentapi.BindZone
	for _, z := range out.Zones {
		zone := findZone(target, z.Zone)
		if !z.Changed || zone == nil || (tk != nil && slices.Contains(tk.paths, z.Path)) || !dynamicIn(target, zone, z.View) {
			continue
		}
		zones = append(zones, agentapi.BindZone{Zone: z.Zone, View: z.View, Path: z.Path, Serial: z.Serial, Dynamic: true})
	}
	if len(zones) == 0 {
		return false
	}
	st, err := p.agent.BindZoneStatus(ctx, agentapi.BindZoneStatusRequest{Zones: zones})
	if err != nil || st == nil {
		return false
	}
	raised := false
	for _, s := range st.Zones {
		if !s.Loaded || s.Serial == 0 || s.Error != "" {
			continue
		}
		for _, z := range zones {
			if z.Zone != s.Zone || z.View != s.View || int32(s.Serial-z.Serial) < 0 {
				continue
			}
			if cur, ok := floor[z.Path]; !ok || int32(s.Serial-cur) > 0 {
				floor[z.Path], raised = s.Serial, true
			}
		}
	}
	return raised
}

// optionsFor are the options of a deployment or a preview on this node:
// its identity, and the files replaced whole when they are this node's
// standby rendering (bind-role.json says so: the previous base revisions
// are another view's).
func (p *Provisioner) optionsFor(ctx context.Context, check bool, overwrite ...string) planOptions {
	o := planOptions{check: check, overwrite: overwrite}
	o.node, o.nodeErr = p.nodeOf(ctx)
	if p.roleFile != "" {
		if r, ok, _ := hapeer.ReadBindRole(p.roleFile); ok && r.Role == dnsplan.NodeStandby {
			o.replace = true
		}
	}
	return o
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func languageOf(path string) string {
	if strings.HasPrefix(path, dnsplan.ZoneDir+"/") {
		return "dns-zone"
	}
	return "bind"
}

// Preview shows what deploying the draft would do. Nothing is written:
// BIND's checks run in a stage the preview removes.
func (p *Provisioner) Preview(ctx context.Context, overwrite ...string) (*Preview, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	return p.PreviewPlan(ctx, st.draft(), overwrite...)
}

// PreviewPlan shows what deploying pl would do (nothing is saved).
func (p *Provisioner) PreviewPlan(ctx context.Context, pl dnsplan.Plan, overwrite ...string) (*Preview, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	c, err := p.plan(ctx, normalize(pl), st, p.optionsFor(ctx, true, overwrite...))
	if err != nil {
		return nil, err
	}
	p.discard(ctx, c)
	c.preview.Expect = expectOf(c)
	return c.preview, nil
}

func (p *Provisioner) discard(ctx context.Context, c *plan) {
	if c.stage != "" {
		if err := p.agent.BindDiscard(context.WithoutCancel(ctx), c.stage); err != nil {
			p.log.Warn("dns: discarding the stage", "stage", c.stage, "err", err)
		}
		c.stage = ""
	}
}

// plan validates and renders target for o.node and works out what a
// deployment changes. With o.check, BIND checks the staged result (the
// stage is kept in c.stage when it passes).
func (p *Provisioner) plan(ctx context.Context, target dnsplan.Plan, st stored, o planOptions) (*plan, error) {
	check, overwrite := o.check, o.overwrite
	pv := &Preview{Files: []PreviewFile{}, Zones: []ZoneDiff{}, Serials: []SerialBump{}, Listeners: []ListenerChange{},
		Checks: []agentapi.BindCheck{}, Problems: []dnsplan.Problem{}, Reload: ReloadNone}
	c := &plan{target: target, applied: st.Applied, preview: pv, live: map[string]liveFile{}, rendered: map[string]string{}, node: o.node, replace: o.replace}
	pv.Problems = append(pv.Problems, p.validate(ctx, target, o.node)...)
	if o.nodeErr != nil {
		pv.Problems = append(pv.Problems, nodeProblem(o.nodeErr))
	}
	pv.Zones = zoneDiffs(st.Applied, target)
	pv.Listeners = listenerChanges(st.Applied, target, o.node)
	if us, err := p.agent.Units(ctx, []string{NamedUnit}); err == nil && len(us) == 1 {
		pv.NamedActive = us[0].ActiveState == "active"
	}
	if dnsplan.HasErrors(pv.Problems) {
		return c, nil
	}
	prior, err := p.store.LastVerified(ctx)
	if err != nil {
		return nil, err
	}
	c.prior = prior
	floors, err := p.store.Floors(ctx)
	if err != nil {
		return nil, err
	}
	if floors == nil {
		floors = map[string]uint32{}
	}
	in := dnsplan.RenderInput{Secrets: resolver{ctx, p.secrets}, Prior: map[string]dnsplan.ZoneState{}, Floor: floors, Now: p.now(), Node: o.node}
	priorFiles := map[string]string{}
	priorSerial := map[string]uint32{}
	if prior != nil {
		for _, z := range prior.Zones {
			in.Prior[z.Path] = z.State()
			priorSerial[z.Path] = z.Serial
		}
		for _, f := range prior.Files {
			priorFiles[f.Path] = f.SHA256
		}
	}
	if tk := o.takeover; tk != nil {
		for path, serial := range tk.floor {
			delete(in.Prior, path)
			if cur, ok := in.Floor[path]; !ok || int32(serial-cur) > 0 {
				in.Floor[path] = serial
			}
		}
	}
	out, err := dnsplan.Render(target, in)
	if err == nil && p.servedFloors(ctx, target, out, in.Floor, o.takeover) {
		out, err = dnsplan.Render(target, in)
	}
	if err != nil {
		pv.Problems = append(pv.Problems, dnsplan.Problem{Message: err.Error(), Severity: dnsplan.SeverityError})
		return c, nil
	}
	if tk := o.takeover; tk != nil {
		for i, z := range out.Zones {
			if cp, ok := tk.dynamic[z.Path]; ok {
				out.Files[z.Path] = cp.Text
				out.Zones[i].Serial, out.Zones[i].Changed = cp.Serial, true
			}
		}
		c.fresh = slices.Clone(tk.paths)
	}
	c.out = out
	if o.node.Paired() && o.node.Role == dnsplan.NodeStandby && len(out.Secondaries) > 0 {
		seed, err := p.seedsFor(ctx, target, out)
		if err != nil {
			return nil, err
		}
		c.seed = seed
	}

	// The live files.
	paths := make([]string, 0, len(out.Files))
	for path := range out.Files {
		paths = append(paths, path)
	}
	// Zone files of the last deployment the new one drops.
	for path := range priorFiles {
		if _, ok := out.Files[path]; !ok && strings.HasPrefix(path, dnsplan.ZoneDir+"/") {
			c.remove = append(c.remove, path)
		}
	}
	sort.Strings(paths)
	sort.Strings(c.remove)
	stats, err := p.agent.StatFiles(ctx, append(slices.Clone(paths), c.remove...))
	if err != nil {
		return nil, err
	}
	for _, x := range stats {
		c.live[x.Path] = liveFile{sha: x.SHA256, exists: x.Exists}
	}
	for _, path := range append(slices.Clone(paths), c.remove...) {
		lf := c.live[path]
		if !lf.exists || dnsplan.IsSecretFile(path) {
			continue
		}
		f, err := p.agent.ReadFile(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		lf.content = f.Content
		c.live[path] = lf
	}

	zoneOf := map[string]dnsplan.ZoneFile{}
	for _, z := range out.Zones {
		zoneOf[z.Path] = z
	}
	for _, path := range paths {
		rendered := out.Files[path]
		lf := c.live[path]
		pf := PreviewFile{Path: path, Language: languageOf(path), Status: StatusNew}
		content := rendered
		switch {
		case dnsplan.IsSecretFile(path):
			pf.Secret = true
			c.keysSHA = sha(rendered)
			if lf.exists {
				pf.Status = StatusChanged
				if lf.sha == c.keysSHA {
					pf.Status = StatusUnchanged
				}
			}
			var err error
			content, c.secrets, err = withPlaceholders(ctx, p.secrets, target, o.node, rendered)
			if err != nil {
				pv.Problems = append(pv.Problems, dnsplan.Problem{Field: "server.keys", Message: err.Error(), Severity: dnsplan.SeverityError})
				continue
			}
		case strings.HasPrefix(path, "/etc/bind/") && o.replace:
			// This node's files are another view's (its standby rendering)
			// or a node render: the rendering is the file, and the base.
			c.rendered[path] = rendered
			if lf.exists && lf.content != rendered {
				pf.Notes = append(pf.Notes, path+" holds this node's standby configuration: the active one replaces it whole.")
			}
		case strings.HasPrefix(path, "/etc/bind/"):
			e, err := p.mergeEdits(ctx, path, rendered, lf.content, lf.exists, slices.Contains(overwrite, path))
			if err != nil {
				return nil, err
			}
			content = e.content
			c.rendered[path] = rendered
			pf.Edits, pf.Conflicts, pf.Notes = e.status, e.conflicts, e.notes
			if e.status == EditsConflict {
				pv.Problems = append(pv.Problems, dnsplan.Problem{Field: "files", Severity: dnsplan.SeverityError,
					Message: fmt.Sprintf("Your edits in %s conflict with the new configuration (%s): fix the file, or choose to replace your edits (overwrite).", path, strings.Join(e.conflicts, "; "))})
			}
		default: // a zone file: the plan is its source
			if want, ok := priorFiles[path]; ok && lf.exists && lf.sha != want && !o.replace {
				pf.Edits = EditsReplaced
				pf.Notes = append(pf.Notes, path+" changed outside EasyDNS since the last deployment (a hand edit, or named writing a zone that takes dynamic updates): the rendering replaces it. Edit the records in EasyDNS.")
			}
		}
		if !pf.Secret && lf.exists {
			pf.Status = StatusChanged
			if lf.content == content {
				pf.Status = StatusUnchanged
			}
			masked, _ := configengine.Mask(Component, path, lf.content)
			pf.Original = masked
		}
		if !pf.Secret {
			pf.Modified = content
			if pf.Status != StatusUnchanged {
				pf.Diff = udiff.Unified("a"+path, "b"+path, pf.Original, pf.Modified)
				pf.Added, pf.Removed = diffStats(pf.Diff)
			}
		}
		if pf.Status == StatusUnchanged && pf.Edits == EditsReplaced {
			pf.Edits, pf.Notes = "", nil
		}
		c.files = append(c.files, agentapi.BindFile{Path: path, Content: content, Mode: dnsplan.FileMode(path)})
		pv.Files = append(pv.Files, pf)
		if z, ok := zoneOf[path]; ok {
			zone := findZone(target, z.Zone)
			taken := o.takeover != nil && slices.Contains(o.takeover.paths, path)
			c.zones = append(c.zones, agentapi.BindZone{Zone: z.Zone, View: z.View, Path: z.Path, Serial: z.Serial,
				Changed: pf.Status != StatusUnchanged, Dynamic: dynamicZone(zone), Redirect: zone != nil && zone.Type == dnsplan.ZoneRedirect,
				// A signed zone, a dynamic zone (its journal: the updates
				// since its file) and a taken-over zone may serve above
				// their file's serial.
				Signed: signedZone(zone) || taken || (zone != nil && dynamicIn(target, zone, z.View))})
			if z.Changed {
				pv.Serials = append(pv.Serials, SerialBump{Zone: z.Zone, View: z.View, Path: z.Path, From: priorSerial[z.Path], To: z.Serial})
			}
		}
	}
	for _, path := range c.remove {
		lf := c.live[path]
		if !lf.exists {
			continue
		}
		masked, _ := configengine.Mask(Component, path, lf.content)
		pf := PreviewFile{Path: path, Status: StatusDelete, Language: languageOf(path), Original: masked}
		pf.Diff = udiff.Unified("a"+path, "b"+path, pf.Original, "")
		pf.Added, pf.Removed = diffStats(pf.Diff)
		pv.Files = append(pv.Files, pf)
	}
	pv.Reload = reloadOf(pv)
	if !check || dnsplan.HasErrors(pv.Problems) {
		return c, nil
	}
	// BIND's word: the whole set staged, named-checkconf -z and
	// named-checkzone on each changed zone.
	sg, err := p.agent.BindStage(ctx, agentapi.BindStageRequest{Files: c.files, Remove: c.remove, Fresh: c.fresh, Seed: c.seed, Zones: c.zones, Secrets: c.secrets})
	if err != nil {
		return nil, fmt.Errorf("staging the configuration: %w", err)
	}
	v, err := p.agent.BindValidate(ctx, sg.ID)
	if err != nil {
		_ = p.agent.BindDiscard(context.WithoutCancel(ctx), sg.ID)
		return nil, fmt.Errorf("BIND's checks: %w", err)
	}
	pv.Checks = nonNil(v.Checks)
	for _, bp := range v.Problems {
		pv.Problems = append(pv.Problems, bindProblem(target, bp))
	}
	if !v.OK {
		_ = p.agent.BindDiscard(context.WithoutCancel(ctx), sg.ID)
		if !dnsplan.HasErrors(pv.Problems) {
			pv.Problems = append(pv.Problems, dnsplan.Problem{Message: "BIND refused the configuration.", Severity: dnsplan.SeverityError})
		}
		return c, nil
	}
	c.stage = sg.ID
	return c, nil
}

// reloadOf says how named takes the files the preview changes.
func reloadOf(pv *Preview) string {
	if !pv.NamedActive {
		return ReloadStart
	}
	r := ReloadNone
	for _, f := range pv.Files {
		if f.Status == StatusUnchanged {
			continue
		}
		switch {
		case f.Path == dnsplan.LocalPath || f.Status == StatusDelete:
			if r != ReloadFull {
				r = ReloadReconfig
			}
		case strings.HasPrefix(f.Path, "/etc/bind/"):
			r = ReloadFull
		default:
			if r == ReloadNone {
				r = ReloadZones
			}
		}
	}
	return r
}

// bindProblem is a BIND finding as a plan problem: the zone's field when
// it is about a zone.
func bindProblem(pl dnsplan.Plan, bp agentapi.BindProblem) dnsplan.Problem {
	field := ""
	switch {
	case bp.Zone != "":
		for i, z := range pl.Zones {
			if z.Name == bp.Zone {
				field = fmt.Sprintf("zones[%d]", i)
				break
			}
		}
	case bp.File == dnsplan.OptionsPath || bp.File == dnsplan.KeysPath || bp.File == dnsplan.PoliciesPath:
		field = "server"
	case bp.File == dnsplan.LocalPath:
		field = "zones"
	}
	sev := dnsplan.SeverityError
	if bp.Severity == "warning" {
		sev = dnsplan.SeverityWarning
	}
	return dnsplan.Problem{Field: field, Message: bp.Tool + ": " + jobs.BindProblemText(bp), Severity: sev}
}

func findZone(pl dnsplan.Plan, name string) *dnsplan.Zone {
	for i := range pl.Zones {
		if pl.Zones[i].Name == name {
			return &pl.Zones[i]
		}
	}
	return nil
}

// dynamicZone: the zone takes updates (named writes its file).
func dynamicZone(z *dnsplan.Zone) bool {
	if z == nil {
		return false
	}
	if len(z.AllowUpdate) > 0 && !(len(z.AllowUpdate) == 1 && strings.TrimSpace(z.AllowUpdate[0]) == "none") {
		return true
	}
	return slices.ContainsFunc(z.Extra, func(o dnsplan.Option) bool { return o.Name == "update-policy" })
}

// signedZone: DNSSEC signs the zone (named may serve a higher serial).
func signedZone(z *dnsplan.Zone) bool {
	return z != nil && z.DNSSEC != nil && z.DNSSEC.Policy != "" && z.DNSSEC.Policy != "none"
}

func diffStats(d string) (added, removed int) {
	for _, l := range strings.Split(d, "\n") {
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
		case strings.HasPrefix(l, "+"):
			added++
		case strings.HasPrefix(l, "-"):
			removed++
		}
	}
	return
}

// nodeListeners are the listeners named answers on when node n renders pl
// (a standalone node's are the plan's).
func nodeListeners(pl dnsplan.Plan, n dnsplan.Node) []dnsplan.Listener {
	if !n.Paired() {
		return pl.Server.Listeners
	}
	return dnsplan.ListenersFor(pl, n)
}

// listenerChanges compares the listeners in force with the target's, as
// node n renders them.
func listenerChanges(applied *dnsplan.Plan, target dnsplan.Plan, n dnsplan.Node) []ListenerChange {
	key := func(l dnsplan.Listener) string {
		port := l.Port
		if port == 0 {
			port = 53
		}
		return fmt.Sprintf("%s#%d", l.Address, port)
	}
	before := map[string]dnsplan.Listener{}
	var was []dnsplan.Listener
	if applied != nil {
		was = nodeListeners(*applied, n)
		for _, l := range was {
			before[key(l)] = l
		}
	}
	out := []ListenerChange{}
	seen := map[string]bool{}
	for _, l := range nodeListeners(target, n) {
		k := key(l)
		seen[k] = true
		port := l.Port
		if port == 0 {
			port = 53
		}
		b, ok := before[k]
		switch {
		case !ok:
			out = append(out, ListenerChange{Address: l.Address, Port: port, Status: "added", Role: l.Role, Service: l.Service})
		case b.Role != l.Role || b.Service != l.Service:
			out = append(out, ListenerChange{Address: l.Address, Port: port, Status: "changed", Role: l.Role, RoleBefore: b.Role, Service: l.Service})
		}
	}
	if applied != nil {
		for _, l := range was {
			if k := key(l); !seen[k] {
				port := l.Port
				if port == 0 {
					port = 53
				}
				out = append(out, ListenerChange{Address: l.Address, Port: port, Status: "removed", Role: l.Role, Service: l.Service})
			}
		}
	}
	return out
}

// expectOf hashes the plan in force, the target, the preview (without its
// timings) and the TSIG secrets' file: a deployment given it runs only if
// nothing changed since.
func expectOf(c *plan) string {
	h := sha256.New()
	var cur []byte
	if c.applied != nil {
		cur, _ = json.Marshal(c.applied)
	}
	tgt, _ := json.Marshal(c.target)
	pv := *c.preview
	pv.Expect = ""
	pv.Checks = nil
	for _, ch := range c.preview.Checks {
		ch.DurationMS = 0
		pv.Checks = append(pv.Checks, ch)
	}
	pb, _ := json.Marshal(pv)
	fmt.Fprintf(h, "%s\n%s\n%s\n%s", cur, tgt, pb, c.keysSHA)
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// samePlan compares two plans as stored.
func samePlan(a, b dnsplan.Plan) bool {
	ja, _ := json.Marshal(normalize(a))
	jb, _ := json.Marshal(normalize(b))
	return string(ja) == string(jb)
}

// clonePlan deep-copies a plan.
func clonePlan(pl dnsplan.Plan) dnsplan.Plan {
	b, _ := json.Marshal(pl)
	var out dnsplan.Plan
	_ = json.Unmarshal(b, &out)
	return out
}
