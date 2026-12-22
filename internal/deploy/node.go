package deploy

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
)

// Node renders (architecture §7.1): each node of an HA pair renders the
// plan in force for itself. A deployment renders the active node's view on
// the active node; the standby node renders its own view from the
// replicated database (RenderNode, from easydns-ha-render.service), and a
// node that became active takes the active role over (Promote): it serves
// the zones only one node may write (signed and dynamic zones) as their
// primary from then on, continuing from its standby copies. A node render
// replaces the /etc/bind files whole (the other node's view is never taken
// for hand edits) and writes nothing to the database unless it records a
// promotion.

// PairAgent is the agent's part for node renders: the standby copies and
// the secondaries' transfers (agentapi.Client, jobs.TracedAgent).
type PairAgent = jobs.BindPairAgent

// NodeRequest is one node render.
type NodeRequest struct {
	// Node is this node, with the role rendered.
	Node dnsplan.Node
	// Promotion takes the single-writer zones over from this node's
	// standby copies (the active role after a promotion).
	Promotion bool
	// Retransfer has named transfer every secondary again after the apply
	// (the standby role taken: its copies may be stale).
	Retransfer bool
	// Log receives each line of the report as it is written.
	Log func(string)
}

// NodeZone is one zone a node serves after a render.
type NodeZone struct {
	Zone string `json:"zone"`
	View string `json:"view,omitempty"`
	// Serial is the primary's serial, or the secondary's as loaded (0:
	// not loaded yet).
	Serial uint32 `json:"serial"`
	// Secondary: the node holds the zone as a secondary of the active
	// node.
	Secondary bool `json:"secondary,omitempty"`
}

// NodeReport is what a node render did.
type NodeReport struct {
	// Lines say what was done, one per step (never a secret).
	Lines []string
	// Version is the DNS version rendered (0: none was deployed yet).
	Version uint64
	// Deployed is false when no plan was deployed yet (nothing rendered).
	Deployed bool
	Zones    []NodeZone
}

func (r *NodeReport) line(log func(string), f string, a ...any) {
	s := fmt.Sprintf(f, a...)
	r.Lines = append(r.Lines, s)
	if log != nil {
		log(s)
	}
}

// nodeRun is one node render's state across its phases.
type nodeRun struct {
	p   *Provisioner
	req NodeRequest
	rep *NodeReport
	st  stored
	c   *plan
	res *agentapi.BindApplyResult
	// secondaryState is the secondaries' state after the render.
	secondaryState *agentapi.BindZoneStatusResponse
}

func (n *nodeRun) line(f string, a ...any) { n.rep.line(n.req.Log, f, a...) }

func roleName(n dnsplan.Node) string {
	if n.Role == dnsplan.NodeActive {
		return "active"
	}
	return "standby"
}

// prepare renders the plan in force for the node (a promotion reads the
// standby copies first) and has BIND check it in a stage. done is true
// when nothing was deployed yet (nothing to render).
func (n *nodeRun) prepare(ctx context.Context) (done bool, err error) {
	p := n.p
	if !n.req.Node.Paired() {
		return false, errors.New("a node render needs a node of a pair")
	}
	if err := n.req.Node.Check(); err != nil {
		return false, fmt.Errorf("the HA node: %w", err)
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return false, err
	}
	n.st = st
	prior, err := p.store.LastVerified(ctx)
	if err != nil {
		return false, err
	}
	if prior != nil {
		n.rep.Version = prior.VersionID
	}
	if st.Applied == nil || !st.Deployed {
		n.line("DNS: no DNS plan was deployed yet: named is left as it is")
		return true, nil
	}
	n.rep.Deployed = true
	target := normalize(clonePlan(*st.Applied))
	o := planOptions{check: true, node: n.req.Node, replace: true}
	if n.req.Promotion {
		tk, err := n.takeover(ctx, target)
		if err != nil {
			return false, err
		}
		o.takeover = tk
	}
	// The plan in force is rendered as it is: the telecom sync's later
	// conflicts hold the next deployment, not this node's view.
	c, err := p.plan(withoutChecks(ctx), target, st, o)
	if err != nil {
		return false, err
	}
	if dnsplan.HasErrors(c.preview.Problems) || c.stage == "" {
		p.discard(ctx, c)
		return false, &ProblemsError{Problems: c.preview.Problems}
	}
	n.c = c
	changed := 0
	for _, f := range c.preview.Files {
		if f.Status != StatusUnchanged {
			changed++
		}
	}
	n.line("DNS: BIND accepts the %s node's configuration of version %d (%d checks; %d of %d files change)", roleName(n.req.Node), n.rep.Version,
		len(c.preview.Checks), changed, len(c.preview.Files))
	return false, nil
}

