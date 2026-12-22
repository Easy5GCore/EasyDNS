package dnsplan

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRenderDefault(t *testing.T) {
	if _, err := Render(Default(), RenderInput{Now: fixedNow}); err != nil {
		t.Fatalf("Render(Default()): %v", err)
	}
}

func TestNextSerial(t *testing.T) {
	cases := []struct {
		prev uint32
		have bool
		want uint32
	}{
		{0, false, 2026122101},
		{2026122101, true, 2026122102},
		{2026122199, true, 2026122200}, // past nn = 99: tomorrow's number space
		{2026010105, true, 2026122101}, // an older day: today's first
		{3000000000, true, 3000000001}, // ahead of the date: keeps increasing
		{4294967295, true, 1},          // RFC 1982 wrap
	}
	for _, c := range cases {
		if got := NextSerial(c.prev, c.have, fixedNow); got != c.want {
			t.Errorf("NextSerial(%d, %v) = %d, want %d", c.prev, c.have, got, c.want)
		}
	}
}

// TestSerialFollowsContent: a zone keeps its serial while its content is
// unchanged and gets a newer one when it changes; other zones keep theirs.
func TestSerialFollowsContent(t *testing.T) {
	p := minimalPlan()
	first, err := Render(p, RenderInput{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	prior := map[string]ZoneState{}
	for _, z := range first.Zones {
		if !z.Changed || z.Serial != 2026122101 {
			t.Fatalf("first rendering: %+v", z)
		}
		prior[z.Path] = z.State()
	}
	later := fixedNow.Add(3 * time.Hour)
	again, err := Render(p, RenderInput{Prior: prior, Now: later.Add(48 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range again.Zones {
		if z.Changed || z.Serial != 2026122101 {
			t.Errorf("unchanged zone %s: %+v", z.Zone, z)
		}
		if again.Files[z.Path] != first.Files[z.Path] {
			t.Errorf("unchanged zone %s renders differently", z.Zone)
		}
	}
	p.Zones[0].Records[7].Data = []string{"192.0.2.82"}
	changed, err := Render(p, RenderInput{Prior: prior, Now: later})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range changed.Zones {
		switch z.Zone {
		case "example.net":
			if !z.Changed || z.Serial != 2026122102 {
				t.Errorf("changed zone: %+v", z)
			}
			if !strings.Contains(changed.Files[z.Path], " 2026122102 3600 900 ") {
				t.Errorf("the SOA does not carry the new serial")
			}
		default:
			if z.Changed || z.Serial != 2026122101 {
				t.Errorf("untouched zone %s: %+v", z.Zone, z)
			}
		}
	}
}

// TestSerialAboveFloor: a serial a failed deployment wrote (and put back)
// is never reused: the next change goes above it, while an unchanged zone
// keeps its deployed serial.
func TestSerialAboveFloor(t *testing.T) {
	p := minimalPlan()
	first, err := Render(p, RenderInput{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	prior := map[string]ZoneState{}
	floor := map[string]uint32{}
	for _, z := range first.Zones {
		prior[z.Path] = z.State()
		floor[z.Path] = z.Serial + 5 // a failed deployment went this far
	}
	same, err := Render(p, RenderInput{Prior: prior, Floor: floor, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range same.Zones {
		if z.Changed || z.Serial != 2026122101 {
			t.Errorf("unchanged zone %s: %+v", z.Zone, z)
		}
	}
	p.Zones[0].Records[7].Data = []string{"192.0.2.82"}
	changed, err := Render(p, RenderInput{Prior: prior, Floor: floor, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range changed.Zones {
		if z.Zone == "example.net" && (!z.Changed || z.Serial != 2026122107) {
			t.Errorf("changed zone above the floor: %+v", z)
		}
	}
}

// TestSerialNeverGoesBackOnSplit: a zone shared between views gets a file
// per view once it has host-local records; the new file continues from the
// zone's deployed serial instead of restarting at today's first.
func TestSerialNeverGoesBackOnSplit(t *testing.T) {
	p := viewsPlan() // example.net is shared by both views (in-view)
	prior := map[string]ZoneState{}
	out, err := Render(p, RenderInput{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range out.Zones {
		st := z.State()
		if z.Zone == "example.net" {
			st.Serial = 2026122107
		}
		prior[z.Path] = st
	}
	p.Zones[1].Records = append(p.Zones[1].Records, hostLocal(set("local", "A", "127.0.0.53"), "core-01"))
	out, err = Render(p, RenderInput{Prior: prior, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, z := range out.Zones {
		if z.Zone == "example.net" {
			n++
			if z.Serial != 2026122108 {
				t.Errorf("%s: serial %d, want 2026122108", z.Path, z.Serial)
			}
		}
	}
	if n != 2 {
		t.Errorf("example.net has %d files, want one per view", n)
	}
}

// TestSecretsOnlyInKeysConf: the TSIG secret appears in keys.conf and
// nowhere else; the plan's JSON holds only the reference.
func TestSecretsOnlyInKeysConf(t *testing.T) {
	const sentinel = "U0VOVElORUwtc2VjcmV0LXNob3VsZC1ub3QtbGVhaw=="
	p := tsigPlan()
	out, err := Render(p, RenderInput{Secrets: fakeSecrets{"tsig/xfr-example": sentinel, "tsig/ddns-update": sentinel}, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range out.Files {
		has := strings.Contains(content, sentinel)
		if path == KeysPath && !has {
			t.Errorf("keys.conf lacks the secret")
		}
		if path != KeysPath && has {
			t.Errorf("%s holds the secret", path)
		}
		if IsSecretFile(path) != (path == KeysPath) {
			t.Errorf("IsSecretFile(%s) = %v", path, IsSecretFile(path))
		}
	}
	if FileMode(KeysPath) != 0o640 {
		t.Errorf("keys.conf mode %o", FileMode(KeysPath))
	}
}

func TestSecretErrorsDoNotLeak(t *testing.T) {
	const bad = `not-base64" ; include "/etc/shadow`
	_, err := Render(tsigPlan(), RenderInput{Secrets: fakeSecrets{"tsig/xfr-example": bad, "tsig/ddns-update": bad}, Now: fixedNow})
	if err == nil || strings.Contains(err.Error(), bad) || !strings.Contains(err.Error(), "not base64") {
		t.Errorf("err = %v", err)
	}
	_, err = Render(tsigPlan(), RenderInput{Secrets: fakeSecrets{}, Now: fixedNow})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Errorf("missing secret: err = %v", err)
	}
	_, err = Render(tsigPlan(), RenderInput{Now: fixedNow})
	if err == nil || !strings.Contains(err.Error(), "no secret resolver") {
		t.Errorf("no resolver: err = %v", err)
	}
}

func TestRenderRefusesInvalidPlan(t *testing.T) {
	p := minimalPlan()
	p.Zones[0].SOA = nil
	_, err := Render(p, RenderInput{Now: fixedNow})
	if err == nil || !strings.Contains(err.Error(), "zones[0].soa") {
		t.Errorf("err = %v", err)
	}
}

// TestViewsOnlyWhenPlanned: without views, named.conf.local holds no view
// and Ubuntu's root hints stay; with views, the hint zone goes.
func TestViewsOnlyWhenPlanned(t *testing.T) {
	out, err := Render(minimalPlan(), RenderInput{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Files[LocalPath], "view ") || out.Files[RootHintsPath] != stockRootHints {
		t.Error("a plan without views renders views or changes the root hints")
	}
	out, err = Render(viewsPlan(), RenderInput{Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Files[LocalPath], `view "core-01" {`) || strings.Contains(out.Files[RootHintsPath], `zone "."`) {
		t.Error("a plan with views renders no views or keeps the hint zone")
	}
}

// TestRenderIsDeterministic: the zones' order in the plan and Go's map
// order don't change the output.
func TestRenderIsDeterministic(t *testing.T) {
	for _, c := range goldenCases {
		p := c.make()
		a, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: c.node})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(p.Zones)
		for i := range p.Zones {
			slices.Reverse(p.Zones[i].Records)
		}
		b, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: c.node})
		if err != nil {
			t.Fatal(err)
		}
		for path := range a.Files {
			if path == LocalPath && len(p.Views) > 0 {
				continue // in-view follows the view order, not the zone order
			}
			if a.Files[path] != b.Files[path] {
				t.Errorf("%s: %s depends on the plan's order:\n%s", c.name, path, firstDiff(a.Files[path], b.Files[path]))
			}
		}
	}
}

// TestRenderedZonesParseBack: every rendered zone file reads back through
// ParseCanonical into the plan's sets (the import path for migrations).
func TestRenderedZonesParseBack(t *testing.T) {
	for _, c := range goldenCases {
		p := c.make()
		out, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: c.node})
		if err != nil {
			t.Fatal(err)
		}
		lp := localize(p, c.node)
		for _, zf := range out.Zones {
			z := findZone(&lp, zf.Zone, zf.View)
			got, err := ParseCanonical(zf.Zone, out.Files[zf.Path])
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, zf.Path, err)
			}
			compareSets(t, c.name+" "+zf.Path, z, zf.View, got, zf.Serial)
		}
	}
}

func findZone(p *Plan, name, view string) *Zone {
	for i := range p.Zones {
		z := &p.Zones[i]
		if z.Name == name && hasSource(z) && (view == "" || slices.Contains(z.Views, view)) {
			return z
		}
	}
	return nil
}

// compareSets checks that parsed sets equal the zone's sets in a view
// (rdata compared in normal form, TTLs effective).
func compareSets(t *testing.T, what string, z *Zone, view string, got *Canonical, serial uint32) {
	t.Helper()
	if got.SOA == nil || *got.SOA != *z.SOA || got.Serial != serial {
		t.Errorf("%s: SOA %+v serial %d, want %+v %d", what, got.SOA, got.Serial, z.SOA, serial)
	}
	want := map[string][]string{}
	ttl := z.DefaultTTL
	if ttl == 0 {
		ttl = DefaultZoneTTL
	}
	key := func(owner, typ string, t uint32) string {
		return strings.ToLower(owner) + " " + typ + " " + itoa(t)
	}
	for _, vs := range viewSets(z, view) {
		t := ttl
		if vs.set.TTL != nil {
			t = *vs.set.TTL
		}
		for _, d := range vs.set.Data {
			k := key(vs.set.Owner, vs.set.Type, t)
			want[k] = append(want[k], normRData(vs.set.Type, d))
		}
	}
	have := map[string][]string{}
	for _, s := range got.Sets {
		for _, d := range s.Data {
			k := key(s.Owner, s.Type, *s.TTL)
			have[k] = append(have[k], normRData(s.Type, d))
		}
	}
	for k, w := range want {
		h := have[k]
		slices.Sort(w)
		slices.Sort(h)
		if !slices.Equal(w, h) {
			t.Errorf("%s: %s: want %q, got %q", what, k, w, h)
		}
		delete(have, k)
	}
	for k, h := range have {
		t.Errorf("%s: unexpected %s %q", what, k, h)
	}
	if len(got.Unsupported) > 0 {
		t.Errorf("%s: unsupported records %+v", what, got.Unsupported)
	}
}

func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

func TestCanonLess(t *testing.T) {
	// RFC 4034 §6.1's example order.
	order := []string{"example.", "a.example.", "yljkjljk.a.example.", "Z.a.example.", "zABC.a.EXAMPLE.", "z.example.", "*.z.example."}
	for i := 0; i+1 < len(order); i++ {
		if !canonLess(order[i], order[i+1]) {
			t.Errorf("%s should sort before %s", order[i], order[i+1])
		}
		if canonLess(order[i+1], order[i]) {
			t.Errorf("%s should not sort before %s", order[i+1], order[i])
		}
	}
}
