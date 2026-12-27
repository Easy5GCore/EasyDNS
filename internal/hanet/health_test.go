package hanet

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ha"
)

// A clock the test moves.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestHealthWindowSpansCalls(t *testing.T) {
	h, n := newHost(t)
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	n.now = c.now
	win := 60 * time.Second
	check := func(want bool, failing int, detail string) {
		t.Helper()
		got, err := n.Health(t.Context(), ha.RoleActive, win)
		if err != nil {
			t.Fatal(err)
		}
		if got.OK != want || len(got.Failing) != failing || (detail != "" && !strings.Contains(got.Detail, detail)) {
			t.Fatalf("at %s: %+v, want ok=%v failing=%d %q", c.t.Format("15:04:05"), got, want, failing, detail)
		}
	}
	check(true, 0, "")
	// named stops answering on the node's loopback.
	h.namedDown = true
	check(false, 0, "named does not answer on 203.0.113.30 port 53")
	c.t = c.t.Add(30 * time.Second)
	check(false, 0, "")
	c.t = c.t.Add(30 * time.Second) // exactly the window: not yet longer than it
	check(false, 0, "")
	c.t = c.t.Add(time.Second)
	check(false, 1, "")
	// It comes back: the clock starts again the next time it is down.
	h.namedDown = false
	check(true, 0, "")
	h.namedDown = true
	c.t = c.t.Add(time.Hour)
	check(false, 0, "")
	c.t = c.t.Add(61 * time.Second)
	got, _ := n.Health(t.Context(), ha.RoleActive, win)
	if len(got.Failing) != 1 || got.Failing[0] != "named" {
		t.Fatalf("%+v", got)
	}
	// The probe: non-recursive, one try of a second, on the loopback.
	if !slices.Contains(h.events, "dig +norec +time=1 +tries=1 -p 53 @203.0.113.30 . SOA") {
		t.Fatalf("probe: %q", h.events)
	}
}

func TestHealthOnAStandbyChecksNamedAndForgets(t *testing.T) {
	h, n := newHost(t)
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	n.now = c.now
	got, err := n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if err != nil || !got.OK || len(got.Failing) != 0 {
		t.Fatalf("named answering on a standby: %+v %v", got, err)
	}
	h.namedDown = true
	n.Health(t.Context(), ha.RoleActive, time.Minute)
	c.t = c.t.Add(time.Hour)
	got, _ = n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if got.OK || len(got.Failing) != 0 || !strings.Contains(got.Detail, "does not answer") {
		t.Fatalf("a standby whose named does not answer is not ready, never failing: %+v", got)
	}
	if len(n.since) != 0 {
		t.Fatal("the failure clock must not run through a standby period")
	}
}

// An active node where named was never deployed is healthy, with a
// detail: a fresh pair is not stuck on a DNS server nobody configured yet.
// A standby node without named is not ready: a switchover would move the
// floating addresses to a node that does not serve them.
func TestHealthNamedNotDeployed(t *testing.T) {
	for name, undeploy := range map[string]func(h *host){
		"disabled": func(h *host) { h.namedDisabled = true },
		"no files": func(h *host) { _ = os.Remove(h.paths.BindConfig) },
	} {
		h, n := newHost(t)
		h.namedDown = true
		undeploy(h)
		got, err := n.Health(t.Context(), ha.RoleActive, 0)
		if err != nil || !got.OK || len(got.Failing) != 0 || !strings.Contains(got.Detail, "not deployed") {
			t.Fatalf("%s, active: %+v %v", name, got, err)
		}
		for _, r := range []ha.Role{ha.RoleStandby, ha.RoleFault} {
			got, err := n.Health(t.Context(), r, 0)
			if err != nil || got.OK || len(got.Failing) != 0 || !strings.Contains(got.Detail, "not ready") || !strings.Contains(got.Detail, "not deployed") {
				t.Fatalf("%s, %s: %+v %v", name, r, got, err)
			}
		}
	}
}

// A standby node whose named does not serve the standby view (bind-role
// says otherwise) is not ready, even when named answers; the active node
// does not ask.
func TestHealthStandbyNeedsTheStandbyView(t *testing.T) {
	h, n := newHost(t)
	h.notStandby = "named serves the active view, not the standby's (the standby render is pending)"
	got, err := n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if err != nil || got.OK || len(got.Failing) != 0 || !strings.Contains(got.Detail, "not ready to take the service over: named serves the active view") {
		t.Fatalf("standby: %+v %v", got, err)
	}
	if got, _ := n.Health(t.Context(), ha.RoleActive, time.Minute); !got.OK {
		t.Fatalf("active: %+v", got)
	}
	h.notStandby = ""
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); !got.OK || got.Detail != "" {
		t.Fatalf("standby view served: %+v", got)
	}
}

// A BindRole failure never fails a role change; it is logged once and shown
// in the detail until it succeeds.
func TestBindRoleFailureIsReportedNotFatal(t *testing.T) {
	h, n := newHost(t)
	h.failBind = errors.New("named-checkconf: secondary zone needs a primary")
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatalf("a BindRole failure failed the activation: %v", err)
	}
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	if c := strings.Count(h.logs.String(), "named does not match the role"); c != 1 {
		t.Fatalf("logged %d times:\n%s", c, h.logs.String())
	}
	got, _ := n.Health(t.Context(), ha.RoleActive, time.Minute)
	if !got.OK || !strings.Contains(got.Detail, "named does not match the role: named-checkconf") {
		t.Fatalf("health: %+v", got)
	}
	h.failBind = nil
	if err := n.Standby(t.Context(), ha.RoleStandby); err != nil {
		t.Fatal(err)
	}
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); got.Detail != "" {
		t.Fatalf("detail after the recovery: %+v", got)
	}
	if !strings.Contains(h.logs.String(), "named matches the role again") {
		t.Error("the recovery is not logged")
	}
}

