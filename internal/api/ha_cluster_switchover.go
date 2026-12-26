package api

// Switching any pair of the EasyCore cluster over from EasyDNS's HA diagram
// (POST /ha/cluster/switchover). The packet core is the hub: it owns the
// cluster, and while it owns this EasyDNS it owns its pair too. So:
//
//   - the owner (the core's owner token) asks for the dns pair: this node
//     switches its own pair, with the target checks, and audits who asked
//     on the core's side (the origin the core sends);
//   - a user asks for the dns pair of an EasyDNS no core owns: the same,
//     locally;
//   - a user asks for any other pair, or for the dns pair while a core owns
//     it: EasyDNS passes it on to the core over its link (the source's link
//     token, pinned TLS, the core pair's active node; POST
//     /link/cluster-switchover with a fresh nonce and the time), and the
//     core switches it (the dns pair through its owner token, so back here
//     as the first case).
//
// The user's ha.write is checked here, where the request starts; every hop
// is audited as ha.cluster_switchover. GET /ha/cluster says per pair whether
// this node can switch it (switch.available, with the reason when not).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/cluster"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
)

// switchoverCode is the problem code of every refused cluster switchover.
const switchoverCode = "ha.cluster_switchover"

// switchoverAction is its audit action.
const switchoverAction = "ha.cluster_switchover"

// clusterLiveFor is how old the core's cluster view may be for this node to
// count its link to the core as working.
const clusterLiveFor = 15 * time.Second

// Switch reasons of EasyDNS's own path.
const (
	switchCoreNotLinked   = "Packet Core Not Linked"
	switchCoreNotAnswer   = "Packet Core Not Answering"
	switchCoreTooOld      = "Packet Core Too Old To Switch"
	switchControllerStale = "HA Controller Not Answering"
	switchOwnerUnreadable = "Owner Record Unreadable"
)

// CoreSwitcher passes a cluster switchover on to the packet core
// (sources.Service.ClusterSwitchover).
type CoreSwitcher interface {
	ClusterSwitchover(ctx context.Context, pair, node, user, host string) (*sources.SwitchoverResult, error)
}

// SwitchOrigin is who asked for a switchover and where: the owner (the
// packet core) sends it; a user's request has its own.
type SwitchOrigin struct {
	Product string `json:"product" maxLength:"64" doc:"The product the request started on: EasyOpen5GS, EasyIMS or EasyDNS"`
	Host    string `json:"host" maxLength:"128" doc:"Its host name"`
	User    string `json:"user" maxLength:"128" doc:"The signed-in user who asked"`
	Via     string `json:"via,omitempty" required:"false" maxLength:"256" doc:"The path the request took before this hop"`
}

// ClusterSwitchoverInput is POST /ha/cluster/switchover.
type ClusterSwitchoverInput struct {
	Body struct {
		Pair string `json:"pair" enum:"core,ims,epdg,dns" doc:"The pair to switch over: core (the packet core), ims (EasyIMS), epdg or dns (this EasyDNS pair)"`
		Node string `json:"node" enum:"a,b" doc:"The node to make active: it must be the pair's standby, heard, eligible and caught up"`
		// Origin is the owner's word only.
		Origin *SwitchOrigin `json:"origin,omitempty" required:"false" doc:"The owning core only: who asked and where (kept in the audit log). Ignored on a user's request"`
	}
}

func switchErr(status int, format string, a ...any) *ProblemDetails {
	return problem(status, switchoverCode, fmt.Sprintf(format, a...))
}

func nodeWord(id string) string { return "Node " + strings.ToUpper(id) }

func hostName() string {
	h, _ := os.Hostname()
	return h
}

// coreSwitcher is the path to the core in use: Deps.CoreSwitch, else the
// sources; nil: none.
func (s *Server) coreSwitcher() CoreSwitcher {
	if s.d.CoreSwitch != nil {
		return s.d.CoreSwitch
	}
	if s.d.Sources != nil {
		return s.d.Sources
	}
	return nil
}

// ownerRecord is the owner of this node (nil: standalone).
func (s *Server) ownerRecord(ctx context.Context) (*owner.Record, error) {
	if s.d.Owner == nil {
		return nil, nil
	}
	return s.d.Owner.Current(ctx)
}

// peerNotReady is why the active node's peer cannot be made active ("" when
// it can), from the active node's own status.
func peerNotReady(st ha.Status, target string) string {
	p, n := st.Peer, nodeWord(target)
	switch {
	case st.Action != nil:
		return "an action is in progress on the active node (" + st.Action.Kind + "); try again"
	case p.Lost:
		return n + " is not heard by the active node: it cannot take over"
	case p.Role != ha.RoleStandby:
		r := string(p.Role)
		if r == "" {
			r = "unknown"
		}
		return n + " is " + r + ", not standby"
	case !p.Eligible:
		return n + " is not eligible to take over (health, routing or data)"
	case !p.CaughtUp:
		return n + " has not caught up with the active node's databases"
	}
	return ""
}