// takeover reads this node's standby copies of the zones it takes over
// as their primary: the zones the standby view holds as secondaries that
// the plan holds as primaries, and that named on this node serves as
// secondaries now (its named.conf.local names their standby copy). A zone
// this node already serves as a primary (it was active, the role file is
// missing: an upgrade, a lost file) keeps its files, journal and signed
// copy: a stale standby copy left from an earlier standby spell never
// replaces it.
func (n *nodeRun) takeover(ctx context.Context, target dnsplan.Plan) (*takeover, error) {
	p := n.p
	pa, ok := p.agent.(PairAgent)
	if !ok {
		return nil, errors.New("the agent client cannot read standby copies")
	}
	sb := n.req.Node
	sb.Role = dnsplan.NodeStandby
	view, err := dnsplan.Render(target, dnsplan.RenderInput{Secrets: resolver{ctx, p.secrets}, Now: p.now(), Node: sb})
	if err != nil {
		return nil, fmt.Errorf("the standby view: %w", err)
	}
	live, err := p.agent.ReadFile(ctx, dnsplan.LocalPath)
	if err != nil {
		return nil, fmt.Errorf("this node's %s: %w", dnsplan.LocalPath, err)
	}
	tk := &takeover{floor: map[string]uint32{}, dynamic: map[string]agentapi.BindZoneCopy{}}
	for _, s := range view.Secondaries {
		z := findZone(target, s.Zone)
		if z == nil || z.Type != dnsplan.ZonePrimary {
			continue // a signed secondary zone: it transfers from its own primaries
		}
		file := dnsplan.ZoneDir + "/" + path.Base(s.Path)
		name := s.Zone
		if s.View != "" {
			name += " (view " + s.View + ")"
		}
		if !live.Exists || !strings.Contains(live.Content, `"`+s.Path+`"`) {
			n.line("DNS: %s is served by this node as its primary already: its file, journal and signed copy stay", name)
			continue
		}
		cp, err := pa.BindZoneCopy(ctx, agentapi.BindZoneRef{Zone: s.Zone, View: s.View})
		if err != nil {
			return nil, fmt.Errorf("this node's copy of %s: %w", name, err)
		}
		tk.paths = append(tk.paths, file)
		switch {
		case dynamicIn(target, z, s.View) && cp.Exists:
			tk.dynamic[file] = *cp
			n.line("DNS: %s takes dynamic updates: served from this node's copy (serial %d), so the updates made on the other node stay", name, cp.Serial)
		case dynamicIn(target, z, s.View):
			n.line("DNS: %s takes dynamic updates but this node has no copy of it: the plan's records are served (updates made on the other node since its last deployment are lost)", name)
		case cp.Exists:
			tk.floor[file] = cp.Serial
			n.line("DNS: %s is signed: this node signs it from now on, its serial above its copy's %d", name, cp.Serial)
		default:
			tk.floor[file] = 0
			n.line("DNS: %s is signed: this node signs it from now on (it has no copy of it)", name)
		}
		if cp.Note != "" {
			n.line("DNS: %s: %s", name, cp.Note)
		}
	}
	slices.Sort(tk.paths)
	return tk, nil
}

// dynamicIn reports whether zone z takes dynamic updates in view: its own
// allow-update or update-policy, or an allow-update it inherits from the
// view or the server options.
func dynamicIn(pl dnsplan.Plan, z *dnsplan.Zone, view string) bool {
	if dynamicZone(z) {
		return true
	}
	if len(z.AllowUpdate) > 0 {
		return false
	}
	inherited := func(opts []dnsplan.Option) (string, bool) {
		for _, o := range opts {
			if o.Name == "allow-update" {
				return o.Value, true
			}
		}
		return "", false
	}
	raw, ok := "", false
	for _, v := range pl.Views {
		if v.Name == view {
			raw, ok = inherited(v.Extra)
		}
	}
	if !ok {
		raw, ok = inherited(pl.Server.Extra)
	}
	if !ok {
		return false
	}
	return strings.Join(strings.Fields(strings.NewReplacer("{", " ", "}", " ", ";", " ").Replace(raw)), " ") != "none"
}

