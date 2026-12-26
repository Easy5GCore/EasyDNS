package main

import (
	"context"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/hactl"
)

// The API follows the controller's role by restarting in the other mode. On
// a planned switchover the promoted node serves its floating addresses with
// named's standby view until that restart has applied the active one, so the
// wait is kept short: a standby API reacts to "active" after modeUpAfter
// (the controller publishes it only once the node holds the service and the
// peer let go, so there is nothing to be careful about; the wait only rides
// out one stray reading), polling every modeTick, and the restart is an exec
// of the same process (reexecSelf), not an exit that systemd restarts after
// RestartSec. The way back to standby keeps hactl.Watch's 10 s debounce: a
// restarting controller leaves a stale status for a few seconds, and an
// active API that restarts early would drop the active node's work.
const (
	modeTick    = 100 * time.Millisecond
	modeUpAfter = 300 * time.Millisecond
	modeDown    = 10 * time.Second
)

// watchMode returns true when the API's mode (active = normal mode) must
// change, false when ctx ends first. read is hactl.Control.Mode.
func watchMode(ctx context.Context, read func() (hactl.Mode, error), now func() time.Time, active bool, tick, up, down time.Duration) bool {
	d := &hactl.Debounce{UpAfter: up, DownAfter: down, Active: active}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			m, err := read()
			if err != nil {
				continue
			}
			if d.Observe(m.Active, now()) {
				return true
			}
		}
	}
}

// execFn is syscall.Exec (tests replace it).
var execFn = syscall.Exec

// reexecSelf replaces this process by a fresh copy of the API with the same
// arguments and environment (the systemd credentials and state directory
// stay), so a role change costs the start-up only, not systemd's restart
// delay. It returns only when it could not: the caller then exits with
// exitModeChange and systemd restarts the unit as before.
func reexecSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// An upgrade that replaced the file leaves "(deleted)" on the old path:
	// the new file at that path is what the unit would start.
	exe = strings.TrimSuffix(exe, " (deleted)")
	return execFn(exe, os.Args, os.Environ())
}
