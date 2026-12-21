package dnscatalog

import (
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/catalog"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

func options(t *testing.T) *Options {
	t.Helper()
	c, err := catalog.Default()
	if err != nil {
		t.Fatal(err)
	}
	o, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// TestPlanAgainstBINDCatalog validates a plan using Extra options of every
// scope against the embedded BIND catalog.
func TestPlanAgainstBINDCatalog(t *testing.T) {
	o := options(t)
	p := dnsplan.Default()
	if ps := dnsplan.Validate(p, o); len(ps) > 0 {
		t.Fatalf("Default(): %+v", ps)
	}
	p.Server.Extra = []dnsplan.Option{
		{Name: "max-cache-size", Value: "256m"},
		{Name: "version", Value: "none"},
		{Name: "querylog", Value: "yes"},
		{Name: "tcp-clients", Value: "300"},
		{Name: "rate-limit", Value: "{ responses-per-second 20; }"},
		{Name: "check-names", Value: "primary warn"},
		{Name: "check-names", Value: "response ignore"},
		{Name: "listen-on", Value: "{ any; }"},
		{Name: "cookie-secret", Value: `"00112233445566778899aabbccddeeff"`},
		{Name: "turbo-mode", Value: "yes"},
		{Name: "querylog", Value: "maybe"},
	}
	p.Server.Statements = []dnsplan.Option{
		{Name: "server", Value: `192.0.2.1 { bogus yes; }`},
		{Name: "server", Value: `192.0.2.2 { bogus yes; }`},
		{Name: "tls", Value: `local-tls { protocols { TLSv1.3; }; }`},
		{Name: "tls", Value: `other-tls { protocols { TLSv1.3; }; }`},
	}
	p.Views = []dnsplan.View{{Name: "all", MatchClients: []string{"any"}, Extra: []dnsplan.Option{{Name: "minimal-responses", Value: "yes"}}}}
	p.Zones = []dnsplan.Zone{
		{Name: "example.org", Type: dnsplan.ZoneSecondary, Views: []string{"all"}, Primaries: []dnsplan.Remote{{Address: "192.0.2.1"}},
			Extra: []dnsplan.Option{{Name: "zone-statistics", Value: "full"}, {Name: "request-ixfr", Value: "no"}, {Name: "max-refresh-time", Value: "3600"}}},
	}
	want := map[string]string{
		"server.extra[7].name":   "server.listeners",
		"server.extra[8].name":   "secret material",
		"server.extra[9].name":   "no server option",
		"server.extra[10].name":  "BIND takes it once",
		"server.extra[10].value": "one of yes, no",
	}
	got := map[string]bool{}
	for _, pr := range dnsplan.Validate(p, o) {
		w, ok := want[pr.Field]
		if !ok || !strings.Contains(pr.Message, w) {
			t.Errorf("unexpected %s %s: %s", pr.Severity, pr.Field, pr.Message)
			continue
		}
		got[pr.Field] = true
	}
	for f := range want {
		if !got[f] {
			t.Errorf("no problem at %s", f)
		}
	}
}

func TestScopes(t *testing.T) {
	o := options(t)
	for _, c := range []struct {
		scope, name string
		ok          bool
	}{
		{"options", "recursion", true},
		{"view", "recursion", true},
		{"zone", "zone-statistics", true},
		{"zone", "request-ixfr", true},
		{"top", "server", true},
		{"top", "trust-anchors", true},
		{"top", "options.recursion", false},
		{"options", "no-such-option", false},
		{"nowhere", "recursion", false},
	} {
		if _, ok := o.Option(c.scope, c.name); ok != c.ok {
			t.Errorf("Option(%s, %s) ok = %v", c.scope, c.name, ok)
		}
	}
	if s, _ := o.Option("top", "tls"); !s.Multi {
		t.Error("tls statements may repeat")
	}
}
