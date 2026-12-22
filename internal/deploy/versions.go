package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// Versions lists the deployed versions, newest first.
func (p *Provisioner) Versions(ctx context.Context, limit int) ([]VersionMeta, error) {
	return p.store.Versions(ctx, limit)
}

// Version returns a version's plan (it never holds a secret).
func (p *Provisioner) Version(ctx context.Context, id uint64) (*VersionMeta, *dnsplan.Plan, error) {
	return p.store.Version(ctx, id)
}

// Live is the plan in force (nil before the first deployment).
func (p *Provisioner) Live(ctx context.Context) (*dnsplan.Plan, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil || st.Applied == nil {
		return nil, err
	}
	a := clonePlan(*st.Applied)
	return &a, nil
}

// RollbackPreview is what redeploying a version would do.
type RollbackPreview struct {
	Version *VersionMeta
	Target  dnsplan.Plan
	Current *dnsplan.Plan
	// DraftDiffers: the draft holds settings that were never deployed.
	DraftDiffers bool
	Preview      *Preview
	// Blockers are reasons the rollback can't run now.
	Blockers []string
	// MissingSecrets are TSIG secrets the version needs that the secret
	// store no longer holds.
	MissingSecrets []string
	Secrets        []string
	// Expect fingerprints the preview.
	Expect string
}

// PreviewRollback shows what redeploying version id would do. Nothing is
// written: BIND checks the version's rendering in a stage.
func (p *Provisioner) PreviewRollback(ctx context.Context, id uint64) (*RollbackPreview, error) {
	v, target, err := p.store.Version(ctx, id)
	if err != nil {
		return nil, err
	}
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	t := normalize(*target)
	c, err := p.plan(withoutChecks(ctx), t, st, p.optionsFor(ctx, true))
	if err != nil {
		return nil, err
	}
	p.discard(ctx, c)
	c.preview.Expect = expectOf(c)
	out := &RollbackPreview{Version: v, Target: t, Current: st.Applied, Preview: c.preview, Blockers: []string{}, MissingSecrets: []string{}, Secrets: []string{}}
	if st.Saved && st.Applied != nil && !samePlan(st.Plan, *st.Applied) {
		out.DraftDiffers = true
	}
	if r := p.Running(); r != 0 {
		out.Blockers = append(out.Blockers, fmt.Sprintf("A DNS deployment is running (job %d).", r))
	}
	for _, k := range t.Server.Keys {
		out.Secrets = append(out.Secrets, k.SecretRef)
		if _, err := p.secrets.Get(ctx, k.SecretRef); err != nil {
			out.MissingSecrets = append(out.MissingSecrets, k.SecretRef)
		}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d\n%s\n%t", id, c.preview.Expect, out.DraftDiffers)
	out.Expect = hex.EncodeToString(h.Sum(nil)[:16])
	return out, nil
}

// RollbackRequest redeploys a version.
type RollbackRequest struct {
	ID     uint64
	Expect string
	// Draft is "keep" or "replace" when the draft holds undeployed
	// settings.
	Draft string
	Actor audit.Actor
	// Reason is recorded in the new version's summary.
	Reason string
}

// ErrDraftPending means the rollback must be told what to do with the
// undeployed draft.
var ErrDraftPending = errors.New("the draft holds undeployed settings: choose to keep or replace it")

// Rollback redeploys version id exactly as previewed and returns the job.
func (p *Provisioner) Rollback(ctx context.Context, req RollbackRequest) (uint64, *RollbackPreview, error) {
	pv, err := p.PreviewRollback(ctx, req.ID)
	if err != nil {
		return 0, nil, err
	}
	if req.Expect != pv.Expect {
		return 0, pv, ErrStale
	}
	if len(pv.Blockers) > 0 {
		return 0, pv, fmt.Errorf("%w: %s", ErrBusy, strings.Join(pv.Blockers, " "))
	}
	if pv.DraftDiffers && req.Draft != "keep" && req.Draft != "replace" {
		return 0, pv, ErrDraftPending
	}
	t := pv.Target
	job, err := p.Deploy(ctx, DeployRequest{Plan: &t, Expect: pv.Preview.Expect, Actor: req.Actor, Source: SourceRollback, RollbackOf: req.ID,
		Reason: req.Reason, KeepDraft: pv.DraftDiffers && req.Draft == "keep"})
	return job, pv, err
}

// RedeployRestored deploys the plan in force after a full restore: the
// restored plan goes through the normal render, check and apply path,
// which writes BIND's files again (merging the hand edits the restored
// history records) with the TSIG secrets of the restored secret store. It
// returns the job, or 0 when no plan was ever deployed.
func (p *Provisioner) RedeployRestored(ctx context.Context, actorName, actorIP string) (uint64, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return 0, err
	}
	if !st.Deployed || st.Applied == nil {
		return 0, nil
	}
	pl := clonePlan(*st.Applied)
	return p.Deploy(ctx, DeployRequest{Plan: &pl, KeepDraft: true, Actor: audit.Actor{Type: "user", Name: actorName, IP: actorIP},
		Source: SourceDeploy, Title: "Redeploy the restored DNS configuration", Trigger: "Full restore (System, Backup & restore)"})
}

