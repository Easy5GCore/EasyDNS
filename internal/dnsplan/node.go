package dnsplan

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// High availability (architecture §7.1): an EasyDNS pair is two nodes, a
// and b, with one replicated plan. The control plane is active/standby;
// serving is active/active: named runs on both nodes and each renders the
// plan for itself (RenderInput.Node). Each node answers on its own
// always-announced loopback (ns1 = node a, ns2 = node b, Server.NameServers)
// and on the floating service addresses while it is active.
//
// Unsigned static primary zones are primaries on both nodes, rendered
// byte for byte the same (the serial state is replicated). A signed or
// dynamic zone has one writer: the active node holds it as a primary,
// notifies the standby and lets it transfer the zone with the pair's
// internal TSIG key; the standby holds it as a secondary of the active
// over the HA link (ha0), its copy in StandbyDir. A promotion renders the
// promoted node as active: the same key directory (the HA agent file-syncs
// it) lets it take over signing with the same keys, so the DS stays valid.

// Node ids, as in Node.Self, Listener.Node and NameServer.Node.
const (
	NodeA = "a"
	NodeB = "b"
)

// Listener node roles besides "" (both nodes), NodeA and NodeB.
const (
	// NodeFloating is a service address that only the active node holds.
	NodeFloating = "floating"
	// NodeLoopback is the node's own loopback, resolved per node.
	NodeLoopback = "loopback"
)

// Node roles in a pair.
const (
	NodeActive  = "active"
	NodeStandby = "standby"
)

// The pair's internal TSIG key, when Node.Key leaves it unset.
const (
	HAKeyName      = "easydns-ha"
	HAKeyAlgorithm = "hmac-sha256"
	HAKeySecretRef = "ha.tsig"
)

// StandbyDir holds a standby node's copies of the active's signed and
// dynamic zones (secondary zone files, written by named).
const StandbyDir = CacheDir + "/standby"

// Node is the node a plan is rendered for. The zero value is a standalone
// server: it renders exactly as before HA existed.
type Node struct {
	// Self is NodeA or NodeB on a node of a pair; "" = standalone (the
	// other fields are then unset).
	Self string `json:"self,omitempty"`
	// Role is NodeActive or NodeStandby.
	Role string `json:"role,omitempty"`
	// Loopback is this node's always-announced loopback /32 (/128), and
	// PeerLoopback the other node's.
	Loopback     netip.Addr `json:"loopback,omitzero"`
	PeerLoopback netip.Addr `json:"peer_loopback,omitzero"`
	// Link and PeerLink are the two nodes' addresses on the HA link (ha0).
	Link     netip.Addr `json:"link,omitzero"`
	PeerLink netip.Addr `json:"peer_link,omitzero"`
	// Key is the pair's internal TSIG key: its name, algorithm and secret
	// reference, resolved through RenderInput.Secrets like the plan's keys
	// (the secret appears in keys.conf only, never in the plan). Unset
	// fields default to HAKeyName, HAKeyAlgorithm and HAKeySecretRef.
	// With views the renderer derives one key per view (<name>-<view>,
	// the same secret) so a transfer reaches the right view on the peer.
	Key TSIGKey `json:"key,omitzero"`
}

// Paired reports whether the node is part of an HA pair.
func (n Node) Paired() bool { return n.Self != "" }

