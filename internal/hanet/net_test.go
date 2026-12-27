package hanet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hanode"
	"github.com/Easy5GCore/EasyDNS/internal/network"
)

func testNode() hanode.Node {
	a := netip.MustParseAddr
	return hanode.Node{ID: hanode.B, Hostname: "b", Management: a("192.0.2.231"), Transit: a("198.51.100.231"), Loopback: a("203.0.113.30"), Link: a("203.0.113.31"),
		Peer: hanode.Peer{ID: hanode.A, Hostname: "a", Management: a("192.0.2.229"), Transit: a("198.51.100.229"), Loopback: a("203.0.113.47"), Link: a("203.0.113.48")}}
}

// host is a fake host: it records what is done to it, in order.
type host struct {
	t      *testing.T
	paths  Paths
	events []string
	// per-command failures
	failFRR error
	daemons string // the daemons file the last ApplyFRR was given
	frrConf string // the conf FRR runs (ApplyFRR of the same is no change)
	logs    bytes.Buffer
	// named: not enabled (never deployed); not answering dig
	namedDisabled, namedDown bool
	// BindRole's failure
	failBind   error
	notStandby string
	// the standby view is missing because the render failed
	renderFailed bool
	// the conf the source renders per role
	floating map[string][]string
	links    map[string]string
	// addresses configured outside the drop-ins (by hand, a leftover), by
	// interface
	extra map[string][]netip.Prefix
	// the guard table as nft lists it ("" for none)
	guard string
	// answers by command text
	out map[string]string
	// own floating stubs reported by vtysh during a kill, for so many reads
	stubReads int
}

func (h *host) Run(_ context.Context, name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	h.events = append(h.events, cmd)
	switch {
	case cmd == "rndc scan":
		return "", nil
	case cmd == "systemctl is-enabled named.service":
		if h.namedDisabled {
			return "disabled\n", errors.New("exit status 1")
		}
		return "enabled\n", nil
	case name == "dig":
		if h.namedDown {
			return ";; communications error: timed out\n", errors.New("exit status 9")
		}
		return ";; ->>HEADER<<- opcode: QUERY, status: REFUSED, id: 1\n", nil
	case name == "nft" && args[0] == "-f":
		b, err := os.ReadFile(args[1])
		if err != nil {
			return "", err
		}
		if strings.Contains(string(b), "chain egress") {
			h.guard = string(b)
		} else {
			h.guard = ""
		}
		return "", nil
	case name == "nft" && args[0] == "list":
		if h.guard == "" {
			return "Error: No such file or directory", errors.New("exit status 1")
		}
		return h.guard, nil
	case name == "ip" && slices.Contains(args, "del"):
		iface := args[len(args)-1]
		p := netip.MustParsePrefix(args[3])
		h.extra[iface] = slices.DeleteFunc(h.extra[iface], func(q netip.Prefix) bool { return q == p })
		return "", nil
	case cmd == "vtysh -c show ip ospf database router self-originate json":
		if h.stubReads > 0 {
			h.stubReads--
			return `{"routerLinkStates":{"areas":{"0.0.0.0":[{"advertisingRouter":"198.51.100.231","routerLinks":{"link0":{"linkType":"Stub Network","networkAddress":"192.0.2.30","networkMask":"255.255.255.255","tos0Metric":59998}}}]}}}`, nil
		}
		return `{"routerLinkStates":{"areas":{"0.0.0.0":[{"advertisingRouter":"198.51.100.231","routerLinks":{}}]}}}`, nil
	case h.out[cmd] != "":
		return h.out[cmd], nil
	}
	return "", nil
}

// ApplyRole is the fake BindRole.
func (h *host) ApplyRole(_ context.Context, active bool) error {
	h.events = append(h.events, fmt.Sprintf("bind active=%t", active))
	return h.failBind
}

// ServesStandby is the fake BindRole's readiness: notStandby says why
// named does not serve the standby view ("" : it does).
func (h *host) ServesStandby() (bool, string) { return h.notStandby == "", h.notStandby }

// StandbyRenderFailed is the fake's RenderFailure.
func (h *host) StandbyRenderFailed() bool { return h.renderFailed }