// The HA invariants: no OSPF graceful restart; the guard matching the role.
func TestHealthInvariants(t *testing.T) {
	h, n := newHost(t)
	got, err := n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.Guard != "off" || len(got.Invariants) != 1 || !strings.Contains(got.Invariants[0], "egress guard is off") {
		t.Fatalf("standby without the guard: %+v", got)
	}
	if err := n.Guard(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	h.out["vtysh -c show running-config"] = "frr version 10.5.1\nrouter ospf\n ospf router-id 198.51.100.231\n graceful-restart grace-period 120\nexit\n!\n"
	got, _ = n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if got.Guard != "on" || len(got.Invariants) != 1 || !strings.Contains(got.Invariants[0], "graceful-restart") {
		t.Fatalf("graceful restart: %+v", got)
	}
	got, _ = n.Health(t.Context(), ha.RoleActive, time.Minute)
	if len(got.Invariants) != 2 || !strings.Contains(got.Invariants[1], "guard is on on a node that holds") {
		t.Fatalf("active with the guard: %+v", got)
	}
}

func TestGracefulRestartOn(t *testing.T) {
	for cfg, want := range map[string]bool{
		"router ospf\n graceful-restart\nexit\n":                            true,
		"router ospf6\n graceful-restart grace-period 60\nexit\n":           true,
		"router bgp 65001\n bgp graceful-restart\nexit\n":                   false,
		"router ospf\n ospf router-id 1.1.1.1\nexit\n!\ngraceful-restart\n": false,
		"": false,
	} {
		if got := GracefulRestartOn(cfg); got != want {
			t.Errorf("%q: %t, want %t", cfg, got, want)
		}
	}
}

// A planned release hands the service over while named is still on the
// active view: until the standby render has switched it, the node is not
// faulted. The grace covers that one condition only.
func TestHealthReleaseGraceForNamedFollowing(t *testing.T) {
	h, n := newHost(t)
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	n.now = c.now
	n.releaseGrace = 30 * time.Second
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	if err := n.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.notStandby = "named serves the active view, not the standby's (the standby render is pending)"
	c.t = c.t.Add(3 * time.Second)
	got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute)
	if !got.OK || !strings.Contains(got.Detail, "switching to the standby view") {
		t.Fatalf("within the grace: %+v", got)
	}
	// named down is a fault at once, grace or not.
	h.namedDown = true
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); got.OK {
		t.Fatalf("named down in the grace: %+v", got)
	}
	h.namedDown = false
	// A render that failed is a fault at once.
	h.renderFailed = true
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); got.OK {
		t.Fatalf("render failed in the grace: %+v", got)
	}
	h.renderFailed = false
	// named follows: ready, and the grace is spent.
	h.notStandby = ""
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); !got.OK || got.Detail != "" {
		t.Fatalf("named on the standby view: %+v", got)
	}
	h.notStandby = "named serves the active view, not the standby's"
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); got.OK {
		t.Fatalf("a regression after the view was reached: %+v", got)
	}
}

// named never follows: the fault comes once the grace has passed.
func TestHealthReleaseGraceEnds(t *testing.T) {
	h, n := newHost(t)
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	n.now = c.now
	n.releaseGrace = 30 * time.Second
	if err := n.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.notStandby = "named serves the active view, not the standby's (the standby render is pending)"
	c.t = c.t.Add(29 * time.Second)
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); !got.OK {
		t.Fatalf("29 s: %+v", got)
	}
	c.t = c.t.Add(2 * time.Second)
	if got, _ := n.Health(t.Context(), ha.RoleStandby, time.Minute); got.OK || !strings.Contains(got.Detail, "not ready to take the service over") {
		t.Fatalf("past the grace: %+v", got)
	}
	// Without a release (a crash demotion, a restart) there is no grace.
	_, n2 := newHost(t)
	n2.bind = h
	if got, _ := n2.Health(t.Context(), ha.RoleStandby, time.Minute); got.OK {
		t.Fatalf("no release: %+v", got)
	}
}

type pendingRole struct{}

func (pendingRole) Error() string { return "named does not serve the standby view yet" }
func (pendingRole) Pending() bool { return true }

// A role that is only pending (the render has not run yet) is logged as a
// warning, a failure stays an error; both show in Health.
func TestBindRolePendingIsAWarning(t *testing.T) {
	h, n := newHost(t)
	h.failBind = pendingRole{}
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	logs := h.logs.String()
	if !strings.Contains(logs, "level=WARN") || strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, "named does not match the role yet") {
		t.Fatalf("pending role logs:\n%s", logs)
	}
	got, _ := n.Health(t.Context(), ha.RoleActive, time.Minute)
	if !strings.Contains(got.Detail, "named does not match the role") {
		t.Fatalf("health: %+v", got)
	}
}
