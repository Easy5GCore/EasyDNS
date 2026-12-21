package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// The DNS plan: the draft, its preview, its deployment (a job) and named's
// state, plus the TSIG keys, whose secrets are write-only. The plan's
// history is the "dns" kind of /history.

// planETag fingerprints a draft for If-Match.
func planETag(st *deploy.State) string {
	b, _ := json.Marshal(struct {
		Plan  dnsplan.Plan `json:"plan"`
		Saved bool         `json:"saved"`
	}{st.Plan, st.Saved})
	h := sha256.Sum256(b)
	return `"` + hex.EncodeToString(h[:12]) + `"`
}

// dnsProblems is a plan that can't be deployed: 409 dns.plan_errors, one
// detail per problem keyed by its field path in the plan.
func dnsProblems(ps []dnsplan.Problem, where string) error {
	var errs []error
	n := 0
	for _, p := range ps {
		if p.Severity != dnsplan.SeverityError {
			continue
		}
		n++
		loc := where
		if p.Field != "" {
			loc = where + "." + p.Field
		}
		errs = append(errs, &huma.ErrorDetail{Location: loc, Message: p.Message})
	}
	return problem(http.StatusConflict, "dns.plan_errors", fmt.Sprintf("the DNS plan has %d problems; nothing was deployed", n), errs...)
}

func (s *Server) dnsErr(err error) error {
	var pe *deploy.ProblemsError
	var ke *deploy.KeyError
	var se huma.StatusError
	switch {
	case errors.As(err, &se):
		return err
	case errors.As(err, &pe):
		return dnsProblems(pe.Problems, "body.plan")
	case errors.As(err, &ke):
		return problem(http.StatusUnprocessableEntity, "dns.tsig_invalid", ke.Error(), &huma.ErrorDetail{Location: ke.Field, Message: ke.Message})
	case errors.Is(err, deploy.ErrStale):
		return problem(http.StatusConflict, "dns.stale", err.Error())
	case errors.Is(err, deploy.ErrBusy):
		return withRetryAfter(problem(http.StatusConflict, "dns.busy", err.Error()), 10)
	case errors.Is(err, deploy.ErrDraftPending):
		return problem(http.StatusConflict, "dns.draft_pending", err.Error())
	case errors.Is(err, deploy.ErrVersionNotFound):
		return problem(http.StatusNotFound, "dns.version_not_found", err.Error())
	case errors.Is(err, deploy.ErrKeyExists):
		return problem(http.StatusConflict, "dns.tsig_exists", err.Error())
	case errors.Is(err, deploy.ErrKeyNotFound):
		return problem(http.StatusNotFound, "dns.tsig_not_found", err.Error())
	case errors.Is(err, deploy.ErrKeyInUse):
		return problem(http.StatusConflict, "dns.tsig_in_use", err.Error())
	}
	return s.internal(err)
}

func (s *Server) dnsReady() error {
	if s.d.DNS == nil {
		return problem(http.StatusServiceUnavailable, "dns.unavailable", "the DNS provisioner is not running")
	}
	return nil
}

