package api

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
)

const testIndex = `<!doctype html><html><head><meta charset="UTF-8"/><link rel="icon" href="./favicon.svg"/>` +
	`<script type="module" crossorigin src="./assets/index-abc.js"></script><link rel="stylesheet" href="./assets/index-abc.css"></head>` +
	`<body><div id="root"></div></body></html>`

func uiServer(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(testIndex), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{d: Deps{Config: appconfig.Config{WebDir: dir}}}
	return s.securityHeaders(s.staticHandler())
}

func get(h http.Handler, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

var envRE = regexp.MustCompile(`<script>(window\.__EASY__=[^<]*)</script>`)

func TestBasePathInjection(t *testing.T) {
	h := uiServer(t)
	for _, c := range []struct {
		name, prefix, embed string
		wantEnv, wantAsset  string
	}{
		{"absent", "", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"present", "/p/dns-a", "", `window.__EASY__={"base":"/p/dns-a","embed":false};`, `src="/p/dns-a/assets/index-abc.js"`},
		{"trailing slash", "/p/dns-b/", "1", `window.__EASY__={"base":"/p/dns-b","embed":true};`, `href="/p/dns-b/favicon.svg"`},
		{"embed only", "", "1", `window.__EASY__={"base":"","embed":true};`, `href="/assets/index-abc.css"`},
		{"invalid: no leading slash", "p/dns-a", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"invalid: characters", "/p/dns a\"</script>", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"invalid: dots", "/p/../x", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"invalid: empty segment", "//evil.example", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"invalid: too long", "/" + strings.Repeat("a", 65), "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"invalid: only a slash", "/", "", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
		{"embed other value", "", "true", `window.__EASY__={"base":"","embed":false};`, `src="/assets/index-abc.js"`},
	} {
		for _, path := range []string{"/", "/index.html", "/zones/example.org"} { // the SPA falls back to index.html
			hdr := map[string]string{}
			if c.prefix != "" {
				hdr["X-Forwarded-Prefix"] = c.prefix
			}
			if c.embed != "" {
				hdr["X-Easy-Embed"] = c.embed
			}
			w := get(h, path, hdr)
			body := w.Body.String()
			m := envRE.FindStringSubmatch(body)
			if w.Code != 200 || m == nil || m[1] != c.wantEnv || !strings.Contains(body, c.wantAsset) {
				t.Errorf("%s %s: %d env=%v asset %q in %q", c.name, path, w.Code, m, c.wantAsset, body)
				continue
			}
			if strings.Contains(body, `"./`) {
				t.Errorf("%s %s: a relative URL is left: %s", c.name, path, body)
			}
			// The inline script is allowed by its hash, and only that script.
			sum := sha256.Sum256([]byte(m[1]))
			if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"';") {
				t.Errorf("%s %s: CSP %q", c.name, path, csp)
			}
			if w.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("%s %s: Cache-Control %q", c.name, path, w.Header().Get("Cache-Control"))
			}
		}
	}
	// Assets are untouched.
	if w := get(h, "/assets/index-abc.js", map[string]string{"X-Forwarded-Prefix": "/p/dns-a"}); w.Body.String() != "console.log(1)" ||
		!strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %q %v", w.Body.String(), w.Header())
	}
}

func TestFraming(t *testing.T) {
	h := uiServer(t)
	// Without the proxy's header: as before.
	w := get(h, "/", nil)
	if w.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("default: %v", w.Header())
	}
	// The embedding proxy: the same origin may frame it.
	w = get(h, "/", map[string]string{"X-Easy-Embed": "1"})
	if w.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'self';") {
		t.Errorf("embed: %v", w.Header())
	}
	// A base path alone does not open it to framing.
	w = get(h, "/", map[string]string{"X-Forwarded-Prefix": "/p/dns-a"})
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("prefix only: %v", w.Header())
	}
}

func TestBasePathFunc(t *testing.T) {
	for in, want := range map[string]string{
		"/p/dns-a": "/p/dns-a", "/p/dns-a/": "/p/dns-a", "/a_b-c/d": "/a_b-c/d", "/x": "/x",
		"": "", "/": "", "x": "", "/a b": "", "/a.b": "", "/a//b": "", "//a": "", "/a?b": "", "/é": "",
	} {
		h := http.Header{}
		if in != "" {
			h.Set("X-Forwarded-Prefix", in)
		}
		if got := basePath(h); got != want {
			t.Errorf("basePath(%q) = %q, want %q", in, got, want)
		}
	}
}