func (h *host) RoleFiles(_ context.Context, r network.HA) (network.RoleFiles, error) {
	conf := fmt.Sprintf("router-conf active=%t cost=%d\n", r.Active, r.Cost)
	return network.RoleFiles{FRRConf: conf, Daemons: "ospfd=yes\n", Floating: h.floating, Links: h.links}, nil
}

// allAddrs is every interface's addresses: the drop-ins' and the extra.
func (h *host) allAddrs() (map[string][]netip.Prefix, error) {
	out := map[string][]netip.Prefix{}
	for _, iface := range []string{"dummy-dns-auth", "dummy-dns-rec"} {
		as, _ := h.addrs(iface)
		for _, a := range as {
			out[iface] = append(out[iface], netip.PrefixFrom(a, 32))
		}
	}
	for iface, ps := range h.extra {
		out[iface] = append(out[iface], ps...)
	}
	return out, nil
}

func (h *host) ApplyFRR(_ context.Context, conf, daemons string) (bool, error) {
	h.events = append(h.events, "frr "+strings.TrimSpace(conf))
	h.daemons = daemons
	if h.failFRR != nil {
		return false, h.failFRR
	}
	changed := conf != h.frrConf
	h.frrConf = conf
	return changed, nil
}

// addrs reads what networkd would have configured from the drop-ins.
var addrRe = regexp.MustCompile(`(?m)^Address=(\S+)$`)

func (h *host) addrs(iface string) ([]netip.Addr, error) {
	b, err := os.ReadFile(filepath.Join(h.paths.DropinDir, network.FilePrefix+iface+".network.d", dropinName))
	if err != nil {
		return nil, nil
	}
	var out []netip.Addr
	for _, m := range addrRe.FindAllStringSubmatch(string(b), -1) {
		out = append(out, netip.MustParsePrefix(m[1]).Addr())
	}
	return out, nil
}