// Check reports what is wrong with the node, or nil.
func (n Node) Check() error {
	if !n.Paired() {
		if n.Role != "" || n.Loopback.IsValid() || n.PeerLoopback.IsValid() || n.Link.IsValid() || n.PeerLink.IsValid() || n.Key != (TSIGKey{}) {
			return errors.New("a standalone node (no self) carries no role, pair addresses or key")
		}
		return nil
	}
	var errs []string
	if n.Self != NodeA && n.Self != NodeB {
		errs = append(errs, fmt.Sprintf("self is a or b, not %q", n.Self))
	}
	if n.Role != NodeActive && n.Role != NodeStandby {
		errs = append(errs, fmt.Sprintf("role is active or standby, not %q", n.Role))
	}
	seen := map[netip.Addr]string{}
	for _, a := range []struct {
		name string
		v    netip.Addr
	}{{"loopback", n.Loopback}, {"peer_loopback", n.PeerLoopback}, {"link", n.Link}, {"peer_link", n.PeerLink}} {
		switch {
		case !a.v.IsValid():
			errs = append(errs, a.name+" is missing")
		case a.v.IsUnspecified() || a.v.Zone() != "" || a.v.Is4In6():
			errs = append(errs, fmt.Sprintf("%s %s is not a node address", a.name, a.v))
		case seen[a.v] != "":
			errs = append(errs, fmt.Sprintf("%s and %s are both %s", seen[a.v], a.name, a.v))
		default:
			seen[a.v] = a.name
		}
	}
	k := n.key()
	if !reKeyName.MatchString(k.Name) || len(k.Name) > 190 {
		errs = append(errs, fmt.Sprintf("the HA key name %q is not a key name", k.Name))
	}
	if !slices.Contains(tsigAlgorithms, k.Algorithm) {
		errs = append(errs, fmt.Sprintf("the HA key algorithm is one of %s", strings.Join(tsigAlgorithms, ", ")))
	}
	if !reSecretRef.MatchString(k.SecretRef) {
		errs = append(errs, fmt.Sprintf("the HA key secret reference %q is not a reference", k.SecretRef))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// key is the pair's internal key with its defaults filled in.
func (n Node) key() TSIGKey {
	k := n.Key
	if k.Name == "" {
		k.Name = HAKeyName
	}
	if k.Algorithm == "" {
		k.Algorithm = HAKeyAlgorithm
	}
	if k.SecretRef == "" {
		k.SecretRef = HAKeySecretRef
	}
	return k
}

// keyName is the internal key a zone in view uses ("" = no views).
func (n Node) keyName(view string) string {
	if view == "" {
		return n.key().Name
	}
	return n.key().Name + "-" + view
}

// haKeys are the internal keys the node renders: one, or one per view.
func (n Node) haKeys(p *Plan) []TSIGKey {
	k := n.key()
	if len(p.Views) == 0 {
		return []TSIGKey{k}
	}
	out := make([]TSIGKey, len(p.Views))
	for i, v := range p.Views {
		out[i] = TSIGKey{Name: n.keyName(v.Name), Algorithm: k.Algorithm, SecretRef: k.SecretRef}
	}
	return out
}

// loopbackOf is the loopback of node id (NodeA or NodeB).
func (n Node) loopbackOf(id string) netip.Addr {
	if id == n.Self {
		return n.Loopback
	}
	return n.PeerLoopback
}

// own is the address this node uses where the replicated plan holds a:
// the peer's loopback and HA link addresses become this node's (as the
// core's hanode.Node.Own); any other address is returned as it is.
func (n Node) own(a string) string {
	ip, err := netip.ParseAddr(a)
	if err != nil || !n.Paired() {
		return a
	}
	switch ip {
	case n.PeerLoopback:
		return n.Loopback.String()
	case n.PeerLink:
		return n.Link.String()
	}
	return a
}

// ListenersFor are the addresses named answers on when node n renders p:
// a standalone node's are the plan's listeners. A node of a pair keeps
// the both-nodes listeners (the peer's loopback becomes its own), its
// own node-only listeners and the floating ones, resolves the
// node-loopback listeners to its loopback, and adds its HA link address
// (auth only: zone transfers between the nodes). Duplicates (address and
// port) are dropped, the first kept.
func ListenersFor(p Plan, n Node) []Listener {
	out := []Listener{}
	if !n.Paired() {
		return append(out, p.Server.Listeners...)
	}
	seen := map[string]bool{}
	add := func(l Listener) {
		port := l.Port
		if port == 0 {
			port = 53
		}
		k := fmt.Sprintf("%s#%d", l.Address, port)
		if l.Address == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, l)
	}
	for _, l := range p.Server.Listeners {
		switch l.Node {
		case "":
			l.Address = n.own(l.Address)
		case NodeA, NodeB:
			if l.Node != n.Self {
				continue
			}
		case NodeLoopback:
			l.Address = n.Loopback.String()
		}
		add(l)
	}
	add(Listener{Address: n.Link.String(), Port: 53, Role: RoleAuth, Node: n.Self})
	return out
}

// Floating are the plan's floating listeners: the service addresses only
// the active node of a pair holds (the HA network's floating set).
func Floating(p Plan) []Listener {
	out := []Listener{}
	for _, l := range p.Server.Listeners {
		if l.Node == NodeFloating {
			out = append(out, l)
		}
	}
	return out
}

// hold is how a node holds a zone.
type hold uint8

const (
	// holdShared: a primary on every node (standalone, or a static zone).
	holdShared hold = iota
	// holdActive: the active node's single-writer zone: primary, notifies
	// the standby and lets it transfer with the internal key.
	holdActive
	// holdStandby: the standby's single-writer zone: a secondary of the
	// active over the HA link.
	holdStandby
)

// optionValue is the value of option name in opts (the first), unquoted
// when it is a quoted string.
func optionValue(opts []Option, name string) (string, bool) {
	for _, o := range opts {
		if o.Name == name {
			return strings.TrimSpace(o.Value), true
		}
	}
	return "", false
}

func viewByName(p *Plan, name string) *View {
	for i := range p.Views {
		if p.Views[i].Name == name {
			return &p.Views[i]
		}
	}
	return nil
}

// inheritedOption is option name as a zone in view inherits it: the
// view's Extra, else the server's.
func inheritedOption(p *Plan, view, name string) (string, bool) {
	if v := viewByName(p, view); v != nil {
		if val, ok := optionValue(v.Extra, name); ok {
			return val, true
		}
	}
	return optionValue(p.Server.Extra, name)
}

// isNoneList reports whether a raw address match list is { none; }.
func isNoneList(raw string) bool {
	return strings.Join(strings.Fields(strings.NewReplacer("{", " ", "}", " ", ";", " ").Replace(raw)), " ") == "none"
}

// inheritedPolicy is the dnssec-policy a zone in view gets from the view
// or the server options ("" = none set).
func inheritedPolicy(p *Plan, view string) string {
	v, _ := inheritedOption(p, view, "dnssec-policy")
	return strings.Trim(v, `"`)
}

// singleWriter reports whether only one node of a pair may hold z as it
// is planned: a primary or secondary zone that is signed (a dnssec-policy
// other than none, its own or inherited from a view or the server
// options; both nodes signing would fight over the one key directory), or
// a primary zone that takes dynamic updates (an allow-update other than
// none, its own or inherited, or an update-policy), in any of its views.
func singleWriter(p *Plan, z *Zone) bool {
	if z.Type != ZonePrimary && z.Type != ZoneSecondary {
		return false
	}
	if _, ok := optionValue(z.Extra, "update-policy"); ok && z.Type == ZonePrimary {
		return true
	}
	views := z.Views
	if len(views) == 0 {
		views = []string{""}
	}
	for _, v := range views {
		policy := inheritedPolicy(p, v)
		if z.DNSSEC != nil {
			policy = z.DNSSEC.Policy
		}
		if policy != "" && policy != "none" {
			return true
		}
		if z.Type != ZonePrimary {
			continue
		}
		if len(z.AllowUpdate) > 0 {
			if slices.ContainsFunc(z.AllowUpdate, func(e string) bool { return strings.TrimSpace(e) != "none" }) {
				return true
			}
		} else if raw, ok := inheritedOption(p, v, "allow-update"); ok && !isNoneList(raw) {
			return true
		}
	}
	return false
}

// pairNames are the name servers' names in list order (each once), and
// each name's node addresses.
func pairNames(p *Plan, n Node) (names []string, addrs map[string][]netip.Addr) {
	addrs = map[string][]netip.Addr{}
	for _, ns := range p.Server.NameServers {
		k := strings.ToLower(ns.Name)
		if _, ok := addrs[k]; !ok {
			names = append(names, k)
			addrs[k] = nil
		}
		if a := n.loopbackOf(ns.Node); a.IsValid() && !slices.Contains(addrs[k], a) {
			addrs[k] = append(addrs[k], a)
		}
	}
	return names, addrs
}

// primaryNameServer is the first node a name server, or "".
func primaryNameServer(p *Plan) string {
	for _, ns := range p.Server.NameServers {
		if ns.Node == NodeA {
			return strings.ToLower(ns.Name)
		}
	}
	return ""
}

// pairRecords gives a primary zone the pair's name servers: every apex NS
// set lists them (the zone's own NS records are kept), the names inside
// the zone get address records at their nodes' loopbacks (replacing the
// zone's own A and AAAA sets there), and the SOA names node a's first
// name server as the primary. z is a copy: its slices are replaced, never
// written through.
func pairRecords(p *Plan, n Node, z *Zone) {
	names, addrs := pairNames(p, n)
	if len(names) == 0 {
		return
	}
	if mname := primaryNameServer(p); mname != "" && z.SOA != nil {
		soa := *z.SOA
		soa.MName = mname
		z.SOA = &soa
	}
	glue := map[string]bool{}
	for _, name := range names {
		if inZone(name, z.Name) && !strings.EqualFold(name, absName("@", z.Name)) {
			glue[strings.ToLower(relName(name, z.Name))] = true
		}
	}
	recs := make([]RRSet, 0, len(z.Records)+len(names)+1)
	hasGlobal, apex := false, false
	covered := map[string]bool{}
	for _, s := range z.Records {
		o := strings.ToLower(s.Owner)
		if (s.Type == "A" || s.Type == "AAAA") && glue[o] {
			continue
		}
		if o == "@" && s.Type == "NS" {
			apex = true
			if s.Scope == ScopeHostLocal {
				for _, v := range s.Views {
					covered[v] = true
				}
			} else {
				hasGlobal = true
			}
			data := slices.Clone(s.Data)
			for _, name := range names {
				if !slices.ContainsFunc(data, func(d string) bool { return strings.EqualFold(strings.TrimSpace(d), name) }) {
					data = append(data, name)
				}
			}
			s.Data = data
		}
		recs = append(recs, s)
	}
	switch {
	case !apex:
		recs = append(recs, RRSet{Owner: "@", Type: "NS", Data: slices.Clone(names)})
	case !hasGlobal:
		var missing []string
		for _, v := range z.Views {
			if !covered[v] {
				missing = append(missing, v)
			}
		}
		if len(missing) > 0 {
			recs = append(recs, RRSet{Owner: "@", Type: "NS", Data: slices.Clone(names), Scope: ScopeHostLocal, Views: missing})
		}
	}
	for _, name := range names {
		if !inZone(name, z.Name) || !glue[strings.ToLower(relName(name, z.Name))] {
			continue
		}
		o := strings.ToLower(relName(name, z.Name))
		var v4, v6 []string
		for _, a := range addrs[name] {
			if a.Is4() {
				v4 = append(v4, a.String())
			} else {
				v6 = append(v6, a.String())
			}
		}
		if len(v4) > 0 {
			recs = append(recs, RRSet{Owner: o, Type: "A", Data: v4})
		}
		if len(v6) > 0 {
			recs = append(recs, RRSet{Owner: o, Type: "AAAA", Data: v6})
		}
	}
	z.Records = recs
}

// localize is p as node n renders it: listeners for the node, the pair's
// internal keys, the views admitting them, the name servers' NS and glue
// in every primary zone, and each single-writer zone held as the node's
// role says. A standalone node's plan is p itself.
func localize(p Plan, n Node) Plan {
	if !n.Paired() {
		return p
	}
	q := p
	q.Server.Listeners = ListenersFor(p, n)
	q.Server.Keys = append(slices.Clone(p.Server.Keys), n.haKeys(&p)...)
	if len(p.Views) > 0 {
		q.Views = make([]View, len(p.Views))
		for i, v := range p.Views {
			// A request signed with view v's internal key lands in v (and
			// only there) on both nodes, wherever it comes from.
			clients := []string{"key " + n.keyName(v.Name)}
			for _, w := range p.Views {
				if w.Name != v.Name {
					clients = append(clients, "!key "+n.keyName(w.Name))
				}
			}
			if len(v.MatchClients) == 0 {
				clients = append(clients, "any")
			}
			v.MatchClients = append(clients, v.MatchClients...)
			if len(v.MatchDestinations) > 0 {
				v.MatchDestinations = append([]string{n.Link.String()}, v.MatchDestinations...)
			}
			q.Views[i] = v
		}
	}
	q.Zones = make([]Zone, len(p.Zones))
	for i := range p.Zones {
		z := p.Zones[i]
		if z.Type == ZonePrimary {
			pairRecords(&p, n, &z)
		}
		if singleWriter(&p, &p.Zones[i]) {
			z.hold = holdActive
			if n.Role == NodeStandby {
				z.hold = holdStandby
			}
		}
		q.Zones[i] = z
	}
	return q
}

// spliceList puts elem first in a raw braced list ("{ a; }" becomes
// "{ elem; a; }"), after any prefix such as "port 53".
func spliceList(raw, elem string) string {
	i := strings.Index(raw, "{")
	if i < 0 {
		return raw
	}
	return raw[:i+1] + " " + elem + ";" + raw[i+1:]
}

// pairACL is an address match list of an active node's single-writer zone
// with the internal key put first: the zone's own list, else the one the
// view or the server sets. ok is false when nothing sets one and BIND's
// default stands.
func pairACL(p *Plan, view, option string, own, server []string, key string) (string, bool) {
	elem := "key " + key
	// "none" matches nothing: beside the key it only adds noise.
	with := func(list []string) string {
		out := []string{elem}
		for _, e := range list {
			if strings.TrimSpace(e) != "none" {
				out = append(out, e)
			}
		}
		return amlText(out)
	}
	if len(own) > 0 {
		return with(own), true
	}
	if v := viewByName(p, view); v != nil {
		if raw, ok := optionValue(v.Extra, option); ok {
			return spliceList(raw, amlElem(elem)), true
		}
	}
	if len(server) > 0 {
		return with(server), true
	}
	return "", false
}

// writePairNotify writes the notify and also-notify of an active node's
// single-writer zone: the standby is always notified (over the HA link,
// signed with the internal key) besides the zone's own targets. A zone
// that notifies nobody notifies the standby only (explicit).
func writePairNotify(w *confWriter, p *Plan, n *Node, z *Zone, view string) {
	peer := remoteText(Remote{Address: n.PeerLink.String(), Key: n.keyName(view)})
	v := viewByName(p, view)
	notify := z.Notify
	if notify == "" && v != nil {
		notify, _ = optionValue(v.Extra, "notify")
	}
	if notify == "" {
		notify = p.Server.Notify
	}
	if notify == "no" {
		w.line("notify explicit;")
		w.line("also-notify { %s; };", peer)
		return
	}
	if z.Notify != "" {
		w.line("notify %s;", z.Notify)
	}
	switch {
	case len(z.AlsoNotify) > 0:
		w.line("also-notify %s;", remotesText(append(slices.Clone(z.AlsoNotify), Remote{Address: n.PeerLink.String(), Key: n.keyName(view)})))
		return
	case v != nil:
		if raw, ok := optionValue(v.Extra, "also-notify"); ok {
			w.line("also-notify %s;", spliceList(raw, peer))
			return
		}
	}
	all := append(slices.Clone(p.Server.AlsoNotify), Remote{Address: n.PeerLink.String(), Key: n.keyName(view)})
	w.line("also-notify %s;", remotesText(all))
}

// primaryOnly are zone options BIND refuses in a secondary zone, or that
// would make the standby sign or take updates: a standby's copy leaves
// them out.
var primaryOnly = map[string]bool{
	"update-policy": true, "serial-update-method": true, "check-dup-records": true, "check-integrity": true,
	"check-mx": true, "check-mx-cname": true, "check-sibling": true, "check-spf": true, "check-srv-cname": true,
	"check-svcb": true, "check-wildcard": true, "dlz": true, "max-zone-ttl": true,
	"parental-agents": true, "parental-source": true, "parental-source-v6": true, "checkds": true,
	"dnssec-loadkeys-interval": true, "sig-signing-nodes": true, "sig-signing-signatures": true,
	"sig-signing-type": true, "sig-validity-interval": true, "dnskey-sig-validity": true,
	"dnssec-dnskey-kskonly": true, "dnssec-secure-to-insecure": true, "dnssec-update-mode": true,
	"update-check-ksk": true, "nsec3-test-zone": true,
}

// writeStandby writes a standby node's copy of a single-writer zone: a
// secondary of the active over the HA link, transferred with the
// internal key into StandbyDir. It notifies nobody (the active does) and
// never signs: an inherited dnssec-policy is turned off for it.
func writeStandby(w *confWriter, p *Plan, n *Node, z *Zone, in instance) {
	w.line("type %s;", ZoneSecondary)
	w.line("file %s;", q(in.path))
	w.line("primaries { %s; };", remoteText(Remote{Address: n.PeerLink.String(), Key: n.keyName(in.view)}))
	if len(z.AllowQuery) > 0 {
		w.line("allow-query %s;", amlText(z.AllowQuery))
	}
	if len(z.AllowTransfer) > 0 {
		w.line("allow-transfer %s;", amlText(z.AllowTransfer))
	}
	w.line("notify no;")
	if pol := inheritedPolicy(p, in.view); pol != "" && pol != "none" {
		w.line("dnssec-policy none;")
	}
	var extra []Option
	for _, o := range z.Extra {
		if !primaryOnly[o.Name] {
			extra = append(extra, o)
		}
	}
	writeOptions(w, extra)
}
