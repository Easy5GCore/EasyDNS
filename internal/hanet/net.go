// Package hanet is the network part of an EasyDNS HA pair: it reads the
// node's routing view and makes its host match a role (EasyCore-HA's ha
// package decides which). The active node holds the floating service
// addresses; the standby does not, and its egress guard drops anything sent
// from a floating source. named is not HA-managed: it runs on both nodes and
// serves each node's own loopback address; a role change only tells it to
// rescan its interfaces and asks BindRole to make it match the role (which
// node signs and serves the dynamic zones). Everything that makes a node
// active lives under /run, so a node that boots is never active. Every side
// effect passes the controller's gate (ha.Permit): an abandoned action
// changes nothing more.
package hanet

import (
	"context"
	"errors"
	"fmt"
	"github.com/Easy5GCore/EasyCore-HA/ospfview"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hanode"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names, before DefaultPaths
	"github.com/Easy5GCore/EasyDNS/internal/network"
)

// Source renders what a role needs from the replicated network
// configuration (network.Service).
type Source interface {
	RoleFiles(ctx context.Context, h network.HA) (network.RoleFiles, error)
}

// FRR applies a complete frr.conf through the product's own FRR path
// (frr-reload.py's delta, never `systemctl reload frr`). daemons is the
// /etc/frr/daemons a deployment would write for it: it is written, and FRR
// restarted, only when a daemon the configuration needs is off (a freshly
// joined node b); it never turns a daemon off. changed is false when FRR
// already ran conf (nothing was written or reloaded).
type FRR interface {
	ApplyFRR(ctx context.Context, conf, daemons string) (changed bool, err error)
}

// BindRole makes named match the node's role: active, the node is the
// primary of the zones only one node may write (signed and dynamic zones);
// standby, it serves them as secondaries of the active over the pair link.
// Activate calls it once the floating addresses and FRR are in place, and
// Standby on every reconcile (every few seconds): it must be idempotent and
// cheap when nothing changed. Its failure is logged and shown in Health's
// Detail, never fails a promotion (named keeps serving its current files).
type BindRole interface {
	ApplyRole(ctx context.Context, active bool) error
}

// StandbyReadiness is what a BindRole may also tell: whether named serves
// this node's standby view (the active node's signed and dynamic zones as
// secondaries). A standby node whose named does not is not ready to take
// the service over (Health).
type StandbyReadiness interface {
	ServesStandby() (ok bool, why string)
}

// RenderFailure is what a StandbyReadiness may also tell: the standby view
// is not served because reading it or rendering it failed (not merely
// because the render has not run yet). The release grace never covers it.
type RenderFailure interface {
	StandbyRenderFailed() bool
}

// DefaultReleaseGrace is how long after a planned release named may still
// serve the old view while the standby render switches it.
const DefaultReleaseGrace = 90 * time.Second

// Paths are the files the node's activation touches (tests change them).
type Paths struct {
	// Marker exists only while the node is active.
	Marker string
	// DropinDir holds <file>.network.d/ha.conf with the floating addresses.
	DropinDir string
	// Applied records the role the network matches.
	Applied string
	// BindConfig is a file every DNS deployment writes: without it named
	// was never deployed on this node.
	BindConfig string
	// GuardFile is the nftables script of the egress guard.
	GuardFile string
	// NetworkDir holds the persistent networkd files (the activation
	// creates a floating interface's files this node lacks); empty: none
	// are created.
	NetworkDir string
}

// DefaultPaths are the production paths.
func DefaultPaths() Paths {
	return Paths{Marker: hanode.ActiveMarker, DropinDir: hanode.NetworkDropinDir, Applied: hanode.AppliedFile,
		BindConfig: dnsplan.KeysPath, GuardFile: hanode.RunDir + "/guard.nft", NetworkDir: network.NetworkDir}
}