func newHost(t *testing.T) (*host, *Net) {
	t.Helper()
	dir := t.TempDir()
	h := &host{t: t, extra: map[string][]netip.Prefix{}, out: map[string]string{}, paths: Paths{
		Marker: filepath.Join(dir, "run", "active"), DropinDir: filepath.Join(dir, "networkd"),
		Applied: filepath.Join(dir, "run", "applied.json"), BindConfig: filepath.Join(dir, "keys.conf"),
		GuardFile: filepath.Join(dir, "run", "guard.nft")}}
	h.floating = map[string][]string{
		network.FilePrefix + "dummy-dns-auth.network": {"192.0.2.32/32"},
		network.FilePrefix + "dummy-dns-rec.network":  {"192.0.2.30/32"},
	}
	if err := os.WriteFile(h.paths.BindConfig, []byte("# deployed\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	n := New(testNode(), h, h, WithRunner(h), WithPaths(h.paths), WithAddrs(h.addrs), WithAllAddrs(h.allAddrs), WithSettle(time.Second), WithBindRole(h),
		WithLogger(slog.New(slog.NewTextHandler(&h.logs, nil))), WithClock(func() time.Time { clock = clock.Add(time.Second); return clock }))
	return h, n
}

func (h *host) cmds() []string {
	var out []string
	for _, e := range h.events {
		if !strings.HasPrefix(e, "systemctl is-enabled") && !strings.HasPrefix(e, "dig ") && !strings.HasPrefix(e, "vtysh") && !strings.HasPrefix(e, "nft list") {
			out = append(out, e)
		}
	}
	return out
}

func (h *host) guardOn() bool { return h.guard != "" }

const promoted = 59998 // ha.FloatingCost(2)

func TestActivate(t *testing.T) {
	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	// A promotion stops a running standby rendering first, and again once
	// the marker exists (it cannot start after that).
	want := []string{
		"systemctl stop " + hanode.RenderUnit,
		"frr router-conf active=true cost=59998",
		"networkctl reload",
		"networkctl reconfigure dummy-dns-auth dummy-dns-rec",
		"systemctl stop " + hanode.RenderUnit,
		"rndc scan", // named takes the floating addresses at once
		"bind active=true",
	}
	if got := h.cmds(); !slices.Equal(got, want) {
		t.Fatalf("steps:\n%q\nwant\n%q", got, want)
	}
	b, err := os.ReadFile(filepath.Join(h.paths.DropinDir, network.FilePrefix+"dummy-dns-auth.network.d", "ha.conf"))
	if err != nil || !strings.Contains(string(b), "[Network]\nAddress=192.0.2.32/32\n") {
		t.Fatalf("drop-in: %q %v", b, err)
	}
	if _, err := os.Stat(h.paths.Marker); err != nil {
		t.Fatal("no marker")
	}
	if a, ok := hanode.ReadApplied(h.paths.Applied); !ok || !a.Active || a.Cost != promoted {
		t.Fatalf("applied: %+v", a)
	}
	// Again (the reconcile of an active node): nothing for networkd or
	// named's interfaces to do, no rendering to stop; frr.conf is applied
	// again (a hand edit of the cost is undone), and the BIND role.
	h.events = nil
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	if got := h.cmds(); !slices.Equal(got, []string{"frr router-conf active=true cost=59998", "bind active=true"}) {
		t.Fatalf("second call: %q", got)
	}
	for _, c := range []int{0, -1, 60001, 65535} {
		if err := n.Activate(t.Context(), c); err == nil {
			t.Errorf("cost %d accepted for an active node", c)
		}
	}
}

// A floating address added on the active node just before a failover (an
// adopted legacy /32): this node's standby rendering has not created its
// interface yet. The activation creates the missing files (never one that
// exists), reloads networkd, then writes the drop-ins.
func TestActivateCreatesMissingFloatingInterfaces(t *testing.T) {
	h, n := newHost(t)
	dir := filepath.Join(t.TempDir(), "network")
	n.paths.NetworkDir = dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, network.FilePrefix+"dummy-dns-auth.netdev")
	if err := os.WriteFile(own, []byte("deployed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.floating[network.FilePrefix+"dummy-legacy.network"] = []string{"192.0.2.34/32"}
	h.links = map[string]string{
		network.FilePrefix + "dummy-dns-auth.netdev": "rendered auth\n",
		network.FilePrefix + "dummy-legacy.netdev":   "[NetDev]\nName=dummy-legacy\nKind=dummy\n",
		network.FilePrefix + "dummy-legacy.network":  "[Match]\nName=dummy-legacy\n",
	}
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"dummy-dns-auth.netdev": "deployed\n",
		"dummy-legacy.netdev":   "[NetDev]\nName=dummy-legacy\nKind=dummy\n",
		"dummy-legacy.network":  "[Match]\nName=dummy-legacy\n",
	} {
		if b, err := os.ReadFile(filepath.Join(dir, network.FilePrefix+name)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v, want %q", name, b, err, want)
		}
	}
	want := []string{
		"systemctl stop " + hanode.RenderUnit,
		"frr router-conf active=true cost=59998",
		"networkctl reload",
		"networkctl reload",
		"networkctl reconfigure dummy-dns-auth dummy-dns-rec dummy-legacy",
		"systemctl stop " + hanode.RenderUnit,
		"rndc scan",
		"bind active=true",
	}
	if got := h.cmds(); !slices.Equal(got, want) {
		t.Fatalf("steps:\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(h.logs.String(), "created a floating interface") {
		t.Error("the creation is not logged")
	}
	// Again: the files exist, nothing is created or reloaded.
	h.events = nil
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	if got := h.cmds(); slices.Contains(got, "networkctl reload") {
		t.Errorf("second call reloaded: %q", got)
	}
	// Only EasyDNS's networkd files.
	h.links = map[string]string{"../../etc/passwd": "x"}
	if err := n.Activate(t.Context(), promoted); err == nil {
		t.Error("a file outside the network directory accepted")
	}
}

func TestActivateFailsClosed(t *testing.T) {
	h, n := newHost(t)
	h.failFRR = errors.New("frr-reload failed")
	if err := n.Activate(t.Context(), promoted); err == nil {
		t.Fatal("a failed FRR apply must fail the activation")
	}
	for _, p := range []string{h.paths.Marker, filepath.Join(h.paths.DropinDir, network.FilePrefix+"dummy-dns-auth.network.d")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s exists after a failed activation: nothing may be announced or started", p)
		}
	}
	for _, e := range h.events {
		if strings.HasPrefix(e, "rndc") || strings.HasPrefix(e, "bind ") || strings.HasPrefix(e, "networkctl") {
			t.Errorf("ran %q after the failure", e)
		}
	}
}

func TestActivateRefusesAnotherNodesRouterID(t *testing.T) {
	h, n := newHost(t)
	n.src = srcFunc(func(network.HA) network.RoleFiles {
		return network.RoleFiles{FRRConf: "router ospf\n ospf router-id 198.51.100.229\nexit\n"}
	})
	if err := n.Activate(t.Context(), promoted); err == nil || !strings.Contains(err.Error(), "router id") {
		t.Fatalf("got %v", err)
	}
	if len(h.events) != 0 {
		t.Fatalf("applied something: %q", h.events)
	}
}

type srcFunc func(network.HA) network.RoleFiles

func (f srcFunc) RoleFiles(_ context.Context, h network.HA) (network.RoleFiles, error) {
	return f(h), nil
}

// abandoned is a context whose action the controller abandoned.
func abandoned(t *testing.T) context.Context {
	t.Helper()
	ctx, revoke := ha.NewToken(t.Context())
	revoke()
	return ctx
}

// Every side effect passes the gate: an abandoned action changes nothing.
func TestAbandonedActionChangesNothing(t *testing.T) {
	h, n := newHost(t)
	ctx := abandoned(t)
	for name, f := range map[string]func() error{
		"activate": func() error { return n.Activate(ctx, promoted) },
		"standby":  func() error { return n.Standby(ctx, ha.RoleStandby) },
		"release":  func() error { return n.Release(ctx) },
		"kill":     func() error { return n.Kill(ctx) },
		"guard":    func() error { return n.Guard(ctx, false) },
	} {
		if err := f(); !errors.Is(err, ha.ErrAbandoned) {
			t.Errorf("%s: %v, want ErrAbandoned", name, err)
		}
	}
	if got := h.cmds(); len(got) != 0 {
		t.Fatalf("an abandoned action ran %q", got)
	}
	if _, err := os.Stat(h.paths.Applied); err == nil {
		t.Fatal("an abandoned action wrote the applied file")
	}
}

func TestStandby(t *testing.T) {
	for _, role := range []ha.Role{ha.RoleStandby, ha.RoleFault} {
		h, n := newHost(t)
		if err := n.Activate(t.Context(), promoted); err != nil {
			t.Fatal(err)
		}
		h.events = nil
		if err := n.Standby(t.Context(), role); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"nft -f " + h.paths.GuardFile, // guard first
			"networkctl reload",
			"networkctl reconfigure dummy-dns-auth dummy-dns-rec",
			"frr router-conf active=false cost=0", // the standby render: 65535
			"rndc scan",                           // named lets the addresses go
			"bind active=false",
		}
		if got := h.cmds(); !slices.Equal(got, want) {
			t.Fatalf("%s steps:\n%q\nwant\n%q", role, got, want)
		}
		if !h.guardOn() || !strings.Contains(h.guard, "192.0.2.30, 192.0.2.32") {
			t.Fatalf("guard %q", h.guard)
		}
		// The role's daemons file goes with its frr.conf: a freshly joined
		// node b has ospfd off until it is written (throwaway pair, join).
		if h.daemons != "ospfd=yes\n" {
			t.Fatalf("daemons given to FRR: %q", h.daemons)
		}
		if _, err := os.Stat(h.paths.Marker); err == nil {
			t.Fatal("marker left behind")
		}
		if ents, _ := filepath.Glob(filepath.Join(h.paths.DropinDir, "*", "ha.conf")); len(ents) != 0 {
			t.Fatalf("drop-ins left behind: %v", ents)
		}
		if a, ok := hanode.ReadApplied(h.paths.Applied); !ok || a.Active || a.Cost != ha.CostStandby {
			t.Fatalf("applied: %+v", a)
		}
		// Idempotent.
		h.events = nil
		if err := n.Standby(t.Context(), role); err != nil {
			t.Fatal(err)
		}
		for _, e := range h.events {
			if strings.HasPrefix(e, "networkctl") || e == "rndc scan" {
				t.Errorf("a second release touched networkd or named's interfaces: %q", e)
			}
		}
		if !slices.Contains(h.events, "bind active=false") {
			t.Error("the reconcile does not keep named in the standby role")
		}
	}
	_, n := newHost(t)
	for _, r := range []ha.Role{ha.RoleActive, ha.RolePromoting, ha.RoleDemoting} {
		if err := n.Standby(t.Context(), r); err == nil {
			t.Errorf("Standby(%s) accepted", r)
		}
	}
}

