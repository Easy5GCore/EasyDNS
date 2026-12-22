package network

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// PairNetwork is what a network model gives a node of an EasyDNS HA pair:
// the transit link with OSPF (area 0, priority 0: the upstream router is the
// DR), the node loopback /32 on dummy-loopback announced into OSPF (ns1 on
// node a, ns2 on node b), and the floating DNS service /32s on their dummies,
// announced into OSPF (the active node holds them). Problems lists what is
// missing or wrong; empty: the model is ready for a pair.
type PairNetwork struct {
	TransitInterface string `json:"transit_interface" doc:"The transit link that runs OSPF (empty: none)"`
	TransitAddress   string `json:"transit_address" doc:"Its static IPv4 address (the node's transit address and OSPF router ID)"`
	Area             string `json:"area" doc:"Its OSPF area"`
	Priority         int    `json:"priority" doc:"Its OSPF router priority"`
	Loopback         string `json:"loopback" doc:"The node loopback /32 on dummy-loopback (empty: none)"`
	// LoopbackAnnounced: an OSPF announcement of the loopback.
	LoopbackAnnounced bool           `json:"loopback_announced" doc:"The node loopback is announced into OSPF"`
	Floating          []PairFloating `json:"floating" doc:"The floating service addresses: the IPv4 /32s on the other dummies"`
	Problems          []string       `json:"problems" doc:"What the model lacks for a node of a pair"`
}

// PairFloating is one floating service address.
type PairFloating struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Announced bool   `json:"announced" doc:"Announced into OSPF (the active node announces it)"`
}

// isArea0 reports whether an area as entered is the backbone.
func isArea0(a string) bool {
	a = strings.TrimSpace(a)
	if a == "0" || a == "0.0.0.0" {
		return true
	}
	n, err := strconv.ParseUint(a, 10, 32)
	return err == nil && n == 0
}

// announcedOSPF reports whether prefix is announced into OSPF.
func announcedOSPF(r *Routing, prefix string) bool {
	if r == nil {
		return false
	}
	for _, a := range r.Advertise {
		if a.Prefix == prefix && slices.Contains(a.Via, ProtoOSPF) {
			return true
		}
	}
	return false
}

// PairNetworkOf checks m (as the node runs it: on a node of a pair,
// HA.Identity of the replicated model) for a node of a pair.
func PairNetworkOf(m Model) PairNetwork {
	out := PairNetwork{Floating: []PairFloating{}, Problems: []string{}}
	bad := func(f string, a ...any) { out.Problems = append(out.Problems, fmt.Sprintf(f, a...)) }
	r := m.Routing
	switch {
	case r == nil:
		bad("routing is off: a node of a pair runs OSPF on its transit link (area 0, priority 0) toward the upstream router")
	case r.OSPF == nil:
		bad("OSPF is off: a node of a pair runs OSPF on its transit link (area 0, priority 0) toward the upstream router")
	default:
		var transits []Transit
		for _, t := range r.Transits {
			if t.OSPF != nil {
				transits = append(transits, t)
			}
		}
		if len(transits) == 0 {
			bad("no transit link runs OSPF: a node of a pair needs one (area 0, priority 0) toward the upstream router")
		}
		for i, t := range transits {
			if i == 0 {
				out.TransitInterface, out.Area, out.Priority = t.Interface, t.OSPF.Area, t.OSPF.Priority
			}
			if !isArea0(t.OSPF.Area) {
				bad("transit %s: OSPF area %s: a pair's transit link is in area 0", t.Interface, t.OSPF.Area)
			}
			if t.OSPF.Priority != 0 {
				bad("transit %s: OSPF priority %d: a node of a pair stays out of the DR election (priority 0; the upstream router is the DR)", t.Interface, t.OSPF.Priority)
			}
			f := m.Find(t.Interface)
			addr := ""
			if f != nil {
				for _, a := range f.Addresses {
					if p, err := netip.ParsePrefix(a); err == nil && p.Addr().Is4() {
						addr = p.Addr().String()
						break
					}
				}
			}
			if addr == "" {
				bad("transit %s: a static IPv4 address is needed (the node's transit address and OSPF router ID)", t.Interface)
			} else if i == 0 {
				out.TransitAddress = addr
			}
		}
		if len(transits) > 1 {
			bad("%d transit links run OSPF: a node of a pair has one transit link (the HA controller reads the upstream router on it)", len(transits))
		}
	}
	lo := m.Find(HALoopbackInterface)
	switch {
	case lo == nil:
		bad("no node loopback: add the dummy interface %s with this node's /32 (ns1 on node a, ns2 on node b), announced into OSPF", HALoopbackInterface)
	case lo.Kind != KindDummy:
		bad("%s must be a dummy interface (the node loopback)", HALoopbackInterface)
	default:
		var v4 []string
		for _, a := range lo.Addresses {
			if p, err := netip.ParsePrefix(a); err == nil && p.Addr().Is4() && p.Bits() == 32 {
				v4 = append(v4, a)
			} else {
				bad("%s: %s: the node loopback carries one IPv4 /32 only", HALoopbackInterface, a)
			}
		}
		switch len(v4) {
		case 0:
			bad("%s has no IPv4 /32: give it this node's address (ns1 on node a, ns2 on node b)", HALoopbackInterface)
		case 1:
			out.Loopback = v4[0]
			out.LoopbackAnnounced = announcedOSPF(r, v4[0])
			if !out.LoopbackAnnounced {
				bad("the node loopback %s is not announced into OSPF: announce it (service-address via ospf)", v4[0])
			}
		default:
			bad("%s has %d IPv4 /32s: the node loopback is one address", HALoopbackInterface, len(v4))
		}
		if !lo.Enabled {
			bad("%s is disabled: the node loopback must be up", HALoopbackInterface)
		}
	}
	for _, f := range m.Interfaces {
		if f.Kind != KindDummy || f.Name == HALoopbackInterface {
			continue
		}
		for _, a := range f.Addresses {
			p, err := netip.ParsePrefix(a)
			if err != nil {
				continue
			}
			if !p.Addr().Is4() || p.Bits() != 32 {
				bad("%s: %s: only IPv4 /32 service addresses float between the nodes (this one would be on both)", f.Name, a)
				continue
			}
			ann := announcedOSPF(r, a)
			out.Floating = append(out.Floating, PairFloating{Interface: f.Name, Address: a, Announced: ann})
			if !ann {
				bad("the floating address %s on %s is not announced into OSPF: the active node announces it", a, f.Name)
			}
		}
	}
	if len(out.Floating) == 0 {
		bad("no floating service address: put the DNS service /32s (for example on dummy-dns-auth and dummy-dns-rec) on dummies, announced into OSPF")
	}
	return out
}

// PairNetwork checks the network model in force for a node of a pair, as
// this node runs it (on a node of a pair: its identity applied).
func (s *Service) PairNetwork(ctx context.Context) (PairNetwork, error) {
	m, err := s.Current(ctx)
	if err != nil {
		return PairNetwork{}, err
	}
	h, err := s.ha()
	if err != nil {
		return PairNetwork{}, err
	}
	if h != nil {
		m = h.Identity(m)
	}
	return PairNetworkOf(m), nil
}
