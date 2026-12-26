package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyCore-HA/hanode"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/hajoin"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

// haAuthorize is the one check every high-availability operation makes on
// its caller: a signed-in user or an API token (service account) holding
// perm. Session-only rules (the CSRF header, the cookie) never apply to an
// API token, so EasyOpen5GS can drive every HA operation with one. While
// an EasyOpen5GS owns this node, every ha.write operation is the owner
// token's alone (ownedCheck: 409 owner.managed for anyone else).
func haAuthorize(ctx context.Context, perm auth.Permission) (*auth.Principal, error) {
	p, err := require(ctx, perm)
	if err != nil {
		return nil, err
	}
	if perm == auth.PermHAWrite {
		if err := ownedCheck(ctx, owner.AreaHA); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// haAuthorizeSwitchover is haAuthorize for the planned switchover (Make Active): the owner may, and so may the core
// as the delegate once EasyManager owns this node, so Make Active works from every host's diagram. Every other
// ha.write operation stays the owner's alone.
func haAuthorizeSwitchover(ctx context.Context) (*auth.Principal, error) {
	p, err := require(ctx, auth.PermHAWrite)
	if err != nil {
		return nil, err
	}
	if err := ownedCheck(ctx, owner.AreaSwitchover); err != nil {
		return nil, err
	}
	return p, nil
}

// haOwner is this node's owner as the pairing compares it (nil: none).
func (s *Server) haOwner(ctx context.Context) (*hajoin.NodeOwner, error) {
	if s.d.Owner == nil {
		return nil, nil
	}
	rec, err := s.d.Owner.Current(ctx)
	if err != nil {
		return nil, s.internal(err)
	}
	if rec == nil {
		return nil, nil
	}
	return &hajoin.NodeOwner{InstanceID: rec.InstanceID, Name: rec.Name}, nil
}

// HAPairStater reports the pair deploy's state (the active node's view of
// its standby's rendering); nil: GET /ha/status has no pair object.
type HAPairStater interface {
	PairState(ctx context.Context) (*hapeer.PairState, error)
}

// HAStandbySyncer brings the standby to the DNS version in force now
// (POST /ha/standby/sync); nil: 501 ha.not_available.
type HAStandbySyncer interface {
	SyncStandby(ctx context.Context, actor audit.Actor) (*hapeer.PairState, error)
}

// SetHAPair connects the pair deploy (either may be nil). Call it before
// the handler serves.
func (s *Server) SetHAPair(state HAPairStater, sync HAStandbySyncer) {
	s.d.PairState, s.d.StandbySync = state, sync
}

// HARoleInfo is GET /ha/role: public, so the standby page, the links and
// other clients can find the active node without signing in.
type HARoleInfo struct {
	Paired         bool   `json:"paired" doc:"True when this host is one node of a high-availability pair (it has a node identity). A single node answers false and the rest is empty."`
	Node           string `json:"node" doc:"This node's id in the pair: a or b."`
	Role           string `json:"role" doc:"active, standby, promoting, demoting or fault; unknown when the controller's status is missing or older than five seconds (a node in that state is treated as not active)."`
	Term           uint64 `json:"term" doc:"The pair's term: raised by every promotion."`
	PeerManagement string `json:"peer_management" doc:"The other node's management address (its web UI and API), where the active node is when this one is standby."`
	// The nodes' own addresses from the identity file (nothing secret): the
	// standby page shows the name servers with them (it has no settings).
	Loopback     string `json:"loopback,omitempty" doc:"This node's own loopback /32: its name server address (ns1 on node a, ns2 on node b), announced into OSPF"`
	Link         string `json:"link,omitempty" doc:"This node's address inside the pair link (WireGuard ha0); never announced"`
	PeerLoopback string `json:"peer_loopback,omitempty" doc:"The other node's own loopback /32: its name server address"`
	PeerLink     string `json:"peer_link,omitempty" doc:"The other node's address inside the pair link"`
	// The answer to a node that is leaving the pair (ha leave): whether this
	// node still counts it as its peer, and whether it hears it.
	PeerWireGuardKey  string `json:"peer_wireguard_key,omitempty" doc:"The WireGuard public key this node accepts from its peer (public; never the private key). A node that leaves the pair compares it with its own: another key means this node replaced it."`
	PeerLost          bool   `json:"peer_lost" doc:"True when this node's controller hears its peer on neither heartbeat path (false when the status is stale)."`
	PeerSilentSeconds *int64 `json:"peer_silent_seconds,omitempty" doc:"Seconds since this node's controller last heard its peer on either path; absent when it never did since it started, or the status is stale."`
}

// HAStatusBody is GET /ha/status.
type HAStatusBody struct {
	Paired bool      `json:"paired" doc:"False on a single node: there is no status."`
	Stale  bool      `json:"stale" doc:"True when the controller did not answer and the status is the last one it published (or none): the figures may be old."`
	Detail string    `json:"detail,omitempty" doc:"Why the status is missing or stale."`
	Status ha.Status `json:"status" doc:"This node's own view, including what it last heard from its peer. EasyDNS replicates MariaDB only: position.mongo, mongo_inc and mongo_term (the HA module's) stay empty and the web UI does not show them."`
	// Pair is the pair deploy's state, on the active node.
	Pair *hapeer.PairState `json:"pair,omitempty" required:"false" doc:"The pair deploy (active node only): whether the standby serves the DNS version in force, since when it does not and why, and the standby's last rendering. Absent on the standby, on a single node, and when the active node cannot tell."`
}

// HASwitchoverResult is POST /ha/switchover.
type HASwitchoverResult struct {
	Accepted bool   `json:"accepted" doc:"True when the controller started the switchover. The standby takes over within seconds; follow it on GET /ha/status."`
	Reason   string `json:"reason" doc:"Why a switchover was refused (peer not caught up or not eligible, not active...), or a note when accepted."`
}

// HAMaintenanceInput is POST /ha/maintenance.
type HAMaintenanceInput struct {
	On bool `json:"on" doc:"True: no automatic failover and no promotion while you work on the pair (upgrades). False: back to normal."`
	// Reason is kept in the audit log (the History tab shows it).
	Reason string `json:"reason,omitempty" required:"false" maxLength:"200" doc:"Why (kept in the audit log with the change; the High availability page shows it while maintenance is on)"`
}

// haStatusBody builds GET /ha/status for a node (shared with the standby API).
func haStatusBody(ctx context.Context, c hactl.Control) HAStatusBody {
	if !c.Paired() {
		return HAStatusBody{}
	}
	st, stale, err := c.Status(ctx)
	b := HAStatusBody{Paired: true, Stale: stale, Status: st}
	if err != nil {
		b.Stale, b.Detail = true, err.Error()
	} else if stale {
		b.Detail = "the controller is not publishing a status; this is the last one"
	}
	return b
}

func haRoleInfo(c hactl.Control) HARoleInfo {
	r := c.Role()
	info := HARoleInfo{Paired: r.Paired, Node: r.Node, Role: r.Role, Term: r.Term, PeerManagement: r.PeerManagement,
		PeerWireGuardKey: r.PeerWireGuardKey, PeerLost: r.PeerLost, PeerSilentSeconds: r.PeerSilentSeconds}
	if r.Paired {
		path := c.NodePath
		if path == "" {
			path = hanode.Path
		}
		if n, err := hanode.Load(path); err == nil {
			info.Loopback, info.Link = addrText(n.Loopback), addrText(n.Link)
			info.PeerLoopback, info.PeerLink = addrText(n.Peer.Loopback), addrText(n.Peer.Link)
		}
	}
	return info
}

func addrText(a netip.Addr) string {
	if a.IsValid() {
		return a.String()
	}
	return ""
}

// haErr maps a controller error to an HTTP error.
func haErr(err error) error {
	if errors.Is(err, hactl.ErrNoController) {
		return problem(http.StatusServiceUnavailable, "ha.no_controller", "the HA controller is not running on this node (easydns-ha.service)")
	}
	return huma.Error502BadGateway(err.Error())
}

func (s *Server) registerHA() {
	tags := []string{"ha"}
	type roleOut struct{ Body HARoleInfo }
	type statusOut struct{ Body HAStatusBody }
	type swOut struct{ Body HASwitchoverResult }
	ctl := func() hactl.Control { return s.d.HA }

	huma.Register(s.api, huma.Operation{OperationID: "getHARole", Method: http.MethodGet, Path: "/ha/role", Tags: tags,
		Summary: "This node's role in its high-availability pair (public)",
		Description: "Needs no sign-in. A single node answers paired=false. On a pair the answer comes from the controller's published status; " +
			"a missing or stale status reads as role unknown (not active). The standby's web UI and API clients that store both node addresses use it to find the active node."},
		func(ctx context.Context, _ *struct{}) (*roleOut, error) {
			return &roleOut{Body: haRoleInfo(ctl())}, nil
		})
	huma.Register(s.api, huma.Operation{OperationID: "getHAStatus", Method: http.MethodGet, Path: "/ha/status", Tags: tags,
		Summary: "This node's high-availability status, with its view of the peer",
		Description: "Role, term and floating cost, data term, this node's OSPF reading (attached to the upstream router, DR, who holds the floating addresses, exclusive), eligibility, " +
			"the action in progress, health and failing units, the watchdog, alerts, heartbeats per path, replication position, maintenance mode and the last transition with its reason. " +
			"On the active node, pair is the pair deploy: whether the standby serves the DNS version in force (degraded, reason, since), the version deployed here and the standby's last rendering. " +
			"The standby serves the same answer read-only without a sign-in (it holds no secrets). Needs ha.read."},
		func(ctx context.Context, _ *struct{}) (*statusOut, error) {
			if _, err := haAuthorize(ctx, auth.PermHARead); err != nil {
				return nil, err
			}
			b := haStatusBody(ctx, ctl())
			if b.Paired && s.d.PairState != nil {
				if ps, err := s.d.PairState.PairState(ctx); err == nil {
					b.Pair = ps
				} else {
					s.d.Log.Warn("ha status: the pair deploy's state", "err", err)
				}
			}
			return &statusOut{Body: b}, nil
		})
	huma.Register(s.api, huma.Operation{OperationID: "switchoverHA", Method: http.MethodPost, Path: "/ha/switchover", Tags: tags,
		Summary: "Switch the pair over to the other node",
		Description: "Asks the controller for a planned switchover: this active node releases the floating DNS addresses and the API, and the standby takes over once it is eligible and exclusive. " +
			"Both nodes keep answering DNS on their own node addresses throughout; clients of a floating address see a gap of about 20 s. Allowed in maintenance mode. " +
			"Audited as ha.switchover. Needs ha.write (admin role; an API token of a service account with that role works the same way). While EasyManager owns this node, the owner and the core (its delegate) may switch over; every other HA write is the owner's alone."},
		func(ctx context.Context, _ *struct{}) (*swOut, error) {
			if _, err := haAuthorizeSwitchover(ctx); err != nil {
				return nil, err
			}
			res, err := ctl().Switchover(ctx)
			d := map[string]any{"accepted": res.Accepted, "reason": res.Reason}
			s.auditWrite(ctx, audit.Entry{Action: "ha.switchover", TargetType: "ha", Result: resultOf(err), Error: errText(err), Details: d})
			if err != nil {
				return nil, haErr(err)
			}
			return &swOut{Body: HASwitchoverResult{Accepted: res.Accepted, Reason: res.Reason}}, nil
		})
	huma.Register(s.api, huma.Operation{OperationID: "setHAMaintenance", Method: http.MethodPost, Path: "/ha/maintenance", Tags: tags,
		Summary:     "Turn maintenance mode on or off",
		Description: "In maintenance mode the controller makes no automatic failover decisions (the pair is being upgraded). Audited as ha.maintenance. Needs ha.write (admin role)."},
		func(ctx context.Context, in *struct{ Body HAMaintenanceInput }) (*statusOut, error) {
			if _, err := haAuthorize(ctx, auth.PermHAWrite); err != nil {
				return nil, err
			}
			st, err := ctl().Maintenance(ctx, in.Body.On)
			s.auditWrite(ctx, audit.Entry{Action: "ha.maintenance", TargetType: "ha", Result: resultOf(err), Error: errText(err), Details: map[string]any{"on": in.Body.On, "reason": in.Body.Reason}})
			if err != nil {
				return nil, haErr(err)
			}
			return &statusOut{Body: HAStatusBody{Paired: true, Status: st}}, nil
		})
	s.registerHAPage()
	s.registerHAPrerequisites()
}