// A standby step that fails is an error, but every step is still taken.
func TestStandbyReportsFailureAfterAllSteps(t *testing.T) {
	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h.failFRR = errors.New("frr down")
	err := n.Standby(t.Context(), ha.RoleStandby)
	if err == nil || !strings.Contains(err.Error(), "frr down") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(h.paths.Marker); err == nil {
		t.Fatal("the marker must be gone even when FRR failed")
	}
}

// Release: the guard, then the addresses; no service stops (named runs on
// both nodes) and named lets the addresses go at once; its role is the
// reconcile's.
func TestRelease(t *testing.T) {
	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h.events = nil
	if err := n.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"nft -f " + h.paths.GuardFile,
		"networkctl reload",
		"networkctl reconfigure dummy-dns-auth dummy-dns-rec",
		"frr router-conf active=false cost=0",
		"rndc scan",
	}
	if got := h.cmds(); !slices.Equal(got, want) {
		t.Fatalf("steps:\n%q\nwant\n%q", got, want)
	}
}

// Kill: guard on, marker off, drop-ins gone, the addresses deleted by
// netlink (a hand-added one too), then it waits for the own router-LSA to
// lose its floating stubs. named is not killed: it runs on both nodes.
func TestKill(t *testing.T) {
	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h.extra["ens20"] = []netip.Prefix{netip.MustParsePrefix("192.0.2.30/24"), netip.MustParsePrefix("198.51.100.5/24")}
	h.stubReads = 2
	h.events = nil
	if err := n.Kill(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"nft -f " + h.paths.GuardFile,
		"ip -4 addr del 192.0.2.30/24 dev ens20",
		"networkctl reload",
	}
	if got := h.cmds(); !slices.Equal(got, want) {
		t.Fatalf("steps:\n%q\nwant\n%q", got, want)
	}
	if h.stubReads != 0 {
		t.Fatal("did not wait for the own router-LSA")
	}
	if _, err := os.Stat(h.paths.Marker); err == nil {
		t.Fatal("marker left behind")
	}
	if ents, _ := filepath.Glob(filepath.Join(h.paths.DropinDir, "*", "ha.conf")); len(ents) != 0 {
		t.Fatalf("drop-ins left behind: %v", ents)
	}
	if !slices.Equal(h.extra["ens20"], []netip.Prefix{netip.MustParsePrefix("198.51.100.5/24")}) {
		t.Fatalf("addresses left: %v", h.extra["ens20"])
	}
	// A floating stub that stays in the own LSA: the kill does not return
	// before its context ends (the controller's deadline, then sysrq).
	h.stubReads = 1 << 30
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := n.Kill(ctx); err == nil || !strings.Contains(err.Error(), "floating stubs") {
		t.Fatalf("kill with a stub left: %v", err)
	}
	for _, e := range h.events {
		if strings.Contains(e, "named") || strings.HasPrefix(e, "systemctl kill") || strings.HasPrefix(e, "systemctl stop --no-block") {
			t.Errorf("a kill touched a service: %q", e)
		}
	}
}

