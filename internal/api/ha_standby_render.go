package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
)

// The standby render (package hapeer): on the standby, the active node's
// POST /api/v1/ha/standby/render over the pair link writes the request,
// runs easydns-ha-render.service through the agent and returns the render's
// report; GET returns the last report. Both need the pair's render token
// and a connection that arrived on this node's pair link address from the
// peer's. The active node documents the same two operations (answering
// 409 ha.not_standby) and offers POST /ha/standby/sync, the pair deploy's
// "bring the standby to the version in force now".

// standbyRenderWait is how long a render request waits for the render's
// report before it answers 202 (tests shorten it).
var standbyRenderWait = 180 * time.Second

// standbyRenderPoll is how often the report is read while waiting.
var standbyRenderPoll = 500 * time.Millisecond

// renderAuth checks a standby render call: the pair link from the peer, and
// the render token (constant time). It writes the problem and returns false
// when the call is refused.
func (s *Server) renderAuth(w http.ResponseWriter, req *http.Request) bool {
	mode, err := s.d.HA.Mode()
	if err != nil || !mode.Paired {
		writeProblem(w, problem(http.StatusNotFound, "ha.not_paired", errEndpointNotPaired.Error()))
		return false
	}
	local := ""
	if la, ok := req.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		local = la.String()
	}
	if !hapeer.LinkPeer(mode.Node, local, req.RemoteAddr) {
		writeProblem(w, problem(http.StatusForbidden, "ha.forbidden", "the standby render is accepted only over the pair link (ha0), from the peer's link address"))
		return false
	}
	got, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok || got == "" {
		writeProblem(w, problem(http.StatusUnauthorized, "ha.unauthorized", "the pair's render token is required"))
		return false
	}
	if s.d.Agent == nil {
		writeProblem(w, problem(http.StatusServiceUnavailable, "ha.agent", "the agent is not available"))
		return false
	}
	want, err := s.d.Agent.HAStandbyRenderToken(req.Context())
	if err != nil {
		writeProblem(w, problem(http.StatusServiceUnavailable, "ha.agent", "the render token could not be read from the agent"))
		return false
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(want)) != 1 {
		writeProblem(w, problem(http.StatusUnauthorized, "ha.unauthorized", "the render token does not match"))
		return false
	}
	return true
}

// standbyRender serves the standby render on the standby.
func (s *Server) standbyRender(r chi.Router, writeJSON func(http.ResponseWriter, any)) {
	r.Get(hapeer.PathRender, func(w http.ResponseWriter, req *http.Request) {
		if !s.renderAuth(w, req) {
			return
		}
		st, ok, err := hapeer.ReadStatus(hapeer.Files.Status)
		if err != nil {
			writeProblem(w, problem(http.StatusInternalServerError, "ha.render", err.Error()))
			return
		}
		if !ok {
			writeProblem(w, problem(http.StatusNotFound, "ha.no_render", "this standby has not rendered yet"))
			return
		}
		writeJSON(w, st)
	})
	r.Post(hapeer.PathRender, func(w http.ResponseWriter, req *http.Request) {
		if !s.renderAuth(w, req) {
			return
		}
		var in hapeer.RenderRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			writeProblem(w, problem(http.StatusBadRequest, "ha.invalid", "a render request is required"))
			return
		}
		if err := in.Validate(); err != nil {
			writeProblem(w, problem(http.StatusUnprocessableEntity, "ha.invalid", err.Error()))
			return
		}
		// One render request at a time: a second one would replace the
		// first's request file before the render read it.
		s.renderMu.Lock()
		defer s.renderMu.Unlock()
		in.Requested = time.Now().UTC()
		if err := hapeer.WriteRequest(hapeer.Files.Request, in); err != nil {
			s.d.Log.Error("ha standby render: writing the request", "err", err)
			writeProblem(w, problem(http.StatusInternalServerError, "ha.render", "the render request could not be written"))
			return
		}
		if err := s.d.Agent.HAStandbyRender(req.Context()); err != nil {
			var re *agentapi.RemoteError
			if errors.As(err, &re) {
				writeProblem(w, problem(re.Status, "ha.render", re.Msg))
				return
			}
			writeProblem(w, problem(http.StatusServiceUnavailable, "ha.agent", err.Error()))
			return
		}
		s.d.Log.Info("ha standby render: requested", "id", in.ID, "version", in.Version)
		st, final := waitRender(req.Context(), in)
		if !final {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(st)
			return
		}
		writeJSON(w, st)
	})
}

