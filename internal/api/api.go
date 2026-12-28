// Package api exposes the EasyDNS REST API (OpenAPI 3.1 via huma), the
// WebSocket endpoint and the static UI.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Easy5GCore/EasyCore-HA/diag"
	"github.com/Easy5GCore/EasyCore-HA/hactl"
	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/haendpoint"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
	"github.com/Easy5GCore/EasyDNS/internal/logs"
	"github.com/Easy5GCore/EasyDNS/internal/network"
	"github.com/Easy5GCore/EasyDNS/internal/osnode"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/relnode"
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
	"github.com/Easy5GCore/EasyDNS/internal/version"
	"github.com/Easy5GCore/EasyDNS/internal/ws"
)

// SessionCookie is the session cookie name.
const SessionCookie = "easydns_session"

// Deps are the services the API uses.
type Deps struct {
	Config  appconfig.Config
	DB      *sql.DB
	Auth    *auth.Service
	Audit   *audit.Logger
	Agent   *agentapi.Client
	Jobs    *jobs.Runner
	Hub     *ws.Hub
	Config2 *configengine.Engine
	Secrets *secretstore.Store
	Network *network.Service
	TLS     *tlsutil.Store
	Logs    *logs.Service // central logging and log shipping
	// DNS is the DNS plan provisioner (nil: the /dns operations answer 503).
	DNS *deploy.Provisioner
	// StandbyDNS builds, on first use, the provisioner of a standby node over
	// the read-only replica (it only renders and reads; nothing writes).
	StandbyDNS func(context.Context) (*deploy.Provisioner, error)
	// CoreSites is the deployed DNS plan's history (site_versions; nil:
	// the "dns" history is empty). DNSCoreSites(DNS) provides it.
	CoreSites CoreSites
	// Sources pairs appliances and syncs their telecom records (nil: the
	// /sources and /telecom operations answer 503).
	Sources *sources.Service
	// Owner is the EasyOpen5GS ownership (nil: the /owner operations
	// answer 503 and nothing is owned).
	Owner *owner.Service
	// Releases is the release-push upgrade (nil: /system/releases and /system/upgrade answer 503).
	Releases *relnode.Manager
	// OSNode is the node's OS settings beyond the host and time pages: swap,
	// sysctl, SSH access, storage, the OS update run, shutdown (nil: those
	// answer 503).
	OSNode *osnode.Manager
	// Diag is the diagnostics toolbox (ping, traceroute, dig, capture, support bundle); nil: /diag answers 503.
	Diag *diag.Manager
	// Rotator rotates generated secrets the deployed plan uses (nil: none).
	Rotator SecretRotator
	// NodeExporterURL is the node exporter GET /metrics/node relays (empty: DefaultNodeExporter; tests set it).
	NodeExporterURL string
	Log             *slog.Logger
	// SetupToken is non-empty while no administrator exists.
	SetupToken func() string
	// SetupDone is called after the first administrator is created.
	SetupDone func()
	// HA reaches this node's high-availability controller (the zero value
	// uses the default paths; a single node has none and answers paired=false).
	HA hactl.Control
	// Endpoints is this node's API endpoint record and its HA peer's
	// (GET /ha/endpoint); nil: none.
	Endpoints *Endpoints
	// StandbyAuth checks an administrator's credentials, or an API token,
	// on a standby node (Leave the pair; nil: the standby cannot check any).
	StandbyAuth StandbyVerifier
	// PairState is the pair deploy's state for GET /ha/status (nil: none);
	// StandbySync brings the standby to the version in force
	// (POST /ha/standby/sync; nil: 501). See SetHAPair.
	PairState   HAPairStater
	StandbySync HAStandbySyncer
	// Cluster reads the core's cluster view for GET /ha/cluster (nil:
	// Sources, else none).
	Cluster ClusterReader
	// CoreSwitch passes a cluster switchover on to the packet core (nil:
	// Sources, else none).
	CoreSwitch CoreSwitcher
}

// StandbyVerifier checks credentials against a standby's read-only replica
// (auth.StandbyCheck).
type StandbyVerifier interface {
	Verify(ctx context.Context, username, password, code, ip string, perm auth.Permission) (*auth.Principal, error)
	VerifyToken(ctx context.Context, token, ip string, perm auth.Permission) (*auth.Principal, error)
}

