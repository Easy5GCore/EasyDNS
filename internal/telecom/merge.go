package telecom

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// DefaultView is the view Merge adds for every other client when a source
// needs a view of its own and the plan had none.
const DefaultView = "default"

// Conflict is a name and type the origins disagree on: never resolved by
// Merge (the set the plan already serves stays, if any) and it holds
// deployment until the administrator resolves it.
type Conflict struct {
	Zone  string `json:"zone" example:"5gc.mnc001.mcc001.3gppnetwork.org"`
	Owner string `json:"owner" example:"amf" doc:"Relative to the zone (@ = the apex)"`
	Name  string `json:"name" example:"amf.5gc.mnc001.mcc001.3gppnetwork.org."`
	Type  string `json:"type" example:"A"`
	Sides []Side `json:"sides" doc:"Every version of the set, with who wants it"`
}

// Side is one version of a conflicting set.
type Side struct {
	// Origin is the set's origin (the first source's, for generated sets).
	Origin dnsplan.Origin `json:"origin"`
	// Sources are every source generating exactly this (generated sides).
	Sources []string `json:"sources"`
	Data    []string `json:"data"`
	Scope   string   `json:"scope" enum:"global,host-local"`
	Views   []string `json:"views"`
	// InPlan: the plan serves this version (it was there before).
	InPlan bool `json:"in_plan"`
}

