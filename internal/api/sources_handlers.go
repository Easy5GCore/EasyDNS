package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
)

// The paired appliances (/sources) and their telecom records (/telecom):
// pair an EasyOpen5GS core from its pairing link, follow its DNS manifest,
// and see, approve and resolve what it brings into the DNS plan. Link
// tokens live in the secret store and never appear in an answer.

func (s *Server) sourcesReady() error {
	if s.d.Sources == nil {
		return problem(http.StatusServiceUnavailable, "sources.unavailable", "the appliance sync is not running")
	}
	return nil
}

func (s *Server) sourcesErr(err error) error {
	var se huma.StatusError
	var ae *sources.Error
	switch {
	case errors.As(err, &se):
		return err
	case errors.Is(err, sources.ErrNotFound):
		return problem(http.StatusNotFound, "sources.not_found", err.Error())
	case errors.Is(err, sources.ErrPairingLink):
		return problem(http.StatusUnprocessableEntity, "sources.link_invalid", err.Error(), &huma.ErrorDetail{Location: "body.link", Message: err.Error()})
	case errors.Is(err, sources.ErrPin):
		return problem(http.StatusConflict, "sources.pin_mismatch", err.Error())
	case errors.Is(err, sources.ErrAlreadyPaired):
		return problem(http.StatusConflict, "sources.already_paired", err.Error())
	case errors.Is(err, sources.ErrPolicy):
		return problem(http.StatusUnprocessableEntity, "sources.policy_invalid", err.Error(), &huma.ErrorDetail{Location: "body.policy", Message: err.Error()})
	case errors.Is(err, sources.ErrNothingHeld):
		return problem(http.StatusConflict, "telecom.nothing_held", err.Error())
	case errors.Is(err, sources.ErrConflicts):
		return problem(http.StatusConflict, "telecom.conflicts", err.Error())
	case errors.Is(err, sources.ErrNoConflict):
		return problem(http.StatusNotFound, "telecom.no_conflict", err.Error())
	case errors.Is(err, sources.ErrKeep):
		return problem(http.StatusUnprocessableEntity, "telecom.keep_invalid", err.Error(), &huma.ErrorDetail{Location: "body.keep", Message: err.Error()})
	case errors.As(err, &ae):
		return problem(http.StatusBadGateway, "sources.appliance_error", ae.Error())
	case sources.TrustError(err):
		return problem(http.StatusBadGateway, "sources.trust_failed", "the appliance's certificate does not verify against the pinned CA: "+err.Error())
	}
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) {
		return problem(http.StatusBadGateway, "sources.unreachable", err.Error())
	}
	return s.dnsErr(err)
}

type sourcePath struct {
	ID string `path:"id" example:"src_1a2b3c4d5e6f" doc:"The paired appliance's id"`
}

type jobBody struct {
	JobID uint64 `json:"job_id" doc:"The deployment job (0: nothing to deploy now)"`
}

