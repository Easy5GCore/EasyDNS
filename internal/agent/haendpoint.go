package agent

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	sd "github.com/coreos/go-systemd/v22/dbus"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
)

// pairKeyFile is the pair key (tests point it elsewhere).
var pairKeyFile = ha.PairKeyFile

// handleHAEndpointKey gives the API the key that authenticates the nodes'
// API endpoint records (haendpoint): derived from the pair key, so the pair
// key itself never leaves this process. Not paired: 404 not_paired.
func (s *Server) handleHAEndpointKey(w http.ResponseWriter, _ *http.Request) {
	k, err := ha.LoadPairKey(pairKeyFile)
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, "not_paired", errors.New("this node is not part of a high-availability pair"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed", err)
		return
	}
	writeJSON(w, agentapi.HAEndpointKey{Key: hex.EncodeToString(haendpoint.DeriveKey(k))})
}

// handleHAStandbyRenderToken gives the API the standby render token
// (hapeer.DeriveToken of the pair key): both nodes derive the same one, the
// active node sends it with a render request over the pair link and the
// standby compares it. The pair key never leaves this process; the token is
// never logged. Not paired: 404 not_paired.
func (s *Server) handleHAStandbyRenderToken(w http.ResponseWriter, _ *http.Request) {
	k, err := ha.LoadPairKey(pairKeyFile)
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, "not_paired", errors.New("this node is not part of a high-availability pair"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed", err)
		return
	}
	writeJSON(w, agentapi.HAStandbyRenderToken{Token: hapeer.DeriveToken(k)})
}

// haRenderBusyWait bounds the wait for a render that is already running
// before the next one starts (tests shorten it).
var haRenderBusyWait = 150 * time.Second

// handleHAStandbyRender runs the standby render unit now for a request the
// API wrote: a render that is running is waited for (it may have read an
// older request), then the unit is started again without waiting for it
// (the API follows the render's report). Refused on a single node and on
// the active node (the unit's own conditions would skip it).
func (s *Server) handleHAStandbyRender(w http.ResponseWriter, r *http.Request) {
	n, err := haNode()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed", err)
		return
	}
	if n == nil {
		writeErr(w, http.StatusNotFound, "not_paired", errors.New("this node is not part of a high-availability pair"))
		return
	}
	if _, err := os.Stat(hanode.ActiveMarker); err == nil {
		writeErr(w, http.StatusConflict, "conflict", errors.New("this node is active: its files come from deployments"))
		return
	}
	unit := hanode.RenderUnit
	ctx := r.Context()
	deadline := time.Now().Add(haRenderBusyWait)
	for {
		st, err := s.units.status(ctx, unit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "failed", fmt.Errorf("%s: %w", unit, err))
			return
		}
		if st.ActiveState != "activating" && st.ActiveState != "deactivating" {
			break
		}
		if time.Now().After(deadline) {
			writeErr(w, http.StatusConflict, "conflict", fmt.Errorf("%s is still running an earlier render", unit))
			return
		}
		select {
		case <-ctx.Done():
			writeErr(w, http.StatusServiceUnavailable, "failed", ctx.Err())
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
	err = s.units.with(ctx, func(c *sd.Conn) error {
		_, err := c.StartUnitContext(ctx, unit, "replace", nil)
		return err
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed", fmt.Errorf("start %s: %w", unit, err))
		return
	}
	s.log.Info("ha: standby render started", "unit", unit)
	w.WriteHeader(http.StatusNoContent)
}