// apply installs the stage and reloads named.
func (n *nodeRun) apply(ctx context.Context) error {
	res, err := n.p.agent.BindApply(ctx, n.c.stage)
	if err != nil {
		return err
	}
	n.res = res
	switch res.Reload {
	case ReloadStart:
		n.line("DNS: %d files written; named enabled and started", len(res.Written))
	case ReloadNone:
		n.line("DNS: every file is already as rendered")
	default:
		n.line("DNS: %d files written, %d removed; named: %s", len(res.Written), len(res.Removed), strings.Join(res.Actions, ", "))
	}
	return nil
}

// verify checks named serves every zone the node holds as a primary on
// the node's listeners (a signed or taken-over zone: its serial or above).
func (n *nodeRun) verify(ctx context.Context) error {
	c := n.c
	v, err := n.p.agent.BindVerify(ctx, agentapi.BindVerifyRequest{Listeners: listenersOf(&c.target, c.node), Zones: c.zones, WaitSec: n.p.verifyWait})
	if err != nil {
		return err
	}
	if !v.OK {
		return fmt.Errorf("named does not serve this node's configuration: %s", strings.Join(v.Problems, "; "))
	}
	n.line("DNS: named serves the %d primary zones with their serials (%d checks)", len(c.zones), len(v.Checks))
	return nil
}

// restore puts the previous files back after a failed verification.
func (n *nodeRun) restore(ctx context.Context) error {
	res, err := n.p.agent.BindRestore(ctx, n.c.stage)
	if err != nil {
		return err
	}
	if res.Stopped {
		n.line("DNS: the previous files are back; named is stopped again, as before")
	} else {
		n.line("DNS: the previous files are back")
	}
	return nil
}

