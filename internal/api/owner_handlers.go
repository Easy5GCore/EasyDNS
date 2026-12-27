package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
)

// Ownership by EasyOpen5GS (/owner, architecture §7.2): the node's owner
// code, the claim that makes a core its owner (public: the proof is the
// authentication), the owner's own operations (owner token only) and the
// owned areas: while a core owns the node, network, HA, appliances and
// telecom DNS, and the handover change only with the owner token
// (ownedCheck). The contract for the core is
// docs/guides/easyopen5gs-ownership.md.

type ownerCtxKey struct{}

// withOwner gives the request the owner service, so ownedCheck needs only
// the context.
func (s *Server) withOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.d.Owner != nil {
			r = r.WithContext(context.WithValue(r.Context(), ownerCtxKey{}, s.d.Owner))
		}
		next.ServeHTTP(w, r)
	})
}

// ownedCheck is the one check of an owned area (network, ha, sources,
// handover): nil when this node has no owner or the caller is the owner's
// token or a person the owner signed in through its SSO (GET /sso); otherwise 409 owner.managed. Every operation that changes an
// owned area calls it after require (the HA API from haAuthorize, for
// ha.write).
func ownedCheck(ctx context.Context, area owner.Area) error {
	svc, _ := ctx.Value(ownerCtxKey{}).(*owner.Service)
	if svc == nil {
		return nil
	}
	rec, err := svc.Current(ctx)
	if err != nil {
		return problem(http.StatusInternalServerError, "", "reading the owner record failed; see the easydns-api log")
	}
	if rec == nil || owner.MayWriteOwned(rec, principalFrom(ctx)) {
		return nil
	}
	// The core after EasyManager took over: a delegate changes only what its
	// DNS plan is built from.
	if (area == owner.AreaSources || area == owner.AreaSwitchover) && rec.Product == owner.ProductManager {
		del, err := svc.Delegate(ctx)
		if err != nil {
			return problem(http.StatusInternalServerError, "", "reading the owner record failed; see the easydns-api log")
		}
		if owner.MayWriteDelegated(del, principalFrom(ctx), area) {
			return nil
		}
	}
	return managedProblem(rec, "change "+area.Label()+" there")
}

// managedProblem is 409 owner.managed (an EasyOpen5GS core owns the node)
// or managed_by_easymanager with manager_url (EasyManager does).
func managedProblem(rec *owner.Record, what string) *ProblemDetails {
	if rec.Product == owner.ProductManager {
		p := problem(http.StatusConflict, "managed_by_easymanager", fmt.Sprintf("managed by EasyManager %s: %s", rec.Name, what))
		p.ManagerURL = owner.ManagerURL(rec)
		return p
	}
	return problem(http.StatusConflict, "owner.managed", fmt.Sprintf("managed by EasyOpen5GS %s: %s", rec.Name, what))
}

// ownerAccountGuard refuses changing the owner's service account (or its
// tokens) while the node is owned.
func (s *Server) ownerAccountGuard(ctx context.Context, userID uint64) error {
	if s.d.Owner == nil {
		return nil
	}
	rec, err := s.d.Owner.Current(ctx)
	if err != nil {
		return s.internal(err)
	}
	if rec == nil {
		return nil
	}
	if rec.AccountID != userID {
		del, err := s.d.Owner.Delegate(ctx)
		if err != nil {
			return s.internal(err)
		}
		if del == nil || del.AccountID != userID {
			return nil
		}
	}
	return managedProblem(rec, "its service account belongs to the ownership (release it from the owner, or easydnsctl owner release in an emergency)")
}