func (s *Server) registerSources() {
	tags := []string{"sources"}

	type listOut struct {
		Body struct {
			Sources []sources.SourceView `json:"sources"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "listSources", Method: http.MethodGet, Path: "/sources", Tags: tags,
		Summary: "The paired appliances: state, last heartbeat and sync, revisions, errors and policy",
		Description: "Never a link token. revision is the last DNS manifest received, accepted_revision the one the DNS plan serves " +
			"(held: a newer one waits, for the policy or a conflict)."},
		func(ctx context.Context, _ *struct{}) (*listOut, error) {
			if _, err := require(ctx, auth.PermSourcesRead); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			list, err := s.d.Sources.List(ctx)
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			out := &listOut{}
			out.Body.Sources = []sources.SourceView{}
			for _, src := range list {
				out.Body.Sources = append(out.Body.Sources, s.d.Sources.ViewOf(ctx, src))
			}
			return out, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "getSource", Method: http.MethodGet, Path: "/sources/{id}", Tags: tags,
		Summary: "One paired appliance, with its overrides and notes"},
		func(ctx context.Context, in *sourcePath) (*struct{ Body sources.SourceView }, error) {
			if _, err := require(ctx, auth.PermSourcesRead); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			src, err := s.d.Sources.Get(ctx, in.ID)
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body sources.SourceView }{Body: s.d.Sources.ViewOf(ctx, src)}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "getSourceStatus", Method: http.MethodGet, Path: "/sources/{id}/status", Tags: tags,
		Summary:     "The link's status as the appliance reports it now (GET /link/status on the appliance)",
		Description: "Asks the appliance: 502 sources.unreachable, sources.appliance_error or sources.trust_failed when it can't answer."},
		func(ctx context.Context, in *sourcePath) (*struct{ Body *sources.SourceLinkStatus }, error) {
			if _, err := require(ctx, auth.PermSourcesRead); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			st, err := s.d.Sources.LinkStatus(ctx, in.ID)
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body *sources.SourceLinkStatus }{Body: st}, nil
		})

	type pairOut struct {
		Location string `header:"Location"`
		Body     sources.SourceView
	}
	huma.Register(s.api, huma.Operation{OperationID: "pairSource", Method: http.MethodPost, Path: "/sources/pair", Tags: tags,
		Summary: "Pair an appliance from its one-time pairing link",
		Description: "The link is minted on EasyOpen5GS (IMS & voice → Pair → EasyDNS; it ends in &kind=easydns). EasyDNS reads the " +
			"appliance's public CA, checks it against the link's pin before sending anything, exchanges the code for a link token " +
			"(stored in the secret store, never returned), then fetches the DNS manifest and merges it (deployed at once under the auto " +
			"policy). 422 sources.link_invalid, 409 sources.pin_mismatch or sources.already_paired, 502 when the appliance refuses " +
			"(e.g. link.code_invalid: make a new link).",
		DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body sources.PairSourceRequest }) (*pairOut, error) {
			if _, err := require(ctx, auth.PermSourcesWrite); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			src, err := s.d.Sources.Pair(ctx, in.Body, actorOf(ctx))
			if err != nil {
				s.auditWrite(ctx, audit.Entry{Action: "sources.pair", TargetType: "source", Result: audit.ResultFailure, Error: err.Error()})
				return nil, s.sourcesErr(err)
			}
			return &pairOut{Location: "/api/v1/sources/" + src.ID, Body: s.d.Sources.ViewOf(ctx, src)}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "unpairSource", Method: http.MethodDelete, Path: "/sources/{id}", Tags: tags,
		Summary: "Unpair an appliance on both sides and remove its records",
		Description: "The appliance is told first (its token is revoked there); when it can't be, note says so. The token is " +
			"deleted, and the appliance's generated records leave the DNS plan (a deployment; pinned sets stay)."},
		func(ctx context.Context, in *sourcePath) (*struct{ Body *sources.UnpairSourceResult }, error) {
			if _, err := require(ctx, auth.PermSourcesWrite); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			r, err := s.d.Sources.Unpair(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body *sources.UnpairSourceResult }{Body: r}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "rotateSourceToken", Method: http.MethodPost, Path: "/sources/{id}/rotate", Tags: tags,
		Summary:     "Rotate the appliance's link token",
		Description: "The appliance issues a new token (its old one works 10 more minutes there); the new one replaces it in the secret store."},
		func(ctx context.Context, in *sourcePath) (*struct{ Body sources.SourceView }, error) {
			if _, err := require(ctx, auth.PermSourcesWrite); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			src, err := s.d.Sources.Rotate(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body sources.SourceView }{Body: s.d.Sources.ViewOf(ctx, src)}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "syncSource", Method: http.MethodPost, Path: "/sources/{id}/sync", Tags: tags,
		Summary:     "Sync an appliance now: fetch its DNS manifest and merge it",
		Description: "Also how a source marked unlinked or trust_failed is tried again."},
		func(ctx context.Context, in *sourcePath) (*struct{ Body sources.SourceView }, error) {
			if _, err := require(ctx, auth.PermSourcesWrite); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			src, err := s.d.Sources.SyncNow(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body sources.SourceView }{Body: s.d.Sources.ViewOf(ctx, src)}, nil
		})

	type policyIn struct {
		ID   string `path:"id" example:"src_1a2b3c4d5e6f" doc:"The paired appliance's id"`
		Body struct {
			Policy string `json:"policy" enum:"auto,hold" doc:"auto: deploy the appliance's validated changes at once; hold: they wait for approval (Telecom DNS, Deployments)"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "setSourcePolicy", Method: http.MethodPut, Path: "/sources/{id}/policy", Tags: tags,
		Summary: "Set an appliance's deploy policy (auto or hold)", Description: "Switching to auto lets a held change through unless it conflicts."},
		func(ctx context.Context, in *policyIn) (*struct{ Body sources.SourceView }, error) {
			if _, err := require(ctx, auth.PermSourcesWrite); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			src, err := s.d.Sources.SetPolicy(ctx, in.ID, in.Body.Policy, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body sources.SourceView }{Body: s.d.Sources.ViewOf(ctx, src)}, nil
		})

	ttags := []string{"telecom"}
	huma.Register(s.api, huma.Operation{OperationID: "getTelecom", Method: http.MethodGet, Path: "/telecom", Tags: ttags,
		Summary: "The telecom records by appliance, zone and rule (each with its reason and status), the conflicts, the held changes and what waits to deploy",
		Description: "A set's status: served (the plan in force has it), pending (accepted, not deployed yet), overridden (a pinned set " +
			"stands instead), conflict (not served until resolved) or covered (an identical administrator set serves it). A conflict " +
			"with held=false holds deployment now; resolve it with POST /telecom/conflicts/resolve."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *sources.TelecomView }, error) {
			if _, err := require(ctx, auth.PermSourcesRead); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			v, err := s.d.Sources.Telecom(ctx)
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &struct{ Body *sources.TelecomView }{Body: v}, nil
		})

	type approveOut struct {
		Body jobBody
	}
	huma.Register(s.api, huma.Operation{OperationID: "approveTelecomChange", Method: http.MethodPost, Path: "/telecom/held/{id}/approve", Tags: ttags,
		Summary: "Approve an appliance's held change: accept its newest revision and deploy it",
		Description: "id is the paired appliance's. 409 telecom.nothing_held; 409 telecom.conflicts when the change conflicts (resolve " +
			"them first); a refused deployment answers like POST /dns/plan/deploy."},
		func(ctx context.Context, in *sourcePath) (*approveOut, error) {
			if _, err := require(ctx, auth.PermDNSDeploy); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			id, err := s.d.Sources.Approve(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &approveOut{Body: jobBody{JobID: id}}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "resolveTelecomConflict", Method: http.MethodPost, Path: "/telecom/conflicts/resolve", Tags: ttags,
		Summary: "Resolve a conflict: keep the administrator's set, one appliance's version, or every version",
		Description: "keep=admin pins the administrator's (or imported) set; keep=<instance ID> serves that appliance's version (pinned " +
			"while other appliances disagree; replacing an administrator's set); keep=all serves every version in one pinned set " +
			"(global versions only). The draft changes, and the plan in force through a deployment. Pinned sets show as overrides; " +
			"unpin one in the zone's Records to hand it back to the sync."},
		func(ctx context.Context, in *struct {
			Body sources.ResolveConflictRequest
		}) (*approveOut, error) {
			if _, err := require(ctx, auth.PermDNSWrite); err != nil {
				return nil, err
			}
			if _, err := require(ctx, auth.PermDNSDeploy); err != nil {
				return nil, err
			}
			if err := ownedCheck(ctx, owner.AreaSources); err != nil {
				return nil, err
			}
			if err := s.sourcesReady(); err != nil {
				return nil, err
			}
			id, err := s.d.Sources.Resolve(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, s.sourcesErr(err)
			}
			return &approveOut{Body: jobBody{JobID: id}}, nil
		})
}
