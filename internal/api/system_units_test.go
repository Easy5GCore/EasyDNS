package api

import "testing"

// FRR and its exporter are on the Services page (Platform) although no
// settings component owns them, and FRR is never reloaded from it.
func TestExtraUnits(t *testing.T) {
	for _, u := range []string{"frr.service", "prometheus-frr-exporter.service", "easydns-api.service", "easydns-agent.service"} {
		if _, ok := extraUnits[u]; !ok {
			t.Errorf("%s is not a managed unit", u)
		}
	}
	if g := extraUnits["frr.service"][2]; g != "host" {
		t.Errorf("frr.service group = %q, want host (the Platform group)", g)
	}
	for _, c := range []struct {
		unit, action string
		refused      bool
	}{
		{"frr.service", "reload", true},
		{"frr.service", "restart", false},
		{"easydns-api.service", "stop", true},
		{"easydns-agent.service", "disable", true},
		{"easydns-api.service", "restart", false},
		{"named.service", "reload", false},
	} {
		if got := unitActionRefused(c.unit, c.action) != ""; got != c.refused {
			t.Errorf("unitActionRefused(%s, %s) refused = %v, want %v", c.unit, c.action, got, c.refused)
		}
	}
}
