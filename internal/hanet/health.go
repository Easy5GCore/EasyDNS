package hanet

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ha"
)

// Health reports named on this node, the HA invariants (no graceful-restart
// under router ospf; the egress guard matching the role) and the guard's
// state. named is not HA-managed, it runs on both nodes: it is healthy when
// it answers a DNS query on the node's own loopback address within a second
// (any answer, REFUSED too). On the active node, named not answering for
// longer than failWindow, over any number of calls, is failing ("named");
// on a node that does not hold the service (standby, fault), OK means it is
// ready to serve the floating addresses: named is deployed, serves the
// standby view (the BindRole's StandbyReadiness) and answers. An active
// node where named was never deployed (named.service not enabled or no DNS
// deployment written) is OK with a detail saying so (a fresh pair must not
// be stuck); a standby node is not ready then. A BindRole failure is in the
// detail.
func (n *Net) Health(ctx context.Context, role ha.Role, failWindow time.Duration) (ha.Health, error) {
	h := n.namedHealth(ctx, role, failWindow)
	if e := n.bindError(); e != "" {
		h.Detail = strings.TrimPrefix(h.Detail+"; named does not match the role: "+e, "; ")
	}
	h.Guard = n.guardState(ctx)
	h.Invariants = n.invariants(ctx, role, h.Guard)
	return h, nil
}

// namedUnit is BIND's unit (Ubuntu's bind9 package).
const namedUnit = "named.service"

// namedCheck is the key of named's failure window.
const namedCheck = "named"

func (n *Net) namedHealth(ctx context.Context, role ha.Role, failWindow time.Duration) ha.Health {
	if !n.namedDeployed(ctx) {
		n.resetFailures()
		if !holds(role) {
			return ha.Health{OK: false, Detail: "not ready to take the service over: named is not deployed on this node (no DNS rendering yet)"}
		}
		return ha.Health{OK: true, Detail: "named is not deployed on this node yet (no DNS deployment)"}
	}
	switching := ""
	if !holds(role) {
		if r, ok := n.bind.(StandbyReadiness); ok {
			if ready, why := r.ServesStandby(); !ready {
				n.resetFailures()
				if !n.inReleaseGrace(r) {
					return ha.Health{OK: false, Detail: "not ready to take the service over: " + why}
				}
				switching = "named is switching to the standby view after the release (" + why + ")"
			} else {
				n.clearRelease()
			}
		}
	}
	if n.namedAnswers(ctx) {
		n.resetFailures()
		return ha.Health{OK: true, Detail: switching}
	}
	h := ha.Health{OK: false, Detail: fmt.Sprintf("named does not answer on %s port 53", n.probeAddr())}
	if role != ha.RoleActive {
		n.resetFailures()
		return h
	}
	now := n.now()
	n.mu.Lock()
	first, ok := n.since[namedCheck]
	if !ok {
		first = now
		n.since[namedCheck] = first
	}
	n.mu.Unlock()
	if now.Sub(first) > failWindow {
		h.Failing = []string{namedCheck}
	}
	return h
}

// inReleaseGrace: a planned release began less than the grace ago and named
// is not on the standby view only because the standby render has not
// finished (it did not fail). The grace covers that one condition: named
// down, or a render that failed, is a fault at once, and named still on the
// old view after the grace is one too.
func (n *Net) inReleaseGrace(r StandbyReadiness) bool {
	if f, ok := r.(RenderFailure); ok && f.StandbyRenderFailed() {
		return false
	}
	n.mu.Lock()
	at, grace := n.releasedAt, n.releaseGrace
	n.mu.Unlock()
	return !at.IsZero() && n.now().Sub(at) < grace
}

func (n *Net) clearRelease() {
	n.mu.Lock()
	n.releasedAt = time.Time{}
	n.mu.Unlock()
}

// namedDeployed: named.service is enabled (the first DNS deployment enables
// it) and a deployment's files are there.
func (n *Net) namedDeployed(ctx context.Context) bool {
	out, _ := n.run.Run(ctx, "systemctl", "is-enabled", namedUnit)
	if strings.TrimSpace(out) != "enabled" {
		return false
	}
	return n.paths.BindConfig == "" || exists(n.paths.BindConfig)
}

// namedAnswers: named answers a non-recursive query on the node's loopback
// within a second (dig exits 0 on any answer, REFUSED and SERVFAIL too, and
// 9 when nothing answered).
func (n *Net) namedAnswers(ctx context.Context) bool {
	_, err := n.run.Run(ctx, "dig", "+norec", "+time=1", "+tries=1", "-p", "53", "@"+n.probeAddr().String(), ".", "SOA")
	return err == nil
}

// probeAddr is the node's own loopback address (127.0.0.1 without one).
func (n *Net) probeAddr() netip.Addr {
	if n.node.Loopback.IsValid() {
		return n.node.Loopback
	}
	return netip.AddrFrom4([4]byte{127, 0, 0, 1})
}

func (n *Net) resetFailures() {
	n.mu.Lock()
	clear(n.since)
	n.mu.Unlock()
}

// invariants are the HA invariants that do not hold.
func (n *Net) invariants(ctx context.Context, role ha.Role, guard string) []string {
	var out []string
	if cfg, err := n.run.Run(ctx, vtysh, "-c", "show running-config"); err == nil && GracefulRestartOn(cfg) {
		out = append(out, "graceful-restart is configured under router ospf (grace-LSAs would keep a dead node routed)")
	}
	switch {
	case holds(role) && guard != "off" && guard != "unknown":
		out = append(out, "the egress guard is "+guard+" on a node that holds the service")
	case !holds(role) && guard != "on" && guard != "unknown":
		out = append(out, "the egress guard is "+guard+" on a node that does not hold the service")
	}
	return out
}

func holds(r ha.Role) bool {
	return r == ha.RoleActive || r == ha.RolePromoting || r == ha.RoleDemoting
}

// GracefulRestartOn reports whether a running configuration has
// graceful-restart under router ospf (or ospf6).
func GracefulRestartOn(cfg string) bool {
	in := false
	for _, l := range strings.Split(cfg, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "router ospf"):
			in = true
		case in && (t == "exit" || t == "!" || (l != "" && l[0] != ' ')):
			in = false
		case in && strings.HasPrefix(t, "graceful-restart"):
			return true
		}
	}
	return false
}