// DNSStatus is the DNS service's state.
type DNSStatus struct {
	// Named is named.service's state.
	Named NamedStatus `json:"named"`
	// Deployed: a plan is in force.
	Deployed   bool       `json:"deployed"`
	DeployedAt *time.Time `json:"deployed_at,omitempty" required:"false"`
	// Pending: the draft differs from the plan in force.
	Pending bool `json:"pending"`
	// Running is the deployment job in progress (0: none).
	Running uint64 `json:"running"`
	// LastDeploy is the last deployment attempt; LastKnownGood the last
	// verified one (the configuration a failed deployment returns to).
	LastDeploy    *DeployRecord `json:"last_deploy,omitempty" required:"false"`
	LastKnownGood *DeployRecord `json:"last_known_good,omitempty" required:"false"`
	// Zones are the zone files in force with their deployed serial and
	// what named serves now.
	Zones []ZoneStatus `json:"zones"`
}

// NamedStatus is named.service's state.
type NamedStatus struct {
	Active        bool       `json:"active"`
	Enabled       bool       `json:"enabled"`
	ActiveState   string     `json:"active_state" example:"active"`
	SubState      string     `json:"sub_state" example:"running"`
	UnitFileState string     `json:"unit_file_state" example:"enabled"`
	ActiveSince   *time.Time `json:"active_since,omitempty" required:"false"`
}

// ZoneStatus is one zone file in force.
type ZoneStatus struct {
	Zone string `json:"zone" example:"example.net"`
	View string `json:"view,omitempty" required:"false"`
	Path string `json:"path"`
	// Serial is the deployed serial; LiveSerial what named serves (0 when
	// it can't be read).
	Serial     uint32 `json:"serial" example:"2026122102"`
	LiveSerial uint32 `json:"live_serial" example:"2026122102"`
	Loaded     bool   `json:"loaded"`
	LastLoaded string `json:"last_loaded,omitempty" required:"false"`
	Error      string `json:"error,omitempty" required:"false"`
}

// Status reports named, the last deployment, the last known-good one and
// each zone's serials.
func (p *Provisioner) Status(ctx context.Context) (*DNSStatus, error) {
	st, _, err := p.store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	out := &DNSStatus{Deployed: st.Deployed, DeployedAt: st.DeployedAt, Running: p.Running(), Zones: []ZoneStatus{}}
	out.Pending = st.Applied == nil || (st.Saved && !samePlan(st.Plan, *st.Applied))
	if us, err := p.agent.Units(ctx, []string{NamedUnit}); err == nil && len(us) == 1 {
		u := us[0]
		out.Named = NamedStatus{Active: u.ActiveState == "active", Enabled: u.UnitFileState == "enabled", ActiveState: u.ActiveState,
			SubState: u.SubState, UnitFileState: u.UnitFileState}
		if !u.ActiveSince.IsZero() {
			t := u.ActiveSince
			out.Named.ActiveSince = &t
		}
	}
	ds, err := p.store.Deploys(ctx, 1)
	if err != nil {
		return nil, err
	}
	if len(ds) > 0 {
		out.LastDeploy = &ds[0]
	}
	if out.LastKnownGood, err = p.store.LastVerified(ctx); err != nil {
		return nil, err
	}
	if out.LastKnownGood == nil {
		return out, nil
	}
	var req agentapi.BindZoneStatusRequest
	for _, z := range out.LastKnownGood.Zones {
		out.Zones = append(out.Zones, ZoneStatus{Zone: z.Zone, View: z.View, Path: z.Path, Serial: z.Serial})
		req.Zones = append(req.Zones, agentapi.BindZone{Zone: z.Zone, View: z.View, Path: z.Path, Serial: z.Serial})
	}
	if !out.Named.Active || len(req.Zones) == 0 {
		return out, nil
	}
	zs, err := p.agent.BindZoneStatus(ctx, req)
	if err != nil {
		for i := range out.Zones {
			out.Zones[i].Error = "named can't be asked: " + err.Error()
		}
		return out, nil
	}
	for i, z := range zs.Zones {
		if i < len(out.Zones) {
			out.Zones[i].LiveSerial, out.Zones[i].Loaded, out.Zones[i].LastLoaded, out.Zones[i].Error = z.Serial, z.Loaded, z.LastLoaded, z.Error
		}
	}
	return out, nil
}