// Net implements ha.Network for one node.
type Net struct {
	node  hanode.Node
	src   Source
	frr   FRR
	bind  BindRole
	run   Runner
	paths Paths
	log   *slog.Logger
	now   func() time.Time
	// addrs lists the addresses of a link (the verification of the
	// drop-ins).
	addrs func(iface string) ([]netip.Addr, error)
	// settle is how long a link may take to take or lose an address.
	settle time.Duration
	// allAddrs lists every interface's addresses (the floating ones found
	// on a node, the kill's deletions).
	allAddrs func() (map[string][]netip.Prefix, error)

	mu    sync.Mutex
	since map[string]time.Time // check -> first seen failing
	float floatCache
	// releasedAt is when the last planned release began (zero: none, or
	// the node holds the service again); releaseGrace bounds how long
	// after it named may still be on the old view without a fault.
	releasedAt   time.Time
	releaseGrace time.Duration
	// bindErr is the last BindRole failure ("" once it succeeds).
	bindErr string
}

// Option configures a Net.
type Option func(*Net)

// WithRunner runs host commands through r.
func WithRunner(r Runner) Option { return func(n *Net) { n.run = r } }

// WithPaths changes the activation paths.
func WithPaths(p Paths) Option { return func(n *Net) { n.paths = p } }

// WithLogger logs the steps to l.
func WithLogger(l *slog.Logger) Option { return func(n *Net) { n.log = l } }

// WithClock replaces the clock.
func WithClock(now func() time.Time) Option { return func(n *Net) { n.now = now } }

// WithAddrs replaces the reading of a link's addresses.
func WithAddrs(f func(iface string) ([]netip.Addr, error)) Option {
	return func(n *Net) { n.addrs = f }
}

// WithBindRole has the role changes and the reconciles call b.
func WithBindRole(b BindRole) Option { return func(n *Net) { n.bind = b } }

// WithReleaseGrace sets how long after a planned release named may still
// serve the old view (the standby render switches it) without the node
// being not ready.
func WithReleaseGrace(d time.Duration) Option { return func(n *Net) { n.releaseGrace = d } }

// WithSettle sets how long a link may take to take or lose an address.
func WithSettle(d time.Duration) Option { return func(n *Net) { n.settle = d } }

// WithAllAddrs replaces the listing of every interface's addresses.
func WithAllAddrs(f func() (map[string][]netip.Prefix, error)) Option {
	return func(n *Net) { n.allAddrs = f }
}

// New returns the network part of the node.
func New(node hanode.Node, src Source, frr FRR, opts ...Option) *Net {
	n := &Net{node: node, src: src, frr: frr, run: execRunner{}, paths: DefaultPaths(), log: slog.Default(), now: time.Now,
		addrs: linkAddrs, allAddrs: hostAddrs, settle: 15 * time.Second, releaseGrace: DefaultReleaseGrace, since: map[string]time.Time{}}
	for _, o := range opts {
		o(n)
	}
	return n
}

var _ ha.Network = (*Net)(nil)

func linkAddrs(iface string) ([]netip.Addr, error) {
	ifc, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, err
	}
	as, err := ifc.Addrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range as {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr())
		}
	}
	return out, nil
}

// hostAddrs lists every interface's addresses.
func hostAddrs() (map[string][]netip.Prefix, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := map[string][]netip.Prefix{}
	for _, ifc := range ifs {
		as, err := ifc.Addrs()
		if err != nil {
			return nil, err
		}
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out[ifc.Name] = append(out[ifc.Name], p)
			}
		}
	}
	return out, nil
}

const dropinName = "ha.conf"

// DropinPath is where the floating addresses of the persistent .network file
// named file live while the node is active (dir: Paths.DropinDir).
func DropinPath(dir, file string) string { return filepath.Join(dir, file+".d", dropinName) }

// DropinContent is the drop-in of a link's floating addresses, exactly as
// activation writes it (so a drop-in written by the pairing is not
// rewritten by the controller).
func DropinContent(addrs []string) string { return dropin(addrs) }

// step runs one side effect through the gate: refused (and nothing done)
// once the controller abandoned the action it belongs to.
func step(ctx context.Context, what string, f func() error) error {
	if err := ha.Permit(ctx); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return f()
}