// Server holds the router and dependencies.
type Server struct {
	d   Deps
	api huma.API
	// root is the whole handler, for the in-process status producers.
	root http.Handler
	// bk is the scheduled backups' runtime state (ADR-0034).
	bk backupRuntime
	// onAudit sees every audit entry before it is written (tests).
	onAudit func(audit.Entry)
	// power replaces the HA controller for reboot and shutdown (tests);
	// switchWait and switchPoll bound and pace the wait for the peer to be
	// active, osWaitFor how long an OS job request waits for its job.
	power      powerHA
	switchWait time.Duration
	switchPoll time.Duration
	osWaitFor  time.Duration
	// leaveTokens are the standby's CSRF tokens for Leave the pair.
	leaveTokens standbyTokens
	// leaveRuns counts the Leave the pair runs in flight (WaitLeaves).
	leaveRuns sync.WaitGroup
	// renderMu serialises the standby render requests.
	renderMu sync.Mutex
	// standby: this server is the standby node scope's copy (see
	// standby_scope.go): it writes no database, and audits to the queue.
	standby bool
	// auditKick wakes the standby audit forwarder (nil: none).
	auditKick chan struct{}
	// peerAudit are the ids of the standby audit entries imported lately.
	peerAudit peerAuditSeen
}

func init() {
	// Responses always use [] rather than null for empty lists.
	huma.DefaultArrayNullable = false
}

type ctxKey int

const (
	principalKey ctxKey = iota
	clientIPKey
	requestInfoKey
)

func principalFrom(ctx context.Context) *auth.Principal {
	p, _ := ctx.Value(principalKey).(*auth.Principal)
	return p
}

func clientIP(ctx context.Context) string {
	s, _ := ctx.Value(clientIPKey).(string)
	return s
}

func actorOf(ctx context.Context) audit.Actor {
	p := principalFrom(ctx)
	a := audit.Actor{Type: "anonymous", IP: clientIP(ctx)}
	if p != nil {
		a.Type = "user"
		if p.Via == "token" {
			a.Type = "token"
		}
		a.ID = p.UserID
		a.Name = p.Username
		if p.ViaOwner {
			a.Name = owner.SSOActorName(p.Username)
		}
	}
	return a
}

// require returns the principal if it holds perm, or a 401/403 error.
func require(ctx context.Context, perm auth.Permission) (*auth.Principal, error) {
	p := principalFrom(ctx)
	if p == nil {
		return nil, huma.Error401Unauthorized("authentication required")
	}
	if perm != "" && !p.Can(perm) {
		return nil, huma.Error403Forbidden("missing permission " + string(perm))
	}
	return p, nil
}

// opAuth is what an operation's handler checks before it runs.
type opAuth struct {
	Public      bool     // no sign-in needed
	Permissions []string // always checked; empty = any signed-in user
	Conditional []string // checked only for some inputs (e.g. secret fields)
}

// annotateOperation adds the x-permission extension (from
// permissions_gen.go) so the API reference can show what each operation
// needs: space-separated permissions that are all required ("" = any
// signed-in user), x-permission-conditional for those needed only for some
// inputs, and x-public for operations that need no sign-in.
func annotateOperation(_ *huma.OpenAPI, op *huma.Operation) {
	a, ok := operationAuth[op.OperationID]
	if !ok {
		return
	}
	if op.Extensions == nil {
		op.Extensions = map[string]any{}
	}
	if a.Public {
		op.Extensions["x-public"] = true
		return
	}
	if standbyScopeOp(op.OperationID) {
		op.Extensions["x-standby"] = true
	}
	op.Extensions["x-permission"] = strings.Join(a.Permissions, " ")
	if len(a.Conditional) > 0 {
		op.Extensions["x-permission-conditional"] = strings.Join(a.Conditional, " ")
	}
}

// OpenAPISpec returns the API's OpenAPI 3.1 document (no services needed).
func OpenAPISpec() ([]byte, error) {
	s := &Server{}
	_ = s.handler()
	return json.MarshalIndent(s.api.OpenAPI(), "", "  ")
}

// New builds the HTTP handler.
func New(d Deps) http.Handler { return NewServer(d).Handler() }

// NewServer builds the server; Handler serves it.
func NewServer(d Deps) *Server {
	return &Server{d: d}
}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	h := s.handler()
	s.root = h
	return h
}

