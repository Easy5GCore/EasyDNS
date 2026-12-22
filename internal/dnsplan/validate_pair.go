package dnsplan

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// Checks of an HA pair's constructs (node.go).

// pairNS reports whether the pair's name servers serve zone z: a primary
// zone on a node of a pair with name servers.
func (c *checker) pairNS(z *Zone) bool {
	return c.node.Paired() && len(c.p.Server.NameServers) > 0 && z.Type == ZonePrimary
}

// isPairName reports whether name is one of the pair's name servers.
func (c *checker) isPairName(name string) bool {
	return slices.ContainsFunc(c.p.Server.NameServers, func(ns NameServer) bool { return strings.EqualFold(ns.Name, name) })
}

// listenerNode checks a listener's address against the node's own
// addresses.
func (c *checker) listenerNode(f string, l Listener, a netip.Addr) {
	n := c.node
	if !n.Paired() {
		return
	}
	other := map[string]string{NodeA: NodeB, NodeB: NodeA}
	switch {
	case a == n.Link || a == n.PeerLink:
		c.err(f+".address", "%s is an HA link address: EasyDNS listens there on its own, for the zone transfers between the nodes.", a)
	case a == n.Loopback || a == n.PeerLoopback:
		id := n.Self
		if a == n.PeerLoopback {
			id = other[n.Self]
		}
		switch {
		case l.Node == NodeFloating:
			c.err(f+".node", "%s is node %s's loopback: it never floats. Use the node-loopback listener (or node %s only).", a, id, id)
		case (l.Node == NodeA || l.Node == NodeB) && l.Node != id:
			c.err(f+".address", "%s is node %s's loopback, not node %s's.", a, id, l.Node)
		}
	}
}

// nameServers checks server.name_servers.
func (c *checker) nameServers() {
	list := c.p.Server.NameServers
	if len(list) == 0 {
		if c.node.Paired() {
			c.warn("server.name_servers", "Name the pair's name servers (ns1 on node a, ns2 on node b): every zone then lists both, each at its node's loopback, and a failover never leaves a zone without a name server that answers.")
		}
		return
	}
	if !c.node.Paired() {
		c.err("server.name_servers", "This server is not part of an HA pair: the pair's name servers are not rendered. Remove them and give each zone its own NS records.")
	}
	seen := map[string]bool{}
	nodes := map[string]bool{}
	for i, ns := range list {
		f := fmt.Sprintf("server.name_servers[%d]", i)
		name := strings.ToLower(ns.Name)
		valid := fqdnProblem(ns.Name) == "" && ns.Name != "."
		switch {
		case !valid:
			c.err(f+".name", "%q is not a fully qualified name ending with a dot (\"ns1.example.net.\").", ns.Name)
		case !isHostname(ns.Name, false):
			c.err(f+".name", "%s is not a host name (letters, digits and hyphens): BIND's check-names refuses it as an NS target.", ns.Name)
		}
		if ns.Node != NodeA && ns.Node != NodeB {
			c.err(f+".node", "The node is a or b.")
		} else {
			nodes[ns.Node] = true
		}
		if k := name + " " + ns.Node; seen[k] {
			c.err(f+".name", "%s is listed twice for node %s.", ns.Name, ns.Node)
		} else {
			seen[k] = true
		}
		if !valid {
			continue
		}
		apexOf, inPrimary := "", false
		for j := range c.p.Zones {
			z := &c.p.Zones[j]
			if z.Type != ZonePrimary {
				continue
			}
			if strings.EqualFold(name, absName("@", z.Name)) {
				apexOf = z.Name
			} else if inZone(name, z.Name) {
				inPrimary = true
			}
		}
		switch {
		case apexOf != "":
			c.err(f+".name", "%s is the apex of zone %s: a name server's name is a host inside a zone (\"ns1.%s.\"), whose address EasyDNS sets.", ns.Name, apexOf, apexOf)
		case !inPrimary && c.node.Paired():
			c.warn(f+".name", "%s is in no primary zone of this plan: publish its address (node %s's loopback) where that zone is served.", ns.Name, ns.Node)
		}
	}
	if c.node.Paired() {
		if !nodes[NodeA] {
			c.warn("server.name_servers", "No name server runs on node a: list one (ns1). Every zone's SOA names node a's first name server as the zone's primary.")
		}
		if !nodes[NodeB] {
			c.warn("server.name_servers", "No name server runs on node b: while node a is down, no name server of the zones answers.")
		}
	}
}