// waitRender waits for the report of request in; final is false when the
// wait ended first (st is the report so far: perhaps an earlier request's).
func waitRender(ctx context.Context, in hapeer.RenderRequest) (st hapeer.RenderStatus, final bool) {
	deadline := time.NewTimer(standbyRenderWait)
	defer deadline.Stop()
	t := time.NewTicker(standbyRenderPoll)
	defer t.Stop()
	for {
		cur, ok, err := hapeer.ReadStatus(hapeer.Files.Status)
		if err == nil && ok {
			st = cur
			if cur.ID == in.ID && cur.Final() {
				return cur, true
			}
		}
		select {
		case <-ctx.Done():
			return pendingStatus(st, in), false
		case <-deadline.C:
			return pendingStatus(st, in), false
		case <-t.C:
		}
	}
}

// pendingStatus is the report so far, or a started one for in when the
// render has not reported at all.
func pendingStatus(st hapeer.RenderStatus, in hapeer.RenderRequest) hapeer.RenderStatus {
	if st.State != "" {
		return st
	}
	return hapeer.RenderStatus{ID: in.ID, State: hapeer.StateStarted, Started: in.Requested, GTID: in.GTID, Version: in.Version,
		Zones: []hapeer.ZoneSerial{}, Lines: []string{"the render has not reported yet"}}
}

// registerHAStandbyRender documents the standby render on the active node
// (it answers 409 ha.not_standby: only a standby renders) and registers the
// pair deploy's sync.
func (s *Server) registerHAStandbyRender() {
	tags := []string{"ha"}
	pairSec := []map[string][]string{{"pair": {}}}
	notStandby := problem(http.StatusConflict, "ha.not_standby", "this node is not the standby of a high-availability pair: only the standby renders")
	huma.Register(s.api, huma.Operation{OperationID: "renderHAStandby", Method: http.MethodPost, Path: "/ha/standby/render", Tags: tags, Security: pairSec,
		Summary: "Standby: render the DNS configuration from the replicated data (pair link only)",
		Description: "Served by the standby node of a pair, for its active node: only over the pair link (ha0) from the peer's link address, with the pair's render token " +
			"(derived from the pair key on both nodes; never shown) as the bearer token. The standby writes the request, runs easydns-ha-render.service, which waits for replication to " +
			"reach gtid (60 s, else the render fails \"replication is behind\"), applies this node's network and renders BIND, and answers its report: 200 when the render ended (done or failed), " +
			"202 with the report so far after 180 s. One request at a time. 403 ha.forbidden off the pair link; 401 ha.unauthorized for a wrong token. The active node answers 409 ha.not_standby. " +
			"No sign-in (the token authenticates the peer)."},
		func(_ context.Context, _ *struct{ Body hapeer.RenderRequest }) (*struct{ Body hapeer.RenderStatus }, error) {
			return nil, notStandby
		})
	huma.Register(s.api, huma.Operation{OperationID: "getHAStandbyRender", Method: http.MethodGet, Path: "/ha/standby/render", Tags: tags, Security: pairSec,
		Summary: "Standby: the last render's report (pair link only)",
		Description: "Served by the standby node of a pair, for its active node, under the same rules as POST: the last render's report (its request id, state, the GTID waited for, " +
			"the version, the zones with their serials and what was done; never a key). 404 ha.no_render before the first render. The active node answers 409 ha.not_standby."},
		func(_ context.Context, _ *struct{}) (*struct{ Body hapeer.RenderStatus }, error) {
			return nil, notStandby
		})

	huma.Register(s.api, huma.Operation{OperationID: "syncHAStandby", Method: http.MethodPost, Path: "/ha/standby/sync", Tags: tags,
		Summary: "Bring the standby to the DNS version in force now",
		Description: "On the active node: asks the standby to render the DNS version in force now (after a failed or missed render, or to clear a degraded pair) and answers the pair " +
			"deploy's state with the standby's report. Audited as ha.standby.sync. 501 ha.not_available when this node has no pair deploy. Needs ha.write."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body hapeer.PairState }, error) {
			if _, err := haAuthorize(ctx, auth.PermHAWrite); err != nil {
				return nil, err
			}
			if s.d.StandbySync == nil {
				return nil, problem(http.StatusNotImplemented, "ha.not_available", "this node has no pair deploy (a single node, or the pair deploy is not available)")
			}
			ps, err := s.d.StandbySync.SyncStandby(ctx, actorOf(ctx))
			d := map[string]any{}
			if ps != nil {
				d["version"], d["degraded"] = ps.Version, ps.Degraded
				if ps.Standby != nil {
					d["standby_state"], d["standby_id"] = ps.Standby.State, ps.Standby.ID
				}
			}
			s.auditWrite(ctx, audit.Entry{Action: "ha.standby.sync", TargetType: "ha", Result: resultOf(err), Error: errText(err), Details: d})
			if err != nil {
				var pd *ProblemDetails
				if errors.As(err, &pd) {
					return nil, pd
				}
				return nil, problem(http.StatusBadGateway, "ha.standby_sync", err.Error())
			}
			if ps == nil {
				ps = &hapeer.PairState{Zones: []hapeer.ZoneSerial{}}
			}
			return &struct{ Body hapeer.PairState }{Body: *ps}, nil
		})
}
