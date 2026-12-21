package telecom

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// The fixtures are EasyOpen5GS's own GET /link/dns answers, made by its
// feat/easydns branch's test code (internal/link: BuildDNSManifest of the
// l3-dns-clients golden plan, siteDNSClients, and of core.Defaults with
// testHost; revision 3, generated 2026-12-17T08:00:00Z).
const (
	fixtureL3       = "testdata/easyopen5gs-l3-dns-clients.json"
	fixtureDefaults = "testdata/easyopen5gs-defaults.json"
	authAddr        = "198.51.100.53"
)

func load(t *testing.T, path string) *Manifest {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decode(KindCore, raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// basePlan is a standalone plan answering on 198.51.100.53.
func basePlan() dnsplan.Plan {
	pl := dnsplan.Default()
	pl.Server.Listeners = append(pl.Server.Listeners, dnsplan.Listener{Address: authAddr, Port: 53, Role: dnsplan.RoleAuth})
	return pl
}

// manifestRecords lists a manifest zone's records as Expand does, with the
// loopback NS glue rewritten to the authoritative address.
func manifestRecords(m *Manifest, z Zone) []string {
	ns := map[string]bool{}
	for _, mz := range m.Zones {
		for _, r := range mz.Records {
			if r.Type == "NS" {
				ns[strings.ToLower(r.RData)] = true
			}
		}
	}
	var out []string
	for _, r := range z.Records {
		data, scope := r.RData, r.Scope
		if r.Type == "NS" {
			data = strings.ToLower(data)
		}
		if ns[strings.ToLower(r.Name)] && strings.HasPrefix(data, "127.") {
			data, scope = authAddr, dnsplan.ScopeGlobal
		}
		out = append(out, fmt.Sprintf("%s %d %s %s %s", strings.ToLower(r.Name), r.TTL, r.Type, data, scope))
	}
	sort.Strings(out)
	return out
}

// planRecords lists a plan zone's sets of one source like manifestRecords.
func planRecords(z *dnsplan.Zone, source string) []string {
	dz := DesiredZone{Name: z.Name, TTL: zoneDefault(z)}
	for _, s := range z.Records {
		if s.Origin.Source == source {
			dz.Sets = append(dz.Sets, s)
		}
	}
	out := dz.Expand()
	sort.Strings(out)
	return out
}

func findZone(pl *dnsplan.Plan, name string) *dnsplan.Zone {
	for i := range pl.Zones {
		if pl.Zones[i].Name == name {
			return &pl.Zones[i]
		}
	}
	return nil
}

func errorsOf(ps []dnsplan.Problem) []string {
	var out []string
	for _, p := range ps {
		if p.Severity == dnsplan.SeverityError {
			out = append(out, p.Field+": "+p.Message)
		}
	}
	return out
}

// The l3-dns-clients core: every zone of its manifest becomes a plan zone
// whose records are exactly the manifest's (the loopback NS glue pointing
// to EasyDNS), host-local records only in the core's view, and the plan
// validates.
func TestGoldenL3DNSClients(t *testing.T) {
	m := load(t, fixtureL3)
	pl := basePlan()
	d := Generate(KindCore, "core1.example.net", m, AuthAddress(pl))
	if d.View != "core-8d0c5a8e" || !slices.Contains(d.ClientAddresses, "198.51.100.20") || len(d.ClientAddresses) != len(m.ClientAddresses) {
		t.Fatalf("view %q clients %v", d.View, d.ClientAddresses)
	}
	if d.Records() != m.Count() {
		t.Fatalf("%d records generated, the manifest has %d", d.Records(), m.Count())
	}
	r := Merge(pl, []Desired{d})
	if len(r.Conflicts) != 0 || len(r.Overrides) != 0 {
		t.Fatalf("conflicts %+v overrides %+v", r.Conflicts, r.Overrides)
	}
	if es := errorsOf(dnsplan.Validate(r.Plan, nil)); len(es) > 0 {
		t.Fatalf("the merged plan doesn't validate:\n%s", strings.Join(es, "\n"))
	}
	if len(r.Plan.Views) != 2 || r.Plan.Views[0].Name != "core-8d0c5a8e" || r.Plan.Views[1].Name != DefaultView {
		t.Fatalf("views %+v", r.Plan.Views)
	}
	hostLocal := 0
	for _, mz := range m.Zones {
		z := findZone(&r.Plan, mz.Name)
		if z == nil {
			t.Fatalf("zone %s missing", mz.Name)
		}
		if z.Origin == nil || z.Origin.Kind != dnsplan.OriginGenerated || z.Origin.Source != m.InstanceID || z.SOA == nil ||
			z.SOA.MName != mz.SOA.MName || z.DefaultTTL != uint32(mz.TTL) || !slices.Equal(z.Views, []string{"core-8d0c5a8e", DefaultView}) {
			t.Errorf("zone %s: %+v", z.Name, z)
		}
		if got, want := planRecords(z, m.InstanceID), manifestRecords(m, mz); !slices.Equal(got, want) {
			t.Errorf("%s:\n plan     %v\n manifest %v", mz.Name, got, want)
		}
		for _, s := range z.Records {
			if s.Origin.Kind != dnsplan.OriginGenerated || s.Origin.Rule == "" || s.Origin.Reason == "" {
				t.Errorf("%s %s %s: origin %+v", z.Name, s.Owner, s.Type, s.Origin)
			}
			if s.Scope == dnsplan.ScopeHostLocal {
				hostLocal++
				if !slices.Equal(s.Views, []string{"core-8d0c5a8e"}) {
					t.Errorf("host-local %s views %v", s.Owner, s.Views)
				}
			}
			if s.Owner == "ns" && s.Type == "A" && (s.Data[0] != authAddr || s.Scope == dnsplan.ScopeHostLocal) {
				t.Errorf("%s: glue %+v", z.Name, s)
			}
		}
	}
	if hostLocal != 2 { // metrics.hss and metrics.pcrf (127.0.9.x)
		t.Errorf("%d host-local sets", hostLocal)
	}

	// The golden plan.
	golden := filepath.Join("testdata", "easyopen5gs-l3-dns-clients.plan.golden.json")
	got, _ := json.MarshalIndent(struct {
		Views []dnsplan.View `json:"views"`
		Zones []dnsplan.Zone `json:"zones"`
		Notes []string       `json:"notes"`
	}{r.Plan.Views, r.Plan.Zones, d.Notes}, "", "  ")
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (go test ./internal/telecom -update)", err)
	}
	if string(got) != string(want) {
		t.Errorf("the merged plan differs from %s (go test ./internal/telecom -update, then review the diff)", golden)
	}

	// Merging again changes nothing.
	again := Merge(r.Plan, []Desired{d})
	if a, b := mustJSON(again.Plan), mustJSON(r.Plan); a != b {
		t.Error("Merge is not idempotent")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Without a listener off the loopback the glue points to the first listener.
func TestAuthAddress(t *testing.T) {
	pl := dnsplan.Default()
	if a := AuthAddress(pl); a != "127.0.0.1" {
		t.Errorf("default plan: %s", a)
	}
	pl.Server.Listeners = append(pl.Server.Listeners, dnsplan.Listener{Address: "203.0.113.31", Role: dnsplan.RoleRecursive},
		dnsplan.Listener{Address: "2001:db8::30", Role: dnsplan.RoleAuth}, dnsplan.Listener{Address: "203.0.113.30", Role: dnsplan.RoleBoth})
	if a := AuthAddress(pl); a != "203.0.113.30" {
		t.Errorf("auth listener: %s", a)
	}
}

// An appliance that deployed nothing asks for nothing; a wrong schema is
// refused.
func TestUndeployedAndSchema(t *testing.T) {
	m := load(t, fixtureL3)
	m.Deployed = false
	if d := Generate(KindCore, "c", m, authAddr); len(d.Zones) != 0 || d.View != "" {
		t.Errorf("undeployed: %+v", d)
	}
	if _, err := Decode(KindCore, []byte(`{"schema":"easyims.dns/v1","instance_id":"x"}`)); err == nil {
		t.Error("a foreign schema was accepted")
	}
	if _, err := Decode(KindCore, []byte(`{"schema":"easyopen5gs.dns/v1"}`)); err == nil {
		t.Error("a manifest without instance_id was accepted")
	}
}

// secondCore is the l3 core with another identity and its AMF moved.
func secondCore(t *testing.T, amf string) *Manifest {
	m := load(t, fixtureL3)
	m.InstanceID = "5e1f2a3b-0c4d-4e5f-8a6b-7c8d9e0f1a2b"
	for i := range m.Zones {
		for j := range m.Zones[i].Records {
			r := &m.Zones[i].Records[j]
			if r.Rule == "nf.address" && strings.HasPrefix(r.Name, "amf.") {
				r.RData = amf
			}
		}
	}
	m.ClientAddresses = []string{"198.51.100.21"}
	return m
}

// Two cores of one PLMN: what they agree on is served once; the AMF they
// disagree on is a conflict that keeps the version served before, and is
// never resolved by the merge.
func TestConflictBetweenTwoCores(t *testing.T) {
	pl := basePlan()
	a := Generate(KindCore, "core1", load(t, fixtureL3), AuthAddress(pl))
	first := Merge(pl, []Desired{a})
	b := Generate(KindCore, "core2", secondCore(t, "192.0.2.204"), AuthAddress(pl))
	r := Merge(first.Plan, []Desired{a, b})
	if len(r.Conflicts) != 1 {
		t.Fatalf("conflicts %+v", r.Conflicts)
	}
	c := r.Conflicts[0]
	if c.Zone != "5gc.mnc001.mcc001.3gppnetwork.org" || c.Owner != "amf" || c.Type != "A" || len(c.Sides) != 2 ||
		!c.Sides[0].InPlan || c.Sides[1].InPlan || !c.Involves(b.Source) || !c.Involves(a.Source) {
		t.Fatalf("conflict %+v", c)
	}
	z := findZone(&r.Plan, c.Zone)
	var amf []string
	nsSets := 0
	for _, s := range z.Records {
		if s.Owner == "amf" && s.Type == "A" {
			amf = append(amf, s.Data...)
		}
		if s.Owner == "@" && s.Type == "NS" {
			nsSets++
		}
	}
	if !slices.Equal(amf, []string{"192.0.2.104"}) || nsSets != 1 {
		t.Errorf("amf %v, %d apex NS sets", amf, nsSets)
	}
	if es := errorsOf(dnsplan.Validate(r.Plan, nil)); len(es) > 0 {
		t.Fatalf("plan: %v", es)
	}
	// Each core has its view; zones are served in both.
	if len(r.Plan.Views) != 3 || !slices.Contains(z.Views, ViewName(KindCore, b.Source)) {
		t.Errorf("views %+v zone views %v", r.Plan.Views, z.Views)
	}
	// From scratch neither version is served.
	if r2 := Merge(pl, []Desired{a, b}); len(r2.Conflicts) != 1 || r2.Conflicts[0].Sides[0].InPlan || r2.Conflicts[0].Sides[1].InPlan {
		t.Errorf("fresh conflict %+v", r2.Conflicts)
	}

	// The administrator pins core1's version: an override, no conflict.
	pinned := clonePlan(r.Plan)
	pz := findZone(&pinned, c.Zone)
	for j := range pz.Records {
		if pz.Records[j].Owner == "amf" && pz.Records[j].Type == "A" {
			pz.Records[j].Pinned = true
		}
	}
	r3 := Merge(pinned, []Desired{a, b})
	if len(r3.Conflicts) != 0 || len(r3.Overrides) != 2 || r3.Overrides[0].Differs || !r3.Overrides[1].Differs {
		t.Errorf("after the pin: conflicts %+v overrides %+v", r3.Conflicts, r3.Overrides)
	}
}

// A host-local record of one core that another core serves globally with
// other data is a conflict too (both reach the first core's view).
func TestConflictHostLocalAgainstGlobal(t *testing.T) {
	pl := basePlan()
	a := Generate(KindCore, "core1", load(t, fixtureL3), AuthAddress(pl))
	b := Generate(KindCore, "core2", load(t, fixtureDefaults), AuthAddress(pl))
	r := Merge(pl, []Desired{a, b})
	names := map[string]bool{}
	for _, c := range r.Conflicts {
		names[c.Owner] = true
	}
	// metrics.smf, .upf, .amf, .pcf (5GC) and metrics.mme (EPC): core1
	// serves them globally, core2 on its loopback.
	for _, n := range []string{"metrics.smf", "metrics.upf", "metrics.amf", "metrics.pcf", "metrics.mme"} {
		if !names[n] {
			t.Errorf("no conflict on %s (%v)", n, names)
		}
	}
	// metrics.hss and metrics.pcrf: both on the loopback, each in its view.
	if names["metrics.hss"] || names["metrics.pcrf"] {
		t.Errorf("host-local sets of two views conflict: %v", names)
	}
	if es := errorsOf(dnsplan.Validate(r.Plan, nil)); len(es) > 0 {
		t.Fatalf("plan: %v", es)
	}
}

// Administrator sets are never removed; one with other data than a source's
// is a conflict; one with the same data covers the source's.
func TestAdminSets(t *testing.T) {
	pl := basePlan()
	pl.Zones = append(pl.Zones, dnsplan.Zone{Name: "5gc.mnc001.mcc001.3gppnetwork.org", Type: dnsplan.ZonePrimary,
		SOA: &dnsplan.SOA{MName: "ns.example.net.", RName: "hostmaster.example.net.", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
		Records: []dnsplan.RRSet{
			{Owner: "@", Type: "NS", Data: []string{"ns.5gc.mnc001.mcc001.3gppnetwork.org."}},
			{Owner: "nrf", Type: "A", Data: []string{"192.0.2.105"}},
			{Owner: "amf", Type: "A", Data: []string{"192.0.2.9"}},
			{Owner: "www", Type: "A", Data: []string{"192.0.2.80"}},
		}})
	a := Generate(KindCore, "core1", load(t, fixtureL3), AuthAddress(pl))
	r := Merge(pl, []Desired{a})
	if len(r.Conflicts) != 1 || r.Conflicts[0].Owner != "amf" || len(r.Conflicts[0].Sides) != 2 || r.Conflicts[0].Sides[0].Origin.Kind != "" {
		t.Fatalf("conflicts %+v", r.Conflicts)
	}
	z := findZone(&r.Plan, "5gc.mnc001.mcc001.3gppnetwork.org")
	if z.Origin != nil || z.DefaultTTL != 0 {
		t.Errorf("the administrator's zone was taken over: %+v", z)
	}
	count := map[string]int{}
	for _, s := range z.Records {
		count[s.Owner+" "+s.Type]++
		if s.Owner == "smf" && (s.TTL == nil || *s.TTL != 300) {
			t.Errorf("smf TTL %v (the zone's default is 3600)", s.TTL)
		}
	}
	if count["@ NS"] != 1 || count["nrf A"] != 1 || count["amf A"] != 1 || count["www A"] != 1 || count["smf A"] != 1 {
		t.Errorf("sets %v", count)
	}
	// The source goes: its sets and zones go, the administrator's stay.
	gone := Merge(r.Plan, nil)
	z = findZone(&gone.Plan, "5gc.mnc001.mcc001.3gppnetwork.org")
	if z == nil || len(z.Records) != 4 || findZone(&gone.Plan, "epc.mnc001.mcc001.3gppnetwork.org") != nil {
		t.Fatalf("after removal: %+v", gone.Plan.Zones)
	}
	if len(gone.Plan.Views) != 0 || len(z.Views) != 0 {
		t.Errorf("views left: %+v / %v", gone.Plan.Views, z.Views)
	}
}

// A generated set that is no longer produced goes; one that changes is
// replaced; a zone the administrator added records to stays.
func TestRevision(t *testing.T) {
	pl := basePlan()
	m := load(t, fixtureL3)
	r := Merge(pl, []Desired{Generate(KindCore, "c", m, authAddr)})
	m2 := load(t, fixtureL3)
	for i := range m2.Zones {
		var recs []Record
		for _, rec := range m2.Zones[i].Records {
			if strings.HasPrefix(rec.Name, "bsf.") {
				continue
			}
			if strings.HasPrefix(rec.Name, "nrf.") {
				rec.RData = "192.0.2.115"
			}
			recs = append(recs, rec)
		}
		m2.Zones[i].Records = recs
	}
	m2.Zones = slices.DeleteFunc(m2.Zones, func(z Zone) bool { return z.Name == "wo.example.net" })
	pl2 := r.Plan
	wo := findZone(&pl2, "wo.example.net")
	wo.Records = append(wo.Records, dnsplan.RRSet{Owner: "www", Type: "A", Data: []string{"192.0.2.62"}},
		dnsplan.RRSet{Owner: "@", Type: "NS", Data: []string{"ns1.example.net."}})
	r2 := Merge(pl2, []Desired{Generate(KindCore, "c", m2, authAddr)})
	z := findZone(&r2.Plan, "5gc.mnc001.mcc001.3gppnetwork.org")
	for _, s := range z.Records {
		if s.Owner == "bsf" {
			t.Error("bsf stayed")
		}
		if s.Owner == "nrf" && s.Data[0] != "192.0.2.115" {
			t.Errorf("nrf %v", s.Data)
		}
	}
	wo = findZone(&r2.Plan, "wo.example.net")
	if wo == nil || len(wo.Records) != 2 || len(r2.Notes) != 1 {
		t.Fatalf("wo.example.net %+v notes %+v", wo, r2.Notes)
	}
	if es := errorsOf(dnsplan.Validate(r2.Plan, nil)); len(es) > 0 {
		t.Fatalf("plan: %v", es)
	}
}

// Administrator views: the source's view goes first and serves what the
// catch-all view serves.
func TestAdminViews(t *testing.T) {
	pl := basePlan()
	pl.Views = []dnsplan.View{{Name: "inside", MatchClients: []string{"10.0.0.0/8"}}, {Name: "outside", MatchClients: []string{"any"}}}
	pl.Zones = []dnsplan.Zone{
		{Name: "example.net", Type: dnsplan.ZonePrimary, Views: []string{"inside"}, SOA: &dnsplan.SOA{MName: "ns.example.net.", RName: "h.example.net.", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
			Records: []dnsplan.RRSet{{Owner: "@", Type: "NS", Data: []string{"ns.example.net."}}, {Owner: "ns", Type: "A", Data: []string{"10.0.0.53"}}}},
		{Name: "example.org", Type: dnsplan.ZonePrimary, Views: []string{"outside"}, SOA: &dnsplan.SOA{MName: "ns.example.org.", RName: "h.example.org.", Refresh: 3600, Retry: 900, Expire: 604800, Minimum: 300},
			Records: []dnsplan.RRSet{{Owner: "@", Type: "NS", Data: []string{"ns.example.org."}}, {Owner: "ns", Type: "A", Data: []string{"192.0.2.53"}}}},
	}
	r := Merge(pl, []Desired{Generate(KindCore, "c", load(t, fixtureL3), authAddr)})
	if names := viewNames(r.Plan.Views); !slices.Equal(names, []string{"core-8d0c5a8e", "inside", "outside"}) {
		t.Fatalf("views %v", names)
	}
	if v := findZone(&r.Plan, "example.net").Views; !slices.Equal(v, []string{"inside"}) {
		t.Errorf("example.net views %v", v)
	}
	if v := findZone(&r.Plan, "example.org").Views; !slices.Equal(v, []string{"outside", "core-8d0c5a8e"}) {
		t.Errorf("example.org views %v", v)
	}
	if es := errorsOf(dnsplan.Validate(r.Plan, nil)); len(es) > 0 {
		t.Fatalf("plan: %v", es)
	}
	back := Merge(r.Plan, nil)
	if names := viewNames(back.Plan.Views); !slices.Equal(names, []string{"inside", "outside"}) || !slices.Equal(findZone(&back.Plan, "example.org").Views, []string{"outside"}) {
		t.Errorf("after removal %v", names)
	}
}

// A zone the plan holds as a secondary gets no generated sets.
func TestSecondaryZone(t *testing.T) {
	pl := basePlan()
	pl.Zones = []dnsplan.Zone{{Name: "wo.example.net", Type: dnsplan.ZoneSecondary, Primaries: []dnsplan.Remote{{Address: "192.0.2.113"}}}}
	r := Merge(pl, []Desired{Generate(KindCore, "c", load(t, fixtureL3), authAddr)})
	z := findZone(&r.Plan, "wo.example.net")
	if len(z.Records) != 0 || len(r.Notes) != 1 {
		t.Errorf("records %v notes %v", z.Records, r.Notes)
	}
}
