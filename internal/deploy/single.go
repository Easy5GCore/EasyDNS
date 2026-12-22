package deploy

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// HasPairParts reports whether pl holds what only a node of an HA pair
// renders: a listener with a node role other than floating (a, b, the node
// loopback) or the pair's name servers. A standalone server refuses them
// (dnsplan.ValidateNode).
func HasPairParts(pl dnsplan.Plan) bool {
	if len(pl.Server.NameServers) > 0 {
		return true
	}
	for _, l := range pl.Server.Listeners {
		if l.Node != "" && l.Node != dnsplan.NodeFloating {
			return true
		}
	}
	return false
}

// SingleNodePlan converts a pair's plan for one of its nodes that is a
// single node now (after a dissolve): self is the node's id in the pair
// that ended (a or b) and loopback its own loopback address. The node
// loopback listener becomes a listener on that address (no node role); the
// other node's listeners go; this node's lose their node role; floating
// ones stay (a single node holds its service addresses); the pair's name
// servers go. A listener that would repeat another (same address and port)
// goes too. notes say what changed, for the version's summary. pl is not
// changed.
func SingleNodePlan(pl dnsplan.Plan, self, loopback string) (dnsplan.Plan, []string) {
	out := clonePlan(pl)
	notes := []string{}
	ls := make([]dnsplan.Listener, 0, len(out.Server.Listeners))
	seen := map[string]bool{}
	keep := func(l dnsplan.Listener) {
		k := l.Address + "#" + strconv.Itoa(l.Port)
		if l.Node == "" && seen[k] {
			notes = append(notes, fmt.Sprintf("listener %s repeated another: removed", l.Address))
			return
		}
		if l.Node == "" {
			seen[k] = true
		}
		ls = append(ls, l)
	}
	for _, l := range out.Server.Listeners {
		switch l.Node {
		case "", dnsplan.NodeFloating:
			keep(l)
		case dnsplan.NodeLoopback:
			if loopback == "" {
				notes = append(notes, "the node loopback listener was removed (this node's loopback address is unknown)")
				continue
			}
			l.Node, l.Address = "", loopback
			notes = append(notes, "the node loopback listener is "+loopback+", this node's loopback")
			keep(l)
		case self:
			l.Node = ""
			notes = append(notes, fmt.Sprintf("listener %s (node %s only) stays, for the single node", l.Address, self))
			keep(l)
		default:
			notes = append(notes, fmt.Sprintf("listener %s of node %s (the other node) was removed", l.Address, l.Node))
		}
	}
	out.Server.Listeners = ls
	if n := len(out.Server.NameServers); n > 0 {
		notes = append(notes, keepNameServers(&out, self, loopback)...)
		out.Server.NameServers = nil
		notes = append(notes, fmt.Sprintf("the pair's %d name server(s) were removed", n))
	}
	return out, notes
}

// keepNameServers writes into pl's primary zones what the pair's name
// servers gave them and the single node still serves: this node's name
// servers in every apex NS set, and an address record at its loopback for
// each of them inside a zone (the zones' own NS records may name them).
// The other node's names leave the apex NS sets. Each zone's SOA keeps its
// own MNAME.
func keepNameServers(pl *dnsplan.Plan, self, loopback string) []string {
	var mine []string
	theirs := map[string]bool{}
	for _, ns := range pl.Server.NameServers {
		name := strings.ToLower(ns.Name)
		if ns.Node == self {
			if !slices.Contains(mine, name) {
				mine = append(mine, name)
			}
		} else {
			theirs[name] = true
		}
	}
	for _, name := range mine {
		delete(theirs, name)
	}
	addr, _ := netip.ParseAddr(loopback)
	var notes []string
	for i := range pl.Zones {
		z := &pl.Zones[i]
		if z.Type != dnsplan.ZonePrimary {
			continue
		}
		apexName := strings.ToLower(z.Name) + "."
		if z.Name == "." {
			apexName = "."
		}
		glue := map[string]bool{} // owners of this node's names inside the zone
		for _, name := range mine {
			if o, ok := ownerIn(name, z.Name); ok && o != "@" && addr.IsValid() {
				glue[o] = true
			}
		}
		recs := make([]dnsplan.RRSet, 0, len(z.Records)+len(mine)+1)
		apex, global := false, false
		covered := map[string]bool{}
		for _, r := range z.Records {
			o := strings.ToLower(r.Owner)
			if (r.Type == "A" || r.Type == "AAAA") && glue[o] {
				continue // replaced by the address at this node's loopback, as the pair served it
			}
			if (o == "@" || o == apexName) && r.Type == "NS" {
				data := make([]string, 0, len(r.Data)+len(mine))
				for _, d := range r.Data {
					if !theirs[strings.ToLower(strings.TrimSpace(d))] {
						data = append(data, d)
					}
				}
				for _, name := range mine {
					if !slices.ContainsFunc(data, func(d string) bool { return strings.EqualFold(strings.TrimSpace(d), name) }) {
						data = append(data, name)
					}
				}
				if len(data) == 0 {
					continue
				}
				r.Data = data
				apex = true
				if r.Scope == dnsplan.ScopeHostLocal {
					for _, v := range r.Views {
						covered[v] = true
					}
				} else {
					global = true
				}
			}
			recs = append(recs, r)
		}
		switch {
		case len(mine) == 0:
		case !apex:
			recs = append(recs, dnsplan.RRSet{Owner: "@", Type: "NS", Data: slices.Clone(mine)})
		case !global:
			var missing []string
			for _, v := range z.Views {
				if !covered[v] {
					missing = append(missing, v)
				}
			}
			if len(missing) > 0 {
				recs = append(recs, dnsplan.RRSet{Owner: "@", Type: "NS", Data: slices.Clone(mine), Scope: dnsplan.ScopeHostLocal, Views: missing})
			}
		}
		for _, name := range mine {
			o, ok := ownerIn(name, z.Name)
			if !ok || !glue[o] {
				continue
			}
			typ := "A"
			if addr.Is6() {
				typ = "AAAA"
			}
			recs = append(recs, dnsplan.RRSet{Owner: o, Type: typ, Data: []string{addr.String()}})
			notes = append(notes, fmt.Sprintf("%s keeps %s %s %s (this node's name server)", z.Name, o, typ, addr))
		}
		z.Records = recs
	}
	if len(mine) > 0 {
		notes = append(notes, fmt.Sprintf("the primary zones' NS sets list %s", strings.Join(mine, ", ")))
	}
	return notes
}

// ownerIn is the owner of the fully qualified name in zone ("@" at the
// apex), when the name lies at or below it.
func ownerIn(name, zone string) (string, bool) {
	name = strings.ToLower(name)
	if zone == "." {
		if name == "." {
			return "@", true
		}
		return strings.TrimSuffix(name, "."), strings.HasSuffix(name, ".")
	}
	z := strings.ToLower(zone) + "."
	switch {
	case name == z:
		return "@", true
	case strings.HasSuffix(name, "."+z):
		return strings.TrimSuffix(name, "."+z), true
	}
	return "", false
}