// ownerTokenGuard is ownerAccountGuard for a token named by its ID.
func (s *Server) ownerTokenGuard(ctx context.Context, tokenID uint64) error {
	if s.d.Owner == nil {
		return nil
	}
	rec, err := s.d.Owner.Current(ctx)
	if err != nil {
		return s.internal(err)
	}
	if rec == nil {
		return nil
	}
	ids := []uint64{rec.AccountID}
	if del, err := s.d.Owner.Delegate(ctx); err != nil {
		return s.internal(err)
	} else if del != nil {
		ids = append(ids, del.AccountID)
	}
	for _, id := range ids {
		toks, err := s.d.Auth.ListAPITokens(ctx, id)
		if err != nil {
			return s.internal(err)
		}
		if slices.ContainsFunc(toks, func(t auth.APIToken) bool { return t.ID == tokenID }) {
			return s.ownerAccountGuard(ctx, id)
		}
	}
	return nil
}

func (s *Server) ownerReady() error {
	if _, ok := s.d.StandbyAuth.(StandbyOwner); ok && s.standby {
		return nil // a standby reads the owner record from the replica
	}
	if s.d.Owner == nil {
		return problem(http.StatusServiceUnavailable, "owner.unavailable", "ownership is not available on this node")
	}
	return nil
}

func (s *Server) ownerErr(err error) error {
	var pe *ownerclaim.Error
	var se huma.StatusError
	switch {
	case errors.As(err, &se):
		return err
	case errors.As(err, &pe):
		return problem(pe.Status, pe.Code, err.Error())
	case errors.Is(err, owner.ErrTransfer):
		return problem(http.StatusConflict, "owner.transfer_unavailable", err.Error())
	case errors.Is(err, owner.ErrOwned):
		return problem(http.StatusConflict, "owner.already_owned", err.Error())
	case errors.Is(err, owner.ErrNotOwned):
		return problem(http.StatusNotFound, "owner.not_owned", err.Error())
	case errors.Is(err, owner.ErrNoTLS):
		return problem(http.StatusConflict, "owner.no_tls", err.Error())
	case errors.Is(err, owner.ErrAddress):
		return problem(http.StatusUnprocessableEntity, "owner.address_needed", err.Error(), &huma.ErrorDetail{Location: "body.address", Message: err.Error()})
	case errors.Is(err, owner.ErrReturnTo):
		return problem(http.StatusUnprocessableEntity, "owner.invalid_return_to", err.Error(), &huma.ErrorDetail{Location: "body.return_to", Message: err.Error()})
	case errors.Is(err, owner.ErrRateLimit):
		return problem(http.StatusTooManyRequests, "owner.rate_limited", err.Error())
	case errors.Is(err, owner.ErrInvalid):
		return problem(http.StatusUnprocessableEntity, "owner.invalid", err.Error())
	case errors.Is(err, owner.ErrAccount):
		return problem(http.StatusConflict, "owner.account_exists", err.Error())
	}
	return s.internal(err)
}

// ownerOnly returns the owner record when the caller is the owner's token;
// 404 owner.not_owned or 409 owner.managed otherwise.
func (s *Server) ownerOnly(ctx context.Context, what string) (*owner.Record, error) {
	var rec *owner.Record
	var err error
	if so, ok := s.d.StandbyAuth.(StandbyOwner); ok && s.standby {
		rec, err = so.OwnerRecord(ctx)
	} else {
		rec, err = s.d.Owner.Current(ctx)
	}
	if err != nil {
		return nil, s.internal(err)
	}
	if rec == nil {
		return nil, problem(http.StatusNotFound, "owner.not_owned", owner.ErrNotOwned.Error())
	}
	if !owner.IsOwner(rec, principalFrom(ctx)) {
		return nil, managedProblem(rec, "only its owner token can "+what+" (in an emergency: easydnsctl owner release on this node)")
	}
	return rec, nil
}

// claimLimit applies the per-address limit of the claim endpoints.
func (s *Server) claimLimit(ctx context.Context) error {
	if ok, wait := s.d.Owner.Allow(clientIP(ctx)); !ok {
		return withRetryAfter(problem(http.StatusTooManyRequests, "owner.rate_limited", owner.ErrRateLimit.Error()), int(math.Ceil(wait.Seconds())))
	}
	return nil
}

