package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/Easy5GCore/EasyCore-HA/ha"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
)

const renderToken = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"

// renderAgent is the agent of a standby: the render token, and a render
// unit that reports on the request it finds (unless silent).
func renderAgent(t *testing.T, silent bool, runs *int) *agentapi.Client {
	t.Helper()
	var mu sync.Mutex
	sock := filepath.Join(t.TempDir(), "a.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/ha/standby-render/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(agentapi.HAStandbyRenderToken{Token: renderToken})
	})
	mux.HandleFunc("POST /v1/ha/standby-render", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		*runs++
		mu.Unlock()
		if !silent {
			go func() {
				time.Sleep(20 * time.Millisecond)
				req, ok, _ := hapeer.ReadRequest(hapeer.Files.Request)
				if !ok {
					return
				}
				now := time.Now()
				_ = hapeer.WriteStatus(hapeer.Files.Status, hapeer.RenderStatus{ID: req.ID, State: hapeer.StateDone, Started: now, Finished: &now,
					GTID: req.GTID, Version: req.Version, Zones: []hapeer.ZoneSerial{{Zone: "example.net", Serial: 2026122201}}, Lines: []string{"rendered"}})
			}()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return agentapi.NewClient(sock)
}

func renderFiles(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	old, oldWait, oldPoll := hapeer.Files, standbyRenderWait, standbyRenderPoll
	hapeer.Files.Request, hapeer.Files.Status = filepath.Join(dir, "render-request.json"), filepath.Join(dir, "render-status.json")
	standbyRenderPoll = 5 * time.Millisecond
	t.Cleanup(func() { hapeer.Files, standbyRenderWait, standbyRenderPoll = old, oldWait, oldPoll })
}

// renderCall is a request that arrived on local from remote.
func renderCall(h http.Handler, method, body, local, remote, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, hapeer.PathRender, strings.NewReader(body))
	req.RemoteAddr = remote
	if local != "" {
		host, port, _ := net.SplitHostPort(local)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(host), Port: atoiOr(port)}))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func atoiOr(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// The pair link addresses of haNodeYAML: this node 192.0.2.110, the peer
// 192.0.2.111.
const (
	linkLocal  = "192.0.2.110:8443"
	linkPeer   = "192.0.2.111:40000"
	mgmtLocal  = "192.0.2.10:8443"
	goodRender = `{"id":"r1","gtid":"0-1-42","version":7}`
)

func TestStandbyRenderAuth(t *testing.T) {
	renderFiles(t)
	var calls []string
	runs := 0
	h := (&Server{d: Deps{Log: slog.New(slog.DiscardHandler), HA: haFixture(t, ha.RoleStandby, &calls), Agent: renderAgent(t, false, &runs)}}).StandbyHandler()
	for name, c := range map[string]struct {
		local, remote, token string
		code                 int
		problem              string
	}{
		"management address": {mgmtLocal, linkPeer, renderToken, http.StatusForbidden, "ha.forbidden"},
		"not the peer":       {linkLocal, "192.0.2.99:40000", renderToken, http.StatusForbidden, "ha.forbidden"},
		"no token":           {linkLocal, linkPeer, "", http.StatusUnauthorized, "ha.unauthorized"},
		"wrong token":        {linkLocal, linkPeer, strings.Repeat("0", 64), http.StatusUnauthorized, "ha.unauthorized"},
	} {
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			w := renderCall(h, m, goodRender, c.local, c.remote, c.token)
			if w.Code != c.code || !strings.Contains(w.Body.String(), `"code":"`+c.problem+`"`) {
				t.Errorf("%s %s: %d %s", name, m, w.Code, w.Body)
			}
		}
	}
	if runs != 0 {
		t.Errorf("a refused call ran the render (%d)", runs)
	}
}

func TestStandbyRender(t *testing.T) {
	renderFiles(t)
	var calls []string
	runs := 0
	h := (&Server{d: Deps{Log: slog.New(slog.DiscardHandler), HA: haFixture(t, ha.RoleStandby, &calls), Agent: renderAgent(t, false, &runs)}}).StandbyHandler()
	if w := renderCall(h, http.MethodGet, "", linkLocal, linkPeer, renderToken); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "ha.no_render") {
		t.Fatalf("no render yet: %d %s", w.Code, w.Body)
	}
	if w := renderCall(h, http.MethodPost, `{"id":"bad id"}`, linkLocal, linkPeer, renderToken); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid id: %d %s", w.Code, w.Body)
	}
	w := renderCall(h, http.MethodPost, goodRender, linkLocal, linkPeer, renderToken)
	var st hapeer.RenderStatus
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.ID != "r1" || st.State != hapeer.StateDone || st.Version != 7 || len(st.Zones) != 1 {
		t.Fatalf("render: %d %s", w.Code, w.Body)
	}
	if req, ok, _ := hapeer.ReadRequest(hapeer.Files.Request); !ok || req.GTID != "0-1-42" || req.Requested.IsZero() {
		t.Errorf("request file %+v %v", req, ok)
	}
	if w := renderCall(h, http.MethodGet, "", linkLocal, linkPeer, renderToken); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"r1"`) {
		t.Errorf("last render: %d %s", w.Code, w.Body)
	}
	if runs != 1 {
		t.Errorf("runs %d", runs)
	}
}

// A render that does not report in time: 202 with the report so far (the
// previous request's here).
func TestStandbyRenderTimeout(t *testing.T) {
	renderFiles(t)
	standbyRenderWait = 50 * time.Millisecond
	_ = hapeer.WriteStatus(hapeer.Files.Status, hapeer.RenderStatus{ID: "r0", State: hapeer.StateDone})
	var calls []string
	runs := 0
	h := (&Server{d: Deps{Log: slog.New(slog.DiscardHandler), HA: haFixture(t, ha.RoleStandby, &calls), Agent: renderAgent(t, true, &runs)}}).StandbyHandler()
	w := renderCall(h, http.MethodPost, goodRender, linkLocal, linkPeer, renderToken)
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"id":"r0"`) {
		t.Fatalf("timeout: %d %s", w.Code, w.Body)
	}
}

