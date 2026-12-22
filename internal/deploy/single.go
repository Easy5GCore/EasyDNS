package deploy

import (
	"fmt"
	"strconv"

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
		out.Server.NameServers = nil
		notes = append(notes, fmt.Sprintf("the pair's %d name server(s) were removed", n))
	}
	return out, notes
}
