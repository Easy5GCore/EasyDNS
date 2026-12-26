package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

// ssoEnv is an owned EasyDNS (owner token in tok) and a client that does
// not follow redirects.
type ssoEnv struct {
	*ownerEnv
	tok string
	nr  *http.Client
}

func newSSOEnv(t *testing.T) *ssoEnv {
	t.Helper()
	e := newOwnerEnv(t, nil)
	res, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	nr := &http.Client{Timeout: 10 * time.Second, Transport: e.http.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &ssoEnv{ownerEnv: e, tok: res.Token, nr: nr}
}

// ticket asks the owner's token for a ticket and returns its URL.
func (e *ssoEnv) ticket(user, role, returnTo string) (int, map[string]any) {
	return e.call("POST", "/owner/sso", e.tok, map[string]any{"user": user, "display_name": "Ann Example", "role": role, "return_to": returnTo})
}

// redeem opens a ticket URL (GET /sso) with optional extra headers.
func (e *ssoEnv) redeem(u string, hdr map[string]string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.ts.URL+u, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := e.nr.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func sessionOf(resp *http.Response) string {
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookie {
			return c.Value
		}
	}
	return ""
}

// asSession makes an API request with the session cookie (and the CSRF token on writes).
func (e *ssoEnv) asSession(method, path, cookie, csrf string, body any) (int, map[string]any) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+"/api/v1"+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookie})
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := e.http.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]any{}
	}
	out["_raw"] = string(b)
	return resp.StatusCode, out
}

