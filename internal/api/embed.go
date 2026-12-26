package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

// Embedding in EasyManager's console. A reverse proxy shows this UI under
// a path of its own (X-Forwarded-Prefix) and asks for the embedded form
// (X-Easy-Embed). Without those headers nothing here changes anything.

const (
	headerPrefix = "X-Forwarded-Prefix"
	headerEmbed  = "X-Easy-Embed"
)

// prefixRE is what X-Forwarded-Prefix may hold.
var prefixRE = regexp.MustCompile(`^/[A-Za-z0-9/_-]{1,64}$`)

// basePath is the proxy's path prefix from the request ("" for none or an
// invalid one): no trailing slash, and no empty segment (a "//" would turn
// a redirect into a protocol-relative URL).
func basePath(h http.Header) string {
	p := h.Get(headerPrefix)
	if !prefixRE.MatchString(p) || strings.Contains(p, "//") {
		return ""
	}
	return strings.TrimRight(p, "/")
}

// embedded reports whether the proxy asked for the embedded UI.
func embedded(h http.Header) bool { return h.Get(headerEmbed) == "1" }

// envScript is the script that gives the UI window.__EASY__.
func envScript(base string, embed bool) string {
	b, _ := json.Marshal(struct {
		Base  string `json:"base"`
		Embed bool   `json:"embed"`
	}{base, embed})
	return "window.__EASY__=" + string(b) + ";"
}

var assetAttr = regexp.MustCompile(`(src|href)="\./`)

// renderIndex is index.html for a request: its relative asset URLs (the UI
// is built with base ./) made absolute under the proxy's prefix, and the
// script that sets window.__EASY__ in front of the app. csp is the
// script-src source that allows that script (its hash).
func renderIndex(src []byte, base string, embed bool) (html []byte, scriptSource string) {
	script := envScript(base, embed)
	sum := sha256.Sum256([]byte(script))
	scriptSource = "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	out := assetAttr.ReplaceAllString(string(src), `$1="`+base+`/`)
	tag := "<script>" + script + "</script>"
	if i := strings.Index(out, "</head>"); i >= 0 {
		out = out[:i] + tag + out[i:]
	} else {
		out = tag + out
	}
	return []byte(out), scriptSource
}

// serveIndex writes index.html from root for this request.
func serveIndex(w http.ResponseWriter, r *http.Request, root fs.FS) {
	src, err := fs.ReadFile(root, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	base, embed := basePath(r.Header), embedded(r.Header)
	body, srcTok := renderIndex(src, base, embed)
	h := w.Header()
	if csp := h.Get("Content-Security-Policy"); strings.Contains(csp, "script-src 'self'") {
		h.Set("Content-Security-Policy", strings.Replace(csp, "script-src 'self'", "script-src 'self' "+srcTok, 1))
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Add("Vary", headerPrefix)
	h.Add("Vary", headerEmbed)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

// handleSSO redeems an SSO ticket (GET /sso?ticket=...): it opens a session
// for the person the owner vouched for and sends the browser (or the
// proxy) on to the page the ticket named, under the proxy's prefix.
func (s *Server) handleSSO(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	if s.d.Owner == nil {
		writeProblem(w, problem(http.StatusServiceUnavailable, "owner.unavailable", "ownership is not available on this node"))
		return
	}
	deny := func(err error) {
		s.auditWrite(ctx, audit.Entry{Actor: audit.Actor{Type: "anonymous", IP: clientIP(ctx)}, Action: "auth.login", TargetType: "user",
			Result: audit.ResultDenied, Error: "owner.sso_ticket", Details: map[string]any{"method": "owner_sso"}})
		writeProblem(w, problem(http.StatusUnauthorized, "owner.sso_ticket", err.Error()))
	}
	g, err := s.d.Owner.RedeemSSOTicket(ctx, r.URL.Query().Get("ticket"))
	if err != nil {
		if err == owner.ErrSSOTicket {
			deny(err)
			return
		}
		writeProblem(w, problem(http.StatusInternalServerError, "", "redeeming the sign-in link failed; see the easydns-api log"))
		s.d.Log.Error("sso: redeem", "err", err)
		return
	}
	res, err := s.d.Auth.CreateOwnerSession(ctx, g.AccountID, g.User, g.DisplayName, g.Role, clientIP(ctx), userAgent(ctx))
	if err != nil {
		s.d.Log.Error("sso: session", "err", err)
		writeProblem(w, problem(http.StatusInternalServerError, "", "starting the session failed; see the easydns-api log"))
		return
	}
	s.auditWrite(ctx, audit.Entry{Actor: audit.Actor{Type: "user", ID: g.AccountID, Name: owner.SSOActorName(g.User), IP: clientIP(ctx)},
		Action: "auth.login", TargetType: "user", TargetID: g.User,
		Details: map[string]any{"method": "owner_sso", "via": owner.SSOVia, "owner": g.Owner, "role": res.Principal.Roles[0], "display_name": g.DisplayName}})
	c := s.sessionCookie(res.SessionToken, res.ExpiresAt)
	http.SetCookie(w, &c)
	w.Header().Set("Location", g.ReturnTo) // prefixLocation adds the proxy's prefix
	w.WriteHeader(http.StatusSeeOther)
}

// ownerSessionDenied lists what a session the owner opened for a person
// may not do: it shares the owner's service account (userID), so it must
// never act on that account: its API tokens, its edits, password, MFA,
// roles, disabling or deletion, nor the self-service credentials under
// /auth. Everything else is the role's own business (the handlers' guards
// repeat this for the owner account for every caller).
func ownerSessionDenied(r *http.Request, userID uint64) bool {
	p := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if p == "/tokens" || strings.HasPrefix(p, "/tokens/") {
		return true
	}
	for _, pre := range []string{"/users/", "/service-accounts/"} {
		if rest, ok := strings.CutPrefix(p, pre); ok {
			id, _, _ := strings.Cut(rest, "/")
			if id == strconv.FormatUint(userID, 10) && r.Method != http.MethodGet && r.Method != http.MethodHead {
				return true
			}
		}
	}
	if !strings.HasPrefix(p, "/auth/") {
		return false
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}
	return p != "/auth/logout"
}

// prefixLocation puts the proxy's X-Forwarded-Prefix in front of every
// absolute-path Location this server answers with (redirects and created
// resources), so a browser behind the proxy follows them. It does nothing
// without a valid prefix, and leaves WebSocket upgrades alone.
func (s *Server) prefixLocation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := basePath(r.Header)
		if base == "" || r.Header.Get("Upgrade") != "" {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&locWriter{ResponseWriter: w, base: base}, r)
	})
}

type locWriter struct {
	http.ResponseWriter
	base string
	done bool
}

func (l *locWriter) WriteHeader(code int) {
	if !l.done {
		l.done = true
		if loc := l.Header().Get("Location"); strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") && !strings.HasPrefix(loc, l.base+"/") {
			l.Header().Set("Location", l.base+loc)
		}
	}
	l.ResponseWriter.WriteHeader(code)
}

func (l *locWriter) Write(b []byte) (int, error) {
	if !l.done {
		l.WriteHeader(http.StatusOK)
	}
	return l.ResponseWriter.Write(b)
}

func (l *locWriter) Flush() {
	if f, ok := l.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (l *locWriter) Unwrap() http.ResponseWriter { return l.ResponseWriter }