// Activate makes the host active with the given floating cost (60000 -
// term): frr.conf with the cost, the floating addresses, the marker, the
// target. The controller turned the guard off just before. It can be
// called again and again (the active node's reconcile, which also restores
// a wrong cost).
func (n *Net) Activate(ctx context.Context, cost int) error {
	n.clearRelease()
	if cost < 1 || cost > ha.FloatingCost(0) {
		return fmt.Errorf("floating cost %d is not an active node's (1-%d)", cost, ha.FloatingCost(0))
	}
	h := network.HA{Node: n.node, Active: true, Cost: cost}
	rf, err := n.src.RoleFiles(ctx, h)
	if err != nil {
		return fmt.Errorf("render the active role: %w", err)
	}
	if rf.FRRConf != "" {
		if err := n.node.CheckFRR(rf.FRRConf); err != nil {
			return err
		}
	}
	// A promotion (the marker is not there yet): a standby rendering that
	// runs now would go on changing the host network and FRR under the
	// activation. Stopped before anything changes, and again once
	// the marker exists (no new one starts after that).
	_, statErr := os.Stat(n.paths.Marker)
	promoting := statErr != nil
	if promoting {
		n.log.Info("ha network: activating", "cost", cost)
		if err := step(ctx, "stop the standby rendering", func() error { n.stopRender(ctx); return nil }); err != nil {
			return err
		}
	}
	n.setFloating(rf)
	if err := step(ctx, "record the role", func() error {
		return hanode.WriteApplied(n.paths.Applied, hanode.Applied{Active: true, Cost: cost})
	}); err != nil {
		return err
	}
	if err := n.applyFRR(ctx, rf, "active role, cost "+fmt.Sprint(cost)); err != nil {
		return err
	}
	if err := n.ensureLinks(ctx, rf.Links); err != nil {
		return err
	}
	moved, err := n.writeDropins(ctx, rf.Floating)
	if err != nil {
		return err
	}
	if err := step(ctx, "create the active marker", func() error {
		if err := os.MkdirAll(filepath.Dir(n.paths.Marker), 0o755); err != nil {
			return err
		}
		return os.WriteFile(n.paths.Marker, []byte(n.now().UTC().Format(time.RFC3339)+"\n"), 0o644)
	}); err != nil {
		return err
	}
	if promoting {
		n.log.Info("ha network: created the active marker", "path", n.paths.Marker)
		n.stopRender(ctx)
	}
	return n.applyBind(ctx, true, moved || promoting)
}

