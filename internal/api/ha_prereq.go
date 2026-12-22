package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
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
	Name string `json:"name" enum:"not_paired,network,transit_adjacency,network_confirmed,certificate,agent,transit_interface,version" doc:"not_paired: the node is not in a pair yet; network: the network model has what a pair needs; transit_adjacency: OSPF is Full with the upstream router on the transit link; network_confirmed: no network change waits for confirmation; certificate: the node serves an HTTPS certificate (its fingerprint is the pairing's trust anchor); agent: the agent answers; transit_interface: the host has the interface the pair's transit link uses (node b joins on the same interface name as node a); version: this node runs the version the other node runs"`
	OK   bool   `json:"ok"`
	// NeededFor says which readiness the check counts toward.
	NeededFor []string `json:"needed_for" doc:"pair: node a needs it to make the pair (ready_to_pair); join: node b needs it to join one (ready_to_join)"`
	Detail    string   `json:"detail" doc:"What holds, or what is missing and how to fix it"`
}

// The checks each side of a pairing needs: node a makes the pair from its
// network model; node b joins with no network of its own (the join brings
// its transit address up and its model is replicated).
var (
	prereqForPair = []string{"not_paired", "agent", "certificate", "network", "network_confirmed", "transit_adjacency", "version"}
	prereqForJoin = []string{"not_paired", "agent", "certificate", "transit_interface", "network_confirmed", "version"}
)

// HAPrereqOSPF is the transit link's OSPF adjacency.
type HAPrereqOSPF struct {
	Interface   string                 `json:"interface" doc:"The transit link (from the network model)"`
	UpstreamRID string                 `json:"upstream_rid,omitempty" required:"false" doc:"The upstream router asked for (upstream_rid)"`
	Full        bool                   `json:"full" doc:"A Full adjacency on the transit link (with the upstream router when one was asked for)"`
	Neighbors   []network.OSPFNeighbor `json:"neighbors" doc:"OSPF neighbors on the transit link"`
}

// HAPrerequisitesBody is GET /ha/prerequisites.
type HAPrerequisitesBody struct {
	ReadyToPair  bool                  `json:"ready_to_pair" doc:"Every check node a needs holds (needed_for pair): this node can make a pair (POST /ha/pairing/session)"`
	ReadyToJoin  bool                  `json:"ready_to_join" doc:"Every check node b needs holds (needed_for join): this node can join a pair (POST /ha/pairing/offer); it needs no network model of its own"`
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
			"certificate (its fingerprint); the agent; the transit interface on the host (with transit_interface: that one); the version (with version: the same). Two answers: ready_to_pair " +
			"(node a: the network model's checks) and ready_to_join (node b, which joins with no network of its own: agent, certificate, not paired, the transit interface, no pending " +
			"network change, version); each check's needed_for says which it counts toward. Also this node's version, hostname, WireGuard key, open join code state and interfaces. " +
			"The pairing session's own checks (the walk of the OSPF database to the upstream router, the four addresses of each node, the owners) run at POST /ha/pairing/session. Needs ha.read."},
		func(ctx context.Context, in *struct {
			UpstreamRID      string `query:"upstream_rid" maxLength:"15" doc:"The upstream router's OSPF router ID: the transit adjacency must be with it"`
			TransitInterface string `query:"transit_interface" maxLength:"15" doc:"On node b: node a's transit interface (GET /ha/prerequisites network.transit_interface there); this host must have one of that name"`
			Version          string `query:"version" maxLength:"64" doc:"The other node's EasyDNS version: this node must run the same"`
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
			return &struct{ Body HAPrerequisitesBody }{Body: s.haPrerequisites(ctx, prereqInput{rid: rid, transit: in.TransitInterface, version: in.Version})}, nil
		})
}

type prereqInput struct {
	rid              netip.Addr
	transit, version string
}

func (s *Server) haPrerequisites(ctx context.Context, in prereqInput) HAPrerequisitesBody {
	rid := in.rid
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

	switch {
	case in.version == "":
		check("version", true, "EasyDNS "+version.Version+" (give version to compare: both nodes of a pair run the same; the pairing session compares them)")
	case in.version == version.Version:
		check("version", true, "both nodes run "+version.Version)
	default:
		check("version", false, fmt.Sprintf("this node runs %s, the other node %s: install the same version on both", version.Version, in.version))
	}

	if s.d.Network == nil {
		check("network", false, "the network service is not available")
		check("network_confirmed", false, "the network service is not available")
		check("transit_adjacency", false, "the network service is not available")
		s.prereqTransit(&b, in.transit, agentOK(b))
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
	s.prereqTransit(&b, in.transit, agentOK(b))
	return s.prereqReady(b)
}

func agentOK(b HAPrerequisitesBody) bool {
	for _, c := range b.Checks {
		if c.Name == "agent" {
			return c.OK
		}
	}
	return false
}

// prereqTransit checks the host has the pair's transit interface: the one
// named (node a's), else the network model's, else any interface besides
// the management one (node b's pairing session checks the name).
func (s *Server) prereqTransit(b *HAPrerequisitesBody, named string, agent bool) {
	add := func(ok bool, detail string) {
		b.Checks = append(b.Checks, HAPrerequisite{Name: "transit_interface", OK: ok, Detail: detail})
	}
	if !agent {
		add(false, "the agent did not answer: the host's interfaces are unknown")
		return
	}
	has := func(name string) bool {
		for _, l := range b.Interfaces {
			if l.Name == name {
				return true
			}
		}
		return false
	}
	want := named
	if want == "" {
		want = b.Network.TransitInterface
	}
	if want != "" {
		if has(want) {
			add(true, want+" is on this host")
		} else {
			add(false, "this host has no interface "+want+": the pair uses the same interface names on both nodes")
		}
		return
	}
	var cands []string
	for _, l := range b.Interfaces {
		if l.Name == "lo" || slices.Contains(l.Addresses, b.Management) {
			continue
		}
		cands = append(cands, l.Name)
	}
	if len(cands) == 0 {
		add(false, "this host has no interface besides the management one: the transit link needs its own")
		return
	}
	add(true, "candidates: "+strings.Join(cands, ", ")+" (give transit_interface, node a's transit link, to check the name; the pairing session checks it)")
}

func (s *Server) prereqReady(b HAPrerequisitesBody) HAPrerequisitesBody {
	ok := map[string]bool{}
	for i, c := range b.Checks {
		ok[c.Name] = c.OK
		b.Checks[i].NeededFor = []string{}
		if slices.Contains(prereqForPair, c.Name) {
			b.Checks[i].NeededFor = append(b.Checks[i].NeededFor, "pair")
		}
		if slices.Contains(prereqForJoin, c.Name) {
			b.Checks[i].NeededFor = append(b.Checks[i].NeededFor, "join")
		}
	}
	all := func(names []string) bool {
		for _, n := range names {
			if !ok[n] {
				return false
			}
		}
		return true
	}
	b.ReadyToPair, b.ReadyToJoin = all(prereqForPair), all(prereqForJoin)
	return b
}