// secondaries has named transfer the secondaries again (when asked) and
// waits, up to the verification's wait, until each is loaded. A secondary
// still transferring is reported, not a failure; named not running is.
func (n *nodeRun) secondaries(ctx context.Context) error {
	secs := n.c.out.Secondaries
	refs := make([]agentapi.BindZoneRef, 0, len(secs))
	zones := make([]agentapi.BindZone, 0, len(secs))
	for _, s := range secs {
		refs = append(refs, agentapi.BindZoneRef{Zone: s.Zone, View: s.View})
		zones = append(zones, agentapi.BindZone{Zone: s.Zone, View: s.View})
	}
	if len(secs) == 0 {
		return nil
	}
	if n.req.Retransfer {
		if pa, ok := n.p.agent.(PairAgent); ok {
			rt, err := pa.BindRetransfer(ctx, agentapi.BindRetransferRequest{Zones: refs})
			switch {
			case err != nil:
				n.line("DNS: asking named to transfer the secondaries again failed: %s", err)
			default:
				failed := 0
				for _, z := range rt.Zones {
					if !z.OK {
						failed++
						n.line("DNS: rndc retransfer %s: %s", z.Zone, z.Error)
					}
				}
				n.line("DNS: named transfers the %d secondaries again from the active node", len(rt.Zones)-failed)
			}
		}
	}
	deadline := n.p.now().Add(time.Duration(n.p.verifyWait) * time.Second)
	var last *agentapi.BindZoneStatusResponse
	for {
		st, err := n.p.agent.BindZoneStatus(ctx, agentapi.BindZoneStatusRequest{Zones: zones})
		if err != nil {
			return err
		}
		if !st.NamedActive {
			return errors.New("named is not running")
		}
		last = st
		loaded := 0
		for _, z := range st.Zones {
			if z.Loaded {
				loaded++
			}
		}
		if loaded == len(zones) || !n.p.now().Before(deadline) || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	missing := []string{}
	for _, z := range last.Zones {
		if !z.Loaded {
			name := z.Zone
			if z.View != "" {
				name += " (view " + z.View + ")"
			}
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		n.line("DNS: %d secondaries are not loaded yet (still transferring from the active node?): %s", len(missing), strings.Join(missing, ", "))
	} else {
		n.line("DNS: named holds the %d secondaries of the active node's signed and dynamic zones", len(zones))
	}
	n.secondaryState = last
	return nil
}

// zones fills the report's zones: the primaries' serials and the
// secondaries' as loaded.
func (n *nodeRun) zones() {
	out := []NodeZone{}
	for _, z := range n.c.out.Zones {
		out = append(out, NodeZone{Zone: z.Zone, View: z.View, Serial: z.Serial})
	}
	loaded := map[string]uint32{}
	if n.secondaryState != nil {
		for _, z := range n.secondaryState.Zones {
			if z.Loaded {
				loaded[z.Zone+"\x00"+z.View] = z.Serial
			}
		}
	}
	for _, s := range n.c.out.Secondaries {
		out = append(out, NodeZone{Zone: s.Zone, View: s.View, Serial: loaded[s.Zone+"\x00"+s.View], Secondary: true})
	}
	n.rep.Zones = out
}

// writeRole records the view named serves now.
func (n *nodeRun) writeRole(errText string) {
	p := n.p
	if p.roleFile == "" {
		return
	}
	r := hapeer.BindRole{Role: n.req.Node.Role, Version: n.rep.Version, At: p.now().UTC(), Error: errText}
	if errText != "" {
		// named still serves what it served: keep that role.
		if cur, ok, _ := hapeer.ReadBindRole(p.roleFile); ok {
			r.Role, r.Version = cur.Role, cur.Version
		} else {
			r.Role = ""
		}
	}
	if err := hapeer.WriteBindRole(p.roleFile, r); err != nil {
		p.log.Warn("dns: recording the view named serves", "file", p.roleFile, "err", err)
	}
}

// RenderNode renders the plan in force for this node of a pair as its
// role says and makes named serve it: BIND checks it in a stage, the agent
// installs it (the /etc/bind files replaced whole), named must serve every
// primary zone with its serial on the node's listeners (else the previous
// files are put back), the secondaries are transferred again when asked
// and reported as they load. Nothing is written to the database: the
// standby render (a read-only replica). The view rendered is recorded in
// bind-role.json, a failure too (named keeps serving its previous view).
func (p *Provisioner) RenderNode(ctx context.Context, req NodeRequest) (*NodeReport, error) {
	n := &nodeRun{p: p, req: req, rep: &NodeReport{Lines: []string{}, Zones: []NodeZone{}}}
	rep, err := n.render(ctx)
	if err != nil {
		n.writeRole(err.Error())
	}
	return rep, err
}

func (n *nodeRun) render(ctx context.Context) (*NodeReport, error) {
	done, err := n.prepare(ctx)
	if err != nil {
		return n.rep, err
	}
	if done {
		n.writeRole("")
		return n.rep, nil
	}
	defer n.p.discard(ctx, n.c)
	if err := n.apply(ctx); err != nil {
		return n.rep, fmt.Errorf("installing the files: %w", err)
	}
	if err := n.verify(ctx); err != nil {
		if rerr := n.restore(ctx); rerr != nil {
			return n.rep, fmt.Errorf("%w; putting the previous files back failed too: %v", err, rerr)
		}
		return n.rep, fmt.Errorf("%w (the previous files were put back)", err)
	}
	if err := n.secondaries(ctx); err != nil {
		return n.rep, err
	}
	n.zones()
	n.writeRole("")
	return n.rep, nil
}

// Promote takes the active role over on this node of a pair, as a job
// ("Serve as the active node of the pair"): the standby copies of the
// signed and dynamic zones are read, the active view is rendered (a
// signed zone renumbered above its copy, a dynamic zone served from its
// copy), checked by BIND, installed (the files replaced whole) and
// verified; the takeover is recorded as a verified deployment of the same
// version (source ha-promotion: the serials the next deployment continues
// from), the /etc/bind files become the configuration history's base on
// this node, and bind-role.json says active. A failure puts the previous
// files back; the deployment slot is held throughout. 0, nil when nothing
// was deployed yet (the role is recorded at once).
func (p *Provisioner) Promote(ctx context.Context, node dnsplan.Node, actor audit.Actor) (uint64, error) {
	node.Role = dnsplan.NodeActive
	if !node.Paired() {
		return 0, errors.New("a promotion needs a node of a pair")
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return 0, err
	}
	n := &nodeRun{p: p, req: NodeRequest{Node: node, Promotion: true}, rep: &NodeReport{Lines: []string{}, Zones: []NodeZone{}}}
	if st.Applied == nil || !st.Deployed {
		if prior, err := p.store.LastVerified(ctx); err == nil && prior != nil {
			n.rep.Version = prior.VersionID
		}
		n.writeRole("")
		return 0, nil
	}
	release := func() {}
	if p.engine != nil {
		r, err := p.engine.Reserve(Component)
		if err != nil {
			return 0, err
		}
		release = r
	}
	p.mu.Lock()
	if p.running != 0 {
		p.mu.Unlock()
		release()
		return 0, fmt.Errorf("%w (job %d)", ErrBusy, p.running)
	}
	p.running = ^uint64(0)
	p.mu.Unlock()
	var deployID uint64
	recorded := false
	steps := []jobs.Step{
		{Name: "Read this node's standby copies and check the active configuration with BIND", Do: func(sc *jobs.StepContext) error {
			n.req.Log = func(s string) { sc.Log.Info(s) }
			if _, err := n.prepare(sc); err != nil {
				return err
			}
			if n.c == nil {
				return errors.New("no DNS plan is deployed any more")
			}
			var files []FileHash
			for _, f := range n.c.files {
				if !dnsplan.IsSecretFile(f.Path) {
					files = append(files, FileHash{Path: f.Path, SHA256: sha(f.Content)})
				}
			}
			id, err := p.store.StartDeploy(sc, DeployRecord{JobID: sc.JobID, Source: SourceHAPromotion, ActorName: actor.Name, Zones: n.c.out.Zones, Files: files})
			if err != nil {
				return err
			}
			deployID = id
			sc.Detail(fmt.Sprintf("version %d; BIND accepts it (%d checks)", n.rep.Version, len(n.c.preview.Checks)))
			return nil
		}},
		{Name: "Install the files and reload named", Do: func(sc *jobs.StepContext) error {
			if err := n.apply(sc); err != nil {
				return err
			}
			p.recordEngine(sc, n.c, n.res, actor, "HA: this node took the active role over")
			sc.Detail(n.rep.Lines[len(n.rep.Lines)-1])
			return nil
		}, Undo: func(sc *jobs.StepContext) error {
			if err := n.restore(sc); err != nil {
				return err
			}
			sc.Detail("the previous files are back (this node's standby configuration)")
			return nil
		}},
		{Name: "Verify named serves this node's zones", Do: func(sc *jobs.StepContext) error {
			if err := n.verify(sc); err != nil {
				return err
			}
			sc.Detail(n.rep.Lines[len(n.rep.Lines)-1])
			return nil
		}},
		{Name: "Record the takeover", Do: func(sc *jobs.StepContext) error {
			if err := p.store.FinishDeploy(sc, deployID, DeployVerified, "", n.rep.Version); err != nil {
				return err
			}
			recorded = true
			n.writeRole("")
			sc.Detail(fmt.Sprintf("this node serves version %d as the active node; the next deployment continues from its serials", n.rep.Version))
			return nil
		}},
	}
	spec := jobs.Spec{Kind: JobHAPromotion, Title: "Serve as the active node of the pair", Trigger: "High availability", Steps: steps,
		Input: map[string]any{"node": node.Self}}
	if actor.Type == "user" {
		spec.CreatedBy = actor.ID
	}
	jobID, err := p.jobs.Start(ctx, spec)
	if err != nil {
		p.mu.Lock()
		p.running = 0
		p.mu.Unlock()
		release()
		return 0, err
	}
	p.mu.Lock()
	p.running = jobID
	p.mu.Unlock()
	go func() {
		bg := context.WithoutCancel(ctx)
		defer release()
		var j *jobs.Job
		for {
			var err error
			j, err = p.jobs.Get(bg, jobID)
			if err != nil || j.FinishedAt != nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if n.c != nil {
			p.discard(bg, n.c)
		}
		msg := ""
		if j != nil {
			msg = j.Error
		}
		if deployID != 0 && !recorded {
			status := DeployFailed
			if n.res != nil {
				status = DeployRestored
			}
			if err := p.store.FinishDeploy(bg, deployID, status, msg, 0); err != nil {
				p.log.Warn("dns: recording the promotion's outcome", "err", err)
			}
		}
		if !recorded {
			n.writeRole(strings.TrimSpace("the active configuration was not applied: " + msg))
		}
		p.mu.Lock()
		if p.running == jobID {
			p.running = 0
		}
		p.mu.Unlock()
		if p.audit == nil || j == nil {
			return
		}
		result := audit.ResultSuccess
		if j.Status != jobs.StatusSucceeded {
			result = audit.ResultFailure
		}
		_ = p.audit.Write(bg, audit.Entry{Actor: actor, Action: JobHAPromotion, TargetType: "dns", TargetID: "plan", Result: result, Error: j.Error,
			Details: map[string]any{"job_id": jobID, "status": j.Status, "node": node.Self, "version": n.rep.Version}})
	}()
	return jobID, nil
}

// LastVerified is the last verified deployment (or takeover) on the pair:
// the version in force and the serials named serves (nil: none yet).
func (p *Provisioner) LastVerified(ctx context.Context) (*DeployRecord, error) {
	return p.store.LastVerified(ctx)
}