func (s *Server) handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.securityHeaders)
	r.Use(s.prefixLocation)
	r.Use(s.withClientIP)
	r.Use(s.requestLog)
	r.Use(liveAfterWrite)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok\n"))
	})

	r.Route("/api/v1", func(ar chi.Router) {
		ar.Use(s.authenticate)
		ar.Use(s.withOwner)
		ar.Use(s.csrf)
		ar.Use(compressConfig)
		ar.Get("/ws", s.serveWS)
		// huma's own docs page loads its renderer from a CDN, which an
		// offline appliance can't reach; the web UI has the API reference.
		ar.Get("/docs", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/docs/api", http.StatusFound)
		})

		cfg := humaConfig()
		s.api = humachi.New(ar, cfg)
		s.api.OpenAPI().OnAddOperation = append(s.api.OpenAPI().OnAddOperation, annotateOperation)

		s.registerSetup()
		s.registerAuth()
		s.registerMFA()
		s.registerUsers()
		s.registerSystem()
		s.registerOSUpdates()
		s.registerAlerts()
		s.registerHostReboot()
		s.registerOSNode()
		s.registerDiag()
		s.registerReleases()
		s.registerSecrets()
		s.registerServices()
		s.registerJobs()
		s.registerConfig()
		s.registerRendered()
		s.registerNetwork()
		s.registerRouting()
		s.registerHost()
		s.registerLogs()
		s.registerHistory()
		s.registerDNS()
		s.registerSources()
		s.registerObservability()
		s.registerNodeMetrics()
		s.registerBackup()
		s.registerBackupSchedule()
		s.registerServiceAccounts()
		s.registerHA()
		s.registerHAEndpoint()
		s.registerHACluster()
		s.registerClusterSwitchover()
		s.registerHAStandbyRender()
		s.registerHAPeerAudit()
		s.registerOwner()
		s.registerUINav()
	})

	// Grafana: the EasyDNS session, no CSRF token (Grafana's frontend
	// doesn't send one; the SameSite=Strict cookie and the proxy's Origin
	// check stand in for it).
	gp := s.grafanaProxy()
	r.With(s.authenticate).Handle("/grafana", gp)
	r.With(s.authenticate).Handle("/grafana/*", gp)

	// The owner's SSO: opens a session from a one-time ticket (embed.go).
	r.Get("/sso", s.handleSSO)

	r.NotFound(s.staticHandler().ServeHTTP)
	return r
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.URL.Path == "/grafana" || strings.HasPrefix(r.URL.Path, "/grafana/") {
			// Grafana runs inline scripts; only EasyDNS may frame it.
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Content-Security-Policy", "frame-ancestors 'self'")
		} else {
			// Monaco needs blob: workers and inline styles; the Dashboards
			// page frames /grafana/ (frame-src 'self').
			ancestors := "'none'"
			if embedded(r.Header) {
				// EasyManager's console frames the UI through its proxy, on
				// its own origin (X-Easy-Embed is set by that proxy only).
				ancestors = "'self'"
				h.Set("X-Frame-Options", "SAMEORIGIN")
			}
			h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; frame-src 'self'; frame-ancestors "+ancestors+"; base-uri 'self'; form-action 'self'")
		}
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		ctx := context.WithValue(r.Context(), clientIPKey, host)
		ctx = context.WithValue(ctx, requestInfoKey, requestInfo{host: r.Host, tls: r.TLS != nil, ua: r.UserAgent()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// quietRequest is a request that is not logged: a successful read of the
// log itself. EasyManager reads GET /api/v1/logs every second, and a log
// line per read would fill the journal it is reading with its own reads.
func quietRequest(r *http.Request, status int) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/api/v1/logs" && status == http.StatusOK
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if quietRequest(r, ww.Status()) {
			return
		}
		if r.URL.Path == "/healthz" || !strings.HasPrefix(r.URL.Path, "/api/") || isInternal(r.Context()) {
			return
		}
		s.d.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(), "ip", clientIP(r.Context()))
	})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var p *auth.Principal
		if isInternal(ctx) {
			// An in-process status producer (live.go): only the process can
			// set this context value.
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, principalKey, internalPrincipal())))
			return
		}
		if r.URL.Path == hapeer.PathRender || r.URL.Path == haendpoint.PeerAuditPath {
			// The standby render carries the pair's token, not an API
			// token: it is checked by the standby alone (renderAuth).
			next.ServeHTTP(w, r)
			return
		}
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			if pp, err := s.d.Auth.AuthenticateAPITokenFrom(ctx, strings.TrimPrefix(h, "Bearer "), clientIP(ctx)); err == nil {
				p = pp
			} else if te := (*auth.TokenError)(nil); errors.As(err, &te) {
				// A bearer token that doesn't work is a 401 with a code.
				writeProblem(w, tokenProblem(te))
				return
			} else if !errors.Is(err, auth.ErrUnauthenticated) {
				s.d.Log.Error("token auth failed", "err", err)
			}
		} else if c, err := r.Cookie(SessionCookie); err == nil {
			if pp, err := s.d.Auth.Authenticate(ctx, c.Value); err == nil {
				p = pp
			} else if !errors.Is(err, auth.ErrUnauthenticated) {
				s.d.Log.Error("session auth failed", "err", err)
			}
		}
		if p != nil && p.ViaOwner && ownerSessionDenied(r, p.UserID) {
			writeProblem(w, problem(http.StatusForbidden, "owner.sso_session", "a session opened from EasyManager cannot act on the owner's own account (its tokens, password, roles or sign-in settings)"))
			return
		}
		if p != nil && p.MFASetupRequired && !enrolAllowed(r) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403,"detail":"` + auth.ErrSetupNeeded.Error() + `"}`))
			return
		}
		if p != nil {
			ctx = context.WithValue(ctx, principalKey, p)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// enrolAllowed lists what a session may do while the sign-in policy
// requires it to set up two-factor sign-in first.
func enrolAllowed(r *http.Request) bool {
	p := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if strings.HasPrefix(p, "/auth/login") || strings.HasPrefix(p, "/auth/passkey-signin") {
		return true
	}
	switch r.Method + " " + p {
	case "GET /auth/me", "POST /auth/logout", "GET /auth/security", "GET /auth/sign-in-options", "GET /setup/status",
		"POST /auth/totp/begin", "POST /auth/totp/confirm", "POST /auth/passkeys/options", "POST /auth/passkeys":
		return true
	}
	return false
}

// csrfExempt endpoints are reachable without a session.
var csrfExempt = map[string]bool{
	"/api/v1/auth/login":                  true,
	"/api/v1/auth/login/totp":             true,
	"/api/v1/auth/login/passkey/options":  true,
	"/api/v1/auth/login/passkey":          true,
	"/api/v1/auth/passkey-signin/options": true,
	"/api/v1/auth/passkey-signin":         true,
	"/api/v1/setup/admin":                 true,
}

func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !csrfExempt[r.URL.Path] {
				if p := principalFrom(r.Context()); p != nil && !auth.CheckCSRF(p, r.Header.Get("X-CSRF-Token")) {
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"title":"Forbidden","status":403,"detail":"missing or invalid CSRF token"}`))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sessionCookie(token string, expires time.Time) http.Cookie {
	return http.Cookie{
		Name: SessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.d.Config.Auth.CookieSecure, SameSite: http.SameSiteStrictMode,
	}
}