// On the active node the standby render is documented and refused with
// 409 ha.not_standby: the pair's token is not an API token (no 401).
func TestActiveRefusesStandbyRender(t *testing.T) {
	var calls []string
	s := NewServer(Deps{Log: slog.New(slog.DiscardHandler), HA: haFixture(t, ha.RoleActive, &calls)})
	h := s.Handler()
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(m, "/api/v1/ha/standby/render", strings.NewReader(goodRender))
		req.Header.Set("Authorization", "Bearer "+renderToken)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "ha.not_standby") {
			t.Errorf("%s: %d %s", m, w.Code, w.Body)
		}
	}
}

type fakePair struct {
	state *hapeer.PairState
	err   error
	actor audit.Actor
}

func (f *fakePair) PairState(context.Context) (*hapeer.PairState, error) { return f.state, f.err }

func (f *fakePair) SyncStandby(_ context.Context, a audit.Actor) (*hapeer.PairState, error) {
	f.actor = a
	return f.state, f.err
}

func TestHAPairStateAndSync(t *testing.T) {
	var calls []string
	var au []audit.Entry
	c := haFixture(t, ha.RoleActive, &calls)
	_, adm := newHAAPI(t, c, &au, nil, auth.PermHARead, auth.PermHAWrite)
	// No pair deploy: no pair object, sync 501.
	if r := adm.Get("/ha/status"); r.Code != 200 || strings.Contains(r.Body.String(), `"pair"`) {
		t.Fatalf("status without a pair deploy: %d %s", r.Code, r.Body)
	}
	if r := adm.Post("/ha/standby/sync"); r.Code != http.StatusNotImplemented || !strings.Contains(r.Body.String(), "ha.not_available") {
		t.Fatalf("sync without a pair deploy: %d %s", r.Code, r.Body)
	}

	since := time.Now().Add(-time.Minute)
	fp := &fakePair{state: &hapeer.PairState{Degraded: true, Reason: "the standby render failed", Since: &since, Version: 12,
		Standby: &hapeer.RenderStatus{ID: "r9", State: hapeer.StateFailed, Error: "replication is behind", Zones: []hapeer.ZoneSerial{}, Lines: []string{}}}}
	_, api := newHAAPI(t, c, &au, fp, auth.PermHARead, auth.PermHAWrite)
	r := api.Get("/ha/status")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"pair":{"degraded":true`) || !strings.Contains(r.Body.String(), `"version":12`) {
		t.Fatalf("status with a pair deploy: %d %s", r.Code, r.Body)
	}
	if r := api.Post("/ha/standby/sync"); r.Code != 200 || !strings.Contains(r.Body.String(), `"degraded":true`) {
		t.Fatalf("sync: %d %s", r.Code, r.Body)
	}
	if fp.actor.Name != "pat" {
		t.Errorf("sync actor %+v", fp.actor)
	}
	if last := au[len(au)-1]; last.Action != "ha.standby.sync" || last.Result != audit.ResultSuccess {
		t.Errorf("audit %+v", last)
	}
	fp.err = errors.New("the standby does not answer")
	if r := api.Post("/ha/standby/sync"); r.Code != http.StatusBadGateway {
		t.Errorf("failed sync: %d %s", r.Code, r.Body)
	}
	if last := au[len(au)-1]; last.Result != audit.ResultFailure {
		t.Errorf("failed sync audit %+v", last)
	}
	// ha.read cannot sync.
	_, ro := newHAAPI(t, c, &au, fp, auth.PermHARead)
	if r := ro.Post("/ha/standby/sync"); r.Code != http.StatusForbidden {
		t.Errorf("viewer sync: %d", r.Code)
	}
}

// newHAAPI is haAPI with a pair deploy (PairState and SyncStandby).
func newHAAPI(t *testing.T, c hactl.Control, audits *[]audit.Entry, fp *fakePair, perms ...auth.Permission) (*Server, humatest.TestAPI) {
	t.Helper()
	_, api := humatest.New(t)
	p := &auth.Principal{UserID: 1, Username: "pat", Permissions: map[auth.Permission]bool{}}
	for _, x := range perms {
		p.Permissions[x] = true
	}
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) { next(huma.WithValue(ctx, principalKey, p)) })
	s := &Server{api: api, d: Deps{Log: slog.New(slog.DiscardHandler), HA: c}, onAudit: func(e audit.Entry) { *audits = append(*audits, e) }}
	if fp != nil {
		s.SetHAPair(fp, fp)
	}
	s.registerHA()
	s.registerHAStandbyRender()
	return s, api
}
