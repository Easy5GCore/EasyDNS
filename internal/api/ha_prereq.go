package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/network"
	"github.com/Easy5GCore/EasyDNS/internal/version"
)

// HAPrerequisite is one thing a node needs before it pairs.
type HAPrerequisite struct {
	Name   string `json:"name" enum:"not_paired,network,transit_adjacency,network_confirmed,certificate,agent" doc:"not_paired: the node is not in a pair yet; network: the network model has what a pair needs; transit_adjacency: OSPF is Full with the upstream router on the transit link; network_confirmed: no network change waits for confirmation; certificate: the node serves an HTTPS certificate (its fingerprint is the pairing's trust anchor); agent: the agent answers"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail" doc:"What holds, or what is missing and how to fix it"`
}

// HAPrereqOSPF is the transit link's OSPF adjacency.
type HAPrereqOSPF struct {
	Interface   string                 `json:"interface" doc:"The transit link (from the network model)"`
	UpstreamRID string                 `json:"upstream_rid,omitempty" required:"false" doc:"The upstream router asked for (upstream_rid)"`
	Full        bool                   `json:"full" doc:"A Full adjacency on the transit link (with the upstream router when one was asked for)"`
	Neighbors   []network.OSPFNeighbor `json:"neighbors" doc:"OSPF neighbors on the transit link"`
}

// HAPrerequisitesBody is GET /ha/prerequisites.
type HAPrerequisitesBody struct {
	Ready        bool                  `json:"ready" doc:"Every prerequisite holds: this node can be node a (POST /ha/pairing/session) or node b (POST /ha/pairing/offer) of a new pair"`
	Paired       bool                  `json:"paired"`
	Node         string                `json:"node,omitempty" required:"false" doc:"a or b when paired"`
	Version      string                `json:"version" doc:"This node's EasyDNS version: both nodes of a pair run the same"`
	Hostname     string                `json:"hostname"`
	Management   string                `json:"management" doc:"The address this request reached (the pairing's management address for this node)"`
	Fingerprint  string                `json:"fingerprint" doc:"SHA-256 fingerprint of this node's HTTPS certificate: node a's session takes node b's"`
	WireGuardKey string                `json:"wireguard_public_key,omitempty" required:"false" doc:"This node's WireGuard public key (made with the join code on node b; empty: none yet)"`
	Offer        *agentapi.HAOffer     `json:"offer,omitempty" required:"false" doc:"The open join code's state on this node (never the code)"`
	Network      network.PairNetwork   `json:"network" doc:"The network model in force, checked for a node of a pair"`
	OSPF         HAPrereqOSPF          `json:"ospf"`
	Pending      string                `json:"pending_network_change,omitempty" required:"false" doc:"The network change waiting for confirmation (keep or revert it first)"`
	Interfaces   []agentapi.HAHostLink `json:"interfaces" doc:"The host's interfaces with their IPv4 addresses"`
	Checks       []HAPrerequisite      `json:"checks"`
}

func (s *Server) registerHAPrerequisites() {
	huma.Register(s.api, huma.Operation{OperationID: "getHAPrerequisites", Method: http.MethodGet, Path: "/ha/prerequisites", Tags: []string{"ha"},
		Summary: "What this node has and lacks for a high-availability pair",
		Description: "Run it on both nodes before pairing (EasyOpen5GS does). Checks: not already paired; the network model in force has what a pair needs (the transit link with OSPF area 0 " +
			"and priority 0, the node loopback /32 on dummy-loopback announced into OSPF, the floating service /32s on their dummies announced into OSPF: set them with POST " +
			"/network/apply, for_pair=true); a Full OSPF adjacency on the transit link (with upstream_rid: with that router); no network change waiting for confirmation; an HTTPS " +
			"certificate (its fingerprint); the agent. Also this node's version, hostname, WireGuard key, open join code state and interfaces. The pairing session's own checks " +
			"(the walk of the OSPF database to the upstream router, the four addresses of each node) run at POST /ha/pairing/session. Needs ha.read."},
		func(ctx context.Context, in *struct {
			UpstreamRID string `query:"upstream_rid" maxLength:"15" doc:"The upstream router's OSPF router ID: the transit adjacency must be with it"`
		}) (*struct{ Body HAPrerequisitesBody }, error) {
			if _, err := haAuthorize(ctx, auth.PermHARead); err != nil {
				return nil, err
			}
			var rid netip.Addr
			if in.UpstreamRID != "" {
				a, err := netip.ParseAddr(in.UpstreamRID)
				if err != nil || !a.Is4() {
					return nil, problem(http.StatusUnprocessableEntity, "invalid", "upstream_rid: an IPv4 router ID",
						&huma.ErrorDetail{Location: "query.upstream_rid", Message: "an IPv4 router ID", Value: in.UpstreamRID})
				}
				rid = a
			}
			return &struct{ Body HAPrerequisitesBody }{Body: s.haPrerequisites(ctx, rid)}, nil
		})
}