// switchLocal makes node of this EasyDNS pair active.
func (s *Server) switchLocal(ctx context.Context, node string) (*HASwitchoverResult, error) {
	mode, err := s.d.HA.Mode()
	if err != nil || !mode.Paired {
		return nil, switchErr(http.StatusConflict, "this EasyDNS is a single node: there is nothing to switch")
	}
	st, fresh, err := s.d.HA.ReadStatus()
	if err != nil || !fresh {
		return nil, switchErr(http.StatusServiceUnavailable, "this node's HA controller is not publishing its status")
	}
	self, peer := string(mode.Node.ID), string(mode.Node.Peer.ID)
	if st.Role != ha.RoleActive {
		return nil, switchErr(http.StatusServiceUnavailable, "this EasyDNS node (%s) is %s, not active: switch from the active node", nodeWord(self), st.Role)
	}
	if node == self {
		return &HASwitchoverResult{Accepted: false, Reason: "already active"}, nil
	}
	if node != peer {
		return nil, switchErr(http.StatusUnprocessableEntity, "the EasyDNS pair has no %s", nodeWord(node))
	}
	if why := peerNotReady(st, node); why != "" {
		return nil, switchErr(http.StatusConflict, "%s", why)
	}
	res, err := s.d.HA.Switchover(ctx)
	if err != nil {
		if errors.Is(err, hactl.ErrNoController) {
			return nil, switchErr(http.StatusServiceUnavailable, "the HA controller is not running on this node (easydns-ha.service)")
		}
		return nil, switchErr(http.StatusBadGateway, "the HA controller: %v", err)
	}
	if !res.Accepted {
		return nil, switchErr(http.StatusConflict, "the HA controller refused: %s", res.Reason)
	}
	return &HASwitchoverResult{Accepted: true, Reason: res.Reason}, nil
}

// switchViaCore passes the switchover on to the packet core.
func (s *Server) switchViaCore(ctx context.Context, pair, node, user string) (*HASwitchoverResult, error) {
	cs := s.coreSwitcher()
	if cs == nil {
		return nil, switchErr(http.StatusConflict, "this EasyDNS is not linked to a packet core: only the core switches the %s pair", pair)
	}
	res, err := cs.ClusterSwitchover(ctx, pair, node, user, hostName())
	if err == nil {
		return &HASwitchoverResult{Accepted: res.Accepted, Reason: res.Reason}, nil
	}
	if errors.Is(err, sources.ErrNoSource) {
		return nil, switchErr(http.StatusConflict, "this EasyDNS is not linked to a packet core: only the core switches the %s pair", pair)
	}
	var se *sources.Error
	if errors.As(err, &se) {
		if se.Status >= 400 && se.Status < 500 {
			return nil, switchErr(se.Status, "the packet core refused: %s", se.Detail)
		}
		return nil, switchErr(http.StatusBadGateway, "the packet core answered %d %s: %s", se.Status, se.Code, se.Detail)
	}
	return nil, switchErr(http.StatusBadGateway, "the packet core could not be reached: %v", err)
}

func (s *Server) registerClusterSwitchover() {
	type swOut struct{ Body HASwitchoverResult }
	huma.Register(s.api, huma.Operation{OperationID: "switchoverHACluster", Method: http.MethodPost, Path: "/ha/cluster/switchover", Tags: []string{"ha"},
		MaxBodyBytes: 4 << 10,
		Summary:      "Make a node of any pair of the cluster active",
		Description: "Switches the named pair (core, ims, epdg or dns) over so that the named node becomes active; the pair's active node checks that it is its standby, heard, " +
			"eligible and caught up. This EasyDNS switches its own pair itself when no packet core owns it, and when the owner asks (its owner token, with the origin " +
			"of the request: the owning core, or EasyManager); once EasyManager owns this node, the core (its delegate) may ask the same way, so Make Active works from every host's diagram; everything else goes to the packet core over the link (POST /link/cluster-switchover), which reaches every pair. GET /ha/cluster says per pair " +
			"whether this node can (switch.available). The node already active answers 200 with accepted false and the reason \"already active\"; any other refusal is a " +
			"problem with the code ha.cluster_switchover that says why. Audited as ha.cluster_switchover. Needs ha.write (admin role; while a core owns this node a local " +
			"administrator may still ask: the core decides)."},
		func(ctx context.Context, in *ClusterSwitchoverInput) (*swOut, error) {
			p, err := require(ctx, auth.PermHAWrite)
			if err != nil {
				return nil, err
			}
			b := in.Body
			d := map[string]any{"pair": b.Pair, "node": b.Node, "user": p.Username, "origin": "EasyDNS " + hostName()}
			var res *HASwitchoverResult
			rec, oerr := s.ownerRecord(ctx)
			// The core after EasyManager took this node over is the delegate: it may still ask for the switchover
			// (an operation, not configuration), so Make Active works on the core's and EasyIMS's diagrams too.
			var del *owner.Record
			if oerr == nil && rec != nil && !owner.IsOwner(rec, p) && s.d.Owner != nil {
				if del, oerr = s.d.Owner.Delegate(ctx); oerr != nil {
					del = nil
				}
			}
			switch {
			case oerr != nil:
				s.d.Log.Error("cluster switchover: reading the owner record", "err", oerr)
				err = switchErr(http.StatusInternalServerError, "reading this node's owner record failed; see the easydns-api log")
			case owner.IsOwner(rec, p) || owner.IsDelegate(del, p):
				d["hop"] = "owner"
				if owner.IsDelegate(del, p) {
					d["hop"] = "delegate"
				}
				if o := b.Origin; o != nil {
					d["user"], d["origin"], d["via"] = clip(o.User), strings.TrimSpace(clip(o.Product)+" "+clip(o.Host)), clip(o.Via)
				} else {
					d["user"], d["origin"] = "", rec.Name
					if del != nil {
						d["origin"] = del.Name
					}
				}
				if b.Pair != cluster.KindDNS {
					err = switchErr(http.StatusUnprocessableEntity, "the owner switches only this EasyDNS pair here (pair dns), not %s", b.Pair)
					break
				}
				res, err = s.switchLocal(ctx, b.Node)
			case b.Pair == cluster.KindDNS && rec == nil:
				d["hop"] = "local"
				res, err = s.switchLocal(ctx, b.Node)
			default:
				d["hop"] = "core link"
				res, err = s.switchViaCore(ctx, b.Pair, b.Node, p.Username)
			}
			if res != nil {
				d["accepted"], d["reason"] = res.Accepted, res.Reason
			}
			s.auditWrite(ctx, audit.Entry{Action: switchoverAction, TargetType: "ha", TargetID: b.Pair + "/" + b.Node, Result: resultOf(err), Error: errText(err), Details: d})
			if err != nil {
				return nil, err
			}
			return &swOut{Body: *res}, nil
		})
}