func TestOwnerSSO(t *testing.T) {
	e := newSSOEnv(t)

	// Only the owner's token may ask.
	st, out := e.call("POST", "/owner/sso", e.admin, map[string]any{"user": "ann", "role": "admin", "return_to": "/"})
	wantProblem(t, "admin asks", st, out, 409, "owner.managed")
	st, out = e.call("POST", "/owner/sso", "", map[string]any{"user": "ann", "role": "admin", "return_to": "/"})
	if st != 401 {
		t.Fatalf("anonymous asks: %d %v", st, out["_raw"])
	}

	// The owner's token makes a ticket: a relative URL.
	st, out = e.ticket("ann", "operator", "/zones")
	u, _ := out["url"].(string)
	if st != 200 || !strings.HasPrefix(u, "/sso?ticket=") || len(u) < 40 {
		t.Fatalf("ticket: %d %v", st, out["_raw"])
	}
	if strings.Contains(out["_raw"].(string), e.tok) {
		t.Fatal("the token is in the answer")
	}

	// Opening it starts a session and goes on to return_to.
	resp := e.redeem(u, nil)
	resp.Body.Close()
	cookie := sessionOf(resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/zones" || cookie == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("redeem: %d loc=%q cookie=%q", resp.StatusCode, resp.Header.Get("Location"), cookie)
	}

	// The session is the person's, via the owner, with the role's rights
	// from the built-in role.
	st, me := e.asSession("GET", "/auth/me", cookie, "", nil)
	perms := toStrings(me["permissions"])
	if st != 200 || me["username"] != "ann" || me["display_name"] != "Ann Example" || me["via"] != "session" || !slices.Equal(toStrings(me["roles"]), []string{"operator"}) {
		t.Fatalf("me: %d %v", st, me["_raw"])
	}
	for _, p := range []string{"dns.write", "ha.read"} {
		if !slices.Contains(perms, p) {
			t.Errorf("operator misses %s: %v", p, perms)
		}
	}
	for _, p := range []string{"users.manage", "backup.full", "system.power", "config.advanced", "ha.write"} {
		if slices.Contains(perms, p) {
			t.Errorf("operator holds %s", p)
		}
	}
	csrf, _ := me["csrf_token"].(string)
	if csrf == "" {
		t.Fatal("no csrf token")
	}

	// The audit says who did what and how: the chain, not just the owner account.
	login := e.audits("auth.login")
	if len(login) != 1 || login[0]["actor_name"] != "ann via EasyOpen5GS owner (EasyManager)" || login[0]["method"] != "owner_sso" {
		t.Fatalf("login audit: %v", login)
	}
	if tk := e.audits("owner.sso_ticket"); len(tk) != 1 || tk[0]["actor_type"] != "token" {
		t.Fatalf("ticket audit: %v", tk)
	}

	// The second use of the ticket is refused; so is a made-up one.
	resp = e.redeem(u, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || sessionOf(resp) != "" {
		t.Fatalf("reused ticket: %d", resp.StatusCode)
	}
	resp = e.redeem("/sso?ticket=nope", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("made-up ticket: %d", resp.StatusCode)
	}
	if d := e.audits("auth.login"); len(d) != 3 || d[1]["result"] != "denied" {
		t.Errorf("refused tickets audited: %v", d)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestOwnerSSOExpires(t *testing.T) {
	e := newSSOEnv(t)
	t0 := time.Now()
	e.setNow(t0)
	_, out := e.ticket("ann", "admin", "/")
	u := out["url"].(string)
	if exp, _ := time.Parse(time.RFC3339Nano, out["expires_at"].(string)); !exp.Equal(t0.Add(owner.SSOTicketTTL)) {
		t.Errorf("expires_at %v, want %v", out["expires_at"], t0.Add(owner.SSOTicketTTL))
	}
	// 59 seconds on it still works ...
	e.setNow(t0.Add(59 * time.Second))
	resp := e.redeem(u, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("at 59 s: %d", resp.StatusCode)
	}
	// ... a second ticket is dead at 60 s.
	e.setNow(t0)
	_, out = e.ticket("ann", "admin", "/")
	u = out["url"].(string)
	e.setNow(t0.Add(60 * time.Second))
	resp = e.redeem(u, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || sessionOf(resp) != "" {
		t.Fatalf("at 60 s: %d", resp.StatusCode)
	}
}

func TestOwnerSSOReturnTo(t *testing.T) {
	e := newSSOEnv(t)
	for _, bad := range []string{"", "zones", "//evil.example/x", "https://evil.example/", "/\\evil.example", "/a/../b", "/x y", "/a\nb", "javascript:alert(1)"} {
		st, out := e.ticket("ann", "admin", bad)
		wantProblem(t, "return_to "+bad, st, out, 422, "owner.invalid_return_to")
	}
	// Too long: the schema refuses it.
	if st, _ := e.ticket("ann", "admin", "/"+strings.Repeat("a", 600)); st != 422 {
		t.Errorf("long return_to: %d", st)
	}
	if st, out := e.call("POST", "/owner/sso", e.tok, map[string]any{"user": "", "role": "admin", "return_to": "/"}); st != 422 {
		t.Errorf("empty user: %d %v", st, out["_raw"])
	}
	for _, ok := range []string{"/", "/zones", "/zones/example.org?tab=records", "/config/dns#top", "/docs/api"} {
		if st, out := e.ticket("ann", "admin", ok); st != 200 {
			t.Errorf("return_to %q: %d %v", ok, st, out["_raw"])
		}
	}
	// The redirect honours the proxy's prefix; an invalid one is ignored.
	for _, c := range []struct{ prefix, loc string }{
		{"/p/dns-a", "/p/dns-a/zones?x=1"}, {"/p/dns-a/", "/p/dns-a/zones?x=1"}, {"", "/zones?x=1"},
		{"p/dns-a", "/zones?x=1"}, {"//evil.example", "/zones?x=1"}, {"/a b", "/zones?x=1"}, {"/../x", "/zones?x=1"},
	} {
		_, out := e.ticket("ann", "viewer", "/zones?x=1")
		hdr := map[string]string{}
		if c.prefix != "" {
			hdr["X-Forwarded-Prefix"] = c.prefix
		}
		resp := e.redeem(out["url"].(string), hdr)
		resp.Body.Close()
		if got := resp.Header.Get("Location"); got != c.loc {
			t.Errorf("prefix %q: Location %q, want %q", c.prefix, got, c.loc)
		}
	}
}

func TestOwnerSSORoles(t *testing.T) {
	e := newSSOEnv(t)
	open := func(role string) (cookie string, perms []string) {
		_, out := e.ticket("ann", role, "/")
		resp := e.redeem(out["url"].(string), nil)
		resp.Body.Close()
		cookie = sessionOf(resp)
		_, me := e.asSession("GET", "/auth/me", cookie, "", nil)
		return cookie, toStrings(me["permissions"])
	}
	// An unknown role is a viewer: it reads, never writes.
	_, perms := open("superuser")
	if !slices.Contains(perms, "dns.read") || slices.Contains(perms, "dns.write") || slices.Contains(perms, "network.write") {
		t.Errorf("unknown role: %v", perms)
	}
	// An admin gets the full built-in admin role, not the owner account's
	// narrower one.
	cookie, perms := open("admin")
	for _, p := range []string{"users.manage", "backup.full", "system.power", "config.advanced", "system.write", "ha.write", "network.write", "dns.deploy", "sources.write"} {
		if !slices.Contains(perms, p) {
			t.Errorf("admin session misses %s: %v", p, perms)
		}
	}

	// It makes the owned writes the owner token makes (a local
	// administrator's token is refused the same call) ...
	_, me := e.asSession("GET", "/auth/me", cookie, "", nil)
	csrf := me["csrf_token"].(string)
	st, out := e.call("POST", "/ha/maintenance", e.admin, map[string]any{"on": true})
	wantProblem(t, "local admin", st, out, 409, "owner.managed")
	if st, out := e.asSession("POST", "/ha/maintenance", cookie, csrf, map[string]any{"on": true}); st == 409 && out["code"] == "owner.managed" || st == 403 {
		t.Errorf("owner session refused an owned write: %d %v", st, out["_raw"])
	}
	// ... but not the owner's own operations, nor its account.
	for _, c := range []struct{ method, path string }{
		{"POST", "/owner/release"}, {"POST", "/owner/token/rotate"}, {"POST", "/owner/sso"},
	} {
		var body any
		if c.path == "/owner/sso" {
			body = map[string]any{"user": "x", "role": "admin", "return_to": "/"}
		}
		st, out := e.asSession(c.method, c.path, cookie, csrf, body)
		if st != 409 || out["code"] != "owner.managed" {
			t.Errorf("session %s %s: %d %v", c.method, c.path, st, out["_raw"])
		}
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/tokens"}, {"GET", "/tokens"}, {"POST", "/auth/totp/begin"}, {"POST", "/auth/password"}, {"POST", "/auth/passkeys/options"},
	} {
		st, out := e.asSession(c.method, c.path, cookie, csrf, map[string]any{"name": "x"})
		if st != 403 || out["code"] != "owner.sso_session" {
			t.Errorf("session %s %s: %d %v", c.method, c.path, st, out["_raw"])
		}
	}
	// A viewer session's owned write is refused for lack of rights, not as managed.
	vc, _ := open("viewer")
	_, vme := e.asSession("GET", "/auth/me", vc, "", nil)
	if st, _ := e.asSession("POST", "/ha/maintenance", vc, vme["csrf_token"].(string), map[string]any{"on": true}); st != 403 {
		t.Errorf("viewer owned write: %d", st)
	}

	// Signing out ends it.
	if st, _ := e.asSession("POST", "/auth/logout", cookie, csrf, nil); st != 204 {
		t.Errorf("logout: %d", st)
	}
	if st, _ := e.asSession("GET", "/auth/me", cookie, "", nil); st != 401 {
		t.Errorf("after logout: %d", st)
	}
	// Releasing the node ends the sessions it opened.
	c2, _ := open("admin")
	if st, out := e.call("POST", "/owner/release", e.tok, nil); st != 200 {
		t.Fatalf("release: %d %v", st, out["_raw"])
	}
	if st, _ := e.asSession("GET", "/auth/me", c2, "", nil); st != 401 {
		t.Errorf("after release: %d", st)
	}
}

func TestUINavFilteredBySession(t *testing.T) {
	e := newSSOEnv(t)
	paths := func(cookie string) []string {
		_, out := e.asSession("GET", "/ui/nav", cookie, "", nil)
		var m NavManifest
		if err := json.Unmarshal([]byte(out["_raw"].(string)), &m); err != nil {
			t.Fatal(err)
		}
		var ps []string
		for _, s := range m.Sections {
			for _, it := range s.Items {
				ps = append(ps, it.Path)
			}
		}
		return ps
	}
	open := func(role string) string {
		_, out := e.ticket("ann", role, "/")
		resp := e.redeem(out["url"].(string), nil)
		resp.Body.Close()
		return sessionOf(resp)
	}
	v := paths(open("viewer"))
	for _, want := range []string{"/", "/zones", "/ha"} {
		if !slices.Contains(v, want) {
			t.Errorf("viewer misses %s: %v", want, v)
		}
	}
	for _, no := range []string{"/users", "/audit", "/service-accounts"} {
		if slices.Contains(v, no) {
			t.Errorf("viewer sees %s", no)
		}
	}
	// An admin session has the full admin role: user administration too.
	if a := paths(open("admin")); !slices.Contains(a, "/users") || !slices.Contains(a, "/audit") {
		t.Errorf("admin session misses /users: %v", a)
	}
}

func TestLocationPrefixed(t *testing.T) {
	h := uiServer(t)
	s := &Server{}
	redir := s.prefixLocation(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/docs/api", http.StatusFound) }))
	for prefix, want := range map[string]string{"/p/dns-a": "/p/dns-a/docs/api", "": "/docs/api", "//x": "/docs/api"} {
		req := httptest.NewRequest("GET", "/api/v1/docs", nil)
		if prefix != "" {
			req.Header.Set("X-Forwarded-Prefix", prefix)
		}
		w := httptest.NewRecorder()
		redir.ServeHTTP(w, req)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("prefix %q: %q, want %q", prefix, got, want)
		}
	}
	_ = h
}

// A via-owner admin does what a local admin does: user administration, full
// backups and Advanced mode; an operator and a viewer keep their own limits.
func TestOwnerSSOAdminFull(t *testing.T) {
	e := newSSOEnv(t)
	open := func(role string) (string, string) {
		_, out := e.ticket("ann", role, "/")
		resp := e.redeem(out["url"].(string), nil)
		resp.Body.Close()
		c := sessionOf(resp)
		_, me := e.asSession("GET", "/auth/me", c, "", nil)
		return c, me["csrf_token"].(string)
	}
	ac, acsrf := open("admin")

	// users.manage: create, change and delete a local user.
	st, out := e.asSession("POST", "/users", ac, acsrf, map[string]any{"username": "bob", "password": "correct-horse-battery", "roles": []string{"viewer"}})
	if st != 201 {
		t.Fatalf("create user: %d %v", st, out["_raw"])
	}
	bob := strconv.Itoa(int(out["id"].(float64)))
	if st, out := e.asSession("POST", "/users/"+bob+"/password", ac, acsrf, map[string]any{"password": "another-long-password"}); st != 204 {
		t.Errorf("set password: %d %v", st, out["_raw"])
	}
	if st, out := e.asSession("POST", "/service-accounts", ac, acsrf, map[string]any{"name": "bot", "roles": []string{"viewer"}}); st != 201 {
		t.Errorf("create service account: %d %v", st, out["_raw"])
	}
	// backup.full.
	if st, out := e.asSession("GET", "/backup/settings", ac, "", nil); st != 200 {
		t.Errorf("backup settings: %d %v", st, out["_raw"])
	}
	// config.advanced: a write that passes the permission (a reserved name is refused after it).
	st, out = e.asSession("PUT", "/secrets/logship.x", ac, acsrf, map[string]any{"value": "v"})
	wantProblem(t, "advanced write", st, out, 422, "invalid")
	if out["detail"] == nil || !strings.Contains(out["detail"].(string), "belongs to EasyDNS") {
		t.Errorf("advanced write: %v", out["_raw"])
	}
	// The audit names the person and the chain.
	if a := e.audits("user.create"); len(a) != 1 || a[0]["actor_name"] != "ann via EasyOpen5GS owner (EasyManager)" {
		t.Errorf("audit: %v", a)
	}
	if st, _ := e.asSession("DELETE", "/users/"+bob, ac, acsrf, nil); st != 204 {
		t.Errorf("delete user: %d", st)
	}

	// An operator and a viewer keep their roles' limits.
	oc, ocsrf := open("operator")
	if st, _ := e.asSession("POST", "/users", oc, ocsrf, map[string]any{"username": "carl", "password": "correct-horse-battery", "roles": []string{"viewer"}}); st != 403 {
		t.Errorf("operator creates user: %d", st)
	}
	if st, _ := e.asSession("GET", "/backup/settings", oc, "", nil); st != 403 {
		t.Errorf("operator backup: %d", st)
	}
	if st, _ := e.asSession("PUT", "/secrets/logship.x", oc, ocsrf, map[string]any{"value": "v"}); st != 403 {
		t.Errorf("operator advanced: %d", st)
	}
}

// No way of touching the owner account itself works from a via-owner
// session, whatever its role; every other account stays manageable.
func TestOwnerSSOOwnerAccountProtected(t *testing.T) {
	e := newSSOEnv(t)
	_, own := e.call("GET", "/owner", e.admin, nil)
	oid := strconv.Itoa(int(own["owner"].(map[string]any)["account_id"].(float64)))
	_, out := e.ticket("ann", "admin", "/")
	resp := e.redeem(out["url"].(string), nil)
	resp.Body.Close()
	c := sessionOf(resp)
	_, me := e.asSession("GET", "/auth/me", c, "", nil)
	csrf := me["csrf_token"].(string)

	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/tokens", map[string]any{"name": "x"}},
		{"DELETE", "/tokens/1", nil},
		{"PATCH", "/users/" + oid, map[string]any{"disabled": true}},
		{"PATCH", "/users/" + oid, map[string]any{"roles": []string{"admin"}}},
		{"POST", "/users/" + oid + "/password", map[string]any{"password": "another-long-password"}},
		{"POST", "/users/" + oid + "/mfa/reset", nil},
		{"DELETE", "/users/" + oid, nil},
		{"PATCH", "/service-accounts/" + oid, map[string]any{"disabled": true}},
		{"PATCH", "/service-accounts/" + oid, map[string]any{"roles": []string{"admin"}}},
		{"DELETE", "/service-accounts/" + oid, nil},
		{"POST", "/service-accounts/" + oid + "/tokens", map[string]any{"name": "x"}},
		{"DELETE", "/service-accounts/" + oid + "/tokens/1", nil},
		{"POST", "/service-accounts/" + oid + "/tokens/1/rotate", nil},
		{"POST", "/auth/password", map[string]any{"current_password": "x", "new_password": "another-long-password"}},
		{"POST", "/auth/totp/begin", nil},
		{"POST", "/auth/passkeys/options", nil},
	} {
		st, out := e.asSession(r.method, r.path, c, csrf, r.body)
		if st != 403 || out["code"] != "owner.sso_session" {
			t.Errorf("%s %s: %d %v", r.method, r.path, st, out["_raw"])
		}
	}
	// The handlers refuse it for a local administrator too (defence in depth).
	for _, r := range []struct{ method, path string }{
		{"POST", "/users/" + oid + "/password"}, {"POST", "/users/" + oid + "/mfa/reset"}, {"DELETE", "/users/" + oid},
	} {
		body := any(nil)
		if strings.HasSuffix(r.path, "password") {
			body = map[string]any{"password": "another-long-password"}
		}
		st, out := e.call(r.method, r.path, e.admin, body)
		wantProblem(t, "local admin "+r.method+" "+r.path, st, out, 409, "owner.managed")
	}
	// The owner account is still there and still works.
	if st, out := e.call("GET", "/owner", e.tok, nil); st != 200 || out["owned"] != true {
		t.Errorf("owner after: %d %v", st, out["_raw"])
	}
}