func (s *Server) auditWrite(ctx context.Context, e audit.Entry) {
	if s.standby {
		if e.Actor.Type == "" {
			e.Actor = actorOf(ctx)
		}
		s.standbyQueueAudit(ctx, e)
		return
	}
	if s.onAudit != nil {
		s.onAudit(e)
	}
	if s.d.Audit == nil {
		return
	}
	if e.Actor.Type == "" {
		e.Actor = actorOf(ctx)
	}
	if err := s.d.Audit.Write(context.WithoutCancel(ctx), e); err != nil {
		s.d.Log.Error("audit write failed", "action", e.Action, "err", err)
	}
}

// tokenProblem is the 401 for a bearer token that doesn't work.
func tokenProblem(te *auth.TokenError) *ProblemDetails {
	switch te.Reason {
	case "expired":
		return problem(http.StatusUnauthorized, "auth.token_expired", te.Error())
	case "revoked":
		return problem(http.StatusUnauthorized, "auth.token_revoked", te.Error())
	case "source_not_allowed":
		return problem(http.StatusUnauthorized, "auth.source_not_allowed", te.Error())
	}
	return problem(http.StatusUnauthorized, "auth.token_invalid", te.Error())
}

// internal maps unexpected errors to a 500 without leaking details.
func (s *Server) internal(err error) error {
	s.d.Log.Error("internal error", "err", err)
	return huma.Error500InternalServerError("internal error; see the easydns-api log")
}