func (s *Server) registerDNS() {
	tags := []string{"dns"}
	s.registerLookup()

	type planOutput struct {
		ETag string `header:"ETag"`
		Body *deploy.State
	}
	huma.Register(s.api, huma.Operation{OperationID: "getDNSPlan", Method: http.MethodGet, Path: "/dns/plan",
		Summary: "The DNS plan: the draft, the plan in force, the draft's problems and a fresh default plan", Tags: tags,
		Description: "TSIG keys appear by name and secret_ref only: their secrets are never returned. The ETag goes in If-Match on PUT."},
		func(ctx context.Context, _ *struct{}) (*planOutput, error) {
			if _, err := require(ctx, auth.PermDNSRead); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			st, err := s.d.DNS.Load(ctx)
			if err != nil {
				return nil, s.dnsErr(err)
			}
			return &planOutput{ETag: planETag(st), Body: st}, nil
		})

	type putPlanInput struct {
		IfMatch string `header:"If-Match" required:"false" doc:"The ETag of GET /dns/plan: the save is refused (412) if the draft changed since"`
		Body    dnsplan.Plan
	}
	huma.Register(s.api, huma.Operation{OperationID: "putDNSPlan", Method: http.MethodPut, Path: "/dns/plan",
		Summary: "Save the DNS plan draft (nothing is deployed)", Tags: tags,
		Description: "The draft is saved even with problems; they come back in problems (field: the JSON path in the plan). " +
			"TSIG keys reference their secret by secret_ref (dns.tsig.<key>): create the secret with POST /dns/tsig-keys."},
		func(ctx context.Context, in *putPlanInput) (*planOutput, error) {
			if _, err := require(ctx, auth.PermDNSWrite); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			if in.IfMatch != "" {
				cur, err := s.d.DNS.Load(ctx)
				if err != nil {
					return nil, s.dnsErr(err)
				}
				if in.IfMatch != planETag(cur) {
					return nil, problem(http.StatusPreconditionFailed, "dns.plan_changed", "the draft changed since it was read; load it again")
				}
			}
			st, err := s.d.DNS.SaveDraft(ctx, in.Body)
			if err != nil {
				s.auditWrite(ctx, audit.Entry{Action: "dns.plan.save", TargetType: "dns", TargetID: "plan", Result: audit.ResultFailure, Error: err.Error()})
				return nil, s.dnsErr(err)
			}
			s.auditWrite(ctx, audit.Entry{Action: "dns.plan.save", TargetType: "dns", TargetID: "plan", Result: audit.ResultSuccess,
				Details: map[string]any{"zones": len(st.Plan.Zones), "listeners": len(st.Plan.Server.Listeners), "problems": len(st.Problems)}})
			return &planOutput{ETag: planETag(st), Body: st}, nil
		})

	type previewInput struct {
		Body struct {
			Plan      *dnsplan.Plan `json:"plan,omitempty" required:"false" doc:"Preview this plan instead of the saved draft (needs dns.write)"`
			Overwrite []string      `json:"overwrite,omitempty" required:"false" doc:"/etc/bind files whose conflicting edits the new rendering replaces"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "previewDNSPlan", Method: http.MethodPost, Path: "/dns/plan/preview",
		Summary: "What deploying the draft would do: every file with its diff, the record changes per zone, serial bumps, listener changes and BIND's checks", Tags: tags,
		Description: "Nothing is written: BIND checks (named-checkconf -z, named-checkzone) run on a staged copy that is removed. keys.conf shows " +
			"only changed/unchanged, never its content. Pass expect to POST /dns/plan/deploy to deploy exactly this."},
		func(ctx context.Context, in *previewInput) (*struct{ Body *deploy.Preview }, error) {
			if _, err := require(ctx, auth.PermDNSRead); err != nil {
				return nil, err
			}
			if in.Body.Plan != nil {
				if _, err := require(ctx, auth.PermDNSWrite); err != nil {
					return nil, err
				}
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			var pv *deploy.Preview
			var err error
			if in.Body.Plan != nil {
				pv, err = s.d.DNS.PreviewPlan(ctx, *in.Body.Plan, in.Body.Overwrite...)
			} else {
				pv, err = s.d.DNS.Preview(ctx, in.Body.Overwrite...)
			}
			if err != nil {
				return nil, s.dnsErr(err)
			}
			return &struct{ Body *deploy.Preview }{Body: pv}, nil
		})

	type deployInput struct {
		Body struct {
			Expect    string   `json:"expect" minLength:"1" doc:"The preview's expect: the deployment is refused (409 dns.stale) if anything changed since that preview"`
			Overwrite []string `json:"overwrite,omitempty" required:"false" doc:"/etc/bind files whose conflicting edits the new rendering replaces (as previewed)"`
		}
	}
	type deployOutput struct {
		Location string `header:"Location"`
		Body     struct {
			JobID uint64 `json:"job_id"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "deployDNSPlan", Method: http.MethodPost, Path: "/dns/plan/deploy",
		Summary: "Deploy the saved draft exactly as previewed: check with BIND, install, reload named and verify; the previous set comes back on failure", Tags: tags,
		DefaultStatus: http.StatusAccepted,
		Description: "Returns the job (follow it at Location or over the WebSocket). 409 dns.plan_errors: the plan's problems (nothing written; " +
			"each detail's location is the field path); 409 dns.stale: preview again; 409 dns.busy: a deployment is running."},
		func(ctx context.Context, in *deployInput) (*deployOutput, error) {
			if _, err := require(ctx, auth.PermDNSDeploy); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			id, err := s.d.DNS.Deploy(ctx, deploy.DeployRequest{Expect: in.Body.Expect, Overwrite: in.Body.Overwrite, Actor: actorOf(ctx)})
			if err != nil {
				s.auditWrite(ctx, audit.Entry{Action: deploy.JobDeploy, TargetType: "dns", TargetID: "plan", Result: audit.ResultFailure, Error: err.Error()})
				return nil, s.dnsErr(err)
			}
			out := &deployOutput{Location: fmt.Sprintf("/api/v1/jobs/%d", id)}
			out.Body.JobID = id
			return out, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "getDNSStatus", Method: http.MethodGet, Path: "/dns/status",
		Summary: "named's state, the last deployment, the last known-good one and each zone's deployed and served serial", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *deploy.DNSStatus }, error) {
			if _, err := require(ctx, auth.PermDNSRead); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			st, err := s.d.DNS.Status(ctx)
			if err != nil {
				return nil, s.dnsErr(err)
			}
			return &struct{ Body *deploy.DNSStatus }{Body: st}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "listDNSTSIGKeys", Method: http.MethodGet, Path: "/dns/tsig-keys",
		Summary: "TSIG keys: the draft's, the plan in force's and stored secrets no plan uses (never the secret)", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []deploy.TSIGKeyInfo }, error) {
			if _, err := require(ctx, auth.PermDNSRead); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			ks, err := s.d.DNS.TSIGKeys(ctx)
			if err != nil {
				return nil, s.dnsErr(err)
			}
			return &struct{ Body []deploy.TSIGKeyInfo }{Body: ks}, nil
		})

	type createKeyInput struct {
		Body deploy.TSIGKeyRequest
	}
	huma.Register(s.api, huma.Operation{OperationID: "createDNSTSIGKey", Method: http.MethodPost, Path: "/dns/tsig-keys",
		Summary: "Create a TSIG key: generate its secret, or import one; it is added to the draft (deploy to use it)", Tags: tags,
		DefaultStatus: http.StatusCreated,
		Description:   "The secret is write-only: it is stored encrypted and written only into BIND's keys.conf; no response, log, job or audit entry holds it."},
		func(ctx context.Context, in *createKeyInput) (*struct{ Body *deploy.TSIGKeyInfo }, error) {
			if _, err := require(ctx, auth.PermDNSWrite); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			k, err := s.d.DNS.CreateTSIGKey(ctx, in.Body)
			details := map[string]any{"algorithm": in.Body.Algorithm, "imported": in.Body.Secret != ""}
			if err != nil {
				s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.create", TargetType: "tsig_key", TargetID: in.Body.Name, Result: audit.ResultFailure, Error: err.Error(), Details: details})
				return nil, s.dnsErr(err)
			}
			s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.create", TargetType: "tsig_key", TargetID: k.Name, Result: audit.ResultSuccess, Details: details})
			return &struct{ Body *deploy.TSIGKeyInfo }{Body: k}, nil
		})

	type keyPath struct {
		Name string `path:"name" pattern:"^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$" maxLength:"63"`
	}
	type rotateKeyInput struct {
		Name string `path:"name" pattern:"^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$" maxLength:"63"`
		Body *struct {
			Secret string `json:"secret,omitempty" required:"false" writeOnly:"true" doc:"Import this secret (base64) instead of generating one. Never returned"`
		} `required:"false"`
	}
	huma.Register(s.api, huma.Operation{OperationID: "rotateDNSTSIGKey", Method: http.MethodPost, Path: "/dns/tsig-keys/{name}/rotate",
		Summary: "Give a TSIG key a new secret (generated, or imported); the next deployment writes it", Tags: tags,
		Description: "Peers using the key (secondaries, update clients) need the new secret once it is deployed."},
		func(ctx context.Context, in *rotateKeyInput) (*struct{ Body *deploy.TSIGKeyInfo }, error) {
			if _, err := require(ctx, auth.PermDNSWrite); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			secret := ""
			if in.Body != nil {
				secret = in.Body.Secret
			}
			k, err := s.d.DNS.RotateTSIGKey(ctx, in.Name, secret)
			details := map[string]any{"imported": secret != ""}
			if err != nil {
				s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.rotate", TargetType: "tsig_key", TargetID: in.Name, Result: audit.ResultFailure, Error: err.Error(), Details: details})
				return nil, s.dnsErr(err)
			}
			s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.rotate", TargetType: "tsig_key", TargetID: in.Name, Result: audit.ResultSuccess, Details: details})
			return &struct{ Body *deploy.TSIGKeyInfo }{Body: k}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "deleteDNSTSIGKey", Method: http.MethodDelete, Path: "/dns/tsig-keys/{name}",
		Summary: "Delete a TSIG key and its secret (refused while the plan in force uses it)", Tags: tags, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *keyPath) (*struct{}, error) {
			if _, err := require(ctx, auth.PermDNSWrite); err != nil {
				return nil, err
			}
			if err := s.dnsReady(); err != nil {
				return nil, err
			}
			if err := s.d.DNS.DeleteTSIGKey(ctx, in.Name); err != nil {
				s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.delete", TargetType: "tsig_key", TargetID: in.Name, Result: audit.ResultFailure, Error: err.Error()})
				return nil, s.dnsErr(err)
			}
			s.auditWrite(ctx, audit.Entry{Action: "dns.tsig.delete", TargetType: "tsig_key", TargetID: in.Name, Result: audit.ResultSuccess})
			return &struct{}{}, nil
		})
}

