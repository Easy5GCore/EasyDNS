package api

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/configengine"
)

func TestBuildNav(t *testing.T) {
	m, err := BuildNav([]configengine.Component{
		{Name: "dns", Title: "BIND"}, {Name: "chrony", Title: "Time"}, {Name: "grafana", Title: "Grafana"}, {Name: "mystery", Title: "Mystery"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Product != "easydns" {
		t.Errorf("product %q", m.Product)
	}
	known := map[string]bool{}
	for _, p := range auth.AllPermissions {
		known[string(p.Name)] = true
	}
	seen := map[string]bool{}
	var check func(it NavItem, group bool)
	check = func(it NavItem, group bool) {
		if it.Label == "" || it.Icon == "" || (it.Scope != "pair" && it.Scope != "node") {
			t.Errorf("incomplete item %+v", it)
		}
		if it.Permission != "" && !known[it.Permission] {
			t.Errorf("%s: unknown permission %q", it.Path, it.Permission)
		}
		if it.Path == "" && len(it.Children) == 0 {
			t.Errorf("%q has neither a path nor children", it.Label)
		}
		if it.Path != "" {
			if it.Path[0] != '/' || seen[it.Path] {
				t.Errorf("bad or repeated path %q", it.Path)
			}
			seen[it.Path] = true
		}
		for _, c := range it.Children {
			check(c, false)
		}
	}
	ids := []string{}
	for _, s := range m.Sections {
		ids = append(ids, s.ID)
		for _, it := range s.Items {
			check(it, true)
		}
	}
	if want := []string{"monitoring", "dns", "integrations", "system", "admin", "components"}; !slices.Equal(ids, want) {
		t.Errorf("sections %v, want %v", ids, want)
	}
	for _, p := range []string{"/", "/zones", "/ha", "/config/dns", "/config/mystery", "/config/chrony"} {
		if !seen[p] {
			t.Errorf("%s missing", p)
		}
	}
	// Pages that show one node say so; the plan's pages are the pair's.
	scope := map[string]string{}
	for _, s := range m.Sections {
		for _, it := range s.Items {
			scope[it.Path] = it.Scope
		}
	}
	for p, want := range map[string]string{"/zones": "pair", "/deployments": "pair", "/ha": "pair", "/system": "node", "/logs": "node", "/services": "node", "/health": "node", "/network": "node"} {
		if scope[p] != want {
			t.Errorf("%s scope %q, want %q", p, scope[p], want)
		}
	}
	// Components: grouped as the sidebar groups them, unlisted ones in Other.
	last := m.Sections[len(m.Sections)-1]
	var titles []string
	for _, g := range last.Items {
		titles = append(titles, g.Label)
	}
	if want := []string{"DNS", "Platform", "Other"}; !slices.Equal(titles, want) {
		t.Errorf("component groups %v, want %v", titles, want)
	}
	if got := last.Items[1].Children; len(got) != 2 || got[0].Path != "/config/chrony" || got[0].Label != "Time" || got[0].Icon != "Clock" || got[1].Path != "/config/grafana" {
		t.Errorf("platform children: %+v", got)
	}
	// Without components there is no Components section.
	m2, _ := BuildNav(nil)
	if m2.Sections[len(m2.Sections)-1].ID == "components" {
		t.Error("a Components section without components")
	}
}

func TestUINavEndpoint(t *testing.T) {
	e := newOwnerEnv(t, nil)
	if st, _ := e.call("GET", "/ui/nav", "", nil); st != 401 {
		t.Errorf("anonymous: %d", st)
	}
	st, out := e.call("GET", "/ui/nav", e.admin, nil)
	if st != 200 || out["product"] != "easydns" {
		t.Fatalf("nav: %d %v", st, out["_raw"])
	}
	var m NavManifest
	if err := json.Unmarshal([]byte(out["_raw"].(string)), &m); err != nil || len(m.Sections) < 5 || m.Sections[0].Items[0].Path != "/" {
		t.Errorf("manifest: %v %+v", err, m)
	}
}