// codeAddress is the management address and port a new code names: the
// one given, or the address and port this request reached the node on.
func (s *Server) codeAddress(ctx context.Context, given string) (netip.AddrPort, error) {
	var local netip.AddrPort
	if la, ok := ctx.Value(http.LocalAddrContextKey).(net.Addr); ok {
		local, _ = netip.ParseAddrPort(la.String())
	}
	port := local.Port()
	if port == 0 {
		if _, p, err := net.SplitHostPort(s.d.Config.HTTP.Listen); err == nil {
			n, _ := strconv.ParseUint(p, 10, 16)
			port = uint16(n)
		}
	}
	if given != "" {
		if ap, err := netip.ParseAddrPort(given); err == nil {
			return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), nil
		}
		a, err := netip.ParseAddr(given)
		if err != nil {
			return netip.AddrPort{}, fmt.Errorf("%w (%q is no IP address)", owner.ErrAddress, given)
		}
		return netip.AddrPortFrom(a.Unmap(), port), nil
	}
	a := local.Addr().Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsUnspecified() {
		return netip.AddrPort{}, owner.ErrAddress
	}
	return netip.AddrPortFrom(a, port), nil
}

// ownerTokenOnly marks the owner's own operations in the spec: only the
// owner token may call them (409 owner.managed otherwise).
var ownerTokenOnly = map[string]any{"x-owner-token": true}