// DNSCoreSites is the DNS plan's history (the "dns" kind of /history).
func DNSCoreSites(p *deploy.Provisioner) CoreSites { return dnsSites{p} }

type dnsSites struct{ p *deploy.Provisioner }

func historyVersionOf(v deploy.VersionMeta) HistoryVersion {
	return HistoryVersion{ID: v.ID, Created: v.Created, Source: v.Source, ActorName: v.ActorName, Summary: v.Summary, JobID: v.JobID}
}

func (d dnsSites) Versions(ctx context.Context, limit int) ([]HistoryVersion, error) {
	vs, err := d.p.Versions(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryVersion, 0, len(vs))
	for i, v := range vs {
		h := historyVersionOf(v)
		h.Current = i == 0
		out = append(out, h)
	}
	return out, nil
}

func (d dnsSites) Version(ctx context.Context, id uint64) (any, error) {
	_, pl, err := d.p.Version(ctx, id)
	if errors.Is(err, deploy.ErrVersionNotFound) {
		return nil, huma.Error404NotFound(fmt.Sprintf("version %d not found", id))
	}
	if err != nil {
		return nil, err
	}
	return pl, nil
}

func (d dnsSites) Live(ctx context.Context) (any, error) {
	pl, err := d.p.Live(ctx)
	if err != nil || pl == nil {
		return nil, err
	}
	return pl, nil
}