// pairServer checks server options a pair depends on.
func (c *checker) pairServer() {
	if !c.node.Paired() {
		return
	}
	for i, o := range c.p.Server.Extra {
		if o.Name == "automatic-interface-scan" && strings.TrimSpace(o.Value) == "no" {
			c.warn(fmt.Sprintf("server.extra[%d]", i), "In an HA pair named must notice the floating addresses arriving at a promotion: with automatic-interface-scan off it finds them only at the next interface-interval rescan (or rndc reconfig).")
		}
	}
}

// pairZones checks the zones against the pair: the name servers' own
// address records, and zones whose name servers only float.
func (c *checker) pairZones() {
	if !c.node.Paired() {
		return
	}
	nsIndex := map[string]int{}
	for i, ns := range c.p.Server.NameServers {
		if _, ok := nsIndex[strings.ToLower(ns.Name)]; !ok {
			nsIndex[strings.ToLower(ns.Name)] = i
		}
	}
	floating := map[string]bool{}
	for _, l := range Floating(*c.p) {
		if a, err := netip.ParseAddr(l.Address); err == nil {
			floating[a.String()] = true
		}
	}
	for i := range c.p.Zones {
		z := &c.p.Zones[i]
		if z.Type != ZonePrimary {
			continue
		}
		f := fmt.Sprintf("zones[%d]", i)
		for j, s := range z.Records {
			if ownerProblem(s.Owner, z.Name) != "" {
				continue
			}
			k, ok := nsIndex[strings.ToLower(absName(s.Owner, z.Name))]
			if !ok {
				continue
			}
			sf := fmt.Sprintf("%s.records[%d]", f, j)
			switch s.Type {
			case "A", "AAAA":
				c.warn(sf, "%s is a name server of the pair (server.name_servers[%d]): its address is its node's loopback, which replaces this set.", absName(s.Owner, z.Name), k)
			case "CNAME":
				c.err(sf, "%s is a name server of the pair (server.name_servers[%d]): it can't be a CNAME.", absName(s.Owner, z.Name), k)
			}
		}
		if len(c.p.Server.NameServers) > 0 || len(floating) == 0 {
			continue
		}
		for j, s := range z.Records {
			if s.Owner != "@" || s.Type != "NS" || len(s.Data) == 0 {
				continue
			}
			var addrs []string
			known := true
			for _, d := range s.Data {
				as := c.addressesOf(strings.TrimSpace(d))
				if len(as) == 0 {
					known = false
					break
				}
				addrs = append(addrs, as...)
			}
			if known && !slices.ContainsFunc(addrs, func(a string) bool { return !floating[a] }) {
				slices.Sort(addrs)
				c.err(fmt.Sprintf("%s.records[%d]", f, j), "In an HA pair only the active node holds %s: this zone's name servers resolve to floating addresses only, so it goes unanswered during a failover. Name the pair's name servers (server.name_servers) or point NS at the nodes' loopbacks.", strings.Join(slices.Compact(addrs), ", "))
			}
		}
	}
}

// addressesOf are the A and AAAA data of name in the deepest primary zone
// of the plan that holds it (none when no zone does).
func (c *checker) addressesOf(name string) []string {
	var best *Zone
	for i := range c.p.Zones {
		z := &c.p.Zones[i]
		if z.Type == ZonePrimary && inZone(name, z.Name) && (best == nil || len(z.Name) > len(best.Name)) {
			best = z
		}
	}
	if best == nil {
		return nil
	}
	o := strings.ToLower(relName(strings.ToLower(name), best.Name))
	var out []string
	for _, s := range best.Records {
		if strings.ToLower(s.Owner) != o || (s.Type != "A" && s.Type != "AAAA") {
			continue
		}
		for _, d := range s.Data {
			if a, err := netip.ParseAddr(strings.TrimSpace(d)); err == nil {
				out = append(out, a.String())
			}
		}
	}
	return out
}
