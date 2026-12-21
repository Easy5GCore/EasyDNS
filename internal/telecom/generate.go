package telecom

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// Rules this package acts on (the others are carried as they come).
const (
	// RuleZoneNS is a zone's name server and its glue.
	RuleZoneNS = "zone.ns"
	// RuleZoneChild delegates a core zone inside a PLMN parent.
	RuleZoneChild = "zone.child"
)

// Desired is what one source asks the plan to serve.
type Desired struct {
	// Source is the appliance's instance ID (Origin.Source of its sets).
	Source string `json:"source" example:"8d0c5a8e-3c1e-4a8e-9a43-1f0d6f5b2c11"`
	Kind   string `json:"kind" enum:"core,ims" example:"core"`
	// Name is how the administrator knows the appliance.
	Name string `json:"name" example:"core1.example.net"`
	// View serves the source's host-local sets (only when it has some).
	View string `json:"view,omitempty" example:"core-8d0c5a8e"`
	// ClientAddresses match the view.
	ClientAddresses []string      `json:"client_addresses"`
	Zones           []DesiredZone `json:"zones"`
	// Notes say what was changed or left out, in words.
	Notes []string `json:"notes"`
}

// DesiredZone is a zone a source serves, with its sets.
type DesiredZone struct {
	Name    string      `json:"name" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	Purpose string      `json:"purpose" example:"core-5gc"`
	TTL     uint32      `json:"ttl" example:"300"`
	SOA     dnsplan.SOA `json:"soa"`
	// Sets carry an explicit TTL; Merge leaves it out where it is the
	// zone's default.
	Sets []dnsplan.RRSet `json:"sets"`
}

// Records counts the records of the desired zones.
func (d *Desired) Records() int {
	n := 0
	for _, z := range d.Zones {
		for _, s := range z.Sets {
			n += len(s.Data)
		}
	}
	return n
}

var reViewID = regexp.MustCompile(`[^a-z0-9]`)

// ViewName is the view of a source's host-local sets: <kind>-<the first
// eight letters and digits of its instance ID>.
func ViewName(kind, instanceID string) string {
	id := reViewID.ReplaceAllString(strings.ToLower(instanceID), "")
	if len(id) > 8 {
		id = id[:8]
	}
	if id == "" {
		id = "0"
	}
	return kind + "-" + id
}

var reTelecomView = regexp.MustCompile(`^(core|ims)-[a-z0-9]{1,8}$`)

// IsSourceView reports whether a view name is a source's view (Merge
// manages those).
func IsSourceView(name string) bool { return reTelecomView.MatchString(name) }

// AuthAddress is the address the rewritten NS glue points to: the plan's
// first authoritative listener off the loopback (role auth or both), else
// its first listener off the loopback, else its first listener, else
// 127.0.0.1.
func AuthAddress(pl dnsplan.Plan) string {
	ls := pl.Server.Listeners
	pick := func(ok func(dnsplan.Listener, netip.Addr) bool) string {
		for _, l := range ls {
			if ip, err := netip.ParseAddr(l.Address); err == nil && ok(l, ip) {
				return ip.String()
			}
		}
		return ""
	}
	if a := pick(func(l dnsplan.Listener, ip netip.Addr) bool {
		return (l.Role == dnsplan.RoleAuth || l.Role == dnsplan.RoleBoth) && !ip.IsLoopback() && !ip.IsUnspecified() && ip.Is4()
	}); a != "" {
		return a
	}
	if a := pick(func(l dnsplan.Listener, ip netip.Addr) bool {
		return (l.Role == dnsplan.RoleAuth || l.Role == dnsplan.RoleBoth) && !ip.IsLoopback() && !ip.IsUnspecified()
	}); a != "" {
		return a
	}
	if a := pick(func(_ dnsplan.Listener, ip netip.Addr) bool { return !ip.IsLoopback() && !ip.IsUnspecified() }); a != "" {
		return a
	}
	if a := pick(func(dnsplan.Listener, netip.Addr) bool { return true }); a != "" {
		return a
	}
	return "127.0.0.1"
}

// fqdn lower-cases a name and drops the trailing dot.
func fqdn(n string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".") }

// relOwner is name relative to zone ("@" at the apex); ok is false outside
// the zone.
func relOwner(name, zone string) (string, bool) {
	n, z := fqdn(name), fqdn(zone)
	switch {
	case n == z:
		return "@", true
	case strings.HasSuffix(n, "."+z):
		return strings.TrimSuffix(n, "."+z), true
	}
	return "", false
}

// absOwner is the FQDN (trailing dot) of a relative owner.
func absOwner(owner, zone string) string {
	if owner == "@" {
		return fqdn(zone) + "."
	}
	return fqdn(owner) + "." + fqdn(zone) + "."
}

// canonData is a record's rdata as the plan holds it: names fully
// qualified and lower case; addresses in their canonical form.
func canonData(typ, d string) string {
	d = strings.TrimSpace(d)
	switch strings.ToUpper(typ) {
	case "A", "AAAA":
		if ip, err := netip.ParseAddr(d); err == nil {
			return ip.String()
		}
	case "NS", "CNAME", "PTR":
		if !strings.HasSuffix(d, ".") {
			d += "."
		}
		return strings.ToLower(d)
	}
	return strings.Join(strings.Fields(d), " ")
}

func loopback(typ, d string) bool {
	if typ != "A" && typ != "AAAA" {
		return false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(d))
	return err == nil && ip.IsLoopback()
}

// Generate turns a source's manifest into the zones and sets it asks for.
// auth is this EasyDNS's authoritative address (AuthAddress): the core's
// loopback NS glue points there instead. A manifest of an appliance that
// has deployed nothing asks for nothing.
func Generate(kind, name string, m *Manifest, auth string) Desired {
	d := Desired{Source: m.InstanceID, Kind: kind, Name: name, ClientAddresses: []string{}, Zones: []DesiredZone{}, Notes: []string{}}
	if !m.Deployed {
		return d
	}
	// Every NS target of the manifest: their loopback A/AAAA records are
	// the core's own name server, which EasyDNS now is.
	nsTargets := map[string]bool{}
	for _, z := range m.Zones {
		for _, r := range z.Records {
			if strings.EqualFold(r.Type, "NS") {
				nsTargets[fqdn(r.RData)] = true
			}
		}
	}
	authIP, _ := netip.ParseAddr(auth)
	rewritten := 0
	hostLocal := false
	for _, mz := range m.Zones {
		zn := fqdn(mz.Name)
		if zn == "" {
			continue
		}
		dz := DesiredZone{Name: zn, Purpose: mz.Purpose, TTL: uint32(max(mz.TTL, 0)),
			SOA: dnsplan.SOA{MName: strings.ToLower(mz.SOA.MName), RName: strings.ToLower(mz.SOA.RName), Refresh: u32(mz.SOA.Refresh),
				Retry: u32(mz.SOA.Retry), Expire: u32(mz.SOA.Expire), Minimum: u32(mz.SOA.Minimum)}}
		type group struct {
			owner, typ string
			scope      string
			ttl        uint32
			data       []string
			rules      []string
			reasons    []string
		}
		var order []string
		groups := map[string]*group{}
		for _, r := range mz.Records {
			typ := strings.ToUpper(strings.TrimSpace(r.Type))
			owner, ok := relOwner(r.Name, zn)
			if !ok {
				d.Notes = append(d.Notes, fmt.Sprintf("%s %s is outside zone %s: left out.", r.Name, typ, zn))
				continue
			}
			data := canonData(typ, r.RData)
			scope := dnsplan.ScopeGlobal
			if r.Scope == dnsplan.ScopeHostLocal || loopback(typ, data) {
				scope = dnsplan.ScopeHostLocal
			}
			reason := r.Reason
			if scope == dnsplan.ScopeHostLocal && loopback(typ, data) && nsTargets[fqdn(r.Name)] && authIP.IsValid() &&
				((typ == "A" && authIP.Is4()) || (typ == "AAAA" && authIP.Is6())) {
				data, scope = authIP.String(), dnsplan.ScopeGlobal
				reason = strings.TrimSpace(reason + " (the appliance's own name server, " + r.RData + " there: EasyDNS's authoritative address here)")
				rewritten++
			}
			key := owner + "\x00" + typ + "\x00" + scope
			g := groups[key]
			if g == nil {
				g = &group{owner: owner, typ: typ, scope: scope, ttl: uint32(max(r.TTL, 0))}
				groups[key] = g
				order = append(order, key)
			}
			if !slices.Contains(g.data, data) {
				g.data = append(g.data, data)
			}
			if r.Rule != "" && !slices.Contains(g.rules, r.Rule) {
				g.rules = append(g.rules, r.Rule)
			}
			if reason != "" && !slices.Contains(g.reasons, reason) {
				g.reasons = append(g.reasons, reason)
			}
		}
		// A name and type with records of both scopes: the global records
		// win (everyone, the appliance included, can reach them).
		for _, key := range order {
			g := groups[key]
			if g.scope != dnsplan.ScopeHostLocal {
				continue
			}
			if _, both := groups[g.owner+"\x00"+g.typ+"\x00"+dnsplan.ScopeGlobal]; both {
				d.Notes = append(d.Notes, fmt.Sprintf("%s %s has global and loopback records: only the global ones are served (%s left out).",
					absOwner(g.owner, zn), g.typ, strings.Join(g.data, ", ")))
				g.data = nil
			}
		}
		for _, key := range order {
			g := groups[key]
			if len(g.data) == 0 {
				continue
			}
			rule := strings.Join(g.rules, "+")
			if rule == "" {
				rule = "unnamed"
			}
			s := dnsplan.RRSet{Owner: g.owner, Type: g.typ, TTL: dnsplan.U32(g.ttl), Data: g.data,
				Origin: dnsplan.Origin{Kind: dnsplan.OriginGenerated, Source: m.InstanceID, Rule: rule, Reason: strings.Join(g.reasons, "; ")}}
			if g.scope == dnsplan.ScopeHostLocal {
				s.Scope = dnsplan.ScopeHostLocal
				hostLocal = true
			}
			sortData(s.Type, s.Data)
			dz.Sets = append(dz.Sets, s)
		}
		d.Zones = append(d.Zones, dz)
	}
	if rewritten > 0 {
		d.Notes = append(d.Notes, fmt.Sprintf("%d name-server glue records pointed to the appliance's loopback: they point to %s (this EasyDNS) here.", rewritten, auth))
	}
	if hostLocal {
		d.View = ViewName(kind, m.InstanceID)
		for _, a := range m.ClientAddresses {
			if p, err := netip.ParsePrefix(a); err == nil {
				a = p.Masked().String()
			} else if ip, err := netip.ParseAddr(a); err == nil {
				a = ip.String()
			} else {
				continue
			}
			if !slices.Contains(d.ClientAddresses, a) {
				d.ClientAddresses = append(d.ClientAddresses, a)
			}
		}
		if len(d.ClientAddresses) == 0 {
			d.Notes = append(d.Notes, "The appliance lists no client addresses: its host-local records are served to nobody.")
		}
		for i := range d.Zones {
			for j := range d.Zones[i].Sets {
				if d.Zones[i].Sets[j].Scope == dnsplan.ScopeHostLocal {
					d.Zones[i].Sets[j].Views = []string{d.View}
				}
			}
		}
	}
	return d
}

func u32(n int) uint32 {
	if n < 0 {
		return 0
	}
	return uint32(n)
}

// sortData orders a set's records (addresses numerically, others by text),
// so the same records always compare equal.
func sortData(typ string, data []string) {
	sort.SliceStable(data, func(i, j int) bool {
		if typ == "A" || typ == "AAAA" {
			a, ea := netip.ParseAddr(data[i])
			b, eb := netip.ParseAddr(data[j])
			if ea == nil && eb == nil {
				return a.Less(b)
			}
		}
		return data[i] < data[j]
	})
}

// Expand lists the records of a desired zone as "fqdn ttl type rdata scope"
// lines (tests and the Telecom DNS page's counts).
func (z DesiredZone) Expand() []string {
	var out []string
	for _, s := range z.Sets {
		ttl := z.TTL
		if s.TTL != nil {
			ttl = *s.TTL
		}
		scope := s.Scope
		if scope == "" {
			scope = dnsplan.ScopeGlobal
		}
		for _, d := range s.Data {
			out = append(out, fmt.Sprintf("%s %d %s %s %s", absOwner(s.Owner, z.Name), ttl, s.Type, d, scope))
		}
	}
	return out
}