func (s *Server) haPrerequisites(ctx context.Context, rid netip.Addr) HAPrerequisitesBody {
	host, _ := splitHostPort(requestHost(ctx))
	b := HAPrerequisitesBody{Version: version.Version, Management: host, Interfaces: []agentapi.HAHostLink{}, Checks: []HAPrerequisite{},
		Network: network.PairNetwork{Floating: []network.PairFloating{}, Problems: []string{}}, OSPF: HAPrereqOSPF{Neighbors: []network.OSPFNeighbor{}}}
	check := func(name string, ok bool, detail string) {
		b.Checks = append(b.Checks, HAPrerequisite{Name: name, OK: ok, Detail: detail})
	}
	if rid.IsValid() {
		b.OSPF.UpstreamRID = rid.String()
	}
	role := s.d.HA.Role()
	b.Paired, b.Node = role.Paired, role.Node
	if role.Paired {
		check("not_paired", false, fmt.Sprintf("this node is node %s of a pair already", role.Node))
	} else {
		check("not_paired", true, "a single node")
	}

	// The agent: the host's identity and interfaces, the open join code.
	if s.d.Agent == nil {
		check("agent", false, "the agent is not available")
	} else if n, err := s.d.Agent.HANode(ctx); err != nil {
		check("agent", false, "the agent did not answer: "+err.Error())
	} else {
		check("agent", true, "the agent answers")
		b.Hostname, b.WireGuardKey = n.Hostname, n.WireGuardKey
		if n.Interfaces != nil {
			b.Interfaces = n.Interfaces
		}
		if pr, err := s.d.Agent.HAPairing(ctx); err == nil && pr.Offer != nil {
			o := *pr.Offer
			o.Code = ""
			b.Offer = &o
		}
	}

	if s.d.TLS == nil {
		check("certificate", false, "this node serves no HTTPS certificate (http.insecure): pairing needs one")
	} else if ci, err := s.d.TLS.Info(); err != nil {
		check("certificate", false, "this node's certificate: "+err.Error())
	} else {
		b.Fingerprint = ci.Fingerprint
		check("certificate", true, "SHA-256 "+ci.Fingerprint)
	}

	if s.d.Network == nil {
		check("network", false, "the network service is not available")
		check("network_confirmed", false, "the network service is not available")
		check("transit_adjacency", false, "the network service is not available")
		return s.prereqReady(b)
	}
	if pn, err := s.d.Network.PairNetwork(ctx); err != nil {
		check("network", false, "the network model could not be read: "+err.Error())
	} else {
		b.Network = pn
		if len(pn.Problems) == 0 {
			check("network", true, fmt.Sprintf("transit %s (area %s, priority %d), node loopback %s, %d floating address(es), all announced into OSPF",
				pn.TransitInterface, pn.Area, pn.Priority, pn.Loopback, len(pn.Floating)))
		} else {
			check("network", false, strings.Join(pn.Problems, "; "))
		}
	}
	if id, err := s.d.Network.PendingChange(ctx); err != nil {
		check("network_confirmed", false, "the network state could not be read: "+err.Error())
	} else if id != "" {
		b.Pending = id
		check("network_confirmed", false, "network change "+id+" waits for confirmation: keep or revert it first")
	} else {
		check("network_confirmed", true, "no network change waits for confirmation")
	}
	b.OSPF.Interface = b.Network.TransitInterface
	switch st, err := s.d.Network.CachedRoutingStatus(ctx, 5*time.Second); {
	case b.OSPF.Interface == "":
		check("transit_adjacency", false, "no transit link runs OSPF")
	case err != nil:
		check("transit_adjacency", false, "OSPF's state could not be read: "+err.Error())
	case st.OSPF == nil:
		check("transit_adjacency", false, "OSPF is not running")
	default:
		for _, nb := range st.OSPF.Neighbors {
			if nb.IPv6 || (nb.Interface != b.OSPF.Interface && !strings.HasPrefix(nb.Interface, b.OSPF.Interface+":")) {
				continue
			}
			b.OSPF.Neighbors = append(b.OSPF.Neighbors, nb)
			full := strings.HasPrefix(nb.State, "Full")
			if full && (!rid.IsValid() || nb.RouterID == rid.String()) {
				b.OSPF.Full = true
			}
		}
		switch {
		case b.OSPF.Full && rid.IsValid():
			check("transit_adjacency", true, "OSPF is Full with the upstream router "+rid.String()+" on "+b.OSPF.Interface)
		case b.OSPF.Full:
			check("transit_adjacency", true, "OSPF is Full on "+b.OSPF.Interface+" (give upstream_rid to check the upstream router itself)")
		case rid.IsValid():
			check("transit_adjacency", false, "no Full OSPF adjacency with the upstream router "+rid.String()+" on "+b.OSPF.Interface)
		default:
			check("transit_adjacency", false, "no Full OSPF adjacency on "+b.OSPF.Interface)
		}
	}
	return s.prereqReady(b)
}

func (s *Server) prereqReady(b HAPrerequisitesBody) HAPrerequisitesBody {
	b.Ready = true
	for _, c := range b.Checks {
		if !c.OK {
			b.Ready = false
		}
	}
	return b
}