// Override is a pinned set (an administrator's override) standing where a
// source generates a set.
type Override struct {
	Zone  string `json:"zone"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	// Source is the source whose set is overridden.
	Source string `json:"source"`
	// Pinned is the pinned set's data; Generated what the source sends.
	Pinned    []string       `json:"pinned"`
	Generated []string       `json:"generated"`
	Origin    dnsplan.Origin `json:"origin" doc:"The pinned set's origin"`
	// Differs: the pinned data is not what the source generates.
	Differs bool `json:"differs"`
}

// Note is something Merge left out or changed, in words.
type Note struct {
	Source  string `json:"source"`
	Zone    string `json:"zone,omitempty"`
	Message string `json:"message"`
}

// Result is a merged plan with its findings.
type Result struct {
	Plan      dnsplan.Plan
	Conflicts []Conflict
	Overrides []Override
	Notes     []Note
}

// Involves reports whether a conflict involves a source.
func (c Conflict) Involves(source string) bool {
	for _, s := range c.Sides {
		if slices.Contains(s.Sources, source) {
			return true
		}
	}
	return false
}

func clonePlan(pl dnsplan.Plan) dnsplan.Plan {
	b, _ := json.Marshal(pl)
	var out dnsplan.Plan
	_ = json.Unmarshal(b, &out)
	return out
}

// dataKey compares rdata lists ignoring order, case and spacing.
func dataKey(d []string) string {
	n := make([]string, len(d))
	for i, s := range d {
		n[i] = strings.ToLower(strings.Join(strings.Fields(s), " "))
	}
	sort.Strings(n)
	return strings.Join(n, "\n")
}

func isManaged(s dnsplan.RRSet) bool { return s.Origin.Kind == dnsplan.OriginGenerated && !s.Pinned }

func scopeOf(s dnsplan.RRSet) string {
	if s.Scope == dnsplan.ScopeHostLocal {
		return dnsplan.ScopeHostLocal
	}
	return dnsplan.ScopeGlobal
}

// overlap: two sets of a name and type are both served to some client.
func overlap(a, b dnsplan.RRSet) bool {
	if scopeOf(a) == dnsplan.ScopeGlobal || scopeOf(b) == dnsplan.ScopeGlobal {
		return true
	}
	for _, v := range a.Views {
		if slices.Contains(b.Views, v) {
			return true
		}
	}
	return false
}

func zoneDefault(z *dnsplan.Zone) uint32 {
	if z.DefaultTTL == 0 {
		return 3600
	}
	return z.DefaultTTL
}

// Merge puts the sets of every source (in the order given: the first
// source's zone settings win) into the plan. See the package comment.
func Merge(pl dnsplan.Plan, srcs []Desired) Result {
	out := clonePlan(pl)
	res := Result{Conflicts: []Conflict{}, Overrides: []Override{}, Notes: []Note{}}

	allViews := mergeViews(&out, srcs)

	// Zones the sources serve: created when missing (the first source's
	// settings), served in every view.
	type zoneWant struct {
		dz      DesiredZone
		sources []string
	}
	wants := map[string]*zoneWant{}
	var wantOrder []string
	for _, d := range srcs {
		for _, z := range d.Zones {
			w := wants[z.Name]
			if w == nil {
				w = &zoneWant{dz: z}
				wants[z.Name] = w
				wantOrder = append(wantOrder, z.Name)
			}
			if !slices.Contains(w.sources, d.Source) {
				w.sources = append(w.sources, d.Source)
			}
		}
	}
	zoneAt := map[string]int{}
	for i, z := range out.Zones {
		if _, dup := zoneAt[z.Name]; !dup {
			zoneAt[z.Name] = i
		}
	}
	for _, name := range wantOrder {
		w := wants[name]
		if i, ok := zoneAt[name]; ok {
			z := &out.Zones[i]
			if z.Origin != nil && z.Origin.Kind == dnsplan.OriginGenerated && !slices.Contains(w.sources, z.Origin.Source) {
				z.Origin.Source = w.sources[0]
			}
			continue
		}
		soa := w.dz.SOA
		z := dnsplan.Zone{Name: name, Type: dnsplan.ZonePrimary, DefaultTTL: w.dz.TTL, SOA: &soa, Views: slices.Clone(allViews),
			Origin: &dnsplan.Origin{Kind: dnsplan.OriginGenerated, Source: w.sources[0], Rule: "zone",
				Reason: zoneReason(w.dz.Purpose)}}
		zoneAt[name] = len(out.Zones)
		out.Zones = append(out.Zones, z)
	}

	// Sets.
	type contrib struct {
		src string
		set dnsplan.RRSet
	}
	for zi := range out.Zones {
		z := &out.Zones[zi]
		var kept, prev []dnsplan.RRSet
		for _, s := range z.Records {
			if isManaged(s) {
				prev = append(prev, s)
			} else {
				kept = append(kept, s)
			}
		}
		// Contributions grouped by name and type.
		groups := map[string][]contrib{}
		var order []string
		for _, d := range srcs {
			for _, dz := range d.Zones {
				if dz.Name != z.Name {
					continue
				}
				for _, s := range dz.Sets {
					k := strings.ToLower(s.Owner) + "\x00" + s.Type
					if _, ok := groups[k]; !ok {
						order = append(order, k)
					}
					groups[k] = append(groups[k], contrib{d.Source, s})
				}
			}
		}
		if len(order) > 0 && z.Type != dnsplan.ZonePrimary {
			for _, d := range srcs {
				for _, dz := range d.Zones {
					if dz.Name == z.Name {
						res.Notes = append(res.Notes, Note{Source: d.Source, Zone: z.Name,
							Message: fmt.Sprintf("Zone %s is a %s zone in this plan: the %d sets the appliance generates for it are not added.", z.Name, z.Type, len(dz.Sets))})
					}
				}
			}
			z.Records = kept
			continue
		}
		var added []dnsplan.RRSet
		for _, k := range order {
			cs := groups[k]
			owner, typ := cs[0].set.Owner, cs[0].set.Type
			name := absOwner(owner, z.Name)
			var ks []dnsplan.RRSet // kept sets of the name and type
			for _, s := range kept {
				if strings.EqualFold(s.Owner, owner) && strings.EqualFold(s.Type, typ) {
					ks = append(ks, s)
				}
			}
			// An override: the pinned set stands, the sources' sets don't.
			if p := pinnedOf(ks); p != nil {
				for _, c := range cs {
					res.Overrides = append(res.Overrides, Override{Zone: z.Name, Owner: owner, Name: name, Type: typ, Source: c.src,
						Pinned: slices.Clone(p.Data), Generated: slices.Clone(c.set.Data), Origin: p.Origin, Differs: dataKey(p.Data) != dataKey(c.set.Data)})
				}
				continue
			}
			// Versions: one per distinct data and scope (views).
			type version struct {
				set     dnsplan.RRSet
				sources []string
			}
			var vs []*version
			for _, c := range cs {
				found := false
				for _, v := range vs {
					if dataKey(v.set.Data) == dataKey(c.set.Data) && scopeOf(v.set) == scopeOf(c.set) && slices.Equal(v.set.Views, c.set.Views) {
						v.sources = append(v.sources, c.src)
						found = true
						break
					}
				}
				if !found {
					vs = append(vs, &version{set: c.set, sources: []string{c.src}})
				}
			}
			// A host-local version that is exactly a global one is covered.
			for i := 0; i < len(vs); i++ {
				v := vs[i]
				if scopeOf(v.set) != dnsplan.ScopeHostLocal {
					continue
				}
				for _, g := range vs {
					if scopeOf(g.set) == dnsplan.ScopeGlobal && dataKey(g.set.Data) == dataKey(v.set.Data) {
						vs = append(vs[:i], vs[i+1:]...)
						i--
						break
					}
				}
			}
			// Versions that collide: with a kept set (admin or imported) of
			// other data, or with each other.
			clash := map[int]bool{}
			covered := map[int]bool{}
			keptClash := map[int]bool{}
			for i, v := range vs {
				for j, s := range ks {
					if !overlap(v.set, s) {
						continue
					}
					if dataKey(s.Data) == dataKey(v.set.Data) && scopeOf(s) == scopeOf(v.set) {
						covered[i] = true
						continue
					}
					clash[i], keptClash[j] = true, true
				}
				for j, w := range vs {
					if i != j && overlap(v.set, w.set) && dataKey(v.set.Data) != dataKey(w.set.Data) {
						clash[i] = true
					}
				}
			}
			if len(clash) > 0 {
				c := Conflict{Zone: z.Name, Owner: owner, Name: name, Type: typ}
				for j, s := range ks {
					if keptClash[j] {
						c.Sides = append(c.Sides, Side{Origin: s.Origin, Sources: []string{}, Data: slices.Clone(s.Data), Scope: scopeOf(s),
							Views: nonNil(s.Views), InPlan: true})
					}
				}
				// The version the plan served before stays (when it clashes
				// with no kept set); the others wait for the administrator.
				keep := -1
				for i, v := range vs {
					if clash[i] && keep < 0 && !keptOverlap(v.set, ks) && servedBefore(prev, v.set) {
						keep = i
					}
				}
				for i, v := range vs {
					if clash[i] {
						c.Sides = append(c.Sides, Side{Origin: v.set.Origin, Sources: slices.Clone(v.sources), Data: slices.Clone(v.set.Data),
							Scope: scopeOf(v.set), Views: nonNil(v.set.Views), InPlan: i == keep})
					}
				}
				res.Conflicts = append(res.Conflicts, c)
				if keep >= 0 {
					added = append(added, place(z, vs[keep].set))
				}
			}
			for i, v := range vs {
				if clash[i] || covered[i] {
					continue
				}
				added = append(added, place(z, v.set))
			}
		}
		z.Records = append(kept, added...)
	}

	// Zones the sources made and no longer serve go, unless something not
	// generated is left in them.
	zs := out.Zones[:0]
	for _, z := range out.Zones {
		if z.Origin != nil && z.Origin.Kind == dnsplan.OriginGenerated && wants[z.Name] == nil {
			if len(z.Records) == 0 {
				continue
			}
			res.Notes = append(res.Notes, Note{Source: z.Origin.Source, Zone: z.Name,
				Message: fmt.Sprintf("No appliance serves zone %s any more; it stays for its %d sets that are not generated.", z.Name, len(z.Records))})
		}
		zs = append(zs, z)
	}
	out.Zones = zs
	if out.Zones == nil {
		out.Zones = []dnsplan.Zone{}
	}
	res.Plan = out
	return res
}

// place prepares a source's set for zone z: the TTL is left out where it
// is the zone's default, and a host-local set's view serves the zone.
func place(z *dnsplan.Zone, s dnsplan.RRSet) dnsplan.RRSet {
	s.Data = slices.Clone(s.Data)
	s.Views = slices.Clone(s.Views)
	if s.TTL != nil && *s.TTL == zoneDefault(z) {
		s.TTL = nil
	} else if s.TTL != nil {
		s.TTL = dnsplan.U32(*s.TTL)
	}
	for _, v := range s.Views {
		if !slices.Contains(z.Views, v) {
			z.Views = append(z.Views, v)
		}
	}
	return s
}

func servedBefore(prev []dnsplan.RRSet, s dnsplan.RRSet) bool {
	for _, p := range prev {
		if strings.EqualFold(p.Owner, s.Owner) && p.Type == s.Type && dataKey(p.Data) == dataKey(s.Data) && scopeOf(p) == scopeOf(s) {
			return true
		}
	}
	return false
}

func pinnedOf(ks []dnsplan.RRSet) *dnsplan.RRSet {
	for i := range ks {
		if ks[i].Pinned {
			return &ks[i]
		}
	}
	return nil
}

func keptOverlap(s dnsplan.RRSet, ks []dnsplan.RRSet) bool {
	for _, k := range ks {
		if overlap(s, k) && dataKey(k.Data) != dataKey(s.Data) {
			return true
		}
	}
	return false
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return slices.Clone(l)
}

func zoneReason(purpose string) string {
	switch purpose {
	case "core-5gc":
		return "The core's 5GC zone"
	case "core-epc":
		return "The core's EPC zone"
	case "plmn-parent":
		return "The PLMN's domain: delegates the core and IMS zones"
	case "plmn-pub-parent":
		return "The PLMN's public domain (ePDG, IMS delegation)"
	case "local":
		return "A zone of the core's local records"
	}
	if purpose == "" {
		return "A zone the appliance serves"
	}
	return "A zone the appliance serves (" + purpose + ")"
}

// mergeViews puts the sources' views first (they must match before any
// catch-all), drops the views of sources that no longer need one, adds a
// catch-all "default" view when the plan had none, and removes it again
// when no source needs a view. Every zone served in the last of the other
// views (the catch-all, where a source's queries went before) is served in
// the sources' views too. It returns every view, in order.
func mergeViews(out *dnsplan.Plan, srcs []Desired) []string {
	var want []dnsplan.View
	var wantNames []string
	for _, d := range srcs {
		if d.View == "" || slices.Contains(wantNames, d.View) {
			continue
		}
		mc := slices.Clone(d.ClientAddresses)
		if len(mc) == 0 {
			mc = []string{"none"}
		}
		want = append(want, dnsplan.View{Name: d.View, MatchClients: mc})
		wantNames = append(wantNames, d.View)
	}
	var others []dnsplan.View
	for _, v := range out.Views {
		if !IsSourceView(v.Name) {
			others = append(others, v)
		}
	}
	stale := func(v string) bool { return IsSourceView(v) && !slices.Contains(wantNames, v) }
	for i := range out.Zones {
		z := &out.Zones[i]
		z.Views = slices.DeleteFunc(z.Views, stale)
		for j := range z.Records {
			if len(z.Records[j].Views) > 0 {
				z.Records[j].Views = slices.DeleteFunc(z.Records[j].Views, stale)
			}
		}
	}
	if len(want) == 0 {
		if len(others) == 1 && plainDefault(others[0]) {
			// Only the catch-all Merge added is left: no views.
			out.Views = nil
			for i := range out.Zones {
				if len(out.Zones[i].Views) == 1 && out.Zones[i].Views[0] == DefaultView {
					out.Zones[i].Views = nil
				}
			}
			return nil
		}
		out.Views = others
		return viewNames(others)
	}
	if len(others) == 0 {
		others = []dnsplan.View{{Name: DefaultView, MatchClients: []string{"any"}}}
		for i := range out.Zones {
			if len(out.Zones[i].Views) == 0 {
				out.Zones[i].Views = []string{DefaultView}
			}
		}
	}
	fallback := others[len(others)-1].Name
	for i := range out.Zones {
		z := &out.Zones[i]
		if !slices.Contains(z.Views, fallback) {
			continue
		}
		for _, n := range wantNames {
			if !slices.Contains(z.Views, n) {
				z.Views = append(z.Views, n)
			}
		}
	}
	out.Views = append(want, others...)
	return viewNames(out.Views)
}

func plainDefault(v dnsplan.View) bool {
	return v.Name == DefaultView && slices.Equal(v.MatchClients, []string{"any"}) && len(v.MatchDestinations) == 0 && v.Recursion == "" && len(v.Extra) == 0
}

func viewNames(vs []dnsplan.View) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Name)
	}
	return out
}
