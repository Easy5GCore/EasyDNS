package deploy

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// ZoneDiff is what a deployment changes in one zone, against the plan in
// force: its record sets added, changed and removed (with their origin
// and reason), and whether its settings change.
type ZoneDiff struct {
	Zone   string   `json:"zone" example:"example.net"`
	Type   string   `json:"type" example:"primary"`
	Views  []string `json:"views,omitempty" required:"false"`
	Status string   `json:"status" enum:"new,changed,unchanged,removed"`
	// SettingsChanged: the zone statement's settings change (type, SOA
	// timers, transfers, DNSSEC, options...), not only its records.
	SettingsChanged bool        `json:"settings_changed"`
	Added           []SetChange `json:"added"`
	Changed         []SetChange `json:"changed"`
	Removed         []SetChange `json:"removed"`
}

// SetChange is one record set added, changed or removed.
type SetChange struct {
	Owner string `json:"owner" example:"www"`
	Type  string `json:"type" example:"A"`
	// Scope and Views: a host-local set and the views serving it.
	Scope string   `json:"scope,omitempty" required:"false"`
	Views []string `json:"views,omitempty" required:"false"`
	// TTLBefore/TTLAfter: nil = the zone's default TTL (or absent).
	TTLBefore *uint32  `json:"ttl_before,omitempty" required:"false"`
	TTLAfter  *uint32  `json:"ttl_after,omitempty" required:"false"`
	Before    []string `json:"before"`
	After     []string `json:"after"`
	// Origin is where the set comes from (the new set's; the removed
	// set's for a removal), with its reason.
	Origin dnsplan.Origin `json:"origin"`
	Pinned bool           `json:"pinned,omitempty" required:"false"`
}

func setKey(s dnsplan.RRSet) string {
	scope := s.Scope
	if scope == "" {
		scope = dnsplan.ScopeGlobal
	}
	views := ""
	if scope == dnsplan.ScopeHostLocal {
		v := slices.Clone(s.Views)
		sort.Strings(v)
		views = strings.Join(v, ",")
	}
	return strings.ToLower(s.Owner) + "\x00" + strings.ToUpper(s.Type) + "\x00" + scope + "\x00" + views
}

// sameData compares rdata ignoring order and spacing.
func sameData(a, b []string) bool {
	norm := func(x []string) []string {
		out := make([]string, len(x))
		for i, d := range x {
			out[i] = strings.Join(strings.Fields(d), " ")
		}
		sort.Strings(out)
		return out
	}
	return slices.Equal(norm(a), norm(b))
}

func sameTTL(a, b *uint32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func change(s dnsplan.RRSet) SetChange {
	c := SetChange{Owner: s.Owner, Type: s.Type, Origin: s.Origin, Pinned: s.Pinned, Before: []string{}, After: []string{}}
	if s.Scope == dnsplan.ScopeHostLocal {
		c.Scope, c.Views = s.Scope, s.Views
	}
	return c
}

// ZoneDiffs is what deploying target changes in each zone against applied
// (nil: nothing deployed): the telecom sync's held changes.
func ZoneDiffs(applied *dnsplan.Plan, target dnsplan.Plan) []ZoneDiff {
	return zoneDiffs(applied, target)
}

// zoneDiffs compares the plan in force (nil: none) with the target, zone
// by zone, in the target's order, removed zones last.
func zoneDiffs(applied *dnsplan.Plan, target dnsplan.Plan) []ZoneDiff {
	before := map[string]dnsplan.Zone{}
	if applied != nil {
		for _, z := range applied.Zones {
			before[z.Name] = z
		}
	}
	out := []ZoneDiff{}
	seen := map[string]bool{}
	for _, z := range target.Zones {
		seen[z.Name] = true
		d := ZoneDiff{Zone: z.Name, Type: z.Type, Views: z.Views, Status: "unchanged", Added: []SetChange{}, Changed: []SetChange{}, Removed: []SetChange{}}
		b, ok := before[z.Name]
		if !ok {
			d.Status = "new"
			for _, s := range z.Records {
				c := change(s)
				c.TTLAfter, c.After = s.TTL, s.Data
				d.Added = append(d.Added, c)
			}
			out = append(out, d)
			continue
		}
		d.SettingsChanged = !sameSettings(b, z)
		old := map[string]dnsplan.RRSet{}
		for _, s := range b.Records {
			old[setKey(s)] = s
		}
		kept := map[string]bool{}
		for _, s := range z.Records {
			k := setKey(s)
			kept[k] = true
			o, ok := old[k]
			switch {
			case !ok:
				c := change(s)
				c.TTLAfter, c.After = s.TTL, s.Data
				d.Added = append(d.Added, c)
			case !sameData(o.Data, s.Data) || !sameTTL(o.TTL, s.TTL):
				c := change(s)
				c.TTLBefore, c.TTLAfter, c.Before, c.After = o.TTL, s.TTL, o.Data, s.Data
				d.Changed = append(d.Changed, c)
			}
		}
		for _, s := range b.Records {
			if !kept[setKey(s)] {
				c := change(s)
				c.TTLBefore, c.Before = s.TTL, s.Data
				d.Removed = append(d.Removed, c)
			}
		}
		if d.SettingsChanged || len(d.Added)+len(d.Changed)+len(d.Removed) > 0 {
			d.Status = "changed"
		}
		out = append(out, d)
	}
	if applied != nil {
		for _, z := range applied.Zones {
			if seen[z.Name] {
				continue
			}
			d := ZoneDiff{Zone: z.Name, Type: z.Type, Views: z.Views, Status: "removed", Added: []SetChange{}, Changed: []SetChange{}, Removed: []SetChange{}}
			for _, s := range z.Records {
				c := change(s)
				c.TTLBefore, c.Before = s.TTL, s.Data
				d.Removed = append(d.Removed, c)
			}
			out = append(out, d)
		}
	}
	return out
}

// sameSettings compares two zones without their records.
func sameSettings(a, b dnsplan.Zone) bool {
	a.Records, b.Records = nil, nil
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}
