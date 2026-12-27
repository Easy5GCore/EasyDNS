package hadns

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
)

// RoleHook is the HA controller's hook (hanet.BindRole) that keeps named
// matching the node's role. It reads bind-role.json, the view named was
// last made to serve, and never blocks:
//   - active: named serves the active view once a deployment or the API's
//     takeover after its restart rendered it; until then it says so (the
//     controller shows it in Health's detail).
//   - standby: named serves the standby view once the standby render
//     rendered it; until then the render is started (without waiting, at
//     most every MinGap, every FailGap after a failed render) and the hook
//     says it is pending.
//
// It is called every few seconds: one small file read per call.
type RoleHook struct {
	// Path is bind-role.json ("": hapeer.RoleFile).
	Path string
	// Start starts the standby render without waiting for it (systemctl
	// start --no-block easydns-ha-render.service).
	Start func(ctx context.Context) error
	// MinGap and FailGap space the starts (0: 30 s and 2 min).
	MinGap, FailGap time.Duration
	// Now is the clock (tests).
	Now func() time.Time

	mu      sync.Mutex
	started time.Time
}

func (h *RoleHook) path() string {
	if h.Path == "" {
		return hapeer.RoleFile
	}
	return h.Path
}

func (h *RoleHook) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// pendingError is a role that is not applied yet because the render that does
// it is still to run or running (a role change in progress), not because it
// failed: hanet logs it as a warning, not an error.
type pendingError struct{ msg string }

func (e *pendingError) Error() string { return e.msg }

// Pending marks the error as transitional (see hanet.Pending).
func (e *pendingError) Pending() bool { return true }

// pending is a transitional error, or a plain one when the last render failed.
func pending(msg, lastErr string) error {
	if lastErr != "" {
		return errors.New(msg + "; its last attempt failed: " + lastErr)
	}
	return &pendingError{msg}
}

// ApplyRole implements hanet.BindRole.
func (h *RoleHook) ApplyRole(ctx context.Context, active bool) error {
	r, ok, err := hapeer.ReadBindRole(h.path())
	if err != nil {
		ok = false
	}
	if active {
		switch {
		case ok && r.Role == dnsplan.NodeActive:
			return nil
		case ok && r.Role == dnsplan.NodeStandby:
			return pending("named still serves the standby view; the API applies the active one after its restart (the job \"Serve as the active node of the pair\")", r.Error)
		}
		return &pendingError{"the view named serves is not recorded yet; the API's next DNS deployment (or its takeover after its restart) applies the active one"}
	}
	if ok && r.Role == dnsplan.NodeStandby {
		return nil
	}
	gap, failGap := h.MinGap, h.FailGap
	if gap <= 0 {
		gap = 30 * time.Second
	}
	if failGap <= 0 {
		failGap = 2 * time.Minute
	}
	if ok && r.Error != "" {
		gap = failGap
	}
	h.mu.Lock()
	start := h.started.IsZero() || h.now().Sub(h.started) >= gap
	if start {
		h.started = h.now()
	}
	h.mu.Unlock()
	if start && h.Start != nil {
		if err := h.Start(ctx); err != nil {
			return fmt.Errorf("named does not serve the standby view yet, and starting the standby rendering failed: %w", err)
		}
	}
	lastErr := ""
	if ok {
		lastErr = r.Error
	}
	return pending("named does not serve the standby view yet: the standby rendering (easydns-ha-render.service) is pending", lastErr)
}

// ServesStandby reports whether named serves this node's standby view
// (bind-role.json says so): a standby node that does not is not ready to
// take the service over (hanet's health).
func (h *RoleHook) ServesStandby() (bool, string) {
	r, ok, err := hapeer.ReadBindRole(h.path())
	switch {
	case err != nil:
		return false, "the view named serves can't be read: " + err.Error()
	case !ok || r.Role == "":
		msg := "named was not rendered for this node's standby role yet (the standby render is pending)"
		if ok && r.Error != "" {
			msg += "; the last render failed: " + r.Error
		}
		return false, msg
	case r.Role != dnsplan.NodeStandby:
		msg := "named serves the " + r.Role + " view, not the standby's (the standby render is pending)"
		if r.Error != "" {
			msg += "; the last render failed: " + r.Error
		}
		return false, msg
	}
	return true, ""
}

// StandbyRenderFailed reports that the standby view is not served because
// it can't be read or its last render failed, not just because the render
// has not run yet (hanet.RenderFailure): no release grace covers it.
func (h *RoleHook) StandbyRenderFailed() bool {
	r, ok, err := hapeer.ReadBindRole(h.path())
	return err != nil || (ok && r.Error != "")
}