// agentErr maps agent errors to HTTP errors.
func (s *Server) agentErr(err error) error {
	var re *agentapi.RemoteError
	if errors.As(err, &re) {
		switch re.Code {
		case "forbidden":
			return huma.Error403Forbidden(re.Msg)
		case "not_found":
			return huma.Error404NotFound(re.Msg)
		case "conflict":
			return huma.Error409Conflict(re.Msg)
		case "invalid":
			return huma.Error422UnprocessableEntity(re.Msg)
		}
		return huma.Error502BadGateway(re.Msg)
	}
	if strings.Contains(err.Error(), "agent unavailable") {
		return huma.Error503ServiceUnavailable("the EasyDNS agent is not running (easydns-agent.service)")
	}
	return s.internal(err)
}

// compressConfig gzips the configuration API's JSON responses: file views
// and the settings catalog are large and compress well.
func compressConfig(next http.Handler) http.Handler {
	gz := middleware.Compress(5, "application/json")(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/config/") {
			gz.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// humaConfig is the API's huma configuration: the main API's and the
// standby scope's alike, so both name the schemas the same way.
func humaConfig() huma.Config {
	cfg := huma.DefaultConfig("EasyDNS API", version.Version)
	cfg.Info.Description = "Management API for EasyDNS, the wizard-driven BIND9 DNS appliance. The web UI uses only this API."
	cfg.Servers = []*huma.Server{{URL: "/api/v1"}}
	cfg.OpenAPIPath = "/openapi"
	cfg.DocsPath = "" // see the /docs redirect above
	cfg.SchemasPath = "/schemas"
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"session": {Type: "apiKey", In: "cookie", Name: SessionCookie},
		"bearer":  {Type: "http", Scheme: "bearer", Description: "API token (edns_...)"},
		// The standby render's token: derived from the pair key on both
		// nodes of an HA pair (never an API token).
		"pair": {Type: "http", Scheme: "bearer", Description: "The HA pair's standby render token (both nodes derive it from the pair key; pair link only)"},
	}
	cfg.Security = []map[string][]string{{"session": {}}, {"bearer": {}}}
	// Types from the network package get a "Network" prefix so their
	// short names (Model, Preview, State...) don't clash with others.
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(t reflect.Type, hint string) string {
		name := huma.DefaultSchemaNamer(t, hint)
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			t = t.Elem()
		}
		if strings.HasSuffix(t.PkgPath(), "/internal/network") {
			return "Network" + name
		}
		if strings.HasSuffix(t.PkgPath(), "/internal/logs") && !strings.HasPrefix(name, "Log") {
			return "Log" + name
		}
		// The high-availability pair: HAStatus, HAHealth, HAOSPF...,
		// and the pair deploy's HARenderStatus, HAPairState...
		if (strings.HasSuffix(t.PkgPath(), "/EasyCore-HA/ha") || strings.HasSuffix(t.PkgPath(), "/internal/hapeer")) && !strings.HasPrefix(name, "HA") {
			return "HA" + name
		}
		// The EasyCore cluster model: ClusterModel, ClusterPair,
		// ClusterNode, ClusterHealth...
		if strings.HasSuffix(t.PkgPath(), "/internal/cluster") && !strings.HasPrefix(name, "Cluster") {
			return "Cluster" + name
		}
		// Backups (ADR-0032/0034): BackupManifest, SshHostKeyInfo...
		if strings.HasSuffix(t.PkgPath(), "/internal/sshkeys") {
			return "Ssh" + name
		}
		if strings.HasSuffix(t.PkgPath(), "/internal/backupfmt") && !strings.HasPrefix(name, "Backup") {
			return "Backup" + name
		}
		// Ownership: OwnerStatus, OwnerRecord...; the claim protocol's
		// ClaimHello, ClaimOwner...
		if strings.HasSuffix(t.PkgPath(), "/internal/owner") && !strings.HasPrefix(name, "Owner") {
			return "Owner" + name
		}
		if strings.HasSuffix(t.PkgPath(), "/EasyCore-HA/ownerclaim") && !strings.HasPrefix(name, "Claim") {
			return "Claim" + name
		}
		return name
	})
	return cfg
}
