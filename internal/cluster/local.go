package cluster

import "time"

// LocalNode is one node of this EasyDNS pair, as its own HA identity gives it.
type LocalNode struct {
	ID         string
	Hostname   string
	Management string
	Transit    string // host part only
	Loopback   string // its name server address
	Link       string // its address inside the pair link (ha0)
	NSName     string // the name server it serves (empty: not known here)
	Version    string
}

// Local is what this node knows about its own pair: its HA controller's
// status, its HA identity and its service addresses.
type Local struct {
	Now    time.Time
	Paired bool
	// Self is this node's id (a on a single node).
	Self  string
	Nodes []LocalNode
	// SelfRole and PeerRole are the roles the controller reports ("" is
	// unknown); PeerLost: neither heartbeat path hears the peer.
	SelfRole, PeerRole string
	PeerLost           bool
	// PeerSeenLink and PeerSeenMgmt are when the peer was last heard on
	// each path (zero: never).
	PeerSeenLink, PeerSeenMgmt time.Time
	// LinkUp is the pair link's state when known.
	LinkUp *bool
	// Degraded and Reason are the pair deploy's verdict (or the status'
	// own problem), when it gives one.
	Degraded bool
	Reason   string
	// Auth and Recursive are the service addresses the active node holds.
	Auth, Recursive []string
	// PeerVersion and PeerLinkUp are what the peer itself reported (its
	// signed node report); empty / nil when it could not be asked.
	PeerVersion string
	PeerLinkUp  *bool
}

func other(id string) string {
	if id == "a" {
		return "b"
	}
	return "a"
}

// Pair builds the dns entry of the model from this node's own data: the
// same meaning as the core's view of EasyDNS (source "local").
func (l Local) Pair() Pair {
	now := l.Now.UTC()
	p := Pair{Kind: KindDNS, Product: Products[KindDNS], Paired: l.Paired, Source: "local", At: &now}
	for _, n := range l.Nodes {
		if n.ID == "a" {
			p.Name = n.Hostname
		}
	}
	if p.Name == "" && len(l.Nodes) > 0 {
		p.Name = l.Nodes[0].Hostname
	}
	peer := other(l.Self)
	heard := l.PeerSeenLink
	if l.PeerSeenMgmt.After(heard) {
		heard = l.PeerSeenMgmt
	}
	var lastHeard *time.Time
	if !heard.IsZero() {
		h := heard.UTC()
		lastHeard = &h
	}
	switch {
	case !l.Paired:
		p.Active = "a"
	case l.SelfRole == "active":
		p.Active = l.Self
	case l.PeerRole == "active" && !l.PeerLost:
		p.Active = peer
	}
	for _, n := range l.Nodes {
		cn := Node{ID: n.ID, Hostname: n.Hostname, Management: n.Management, Transit: n.Transit, Loopback: n.Loopback, Link: n.Link,
			NSName: n.NSName, Version: n.Version, Role: "unknown"}
		switch {
		case !l.Paired:
			cn.Role, cn.Answering = "single", Bool(true)
		case n.ID == l.Self:
			cn.Answering = Bool(true)
			if l.SelfRole != "" {
				cn.Role = l.SelfRole
			}
		default:
			cn.Answering = Bool(!l.PeerLost)
			if l.PeerVersion != "" {
				cn.Version = l.PeerVersion
			}
			cn.LastHeard = lastHeard
			if l.PeerLost {
				cn.Detail = "no heartbeat from this node on either path"
			} else if l.PeerRole != "" {
				cn.Role = l.PeerRole
			}
		}
		p.Nodes = append(p.Nodes, cn)
	}
	for _, f := range []struct {
		list    []string
		purpose string
	}{{l.Auth, "dns-auth"}, {l.Recursive, "dns-recursive"}} {
		for _, a := range f.list {
			p.Floating = append(p.Floating, Address{Address: a, Purpose: f.purpose, Holder: p.Active})
		}
	}
	if l.Paired {
		link := l.LinkUp
		if l.PeerLinkUp != nil && (link == nil || *l.PeerLinkUp) {
			link = l.PeerLinkUp
		}
		p.Health = &Health{HeartbeatUp: Bool(!l.PeerLost), LastPulse: lastHeard, LinkUp: link}
	}
	reason := ""
	if l.Degraded {
		p.Degraded, reason = true, l.Reason
	}
	switch {
	case l.Paired && l.PeerLost:
		p.State = "degraded"
		reason = join(reason, "the other node does not answer")
	case l.Paired && p.Active == "":
		p.State = "degraded"
		reason = join(reason, "no node is active")
	case p.Degraded:
		p.State = "degraded"
		if reason == "" {
			reason = "the pair reports itself degraded"
		}
	default:
		p.State = "ok"
	}
	p.Reason = reason
	p.Normalize()
	return p
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