// clip keeps a caller's words printable and short (the input's limits).
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if len(s) > 256 {
		s = strings.ToValidUTF8(s[:256], "")
	}
	return s
}

// ------------------------------------------------------------ availability

// coreLink is why the core's model cannot be relied on for a switchover
// ("" when it was read live).
func coreLink(m *cluster.Model, at time.Time, err error, now time.Time) string {
	switch {
	case errors.Is(err, sources.ErrNoSource):
		return switchCoreNotLinked
	case err != nil || m == nil:
		return switchCoreNotAnswer
	case now.Sub(at) > clusterLiveFor:
		return switchCoreNotAnswer
	}
	return ""
}

// coreVerdict is the core's own verdict for kind in its model.
func coreVerdict(core *cluster.Model, kind string) cluster.Switch {
	if core != nil {
		for _, p := range core.Pairs {
			if p.Kind == kind {
				if !p.Switch.Available && p.Switch.Reason == "" {
					return cluster.NoSwitch(switchCoreTooOld)
				}
				return p.Switch
			}
		}
	}
	return cluster.NoSwitch(switchCoreTooOld)
}

// localSwitch is whether this node can switch its own pair (a pair no
// core owns).
func (s *Server) localSwitch() cluster.Switch {
	mode, err := s.d.HA.Mode()
	if err != nil || !mode.Paired {
		return cluster.NoSwitch(cluster.SwitchSingle)
	}
	st, fresh, err := s.d.HA.ReadStatus()
	if err != nil || !fresh {
		return cluster.NoSwitch(switchControllerStale)
	}
	if st.Role != ha.RoleActive {
		return cluster.NoSwitch(cluster.SwitchStandby)
	}
	return cluster.CanSwitch()
}

// annotateSwitch sets every pair's switch for this node: core is the core's
// model as read (nil: none), at when it was read, err why not; m is the
// model served.
func (s *Server) annotateSwitch(ctx context.Context, m *cluster.Model, core *cluster.Model, at time.Time, err error) {
	link := coreLink(core, at, err, time.Now())
	viaCore := func(kind string) cluster.Switch {
		if link != "" {
			return cluster.NoSwitch(link)
		}
		return coreVerdict(core, kind)
	}
	rec, oerr := s.ownerRecord(ctx)
	for i := range m.Pairs {
		p := &m.Pairs[i]
		switch {
		case p.Kind != cluster.KindDNS && p.State == "absent":
			p.Switch = cluster.NoSwitch(cluster.SwitchAbsent)
		case p.Kind != cluster.KindDNS:
			p.Switch = viaCore(p.Kind)
		case oerr != nil:
			p.Switch = cluster.NoSwitch(switchOwnerUnreadable)
		case rec != nil:
			p.Switch = viaCore(cluster.KindDNS)
		default:
			p.Switch = s.localSwitch()
		}
	}
}

// noSwitchHere marks every pair as not switchable from this node.
func noSwitchHere(m *cluster.Model, reason string) {
	for i := range m.Pairs {
		m.Pairs[i].Switch = cluster.NoSwitch(reason)
	}
}
