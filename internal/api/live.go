package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/live"
)

// liveTopics are the status topics of the web UI: each is the same JSON as
// its REST endpoint (so the page reads it either way), refreshed by one
// shared poller while a browser is subscribed, and at once when an event
// source calls live.Changed. A topic needs the permissions of its endpoint.
var liveTopics = []struct {
	Topic  string
	Path   string
	OpID   string
	Period time.Duration
}{
	{"status:ha", "/ha/status", "getHAStatus", 2 * time.Second},
	{"status:ha-role", "/ha/role", "getHARole", 2 * time.Second},
	{"status:ha-cluster", "/ha/cluster", "getHACluster", 2 * time.Second},
	{"status:ha-operation", "/ha/operation", "getHAOperation", 2 * time.Second},
	{"status:ha-pairing", "/ha/pairing", "getHAPairing", 2 * time.Second},
	{"status:ha-settings", "/ha/settings", "getHASettings", 3 * time.Second},
	{"status:ha-prerequisites", "/ha/prerequisites", "getHAPrerequisites", 4 * time.Second},
	{"status:services", "/services", "listServices", 2 * time.Second},
	{"status:jobs", "/jobs?limit=200", "listJobs", 2 * time.Second},
	{"status:dns", "/dns/status", "getDNSStatus", 2 * time.Second},
	{"status:network", "/network", "getNetwork", 3 * time.Second},
	{"status:routing", "/network/routing/status", "getRoutingStatus", 2 * time.Second},
	{"status:system", "/system", "getSystem", 3 * time.Second},
	{"status:host-time", "/system/time", "getHostTime", 4 * time.Second},
	{"status:owner", "/owner", "getOwner", 3 * time.Second},
	{"status:sources", "/sources", "listSources", 3 * time.Second},
	{"status:telecom", "/telecom", "getTelecom", 3 * time.Second},
}

type internalKey struct{}

// internalPrincipal is the identity of the in-process status producers: it
// never leaves the process (a request carries it only through its context),
// and each client's own permissions are checked at subscribe.
func internalPrincipal() *auth.Principal {
	perms := map[auth.Permission]bool{}
	for _, p := range auth.AllPermissions {
		perms[p.Name] = true
	}
	return &auth.Principal{Username: "live-status", Via: "internal", Permissions: perms}
}

func isInternal(ctx context.Context) bool {
	v, _ := ctx.Value(internalKey{}).(bool)
	return v
}

// LiveManager registers the status topics of this server on a manager (the
// one the hub starts pollers from). Call it after Handler.
func (s *Server) LiveManager(m *live.Manager) {
	for _, t := range liveTopics {
		path := t.Path
		m.Register(t.Topic, t.Period, func(ctx context.Context) (any, error) { return s.localGET(ctx, path) })
	}
}

// topicPermissions is what a topic needs: its endpoint's permissions.
func topicPermissions(topic string) ([]string, bool) {
	for _, t := range liveTopics {
		if t.Topic == topic {
			return operationAuth[t.OpID].Permissions, true
		}
	}
	return nil, false
}

// localGET reads one of this server's own GET endpoints in process and
// returns its JSON body.
func (s *Server) localGET(ctx context.Context, path string) (any, error) {
	if s.root == nil {
		return nil, fmt.Errorf("the API is not serving yet")
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, internalKey{}, true), 20*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	s.root.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		var p struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		msg := p.Detail
		if msg == "" {
			msg = p.Title
		}
		return nil, fmt.Errorf("%s: %d %s", path, rec.Code, msg)
	}
	return json.RawMessage(rec.Body.Bytes()), nil
}

// liveAfterWrite refreshes every running status topic once a change
// (POST, PUT, PATCH, DELETE) succeeded, so the page that made it, and the
// other open ones, show the result within about a second.
func liveAfterWrite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || isInternal(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		ww := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(ww, r)
		if ww.code < 400 {
			live.ChangedAll()
			// A restart or a deploy settles a moment later.
			time.AfterFunc(1500*time.Millisecond, live.ChangedAll)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

// Unwrap lets http.ResponseController reach the real writer (flush, hijack).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Flush passes streaming responses through.
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// WatchHARole watches this node's HA role every second and, when the role,
// term or peer state changes, refreshes the HA status topics at once.
func (s *Server) WatchHARole(ctx context.Context) {
	key := func() string {
		r := haRoleInfo(s.d.HA)
		return fmt.Sprintf("%v|%s|%d|%v", r.Paired, r.Role, r.Term, r.PeerLost)
	}
	last := key()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if k := key(); k != last {
				last = k
				live.Changed("status:ha", "status:ha-cluster", "status:ha-operation", "status:services", "status:network", "status:routing")
			}
		}
	}
}