func (s *Server) registerOwner() {
	tags := []string{"owner"}

	huma.Register(s.api, huma.Operation{OperationID: "getOwner", Method: http.MethodGet, Path: "/owner", Tags: tags,
		Summary: "Who owns this node (EasyOpen5GS) and its owner code",
		Description: "owned and owner: the EasyOpen5GS core that owns this node (its name, nodes, caller addresses, service account and token " +
			"prefix); areas: what only the owner changes; code: the owner code's state, without its secret. Any signed-in user or token."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *owner.Status }, error) {
			if _, err := require(ctx, ""); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			st, err := s.d.Owner.Status(ctx)
			if err != nil {
				return nil, s.internal(err)
			}
			return &struct{ Body *owner.Status }{Body: st}, nil
		})

	type ownerCodeIn struct {
		Body *struct {
			Address string `json:"address,omitempty" required:"false" maxLength:"64" example:"192.0.2.10" doc:"The management address the core reaches this node on (IP, or IP:port); absent: the address and port this request came in on"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "createOwnerCode", Method: http.MethodPost, Path: "/owner/code", Tags: tags,
		Summary: "Make an owner code for EasyOpen5GS (shown once)",
		Description: "201 with the code (paste it into the EasyOpen5GS core) and its description. It names this node's management address and " +
			"port and its HTTPS certificate fingerprint, and holds a one-time secret: one use, valid one hour, burnt after 5 wrong " +
			"attempts; a new code replaces the open one. 409 owner.already_owned when a core owns the node, owner.no_tls without an HTTPS " +
			"certificate; 422 owner.address_needed when the request came in on a loopback address (give address).",
		DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *ownerCodeIn) (*struct{ Body *owner.NewCode }, error) {
			if _, err := require(ctx, auth.PermUsersManage); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			given := ""
			if in.Body != nil {
				given = in.Body.Address
			}
			ap, err := s.codeAddress(ctx, given)
			if err != nil {
				return nil, s.ownerErr(err)
			}
			fp := ""
			if s.d.TLS != nil {
				if ci, err := s.d.TLS.Info(); err == nil {
					fp = ci.Fingerprint
				}
			}
			nc, err := s.d.Owner.MakeCode(ctx, ap, fp, actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.NewCode }{Body: nc}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "revokeOwnerCode", Method: http.MethodDelete, Path: "/owner/code", Tags: tags,
		Summary: "Revoke the owner code", Description: "204: the code stops working at once. 404 owner.no_code when there is none.",
		DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if _, err := require(ctx, auth.PermUsersManage); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if err := s.d.Owner.RevokeCode(ctx, actorOf(ctx)); err != nil {
				return nil, s.ownerErr(err)
			}
			return nil, nil
		})

	public := []map[string][]string{}
	huma.Register(s.api, huma.Operation{OperationID: "ownerClaimHello", Method: http.MethodPost, Path: "/owner/claim/hello", Tags: tags,
		Security: public,
		Summary:  "Claim step 1: the core proves the owner code (public; the proof is the authentication)",
		Description: "The core's hello, MACed with a key derived from the code; the answer proves the code back and carries a one-time " +
			"server nonce for the claim. 404 owner.no_code, 410 owner.code_expired or owner.code_burnt, 409 owner.code_used, " +
			"owner.already_owned or owner.replay, 403 owner.bad_proof (counts toward the 5 that burn the code), 422 owner.stale, " +
			"owner.version or owner.malformed, 429 owner.rate_limited (Retry-After). See docs/guides/easyopen5gs-ownership.md."},
		func(ctx context.Context, in *struct{ Body ownerclaim.Hello }) (*struct{ Body *ownerclaim.HelloReply }, error) {
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if err := s.claimLimit(ctx); err != nil {
				return nil, err
			}
			r, err := s.d.Owner.Hello(ctx, clientIP(ctx), in.Body)
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *ownerclaim.HelloReply }{Body: r}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "ownerClaim", Method: http.MethodPost, Path: "/owner/claim", Tags: tags,
		Security: public,
		Summary:  "Claim step 2: the core becomes the owner and receives the owner token, sealed (public; the proof is the authentication)",
		Description: "The claim names the core (instance ID, name, nodes with their certificate pins, the addresses it calls from), bound to " +
			"the hello's nonces and MACed with a key derived from the code and both nonces. The answer carries the owner token sealed " +
			"(AES-256-GCM) under a key derived the same way. Errors as for the hello, plus 422 owner.invalid (a bad owner record, or " +
			"caller_addresses that don't cover the claim's own address) and 409 owner.account_exists."},
		func(ctx context.Context, in *struct{ Body ownerclaim.Claim }) (*struct{ Body *ownerclaim.ClaimReply }, error) {
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if err := s.claimLimit(ctx); err != nil {
				return nil, err
			}
			r, err := s.d.Owner.Claim(ctx, clientIP(ctx), in.Body)
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *ownerclaim.ClaimReply }{Body: r}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "updateOwner", Extensions: ownerTokenOnly, Method: http.MethodPut, Path: "/owner", Tags: tags,
		Summary: "The owner updates its record (owner token only)",
		Description: "Replaces the core's name, nodes and caller addresses (a core that became an HA pair, new certificates); the owner " +
			"token's allowed sources follow caller_addresses. 409 owner.managed for any other caller, 404 owner.not_owned, 422 owner.invalid."},
		func(ctx context.Context, in *struct{ Body owner.Update }) (*struct{ Body *owner.Record }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "change the owner record"); err != nil {
				return nil, err
			}
			rec, err := s.d.Owner.UpdateRecord(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.Record }{Body: rec}, nil
		})

	type ownerRotateIn struct {
		Body *struct {
			GraceMinutes int `json:"grace_minutes,omitempty" required:"false" minimum:"0" maximum:"60" doc:"How long the old token keeps working (0-60 minutes; 0 or absent: it stops at once)"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "rotateOwnerToken", Extensions: ownerTokenOnly, Method: http.MethodPost, Path: "/owner/token/rotate", Tags: tags,
		Summary: "The owner rotates its token (owner token only; the new one is shown once)",
		Description: "201 with the new token (same account, same allowed sources). The old token stops at once, or after grace_minutes. " +
			"409 owner.managed for any other caller.",
		DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *ownerRotateIn) (*struct{ Body *owner.Rotated }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "rotate the owner token"); err != nil {
				return nil, err
			}
			grace := 0
			if in.Body != nil {
				grace = in.Body.GraceMinutes
			}
			r, err := s.d.Owner.RotateToken(ctx, grace, actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.Rotated }{Body: r}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "createOwnerSSO", Extensions: ownerTokenOnly, Method: http.MethodPost, Path: "/owner/sso", Tags: tags,
		Summary: "The owner signs a person in (owner token only)",
		Description: "200 with a relative URL, /sso?ticket=..., that starts a web session for the person named: open it (GET /sso) once within 60 " +
			"seconds. The session belongs to the owner's service account, is marked via-owner and is audited as \"<user> via EasyOpen5GS owner " +
			"(EasyManager)\"; its role is the one given (admin, operator or viewer; anything else is viewer) with that built-in role's full permissions (an admin has users.manage, backup.full, system.power and Advanced mode too), " +
			"and it may do anything a local user of that role may, owned writes included, but never act on the owner account itself (tokens, edits, " +
			"password, disable, delete, roles) nor change the owner record, rotate or release. The redirect after opening goes to return_to under the proxy's " +
			"X-Forwarded-Prefix. 422 owner.invalid_return_to unless return_to is a path on this node; 409 owner.managed for any other caller."},
		func(ctx context.Context, in *struct{ Body owner.SSORequest }) (*struct{ Body *owner.SSOTicket }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "sign a person in"); err != nil {
				return nil, err
			}
			t, err := s.d.Owner.NewSSOTicket(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.SSOTicket }{Body: t}, nil
		})

	type pinAckIn struct {
		Body struct {
			SPKI string `json:"spki" doc:"The staged key (next_spki of GET /owner/nodes or POST /system/tls/stage) that the owner has recorded as the next pin"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "createOwnerPinAck", Extensions: ownerTokenOnly, Method: http.MethodPost, Path: "/owner/pins/ack", Tags: tags,
		Summary: "The owner confirms it recorded the staged TLS key as the next pin (owner token only)",
		Description: "After POST /system/tls/stage the node shows next_spki. The owner (EasyManager) records it as the next pin of this node and acknowledges here; " +
			"POST /system/tls/activate switches only after the acknowledgement (or with force). 404 owner.not_owned, 409 tls.not_staged, 422 for another SPKI than the staged one."},
		func(ctx context.Context, in *pinAckIn) (*struct{ Body tlsutil.Staged }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "acknowledge a staged TLS key"); err != nil {
				return nil, err
			}
			if s.d.TLS == nil {
				return nil, huma.Error409Conflict("the UI is served without TLS")
			}
			st, err := s.d.TLS.Ack(in.Body.SPKI, "owner")
			switch {
			case errors.Is(err, tlsutil.ErrNotStaged):
				return nil, problem(http.StatusConflict, "tls.not_staged", err.Error())
			case errors.Is(err, tlsutil.ErrStageMismatch):
				return nil, huma.Error422UnprocessableEntity(err.Error())
			case err != nil:
				return nil, s.internal(err)
			}
			s.auditWrite(ctx, audit.Entry{Action: "owner.pin_ack", TargetType: "certificate", TargetID: st.Fingerprint, Result: audit.ResultSuccess,
				Details: map[string]any{"next_spki": st.SPKI}})
			return &struct{ Body tlsutil.Staged }{Body: *st}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "getOwnerRole", Method: http.MethodGet, Path: "/owner/role", Tags: tags,
		Summary: "What the caller is on this node: owner, delegate or neither",
		Description: "How the EasyOpen5GS core learns that EasyManager took over: role owner (the caller's token is the owner's), delegate (the caller is the " +
			"previous owner, kept with the role core-delegate: it manages the DNS plan and the appliances and telecom DNS, and the network, high availability " +
			"and handover are the manager's), none (anyone else on an owned node) or unowned. owner_product, owner_name and manager_url name the owner; " +
			"manages and managed_by_owner list the owned areas the caller may and may not change. Any signed-in user or token."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *owner.Role }, error) {
			p, err := require(ctx, "")
			if err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			r, err := s.d.Owner.RoleOf(ctx, p)
			if err != nil {
				return nil, s.internal(err)
			}
			if s.d.TLS != nil {
				if ci, err := s.d.TLS.Info(); err == nil {
					r.TLS = &owner.RoleTLS{SPKI: ci.SPKI, NextSPKI: ci.NextSPKI, NextFingerprint: ci.NextFingerprint}
				}
			}
			return &struct{ Body *owner.Role }{Body: r}, nil
		})

	type ownerTransferIn struct {
		Body struct {
			ToProduct string `json:"to_product" enum:"easymanager" doc:"The product that takes over: easymanager"`
			Address   string `json:"address,omitempty" required:"false" maxLength:"64" example:"192.0.2.10" doc:"The management address EasyManager reaches this node on (IP, or IP:port); absent: the address and port this request came in on"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "createOwnerTransfer", Extensions: ownerTokenOnly, Method: http.MethodPost, Path: "/owner/transfer", Tags: tags,
		Summary: "The owner hands this node to EasyManager: a one-use claim code (owner token only)",
		Description: "201 with a transfer code (valid one hour, one use, burnt after 5 wrong attempts; a new one replaces the open one) and its description, " +
			"which carries the certificate fingerprint EasyManager pins. The caller stays the owner until EasyManager claims with the code (the standard " +
			"claim, hello and claim, with the claimer's product easymanager). The claim makes EasyManager the owner, and turns the previous owner (the core) " +
			"into a delegate: its service account keeps its token and gets the role core-delegate (DNS plan, appliances and telecom DNS; network, high " +
			"availability and handover answer 409 managed_by_easymanager with manager_url). If EasyManager releases, ownership goes back to the delegate. " +
			"409 owner.managed for any other caller, 409 owner.transfer_unavailable when EasyManager already owns the node, 422 owner.address_needed.",
		DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *ownerTransferIn) (*struct{ Body *owner.NewCode }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "hand this node to EasyManager"); err != nil {
				return nil, err
			}
			ap, err := s.codeAddress(ctx, in.Body.Address)
			if err != nil {
				return nil, s.ownerErr(err)
			}
			fp := ""
			if s.d.TLS != nil {
				if ci, err := s.d.TLS.Info(); err == nil {
					fp = ci.Fingerprint
				}
			}
			nc, err := s.d.Owner.MakeTransfer(ctx, in.Body.ToProduct, ap, fp, actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.NewCode }{Body: nc}, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "revokeOwnerTransfer", Extensions: ownerTokenOnly, Method: http.MethodDelete, Path: "/owner/transfer", Tags: tags,
		Summary:       "The owner withdraws its transfer code (owner token only)",
		Description:   "204: the transfer code stops working at once. 404 owner.no_code when there is none, 409 owner.managed for any other caller.",
		DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "withdraw the transfer code"); err != nil {
				return nil, err
			}
			if err := s.d.Owner.RevokeCode(ctx, actorOf(ctx)); err != nil {
				return nil, s.ownerErr(err)
			}
			return nil, nil
		})

	huma.Register(s.api, huma.Operation{OperationID: "releaseOwner", Extensions: ownerTokenOnly, Method: http.MethodPost, Path: "/owner/release", Tags: tags,
		Summary: "The owner releases this node (owner token only)",
		Description: "200 with the released owner record. The owner record, the owner's service account and its tokens go; every setting " +
			"stays (network, HA pair, appliances, zones). When EasyManager owns the node by a transfer from the core, the release hands the node back: the " +
			"delegate (the core) becomes the owner again with the token it kept, so the cluster is never left unowned by surprise; otherwise EasyDNS runs standalone. 409 owner.managed for any other caller (in an " +
			"emergency, root on the node runs easydnsctl owner release)."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *owner.Record }, error) {
			if _, err := require(ctx, auth.PermSystemRead); err != nil {
				return nil, err
			}
			if err := s.ownerReady(); err != nil {
				return nil, err
			}
			if _, err := s.ownerOnly(ctx, "release this node"); err != nil {
				return nil, err
			}
			rec, err := s.d.Owner.Release(ctx, "owner", actorOf(ctx))
			if err != nil {
				return nil, s.ownerErr(err)
			}
			return &struct{ Body *owner.Record }{Body: rec}, nil
		})
}