// applyBind has named take the addresses (rndc scan, when they moved) and
// match the role (BindRole). Neither failure is returned: named keeps
// serving what it has, the failure is logged and shown in Health. Only an
// abandoned action is.
func (n *Net) applyBind(ctx context.Context, active, scan bool) error {
	if scan {
		if err := step(ctx, "rndc scan", func() error {
			if out, err := n.run.Run(ctx, "rndc", "scan"); err != nil {
				n.log.Warn("ha network: rndc scan (named takes the moved addresses at its next interface scan)", "err", err, "output", strings.TrimSpace(out))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if n.bind == nil {
		return nil
	}
	var berr error
	if err := step(ctx, "apply the BIND role", func() error { berr = n.bind.ApplyRole(ctx, active); return nil }); err != nil {
		return err
	}
	msg := ""
	if berr != nil {
		msg = berr.Error()
	}
	n.mu.Lock()
	prev := n.bindErr
	n.bindErr = msg
	n.mu.Unlock()
	switch {
	case msg != "" && msg != prev && isPending(berr):
		// A role change in progress: named serves the previous role's view
		// until the render of the new one has run. Health shows it until it
		// is done; a render that failed is still an error below.
		n.log.Warn("ha network: named does not match the role yet (it keeps serving its current files until the render finishes)", "active", active, "pending", berr)
	case msg != "" && msg != prev:
		n.log.Error("ha network: named does not match the role (it keeps serving its current files)", "active", active, "err", berr)
	case msg == "" && prev != "":
		n.log.Info("ha network: named matches the role again", "active", active)
	}
	return nil
}

// isPending reports a transitional BindRole answer (the role is being
// applied, nothing failed).
func isPending(err error) bool {
	var p interface{ Pending() bool }
	return errors.As(err, &p) && p.Pending()
}

// bindError is the last BindRole failure, "" when it succeeded.
func (n *Net) bindError() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.bindErr
}

// stopRender stops a running standby rendering (systemctl stop waits until
// it is gone; the unit's stop timeout bounds the wait). A failure is logged,
// not fatal: the rendering itself also stops at its next role check.
func (n *Net) stopRender(ctx context.Context) {
	if out, err := n.run.Run(ctx, "systemctl", "stop", hanode.RenderUnit); err != nil {
		n.log.Warn("ha network: stopping the standby rendering", "err", err, "output", strings.TrimSpace(out))
	}
}

// Standby makes a node that holds nothing match its role (standby or
// fault): guard on first, then no marker, no floating drop-ins or
// addresses, frr.conf for the standby (cost 65535), and named told the role
// (BindRole). named itself keeps running: it serves the node's own
// loopback. Every step runs; the error reports what failed, so a caller
// never takes a half release for a clean one. Idempotent.
func (n *Net) Standby(ctx context.Context, role ha.Role) error {
	if role != ha.RoleStandby && role != ha.RoleFault {
		return fmt.Errorf("role %q holds the service: not a standby role", role)
	}
	var errs []error
	if err := n.Guard(ctx, true); err != nil {
		if errors.Is(err, ha.ErrAbandoned) {
			return err
		}
		errs = append(errs, err)
	}
	moved, err := n.giveBack(ctx, nil)
	if errors.Is(err, ha.ErrAbandoned) {
		return errors.Join(append(errs, err)...)
	}
	errs = append(errs, err, n.applyBind(ctx, false, moved))
	return errors.Join(errs...)
}

// Release gives the service up in release mode: the guard on, the
// addresses off and frr.conf for the standby. No service stops: named runs
// on both nodes and goes on answering on the node's own loopback; the
// standby reconcile that follows tells it the role (BindRole). The
// controller makes the databases read-only after it.
func (n *Net) Release(ctx context.Context) error { return n.ReleaseStaged(ctx, nil) }

// ReleaseStaged is Release that calls held(ctx) once (when it is not nil),
// after the services are stopped, the guard is on and the floating addresses
// are off, and before the slow rest, the standby frr.conf and its reload.
// The controller tells the peer at that point, so it can take the addresses
// at once. Everything after held only makes this node hold less. A held
// error aborts the release (frr.conf for the standby is then left to the
// reconcile that follows). When a step before it failed (the addresses may still be
// on), held is not called and the release fails: the peer must not be told
// too early.
func (n *Net) ReleaseStaged(ctx context.Context, held func(context.Context) error) error {
	n.log.Info("ha network: releasing")
	n.mu.Lock()
	n.releasedAt = n.now()
	n.mu.Unlock()
	var errs []error
	if err := n.Guard(ctx, true); err != nil {
		if errors.Is(err, ha.ErrAbandoned) {
			return err
		}
		errs = append(errs, err)
	}
	moved, err := n.giveBack(ctx, held)
	errs = append(errs, err)
	if moved && !errors.Is(err, ha.ErrAbandoned) {
		// named lets go of the addresses at once (no BindRole: the
		// reconcile's, so the peer is not kept waiting).
		errs = append(errs, step(ctx, "rndc scan", func() error {
			if out, err := n.run.Run(ctx, "rndc", "scan"); err != nil {
				n.log.Warn("ha network: rndc scan", "err", err, "output", strings.TrimSpace(out))
			}
			return nil
		}))
	}
	return errors.Join(errs...)
}

// giveBack is the end of every demotion: no marker, the standby role
// recorded, no floating drop-ins (networkd takes the addresses off),
// frr.conf for the standby. moved: a floating address was taken off.
func (n *Net) giveBack(ctx context.Context, held func(context.Context) error) (moved bool, _ error) {
	var errs []error
	do := func(what string, f func() error) bool {
		err := step(ctx, what, f)
		switch {
		case errors.Is(err, ha.ErrAbandoned):
			errs = append(errs, err)
			return false
		case err != nil:
			n.log.Error("ha network: "+what+" failed", "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
		return true
	}
	if !do("remove the active marker", func() error { return removeIfExists(n.paths.Marker) }) {
		return false, errors.Join(errs...)
	}
	rf, rerr := n.src.RoleFiles(ctx, network.HA{Node: n.node})
	if rerr == nil {
		n.setFloating(rf)
	}
	if !do("record the standby role", func() error {
		return hanode.WriteApplied(n.paths.Applied, hanode.Applied{Active: false, Cost: ha.CostStandby})
	}) {
		return false, errors.Join(errs...)
	}
	if !do("remove the floating addresses", func() (err error) { moved, err = n.writeDropins(ctx, nil); return err }) {
		return moved, errors.Join(errs...)
	}
	if held != nil && len(errs) == 0 {
		if herr := step(ctx, "tell the peer the service is released", func() error { return held(ctx) }); herr != nil {
			return moved, errors.Join(append(errs, fmt.Errorf("released: %w", herr))...)
		}
	}
	if rerr != nil {
		errs = append(errs, fmt.Errorf("render the standby role: %w", rerr))
	} else {
		do("apply frr.conf for the standby role", func() error { return n.applyFRR(ctx, rf, "standby role") })
	}
	return moved, errors.Join(errs...)
}

// Kill gives the service up in kill mode: guard on, marker removed, the
// floating drop-ins removed and the addresses deleted by netlink. No
// service is killed: named runs on both nodes (the guard drops its answers
// from a floating source). It returns once this node's own router-LSA
// carries no floating stub; the rest (networkd, frr.conf, named's role, the
// databases) is the next reconcile's.
func (n *Net) Kill(ctx context.Context) error {
	n.log.Warn("ha network: killing")
	var errs []error
	keep := func(err error) bool {
		if err == nil {
			return true
		}
		errs = append(errs, err)
		return !errors.Is(err, ha.ErrAbandoned)
	}
	if !keep(n.Guard(ctx, true)) {
		return errors.Join(errs...)
	}
	if !keep(step(ctx, "remove the active marker", func() error { return removeIfExists(n.paths.Marker) })) {
		return errors.Join(errs...)
	}
	if !keep(step(ctx, "remove the floating drop-ins", n.removeDropins)) {
		return errors.Join(errs...)
	}
	if !keep(n.deleteFloating(ctx)) {
		return errors.Join(errs...)
	}
	if !keep(step(ctx, "record the standby role", func() error {
		return hanode.WriteApplied(n.paths.Applied, hanode.Applied{Active: false, Cost: ha.CostStandby})
	})) {
		return errors.Join(errs...)
	}
	// Wait: no floating stub in the own LSA.
	for n.ownStubs(ctx) {
		select {
		case <-ctx.Done():
			return errors.Join(append(errs, fmt.Errorf("kill not complete (own floating stubs left): %w", ctx.Err()))...)
		case <-time.After(200 * time.Millisecond):
		}
	}
	if !keep(step(ctx, "networkd reload", func() error { _, err := n.run.Run(ctx, "networkctl", "reload"); return err })) {
		return errors.Join(errs...)
	}
	return errors.Join(errs...)
}

// removeDropins deletes the floating-address drop-ins (files only: the
// addresses are deleted by netlink).
func (n *Net) removeDropins() error {
	paths, _ := filepath.Glob(filepath.Join(n.paths.DropinDir, network.FilePrefix+"*.network.d", dropinName))
	var errs []error
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		_ = os.Remove(filepath.Dir(p))
	}
	return errors.Join(errs...)
}

// deleteFloating deletes every floating address found on any interface.
func (n *Net) deleteFloating(ctx context.Context) error {
	all, err := n.allAddrs()
	if err != nil {
		return fmt.Errorf("list the addresses: %w", err)
	}
	var errs []error
	for _, iface := range sortedKeys(all) {
		for _, p := range all[iface] {
			if !n.isFloating(p.Addr()) {
				continue
			}
			err := step(ctx, "delete "+p.String()+" from "+iface, func() error {
				_, err := n.run.Run(ctx, "ip", "-4", "addr", "del", p.String(), "dev", iface)
				return err
			})
			if errors.Is(err, ha.ErrAbandoned) {
				return err
			}
			if err != nil {
				errs = append(errs, err)
			} else {
				n.log.Warn("ha network: deleted a floating address", "address", p.String(), "interface", iface)
			}
		}
	}
	return errors.Join(errs...)
}

// ownStubs: this node's own router-LSA still carries a floating stub. A
// failed reading (ospfd down: its adjacency drops, nothing it announced is
// routed) counts as no; the addresses are gone by then anyway.
func (n *Net) ownStubs(ctx context.Context) bool {
	rj, err := n.run.Run(ctx, vtysh, "-c", "show ip ospf database router self-originate json")
	if err != nil {
		n.log.Warn("ha network: reading the own router-LSA during a kill", "err", err)
		return false
	}
	rs, err := ospfview.ParseRouterLSAs(rj)
	if err != nil {
		n.log.Warn("ha network: reading the own router-LSA during a kill", "err", err)
		return false
	}
	for _, r := range rs {
		if r.Router != n.node.Transit {
			continue
		}
		for _, l := range r.Links {
			if l.Type == ha.LinkStub && l.Bits == 32 && n.isFloating(l.ID) {
				return true
			}
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (n *Net) applyFRR(ctx context.Context, rf network.RoleFiles, what string) error {
	if rf.FRRConf == "" {
		n.log.Info("ha network: no dynamic routing configured; frr.conf left alone")
		return nil
	}
	if err := n.node.CheckFRR(rf.FRRConf); err != nil {
		return err
	}
	var changed bool
	if err := step(ctx, "apply frr.conf", func() (err error) {
		changed, err = n.frr.ApplyFRR(ctx, rf.FRRConf, rf.Daemons)
		return err
	}); err != nil {
		return fmt.Errorf("apply frr.conf (%s): %w", what, err)
	}
	if changed {
		// Only a real change: the reconcile applies the role every 5 s.
		n.log.Info("ha network: applied frr.conf", "role", what)
	}
	return nil
}

// writeDropins makes the drop-ins under DropinDir exactly floating (file name
// -> addresses) and has networkd take the change: a reload, then a
// reconfigure of the links whose drop-in changed. moved: a drop-in was
// written or removed (named rescans its interfaces).
func (n *Net) writeDropins(ctx context.Context, floating map[string][]string) (moved bool, _ error) {
	changed, err := n.syncDropins(ctx, floating)
	return len(changed) > 0, err
}

func (n *Net) syncDropins(ctx context.Context, floating map[string][]string) (map[string][]string, error) {
	changed := map[string][]string{} // link -> addresses wanted (empty: none)
	// Stale first: a drop-in of ours for a file no longer floating.
	if err := ha.Permit(ctx); err != nil {
		return changed, err
	}
	stale, _ := filepath.Glob(filepath.Join(n.paths.DropinDir, network.FilePrefix+"*.network.d", dropinName))
	for _, p := range stale {
		name := strings.TrimSuffix(filepath.Base(filepath.Dir(p)), ".d")
		if _, keep := floating[name]; keep {
			continue
		}
		if err := os.Remove(p); err != nil {
			return changed, err
		}
		_ = os.Remove(filepath.Dir(p))
		changed[linkOf(name)] = nil
		n.log.Info("ha network: removed a floating-address drop-in", "file", name)
	}
	for name, addrs := range floating {
		dir := filepath.Join(n.paths.DropinDir, name+".d")
		want := dropin(addrs)
		p := filepath.Join(dir, dropinName)
		if old, err := os.ReadFile(p); err == nil && string(old) == want {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return changed, err
		}
		if err := os.WriteFile(p, []byte(want), 0o644); err != nil {
			return changed, err
		}
		changed[linkOf(name)] = addrs
		n.log.Info("ha network: wrote a floating-address drop-in", "file", name, "addresses", addrs)
	}
	if len(changed) == 0 {
		return changed, nil
	}
	links := make([]string, 0, len(changed))
	for l := range changed {
		links = append(links, l)
	}
	slices.Sort(links)
	if err := ha.Permit(ctx); err != nil {
		return changed, err
	}
	if _, err := n.run.Run(ctx, "networkctl", "reload"); err != nil {
		return changed, err
	}
	if _, err := n.run.Run(ctx, "networkctl", append([]string{"reconfigure"}, links...)...); err != nil {
		return changed, err
	}
	// The addresses are really there (or gone) before anything goes on.
	deadline := n.now().Add(n.settle)
	for {
		bad := n.addrMismatch(links, changed)
		if bad == "" {
			return changed, nil
		}
		if n.now().After(deadline) {
			return changed, fmt.Errorf("networkd did not settle: %s", bad)
		}
		select {
		case <-ctx.Done():
			return changed, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// ensureLinks creates the persistent networkd files of the floating
// addresses' interfaces that this node lacks (RoleFiles.Links), reloads
// networkd and waits until the interfaces exist: the drop-ins are written
// for them next. A file that exists is never touched (deployments and the
// standby rendering own them).
func (n *Net) ensureLinks(ctx context.Context, files map[string]string) error {
	if n.paths.NetworkDir == "" || len(files) == 0 {
		return nil
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var created []string
	for _, name := range names {
		if strings.ContainsAny(name, "/\\") || !strings.HasPrefix(name, network.FilePrefix) {
			return fmt.Errorf("floating interface file %q: not a networkd file of EasyDNS", name)
		}
		p := filepath.Join(n.paths.NetworkDir, name)
		switch _, err := os.Stat(p); {
		case err == nil:
			continue
		case !errors.Is(err, os.ErrNotExist):
			return err
		}
		if err := step(ctx, "create "+name, func() error {
			if err := os.MkdirAll(n.paths.NetworkDir, 0o755); err != nil {
				return err
			}
			return os.WriteFile(p, []byte(files[name]), 0o644)
		}); err != nil {
			return err
		}
		created = append(created, name)
		n.log.Warn("ha network: created a floating interface this node lacked (the standby rendering had not run since it was added)", "file", name)
	}
	if len(created) == 0 {
		return nil
	}
	if err := ha.Permit(ctx); err != nil {
		return err
	}
	if _, err := n.run.Run(ctx, "networkctl", "reload"); err != nil {
		return err
	}
	var links []string
	for _, name := range created {
		if l, ok := strings.CutSuffix(name, ".netdev"); ok {
			links = append(links, strings.TrimPrefix(l, network.FilePrefix))
		}
	}
	deadline := n.now().Add(n.settle)
	for _, l := range links {
		for {
			if _, err := n.addrs(l); err == nil {
				break
			}
			if n.now().After(deadline) {
				return fmt.Errorf("networkd did not create %s", l)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	return nil
}

func (n *Net) addrMismatch(links []string, want map[string][]string) string {
	for _, l := range links {
		have, err := n.addrs(l)
		if err != nil {
			return fmt.Sprintf("%s: %v", l, err)
		}
		for _, a := range want[l] {
			p, _ := netip.ParsePrefix(a)
			if !slices.Contains(have, p.Addr()) {
				return fmt.Sprintf("%s lacks %s", l, a)
			}
		}
		if len(want[l]) == 0 {
			// Removed: no floating address may remain.
			for _, a := range have {
				if n.isFloating(a) {
					return fmt.Sprintf("%s still has %s", l, a)
				}
			}
		}
	}
	return ""
}

// dropin is the networkd drop-in of a link's floating addresses.
func dropin(addrs []string) string {
	var b strings.Builder
	b.WriteString("# Managed by EasyDNS HA: the floating addresses of the active node. Lives under /run: gone after a reboot.\n[Network]\n")
	sorted := slices.Clone(addrs)
	slices.Sort(sorted)
	for _, a := range sorted {
		b.WriteString("Address=" + a + "\n")
	}
	return b.String()
}

// linkOf is the interface of a persistent file name.
func linkOf(file string) string {
	return strings.TrimSuffix(strings.TrimPrefix(file, network.FilePrefix), ".network")
}

func removeIfExists(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
