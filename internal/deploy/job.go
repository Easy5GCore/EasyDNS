package deploy

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
)

// DeployRequest starts a deployment.
type DeployRequest struct {
	// Plan is deployed instead of the saved draft (a rollback, or an API
	// client); the draft is then kept unless KeepDraft is false and it is a
	// rollback replacing it.
	Plan *dnsplan.Plan
	// Expect, when set, is the preview's expect: the deployment runs only
	// if it is still exactly what was previewed (ErrStale).
	Expect string
	// Overwrite lists /etc/bind files whose conflicting hand edits the
	// rendering replaces.
	Overwrite []string
	Actor     audit.Actor
	// Source is recorded with the version (SourceDeploy when empty).
	Source string
	// RollbackOf is the version a rollback redeploys.
	RollbackOf uint64
	// Reason, for a rollback or a telecom change, is recorded in the
	// version's summary.
	Reason string
	// KeepDraft leaves the saved draft as it is.
	KeepDraft bool
	// Title and Trigger name the job (a redeploy after a restore).
	Title, Trigger string
}

// Deploy checks the plan (the pure validation, then BIND in the agent's
// stage: a plan BIND refuses is refused here and nothing is written) and
// starts the deployment job.
func (p *Provisioner) Deploy(ctx context.Context, req DeployRequest) (uint64, error) {
	if id := p.Running(); id != 0 {
		return 0, fmt.Errorf("%w (job %d)", ErrBusy, id)
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return 0, err
	}
	var target dnsplan.Plan
	switch {
	case req.Plan != nil:
		target = normalize(clonePlan(*req.Plan))
	case st.Saved || st.Applied != nil:
		target = normalize(st.draft())
	default:
		return 0, &ProblemsError{Problems: []dnsplan.Problem{{Message: "Save the DNS plan first.", Severity: dnsplan.SeverityError}}}
	}
	if req.Source == "" {
		req.Source = SourceDeploy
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
	p.running = ^uint64(0) // reserved until the job has its ID
	p.mu.Unlock()
	unreserve := func() {
		p.mu.Lock()
		p.running = 0
		p.mu.Unlock()
		release()
	}
	pctx := ctx
	if req.Source == SourceRollback {
		pctx = withoutChecks(ctx)
	}
	c, err := p.plan(pctx, target, st, true, req.Overwrite...)
	if err != nil {
		unreserve()
		return 0, err
	}
	if req.Expect != "" && req.Expect != expectOf(c) {
		p.discard(ctx, c)
		unreserve()
		return 0, ErrStale
	}
	if dnsplan.HasErrors(c.preview.Problems) || c.stage == "" {
		p.discard(ctx, c)
		unreserve()
		return 0, &ProblemsError{Problems: c.preview.Problems}
	}
	kind, title, trigger := JobDeploy, "Deploy the DNS configuration", "DNS deployment"
	if req.Source == SourceRollback {
		kind, title, trigger = JobRollback, fmt.Sprintf("Roll the DNS configuration back to version %d", req.RollbackOf), "History"
	}
	if req.Title != "" {
		title, trigger = req.Title, req.Trigger
	}
	r := &run{p: p, req: req, prev: st, c: c}
	spec := r.spec()
	spec.Kind, spec.Title, spec.Trigger = kind, title, trigger
	if req.Actor.Type == "user" {
		spec.CreatedBy = req.Actor.ID
	}
	spec.Input = map[string]any{"source": req.Source, "rollback_of": req.RollbackOf, "zones": len(target.Zones), "serials": c.preview.Serials,
		"reload": c.preview.Reload, "overwrite": req.Overwrite}
	jobID, err := p.jobs.Start(ctx, spec)
	if err != nil {
		p.discard(ctx, c)
		unreserve()
		return 0, err
	}
	p.mu.Lock()
	p.running = jobID
	p.mu.Unlock()
	go r.finish(context.WithoutCancel(ctx), jobID, kind, release)
	return jobID, nil
}

// run is one deployment job.
type run struct {
	p    *Provisioner
	req  DeployRequest
	prev stored
	c    *plan
	// deployID is the dns_deploys row; applied the apply's result.
	deployID uint64
	applied  *agentapi.BindApplyResult
	restored bool
	verified bool
}

func (r *run) spec() jobs.Spec {
	p, c := r.p, r.c
	steps := []jobs.Step{
		{Name: "Check the configuration with BIND", Do: func(sc *jobs.StepContext) error {
			var files []FileHash
			for _, f := range c.files {
				if !dnsplan.IsSecretFile(f.Path) {
					files = append(files, FileHash{Path: f.Path, SHA256: sha(f.Content)})
				}
			}
			id, err := p.store.StartDeploy(sc, DeployRecord{JobID: sc.JobID, Source: r.req.Source, ActorName: r.req.Actor.Name, Zones: c.out.Zones, Files: files})
			if err != nil {
				return err
			}
			r.deployID = id
			for _, pf := range c.preview.Files {
				switch pf.Edits {
				case EditsKept:
					sc.Log.Info("Kept your edits in " + pf.Path + " (the new configuration doesn't change this file)")
				case EditsMerged:
					sc.Log.Info("Merged your edits in " + pf.Path + " into the new configuration")
				case EditsOverwrite:
					sc.Log.Warn("Replacing your edits in " + pf.Path + " with the new configuration, as requested")
				case EditsReplaced:
					sc.Log.Warn(pf.Path + " changed outside EasyDNS: the rendering replaces it")
				}
			}
			v, err := p.agent.BindValidate(sc, c.stage)
			if err != nil {
				return err
			}
			if !v.OK {
				var ps []string
				for _, bp := range v.Problems {
					if bp.Severity == "error" {
						ps = append(ps, jobs.BindProblemText(bp))
					}
				}
				return fmt.Errorf("BIND refused the configuration; nothing was written: %s", strings.Join(ps, "; "))
			}
			sc.Detail(fmt.Sprintf("named-checkconf -z and named-checkzone accept it (%d checks)", len(v.Checks)))
			return nil
		}},
		{Name: "Install the files and reload named", Do: func(sc *jobs.StepContext) error {
			res, err := p.agent.BindApply(sc, c.stage)
			if err != nil {
				return err
			}
			r.applied = res
			p.recordEngine(sc, c, res, r.req.Actor)
			switch res.Reload {
			case ReloadStart:
				sc.Detail(fmt.Sprintf("%d files written; named enabled and started", len(res.Written)))
			case ReloadNone:
				sc.Detail("every file is already as rendered")
			default:
				sc.Detail(fmt.Sprintf("%d files written, %d removed; named: %s", len(res.Written), len(res.Removed), strings.Join(res.Actions, ", ")))
			}
			return nil
		}, Undo: func(sc *jobs.StepContext) error {
			res, err := p.agent.BindRestore(sc, c.stage)
			if err != nil {
				return err
			}
			r.restored = true
			p.recordEngineRestore(sc, c, res, r.req.Actor)
			if res.Stopped {
				sc.Detail("the previous files are back; named is stopped and disabled again, as before the first deployment")
				return nil
			}
			// The previous set must serve again: its zones this deployment
			// touched, at their previous serials, on the previous listeners.
			touched := map[string]bool{}
			for _, x := range append(append([]string{}, r.applied.Written...), r.applied.Removed...) {
				touched[x] = true
			}
			var zones []agentapi.BindZone
			if c.prior != nil && r.prev.Applied != nil {
				for _, z := range c.prior.Zones {
					if touched[z.Path] {
						zone := findZone(*r.prev.Applied, z.Zone)
						zones = append(zones, agentapi.BindZone{Zone: z.Zone, View: z.View, Path: z.Path, Serial: z.Serial, Changed: true,
							Redirect: zone != nil && zone.Type == dnsplan.ZoneRedirect, Signed: signedZone(zone)})
					}
				}
			}
			v, err := p.agent.BindVerify(sc, agentapi.BindVerifyRequest{Listeners: listenersOf(r.prev.Applied), Zones: zones, WaitSec: p.verifyWait})
			if err != nil {
				return err
			}
			if !v.OK {
				return fmt.Errorf("the previous configuration is back but does not serve correctly: %s", strings.Join(v.Problems, "; "))
			}
			sc.Detail(fmt.Sprintf("the previous files are back and named serves them (%d checks)", len(v.Checks)))
			return nil
		}},
		{Name: "Verify named serves the changed zones", Do: func(sc *jobs.StepContext) error {
			var zones []agentapi.BindZone
			for _, z := range c.zones {
				if z.Changed {
					zones = append(zones, z)
				}
			}
			v, err := p.agent.BindVerify(sc, agentapi.BindVerifyRequest{Listeners: listenersOf(&c.target), Zones: zones, WaitSec: p.verifyWait})
			if err != nil {
				return err
			}
			if !v.OK {
				return fmt.Errorf("named does not serve the new configuration: %s", strings.Join(v.Problems, "; "))
			}
			sc.Detail(fmt.Sprintf("named is active; %d zones answer their new serial (%d checks)", len(zones), len(v.Checks)))
			return nil
		}},
		{Name: "Save the deployed plan", Do: func(sc *jobs.StepContext) error {
			cur, _, err := p.store.LoadState(sc)
			if err != nil {
				return err
			}
			next := cur
			a := clonePlan(c.target)
			now := p.now().UTC()
			next.Applied, next.Deployed, next.DeployedAt = &a, true, &now
			if !r.req.KeepDraft {
				next.Plan, next.Saved = clonePlan(c.target), true
			}
			if err := p.store.SaveState(sc, next); err != nil {
				return err
			}
			sc.Detail("the plan is in force")
			return nil
		}, Undo: func(sc *jobs.StepContext) error {
			return p.store.SaveState(sc, r.prev)
		}},
		{Name: "Record the deployed version", Do: func(sc *jobs.StepContext) error {
			var files []VersionFile
			for _, f := range c.files {
				if !dnsplan.IsSecretFile(f.Path) {
					files = append(files, VersionFile{Path: f.Path, SHA256: sha(f.Content), Content: f.Content})
				}
			}
			sum := summary(c.target)
			if r.req.RollbackOf != 0 {
				sum = fmt.Sprintf("rollback to version %d: %s", r.req.RollbackOf, sum)
				if r.req.Reason != "" {
					sum += " (" + r.req.Reason + ")"
				}
			} else if r.req.Source == SourceTelecom && r.req.Reason != "" {
				sum = r.req.Reason + "; " + sum
			}
			var actorID uint64
			if r.req.Actor.Type == "user" {
				actorID = r.req.Actor.ID
			}
			id, err := p.store.AddVersion(sc, VersionRecord{Plan: c.target, Files: files, Source: r.req.Source, JobID: sc.JobID,
				ActorID: actorID, ActorName: r.req.Actor.Name, Summary: sum})
			if err != nil {
				return err
			}
			if err := p.store.FinishDeploy(sc, r.deployID, DeployVerified, "", id); err != nil {
				return err
			}
			r.verified = true
			sc.Detail(fmt.Sprintf("version %d; the last known-good configuration", id))
			return nil
		}},
		{Name: "Refresh the firewall", Do: func(sc *jobs.StepContext) error {
			if p.firewall == nil {
				sc.Detail("the firewall isn't managed here")
				return nil
			}
			changed, err := p.firewall.RefreshFirewall(sc, r.req.Actor)
			switch {
			case err != nil:
				sc.Log.Warn("the firewall could not be refreshed for the DNS listeners: " + err.Error())
				sc.Detail("not refreshed (see the log)")
			case changed:
				sc.Detail("rules updated for the DNS listeners")
			default:
				sc.Detail("no change (or the firewall isn't managed)")
			}
			return nil
		}},
	}
	return jobs.Spec{Steps: steps}
}

// finish waits for the job, then records its outcome, removes the stage,
// writes the audit entry and frees the deployment slot.
func (r *run) finish(ctx context.Context, jobID uint64, kind string, release func()) {
	p := r.p
	defer release()
	var j *jobs.Job
	for {
		var err error
		j, err = p.jobs.Get(ctx, jobID)
		if err != nil || j.FinishedAt != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	p.discard(ctx, r.c)
	if r.deployID != 0 && !r.verified {
		status := DeployFailed
		if r.restored {
			status = DeployRestored
		}
		msg := ""
		if j != nil {
			msg = j.Error
		}
		if err := p.store.FinishDeploy(ctx, r.deployID, status, msg, 0); err != nil {
			p.log.Warn("dns: recording the deployment's outcome", "err", err)
		}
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
	_ = p.audit.Write(ctx, audit.Entry{Actor: r.req.Actor, Action: kind, TargetType: "dns", TargetID: "plan", Result: result, Error: j.Error,
		Details: map[string]any{"job_id": jobID, "status": j.Status, "source": r.req.Source, "rollback_of": r.req.RollbackOf,
			"zones": len(r.c.target.Zones), "serials": len(r.c.preview.Serials), "reload": r.c.preview.Reload}})
}

// recordEngine records the /etc/bind files the deployment wrote in the
// dns component's history: the rendering as the next merge's base, and
// the file as written when the administrator's edits were merged in.
func (p *Provisioner) recordEngine(sc *jobs.StepContext, c *plan, res *agentapi.BindApplyResult, actor audit.Actor) {
	if p.engine == nil {
		return
	}
	content := map[string]string{}
	for _, f := range c.files {
		content[f.Path] = f.Content
	}
	for _, path := range res.Written {
		if !strings.HasPrefix(path, "/etc/bind/") || dnsplan.IsSecretFile(path) {
			continue
		}
		f := content[path]
		base, ok := c.rendered[path]
		if !ok || base == f {
			if err := p.engine.RecordWrite(sc, Component, path, f, sha(f), configengine.SourceBase, actor.Name, actor.ID, "DNS deployment"); err != nil {
				sc.Log.Warn("configuration history: " + err.Error())
			}
			continue
		}
		if err := p.engine.RecordWrite(sc, Component, path, base, "", configengine.SourceBase, actor.Name, actor.ID, "DNS deployment (rendering)"); err != nil {
			sc.Log.Warn("configuration history: " + err.Error())
		}
		if err := p.engine.RecordWrite(sc, Component, path, f, sha(f), configengine.SourceEasyDNS, actor.Name, actor.ID, "DNS deployment, your edits kept"); err != nil {
			sc.Log.Warn("configuration history: " + err.Error())
		}
	}
}

// recordEngineRestore records the /etc/bind files a restore put back.
func (p *Provisioner) recordEngineRestore(sc *jobs.StepContext, c *plan, res *agentapi.BindRestoreResult, actor audit.Actor) {
	if p.engine == nil {
		return
	}
	for _, path := range res.Restored {
		lf, ok := c.live[path]
		if !ok || !lf.exists || !strings.HasPrefix(path, "/etc/bind/") || dnsplan.IsSecretFile(path) {
			continue
		}
		if err := p.engine.RecordWrite(sc, Component, path, lf.content, lf.sha, configengine.SourceBase, actor.Name, actor.ID, "DNS deployment rolled back"); err != nil {
			sc.Log.Warn("configuration history: " + err.Error())
		}
	}
}

// listenersOf are the addresses a plan answers on (none for nil).
func listenersOf(pl *dnsplan.Plan) []agentapi.BindListener {
	out := []agentapi.BindListener{}
	if pl == nil {
		return out
	}
	for _, l := range pl.Server.Listeners {
		out = append(out, agentapi.BindListener{Address: l.Address, Port: l.Port})
	}
	return out
}

// summary describes a plan in a line.
func summary(pl dnsplan.Plan) string {
	var zones []string
	for _, z := range pl.Zones {
		zones = append(zones, z.Name)
	}
	rec := "recursion off"
	if pl.Server.Recursion.Enabled {
		rec = "recursion on"
	}
	zs := "no zones"
	if len(zones) > 0 {
		if len(zones) > 6 {
			zones = append(zones[:6], fmt.Sprintf("and %d more", len(zones)-6))
		}
		zs = fmt.Sprintf("%d zones (%s)", len(pl.Zones), strings.Join(zones, ", "))
	}
	return fmt.Sprintf("%s; %d listeners, %s; %d TSIG keys", zs, len(pl.Server.Listeners), rec, len(pl.Server.Keys))
}
