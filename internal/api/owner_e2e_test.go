package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
	"github.com/Easy5GCore/EasyDNS/internal/sources"
	"github.com/Easy5GCore/EasyDNS/internal/testdb"
	"github.com/Easy5GCore/EasyDNS/internal/tlsutil"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// ownerEnv is an EasyDNS API over HTTPS with a real database, the real
// auth and owner services, and an administrator's API token. The fake core
// is ownerclaim.Client: it runs the real proof against it.
type ownerEnv struct {
	t     *testing.T
	ts    *httptest.Server
	db    *sql.DB
	auth  *auth.Service
	owner *owner.Service
	admin string // the administrator's API token
	fp    string // the node's certificate fingerprint
	http  *http.Client

	mu  sync.Mutex
	now time.Time // the owner service's clock (zero: real time)
}

func newOwnerEnv(t *testing.T, tune func(*owner.Options)) *ownerEnv {
	t.Helper()
	return newOwnerEnvWith(t, tune, nil)
}

// newOwnerEnvWith is newOwnerEnv with the API's dependencies changed by deps.
func newOwnerEnvWith(t *testing.T, tune func(*owner.Options), deps func(*Deps)) *ownerEnv {
	t.Helper()
	d := testdb.New(t)
	ctx := context.Background()
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	box, err := secrets.New(kek)
	if err != nil {
		t.Fatal(err)
	}
	as := auth.NewService(d, box, appconfig.Auth{})
	if err := as.SeedBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := as.CreateUser(ctx, "admin", "", "correct-horse-battery", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := as.CreateToken(ctx, u.ID, "test", auth.TokenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if _, err := tlsutil.EnsureSelfSigned(cert, key, []net.IP{net.IPv4(127, 0, 0, 1)}); err != nil {
		t.Fatal(err)
	}
	store, err := tlsutil.NewStore(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	ci, _ := store.Info()
	log := slog.New(slog.DiscardHandler)
	e := &ownerEnv{t: t, db: d, auth: as, admin: tok.Token, fp: ci.Fingerprint}
	al := audit.New(d)
	src := sources.New(sources.Options{Store: sources.NewSQLStore(d), Audit: al, Log: log})
	o := owner.Options{DB: d, Box: box, Accounts: as, Audit: al, Instance: src.InstanceID, Version: "test", Log: log,
		Now: func() time.Time {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.now.IsZero() {
				return time.Now()
			}
			return e.now
		}}
	if tune != nil {
		tune(&o)
	}
	e.owner = owner.New(o)
	dp := Deps{DB: d, Auth: as, Audit: al, TLS: store, Sources: src, Owner: e.owner, Log: log}
	if deps != nil {
		deps(&dp)
	}
	h := New(dp)
	e.ts = httptest.NewUnstartedServer(h)
	kp, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	e.ts.TLS = &tls.Config{Certificates: []tls.Certificate{kp}}
	e.ts.StartTLS()
	t.Cleanup(e.ts.Close)
	e.http = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // test server
	return e
}

func (e *ownerEnv) setNow(t time.Time) {
	e.mu.Lock()
	e.now = t
	e.mu.Unlock()
}

// call makes an API request with a bearer token ("" for none) and returns
// the status and the decoded body.
func (e *ownerEnv) call(method, path, token string, body any) (int, map[string]any) {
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
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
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
	out["_retry_after"] = resp.Header.Get("Retry-After")
	return resp.StatusCode, out
}

func (e *ownerEnv) port() string {
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(e.ts.URL, "https://"))
	return p
}

// makeCode makes an owner code naming the test server.
func (e *ownerEnv) makeCode() string {
	e.t.Helper()
	st, out := e.call("POST", "/owner/code", e.admin, map[string]any{"address": "127.0.0.1"})
	if st != http.StatusCreated {
		e.t.Fatalf("code: %d %v", st, out["_raw"])
	}
	return out["code"].(string)
}

var testCore = ownerclaim.CoreInfo{InstanceID: "core-1", Name: "core-west", Product: "easyopen5gs", Version: "1.4.0"}

func (e *ownerEnv) ownerOf(calls ...string) ownerclaim.Owner {
	return ownerclaim.Owner{InstanceID: "core-1", Name: "core-west", Product: "easyopen5gs", Version: "1.4.0",
		Nodes:           []ownerclaim.OwnerNode{{Name: "a", URL: "https://198.51.100.5", Fingerprint: e.fp}},
		CallerAddresses: calls}
}

// claim is the fake core: the real proof over HTTPS, pinned to the code's
// fingerprint.
func (e *ownerEnv) claim(code string, o ownerclaim.Owner) (*ownerclaim.Result, error) {
	c, err := ownerclaim.EasyDNS.NewClient(code, 10*time.Second)
	if err != nil {
		return nil, err
	}
	return c.Claim(context.Background(), testCore, o)
}

func (e *ownerEnv) audits(action string) []map[string]any {
	e.t.Helper()
	rows, err := e.db.Query(`SELECT actor_type, actor_name, result, COALESCE(error,''), COALESCE(details,'{}') FROM audit_log WHERE action = ? ORDER BY id`, action)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var at, an, res, er, det string
		if err := rows.Scan(&at, &an, &res, &er, &det); err != nil {
			e.t.Fatal(err)
		}
		m := map[string]any{"actor_type": at, "actor_name": an, "result": res, "error": er}
		_ = json.Unmarshal([]byte(det), &m)
		out = append(out, m)
	}
	return out
}

func wantProblem(t *testing.T, what string, st int, out map[string]any, status int, code string) {
	t.Helper()
	if st != status || out["code"] != code {
		t.Fatalf("%s: got %d %v, want %d %s", what, st, out["_raw"], status, code)
	}
}

func TestOwnerClaimEndToEnd(t *testing.T) {
	e := newOwnerEnv(t, nil)

	// Standalone at first; GET /owner names this EasyDNS's instance.
	st, out := e.call("GET", "/owner", e.admin, nil)
	if st != 200 || out["owned"] != false || out["instance_id"] == "" {
		t.Fatalf("status: %d %v", st, out["_raw"])
	}
	// The request came in on a loopback address: the code needs one.
	st, out = e.call("POST", "/owner/code", e.admin, nil)
	wantProblem(t, "code without address", st, out, 422, "owner.address_needed")

	code := e.makeCode()
	pc, err := ownerclaim.EasyDNS.ParseCode(code)
	if err != nil || pc.Address.String() != "127.0.0.1:"+e.port() || pc.Fingerprint != e.fp {
		t.Fatalf("code: %+v %v", pc, err)
	}
	st, out = e.call("GET", "/owner", e.admin, nil)
	c := out["code"].(map[string]any)
	if st != 200 || c["state"] != "waiting" || strings.Contains(out["_raw"].(string), code) {
		t.Fatalf("waiting code: %v", out["_raw"])
	}

	res, err := e.claim(code, e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Token, "edns_"+res.TokenPrefix+"_") || res.Account != owner.AccountName || res.Node.InstanceID != out["instance_id"] {
		t.Fatalf("result: %+v", res)
	}

	// The owner token works and GET /owner says who owns the node.
	st, out = e.call("GET", "/owner", res.Token, nil)
	if st != 200 || out["owned"] != true {
		t.Fatalf("owned: %d %v", st, out["_raw"])
	}
	o := out["owner"].(map[string]any)
	if o["name"] != "core-west" || o["instance_id"] != "core-1" || o["token_prefix"] != res.TokenPrefix || o["claimed_from"] != "127.0.0.1" ||
		len(out["areas"].([]any)) != 4 || out["code"].(map[string]any)["state"] != "used" {
		t.Fatalf("owner: %v", out["_raw"])
	}
	if strings.Contains(out["_raw"].(string), res.Token) {
		t.Fatal("the token is in GET /owner")
	}

	// The service account and the audit log show it, never the token.
	st, out = e.call("GET", "/service-accounts", e.admin, nil)
	raw := out["_raw"].(string)
	if st != 200 || !strings.Contains(raw, `"name":"easyopen5gs-owner"`) || !strings.Contains(raw, `"owner"`) || strings.Contains(raw, res.Token) {
		t.Fatalf("service accounts: %s", raw)
	}
	cl := e.audits("owner.claim")
	if len(cl) != 1 || cl[0]["result"] != "success" || cl[0]["token_prefix"] != res.TokenPrefix {
		t.Fatalf("audit: %v", cl)
	}
	if len(e.audits("owner.code_create")) != 1 {
		t.Error("code creation not audited")
	}

	// The same code again: the node is owned.
	if _, err := e.claim(code, e.ownerOf("127.0.0.1")); !isPeer(err, 409, "owner.already_owned") {
		t.Errorf("reused code: %v", err)
	}
	// No new code while owned.
	st, out = e.call("POST", "/owner/code", e.admin, map[string]any{"address": "127.0.0.1"})
	wantProblem(t, "code while owned", st, out, 409, "owner.already_owned")
}

func isPeer(err error, status int, code string) bool {
	var pe *ownerclaim.PeerError
	return errors.As(err, &pe) && pe.Status == status && pe.Code == code
}

func TestOwnerClaimRefusals(t *testing.T) {
	e := newOwnerEnv(t, func(o *owner.Options) { o.ClaimRate = rate.Inf })

	// No code yet.
	other := ownerclaim.EasyDNS.Encode(ownerclaim.Code{Address: netip.MustParseAddrPort("127.0.0.1:" + e.port()), Fingerprint: e.fp, Secret: ownerclaim.NewSecret()})
	if _, err := e.claim(other, e.ownerOf()); !isPeer(err, 404, "owner.no_code") {
		t.Fatalf("no code: %v", err)
	}

	// A wrong code (right node, wrong secret): 403 until the fifth burns it.
	code := e.makeCode()
	for i := range ownerclaim.MaxFailures {
		_, err := e.claim(other, e.ownerOf())
		if !isPeer(err, 403, "owner.bad_proof") {
			t.Fatalf("wrong code %d: %v", i, err)
		}
	}
	if _, err := e.claim(code, e.ownerOf()); !isPeer(err, 410, "owner.code_burnt") {
		t.Fatalf("burnt: %v", err)
	}
	if d := e.audits("owner.claim"); len(d) != ownerclaim.MaxFailures || d[0]["result"] != "denied" || d[0]["error"] != "owner.bad_proof" {
		t.Errorf("denied claims audited: %v", d)
	}

	// A code for another node (fingerprint): the client refuses the TLS
	// connection before anything is sent.
	fpB := strings.Replace(e.fp, e.fp[:2], "00", 1)
	if e.fp[:2] == "00" {
		fpB = strings.Replace(e.fp, "00", "11", 1)
	}
	wrongNode := ownerclaim.EasyDNS.Encode(ownerclaim.Code{Address: netip.MustParseAddrPort("127.0.0.1:" + e.port()), Fingerprint: fpB, Secret: ownerclaim.NewSecret()})
	if _, err := e.claim(wrongNode, e.ownerOf()); !errors.Is(err, ownerclaim.ErrFingerprint) {
		t.Errorf("wrong fingerprint: %v", err)
	}

	// An expired code.
	code = e.makeCode()
	e.setNow(time.Now().Add(ownerclaim.CodeTTL + time.Minute))
	if _, err := e.claim(code, e.ownerOf()); !isPeer(err, 410, "owner.code_expired") {
		t.Errorf("expired: %v", err)
	}
	e.setNow(time.Time{})

	// A revoked code.
	code = e.makeCode()
	if st, out := e.call("DELETE", "/owner/code", e.admin, nil); st != 204 {
		t.Fatalf("revoke: %d %v", st, out["_raw"])
	}
	if _, err := e.claim(code, e.ownerOf()); !isPeer(err, 404, "owner.no_code") {
		t.Errorf("revoked: %v", err)
	}
	st, out := e.call("DELETE", "/owner/code", e.admin, nil)
	wantProblem(t, "revoke twice", st, out, 404, "owner.no_code")

	// caller_addresses that don't cover the claim's address: refused, the
	// code stays open, and a corrected claim goes through.
	code = e.makeCode()
	if _, err := e.claim(code, e.ownerOf("198.51.100.7")); !isPeer(err, 422, "owner.invalid") {
		t.Fatalf("caller mismatch: %v", err)
	}
	bad := e.ownerOf()
	bad.Nodes = []ownerclaim.OwnerNode{{URL: "http://198.51.100.5", Fingerprint: e.fp}}
	if _, err := e.claim(code, bad); !isPeer(err, 422, "owner.invalid") {
		t.Fatalf("plain http node: %v", err)
	}
	if _, err := e.claim(code, e.ownerOf("127.0.0.0/8", "198.51.100.7")); err != nil {
		t.Fatalf("corrected claim: %v", err)
	}

	// Only an administrator makes codes.
	viewerTok := e.tokenWithRole("viewer")
	st, out = e.call("POST", "/owner/code", viewerTok, map[string]any{"address": "127.0.0.1"})
	wantProblem(t, "viewer makes a code", st, out, 403, "forbidden")
}

func (e *ownerEnv) tokenWithRole(role string) string {
	e.t.Helper()
	ctx := context.Background()
	id, err := e.auth.CreateServiceAccount(ctx, role+"-bot", "", []string{role})
	if err != nil {
		e.t.Fatal(err)
	}
	tok, err := e.auth.CreateToken(ctx, id, "t", auth.TokenOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	return tok.Token
}

func TestOwnerClaimRateLimit(t *testing.T) {
	e := newOwnerEnv(t, func(o *owner.Options) {
		o.ClaimRate = rate.Every(time.Hour)
		o.ClaimBurst = 3
	})
	code := e.makeCode()
	c, _ := ownerclaim.EasyDNS.NewClaimer(code)
	h := c.Hello(testCore, time.Now())
	for i := range 3 {
		if st, out := e.call("POST", "/owner/claim/hello", "", h); st != 200 && st != 409 {
			t.Fatalf("hello %d: %d %v", i, st, out["_raw"])
		}
	}
	st, out := e.call("POST", "/owner/claim/hello", "", h)
	wantProblem(t, "fourth hello", st, out, 429, "owner.rate_limited")
	if n, _ := strconv.Atoi(out["_retry_after"].(string)); n <= 0 {
		t.Errorf("Retry-After: %v", out["_retry_after"])
	}
}

func TestOwnedAreas(t *testing.T) {
	e := newOwnerEnv(t, nil)
	res, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	managed := func(what string, st int, out map[string]any) {
		t.Helper()
		wantProblem(t, what, st, out, 409, "owner.managed")
		if !strings.Contains(out["detail"].(string), "managed by EasyOpen5GS core-west") {
			t.Errorf("%s: %v", what, out["detail"])
		}
	}
	var acct float64
	_, out := e.call("GET", "/owner", e.admin, nil)
	acct = out["owner"].(map[string]any)["account_id"].(float64)
	aid := strconv.Itoa(int(acct))

	// A local administrator: 409 on every owned area, in the API.
	for _, c := range []struct{ method, path string }{
		{"POST", "/network/apply"},
		{"POST", "/network/transactions/20261222t100000-abcdef/confirm"},
		{"POST", "/network/transactions/20261222t100000-abcdef/revert"},
		{"DELETE", "/network/restored"},
		{"POST", "/history/network/versions/1/preview"},
		{"POST", "/history/network/versions/1/rollback"},
		{"POST", "/sources/pair"},
		{"DELETE", "/sources/core-1"},
		{"POST", "/sources/core-1/rotate"},
		{"PUT", "/sources/core-1/policy"},
		{"POST", "/telecom/held/core-1/approve"},
		{"POST", "/telecom/conflicts/resolve"},
		// The owner's service account and token.
		{"DELETE", "/service-accounts/" + aid},
		{"PATCH", "/service-accounts/" + aid},
		{"POST", "/service-accounts/" + aid + "/tokens"},
		{"PATCH", "/users/" + aid},
		{"DELETE", "/users/" + aid},
		// The owner's own operations.
		{"PUT", "/owner"},
		{"POST", "/owner/token/rotate"},
		{"POST", "/owner/release"},
	} {
		st, out := e.call(c.method, c.path, e.admin, bodyFor(c.path, e))
		managed(c.method+" "+c.path, st, out)
	}
	toks, _ := e.auth.ListAPITokens(context.Background(), uint64(acct))
	st, out := e.call("DELETE", "/tokens/"+strconv.FormatUint(toks[0].ID, 10), e.admin, nil)
	managed("revoke the owner token", st, out)

	// The operator's own DNS plan stays local (no owner check there).
	if st, out := e.call("PUT", "/dns/plan", e.admin, map[string]any{}); st == 409 && out["code"] == "owner.managed" {
		t.Error("the DNS plan is owned")
	}

	// The owner token passes the owner check (the sources service answers).
	st, out = e.call("POST", "/sources/pair", res.Token, map[string]any{"link": "not-a-link"})
	wantProblem(t, "owner pairs", st, out, 422, "sources.link_invalid")
	st, out = e.call("PUT", "/sources/core-1/policy", res.Token, map[string]any{"policy": "hold"})
	wantProblem(t, "owner sets a policy", st, out, 404, "sources.not_found")
	// ...but has no user administration.
	st, out = e.call("GET", "/service-accounts", res.Token, nil)
	wantProblem(t, "owner lists accounts", st, out, 403, "forbidden")
	st, out = e.call("POST", "/owner/code", res.Token, map[string]any{"address": "127.0.0.1"})
	wantProblem(t, "owner makes a code", st, out, 403, "forbidden")

	// The token works only from the core's addresses.
	if _, err := e.owner.UpdateRecord(context.Background(), owner.Update{Name: "core-west", Nodes: func() (o []owner.ManagerNode) {
		for _, n := range e.ownerOf().Nodes {
			o = append(o, owner.ManagerNode{Name: n.Name, URL: n.URL, Fingerprint: n.Fingerprint})
		}
		return o
	}(),
		CallerAddresses: []string{"198.51.100.7"}}, audit.Actor{Type: "system"}); err != nil {
		t.Fatal(err)
	}
	st, out = e.call("GET", "/owner", res.Token, nil)
	wantProblem(t, "owner token from elsewhere", st, out, 401, "auth.source_not_allowed")
}

// bodyFor gives each owned operation a valid body so the request reaches
// its handler.
func bodyFor(path string, e *ownerEnv) any {
	switch {
	case path == "/network/apply":
		return map[string]any{"model": map[string]any{"interfaces": []any{}, "routes": []any{}}}
	case path == "/sources/pair":
		return map[string]any{"link": "not-a-link"}
	case strings.HasSuffix(path, "/rollback"):
		return map[string]any{"expect": "x"}
	case strings.HasSuffix(path, "/policy"):
		return map[string]any{"policy": "hold"}
	case path == "/telecom/conflicts/resolve":
		return map[string]any{"zone": "example.net", "owner": "x", "type": "A", "keep": "admin"}
	case strings.HasPrefix(path, "/service-accounts/") && strings.HasSuffix(path, "/tokens"):
		return map[string]any{"name": "x"}
	case strings.HasPrefix(path, "/service-accounts/"), strings.HasPrefix(path, "/users/"):
		if strings.Contains(path, "/users/") {
			return map[string]any{"display_name": "x"}
		}
		return map[string]any{"description": "x"}
	case path == "/owner":
		return map[string]any{"name": "x", "nodes": e.ownerOf().Nodes, "caller_addresses": []string{}}
	}
	return nil
}

func TestOwnerUpdateRotateRelease(t *testing.T) {
	e := newOwnerEnv(t, nil)
	res, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}

	// The core became an HA pair: two nodes, two caller addresses.
	upd := map[string]any{"name": "core-west-pair", "nodes": []map[string]any{
		{"name": "a", "url": "https://198.51.100.5", "fingerprint": e.fp},
		{"name": "b", "url": "https://198.51.100.6/", "fingerprint": strings.ToLower(e.fp)},
	}, "caller_addresses": []string{"127.0.0.1", "198.51.100.6"}}
	st, out := e.call("PUT", "/owner", res.Token, upd)
	if st != 200 || out["name"] != "core-west-pair" || len(out["nodes"].([]any)) != 2 || len(out["caller_addresses"].([]any)) != 2 {
		t.Fatalf("update: %d %v", st, out["_raw"])
	}
	if n := out["nodes"].([]any)[1].(map[string]any); n["url"] != "https://198.51.100.6" || n["fingerprint"] != e.fp {
		t.Errorf("normalised node: %v", n)
	}

	// Rotation: the new token works, the old one stops at once.
	st, out = e.call("POST", "/owner/token/rotate", res.Token, nil)
	if st != 201 || out["old_prefix"] != res.TokenPrefix {
		t.Fatalf("rotate: %d %v", st, out["_raw"])
	}
	tok2 := out["token"].(string)
	st, out = e.call("GET", "/owner", res.Token, nil)
	wantProblem(t, "old token", st, out, 401, "auth.token_revoked")
	st, out = e.call("GET", "/owner", tok2, nil)
	if st != 200 || out["owner"].(map[string]any)["token_prefix"] == res.TokenPrefix {
		t.Fatalf("new token: %d %v", st, out["_raw"])
	}

	// Release by the core: standalone again, every setting stays, the
	// account and its token are gone.
	st, out = e.call("POST", "/owner/release", tok2, nil)
	if st != 200 || out["name"] != "core-west-pair" {
		t.Fatalf("release: %d %v", st, out["_raw"])
	}
	st, out = e.call("GET", "/owner", e.admin, nil)
	if st != 200 || out["owned"] != false || out["code"] != nil {
		t.Fatalf("after release: %v", out["_raw"])
	}
	st, out = e.call("GET", "/owner", tok2, nil)
	wantProblem(t, "token after release", st, out, 401, "auth.token_invalid")
	if _, out := e.call("GET", "/service-accounts", e.admin, nil); strings.Contains(out["_raw"].(string), owner.AccountName) {
		t.Error("the owner's account survived the release")
	}
	rel := e.audits("owner.release")
	if len(rel) != 1 || rel[0]["by"] != "owner" || rel[0]["actor_name"] != owner.AccountName {
		t.Errorf("release audit: %v", rel)
	}
	// The administrator changes owned areas again.
	st, out = e.call("POST", "/sources/pair", e.admin, map[string]any{"link": "not-a-link"})
	wantProblem(t, "admin pairs after release", st, out, 422, "sources.link_invalid")

	// A new claim works after a release (a fresh account).
	if _, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1")); err != nil {
		t.Fatalf("claim after release: %v", err)
	}
}

func TestOwnedCheckIsTheOnlySeam(t *testing.T) {
	e := newOwnerEnv(t, nil)
	res, err := e.claim(e.makeCode(), e.ownerOf())
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := e.owner.Current(context.Background())
	ctx := context.WithValue(context.Background(), ownerCtxKey{}, e.owner)
	for name, c := range map[string]struct {
		p    *auth.Principal
		want bool
	}{
		"admin session":       {&auth.Principal{UserID: 1, Via: "session"}, false},
		"owner account token": {&auth.Principal{UserID: rec.AccountID, Via: "token"}, true},
		"owner id by session": {&auth.Principal{UserID: rec.AccountID, Via: "session"}, false},
		"anonymous":           {nil, false},
	} {
		err := ownedCheck(context.WithValue(ctx, principalKey, c.p), owner.AreaHA)
		if (err == nil) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	// No owner service, or no owner: nothing is owned.
	if err := ownedCheck(context.Background(), owner.AreaHA); err != nil {
		t.Error(err)
	}
	_ = res
}