func (d dnsSites) PreviewRollback(ctx context.Context, id uint64, pv *HistoryPreview) error {
	rp, err := d.p.PreviewRollback(ctx, id)
	if errors.Is(err, deploy.ErrVersionNotFound) {
		return huma.Error404NotFound(fmt.Sprintf("version %d not found", id))
	}
	if err != nil {
		return err
	}
	pv.Version = historyVersionOf(*rp.Version)
	if rp.Current != nil {
		pv.Current = prettyRedacted(rp.Current)
	}
	pv.Target = prettyRedacted(rp.Target)
	pv.DraftDiffers, pv.Expect = rp.DraftDiffers, rp.Expect
	pv.Secrets, pv.MissingSecrets, pv.Blockers = rp.Secrets, rp.MissingSecrets, append(pv.Blockers, rp.Blockers...)
	pr := rp.Preview
	changed := false
	for _, z := range pr.Zones {
		switch z.Status {
		case "new":
			pv.Changes = append(pv.Changes, fmt.Sprintf("zone %s is added (%d record sets)", z.Zone, len(z.Added)))
		case "removed":
			pv.Changes = append(pv.Changes, fmt.Sprintf("zone %s is removed", z.Zone))
		case "changed":
			c := fmt.Sprintf("zone %s: %d record sets added, %d changed, %d removed", z.Zone, len(z.Added), len(z.Changed), len(z.Removed))
			if z.SettingsChanged {
				c += "; its settings change"
			}
			pv.Changes = append(pv.Changes, c)
		}
	}
	for _, l := range pr.Listeners {
		pv.Changes = append(pv.Changes, fmt.Sprintf("listener %s port %d is %s", l.Address, l.Port, l.Status))
	}
	for _, f := range pr.Files {
		if f.Status == deploy.StatusUnchanged {
			continue
		}
		changed = true
		st := map[string]string{deploy.StatusNew: "added", deploy.StatusChanged: "changed", deploy.StatusDelete: "removed"}[f.Status]
		pv.Files = append(pv.Files, HistoryFile{Path: f.Path, Status: st, Language: f.Language, Before: f.Original, After: f.Modified,
			External: f.Edits == deploy.EditsReplaced || f.Edits == deploy.EditsMerged || f.Edits == deploy.EditsConflict})
	}
	for _, s := range pr.Serials {
		pv.Effects = append(pv.Effects, fmt.Sprintf("zone %s: serial %d → %d", s.Zone, s.From, s.To))
	}
	switch pr.Reload {
	case deploy.ReloadStart:
		pv.Effects = append(pv.Effects, "named is enabled and started")
	case deploy.ReloadFull:
		pv.Effects = append(pv.Effects, "named reloads its whole configuration (rndc reload)")
	case deploy.ReloadReconfig:
		pv.Effects = append(pv.Effects, "named picks up added and removed zones (rndc reconfig) and reloads the changed ones")
	case deploy.ReloadZones:
		pv.Effects = append(pv.Effects, "named reloads the changed zones (rndc reload <zone>)")
	}
	for _, c := range pr.Checks {
		pv.Checks = append(pv.Checks, HistoryCheck{Title: "BIND", OK: c.OK, Command: c.Command})
	}
	for _, p := range pr.Problems {
		msg := p.Message
		if p.Field != "" {
			msg = p.Field + ": " + msg
		}
		if p.Severity == dnsplan.SeverityError {
			pv.Problems = append(pv.Problems, msg)
		} else {
			pv.Warnings = append(pv.Warnings, msg)
		}
	}
	if len(rp.MissingSecrets) > 0 {
		pv.Problems = append(pv.Problems, "the secret store no longer holds: "+strings.Join(rp.MissingSecrets, ", "))
	}
	pv.Unchanged = !changed && len(pv.Changes) == 0
	return nil
}

