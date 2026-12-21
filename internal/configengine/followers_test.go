package configengine

import (
	"slices"
	"strings"
	"testing"
)

// BIND is managed as its whole directory (stock files included),
// validated by named-checkconf -z on named.conf and reloaded; TSIG
// secrets are always masked.
func TestDNSComponent(t *testing.T) {
	var c Component
	for _, x := range DefaultComponents() {
		if x.Name == "dns" {
			c = x
		}
	}
	if c.Root != "/etc/bind" || len(c.Include) != 0 || c.Validator != "named-checkconf" || c.Entry != "named.conf" ||
		c.Apply != "reload" || !slices.Equal(c.Units, []string{"named.service"}) || !slices.Contains(c.SecretKeys, "secret") {
		t.Fatalf("dns: %+v", c)
	}
	for _, rel := range []string{"named.conf", "named.conf.options", "named.conf.default-zones", "db.root", "zones/db.example.net", "keys/tsig.key"} {
		if !c.includes(rel) {
			t.Errorf("dns: %s not managed", rel)
		}
	}
	for _, x := range DefaultComponents() {
		if strings.HasPrefix(x.Root, "/etc/systemd/resolved.conf.d") || slices.ContainsFunc(x.Files, func(f string) bool { return strings.Contains(f, "resolved.conf.d") }) {
			t.Errorf("%s manages a resolver drop-in", x.Name)
		}
	}
}

func TestFollowersOnceAndNotOwnUnits(t *testing.T) {
	c := Component{Name: "x", Units: []string{"a.service"}, Apply: "reload", Followers: []Follower{
		{Path: "/f1", Unit: "b.service", Why: "b reads f1."},
		{Path: "/f2", Unit: "b.service", Why: "b reads f2."},
		{Path: "/f2", Unit: "a.service", Why: "a is its own."},
	}}
	units, why := c.followers([]string{"/f1", "/f2"})
	if !slices.Equal(units, []string{"b.service"}) || why != "b reads f1. b reads f2." {
		t.Fatalf("followers: %v %q", units, why)
	}
	if got := c.withFollowers([]string{"/f1"}); got.Apply != "reload" || !slices.Equal(got.Units, []string{"a.service", "b.service"}) {
		t.Fatalf("withFollowers: %+v", got)
	}
	none := Component{Name: "y", Apply: "none", Followers: c.Followers}
	if got := none.withFollowers([]string{"/f1"}); got.Apply != "restart" || !slices.Equal(got.Units, []string{"b.service"}) {
		t.Fatalf("withFollowers of an apply-none component: %+v", got)
	}
}