func TestGuard(t *testing.T) {
	h, n := newHost(t)
	if err := n.Guard(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.guard, "elements = { 192.0.2.30, 192.0.2.32 }") || !strings.Contains(h.guard, `oifname != "lo" ip saddr @floating counter drop`) ||
		!strings.Contains(h.guard, "hook postrouting priority 300") {
		t.Fatalf("guard %q", h.guard)
	}
	if st := n.guardState(t.Context()); st != "on" {
		t.Fatalf("state %q", st)
	}
	h.guard = strings.Replace(h.guard, "192.0.2.32", "192.0.2.99", 1)
	if st := n.guardState(t.Context()); st != "partial" {
		t.Fatalf("state with an address missing %q", st)
	}
	if err := n.Guard(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if h.guardOn() || n.guardState(t.Context()) != "off" {
		t.Fatal("guard still on")
	}
	if s := GuardScript(false, nil); !strings.HasPrefix(s, "add table inet "+GuardTable+"\ndelete table inet "+GuardTable) || strings.Contains(s, "chain") {
		t.Fatalf("off script %q", s)
	}
	if s := GuardScript(true, nil); strings.Contains(s, "elements") {
		t.Fatalf("empty set rendered elements: %q", s)
	}
}

// On the throwaway pair the reconcile (every 5 s) logged "applied frr.conf"
// each time, about 12 lines a minute on both nodes: the line is written only
// when FRR's configuration changed.
func TestApplyFRRLogsOnlyChanges(t *testing.T) {
	h, n := newHost(t)
	if err := n.Standby(t.Context(), ha.RoleStandby); err != nil {
		t.Fatal(err)
	}
	if c := strings.Count(h.logs.String(), "applied frr.conf"); c != 1 {
		t.Fatalf("first apply: %d log lines, want 1", c)
	}
	for range 3 {
		if err := n.Standby(t.Context(), ha.RoleStandby); err != nil {
			t.Fatal(err)
		}
	}
	if c := strings.Count(h.logs.String(), "applied frr.conf"); c != 1 {
		t.Fatalf("unchanged re-applies logged: %d lines, want 1", c)
	}
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	if c := strings.Count(h.logs.String(), "applied frr.conf"); c != 2 {
		t.Fatalf("a role change: %d lines, want 2", c)
	}
}

const h0pathsGuardPlaceholder = "<guard>"

// ReleaseStaged: held runs once, after the addresses are off and before the
// slow standby frr.conf; every other step is Release's, in Release's order.
func TestReleaseStaged(t *testing.T) {
	h0, n0 := newHost(t)
	if err := n0.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h0.events = nil
	if err := n0.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	plain := h0.cmds()
	for i := range plain {
		plain[i] = strings.ReplaceAll(plain[i], h0.paths.GuardFile, h0pathsGuardPlaceholder)
	}

	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h.events = nil
	calls := 0
	err := n.ReleaseStaged(t.Context(), func(context.Context) error {
		calls++
		h.events = append(h.events, "HELD")
		if _, err := os.Stat(h.paths.Marker); err == nil {
			t.Error("held ran with the active marker still there")
		}
		if ents, _ := filepath.Glob(filepath.Join(h.paths.DropinDir, "*", "ha.conf")); len(ents) != 0 {
			t.Errorf("held ran with the floating drop-ins still there: %v", ents)
		}
		if !h.guardOn() {
			t.Error("held ran with the guard off")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("held ran %d times", calls)
	}
	var want []string
	for _, c := range plain {
		if strings.HasPrefix(c, "frr router-conf") {
			want = append(want, "HELD")
		}
		want = append(want, strings.ReplaceAll(c, h0pathsGuardPlaceholder, h.paths.GuardFile))
	}
	if got := h.cmds(); !slices.Equal(got, want) {
		t.Fatalf("steps:\n%q\nwant\n%q", got, want)
	}
	held, frr, reconf := -1, -1, -1
	for i, c := range h.cmds() {
		switch {
		case c == "HELD":
			held = i
		case strings.HasPrefix(c, "frr router-conf"):
			frr = i
		case strings.HasPrefix(c, "networkctl reconfigure"):
			reconf = i
		}
	}
	if !(reconf >= 0 && reconf < held && held < frr) {
		t.Fatalf("order: addresses off at %d, held at %d, frr at %d", reconf, held, frr)
	}
}

// A held error aborts the release before the standby frr.conf.
func TestReleaseStagedHeldErrorAborts(t *testing.T) {
	h, n := newHost(t)
	if err := n.Activate(t.Context(), promoted); err != nil {
		t.Fatal(err)
	}
	h.events = nil
	err := n.ReleaseStaged(t.Context(), func(context.Context) error { return errors.New("peer gone") })
	if err == nil || !strings.Contains(err.Error(), "peer gone") {
		t.Fatalf("got %v", err)
	}
	for _, c := range h.cmds() {
		if strings.HasPrefix(c, "frr router-conf") {
			t.Fatalf("the standby frr.conf was applied after a held error: %q", h.cmds())
		}
	}
}