func (d dnsSites) Rollback(ctx context.Context, id uint64, in HistoryRollbackRequest, actor audit.Actor) (uint64, error) {
	job, _, err := d.p.Rollback(ctx, deploy.RollbackRequest{ID: id, Expect: in.Expect, Draft: in.Draft, Actor: actor, Reason: in.Reason})
	var pe *deploy.ProblemsError
	switch {
	case err == nil:
		return job, nil
	case errors.Is(err, deploy.ErrVersionNotFound):
		return 0, huma.Error404NotFound(fmt.Sprintf("version %d not found", id))
	case errors.Is(err, deploy.ErrStale):
		return 0, errHistoryStale
	case errors.Is(err, deploy.ErrBusy), errors.Is(err, deploy.ErrDraftPending):
		return 0, huma.Error409Conflict(err.Error())
	case errors.As(err, &pe):
		return 0, dnsProblems(pe.Problems, "version")
	}
	return 0, err
}

// DNSRotator rotates the TSIG secrets of the plan in force: a new secret,
// then the plan in force deployed again.
func DNSRotator(p *deploy.Provisioner) SecretRotator { return dnsRotator{p} }

type dnsRotator struct{ p *deploy.Provisioner }

func (r dnsRotator) RotatableSecrets(ctx context.Context) ([]RotatableSecret, error) {
	ks, err := r.p.TSIGKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := []RotatableSecret{}
	for _, k := range ks {
		if !k.InForce || !k.SecretSet {
			continue
		}
		out = append(out, RotatableSecret{Name: k.SecretRef, Title: "TSIG key " + k.Name,
			Description: fmt.Sprintf("The %s secret of TSIG key %s (%s)", k.Algorithm, k.Name, strings.Join(k.UsedBy, ", ")),
			Kind:        "deploy", Copies: []string{}, Files: []string{dnsplan.KeysPath}, Units: []string{deploy.NamedUnit},
			Impact: []string{"named reloads its configuration; peers using this key (secondaries, update clients) fail to authenticate until they have the new secret"}})
	}
	return out, nil
}

func (r dnsRotator) RotateSecret(ctx context.Context, name string, actor audit.Actor) (uint64, error) {
	key, ok := strings.CutPrefix(name, deploy.TSIGSecretPrefix)
	if !ok {
		return 0, ErrNotRotatable
	}
	if id := r.p.Running(); id != 0 {
		return 0, huma.Error409Conflict(fmt.Sprintf("a DNS deployment is running (job %d)", id))
	}
	applied, ok := r.p.Applied(ctx)
	if !ok || !strings.Contains(keysOf(applied), "\x00"+key+"\x00") {
		return 0, ErrNotRotatable
	}
	if _, err := r.p.RotateTSIGKey(ctx, key, ""); err != nil {
		return 0, err
	}
	job, err := r.p.Deploy(ctx, deploy.DeployRequest{Plan: applied, KeepDraft: true, Actor: actor, Title: "Rotate the secret of TSIG key " + key, Trigger: "Secrets"})
	if err != nil {
		return 0, fmt.Errorf("the new secret is stored; the next DNS deployment writes it: %w", err)
	}
	return job, nil
}

func keysOf(pl *dnsplan.Plan) string {
	var b strings.Builder
	b.WriteString("\x00")
	for _, k := range pl.Server.Keys {
		b.WriteString(k.Name + "\x00")
	}
	return b.String()
}
