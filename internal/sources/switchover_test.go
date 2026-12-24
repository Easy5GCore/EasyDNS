package sources

import (
	"errors"
	"net/http"
	"regexp"
	"testing"
	"time"
)

// A cluster switchover goes to the core over the link: the link token, the
// pair, node, user and host as asked, a fresh 16-byte nonce in lowercase
// hex and the time it was issued. The core's refusal comes back as *Error
// with its status and code.
func TestClusterSwitchoverToCore(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.ClusterSwitchover(r.ctx, "ims", "b", "pat", "dns-a"); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no source: %v", err)
	}
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.svc.ClusterSwitchover(r.ctx, "ims", "b", "pat", "dns-a")
	if err != nil || !res.Accepted || res.Reason != "started" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := r.svc.ClusterSwitchover(r.ctx, "core", "a", "pat", "dns-a"); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	sw, toks := core.switches, core.switchTokens
	core.mu.Unlock()
	if len(sw) != 2 {
		t.Fatalf("%d switches", len(sw))
	}
	tok, _ := r.secrets.Get(r.ctx, src.TokenSecret)
	hexRe := regexp.MustCompile(`^[0-9a-f]{32}$`)
	for i, b := range sw {
		if toks[i] != tok || tok == "" {
			t.Errorf("switch %d: not the link token", i)
		}
		if n, _ := b["nonce"].(string); !hexRe.MatchString(n) {
			t.Errorf("switch %d: nonce %q", i, b["nonce"])
		}
		at, err := time.Parse(time.RFC3339Nano, b["issued_at"].(string))
		if err != nil || time.Since(at) > time.Minute || time.Until(at) > time.Minute {
			t.Errorf("switch %d: issued_at %v %v", i, b["issued_at"], err)
		}
	}
	if b := sw[0]; b["pair"] != "ims" || b["node"] != "b" || b["user"] != "pat" || b["host"] != "dns-a" {
		t.Errorf("body %v", b)
	}
	if sw[0]["nonce"] == sw[1]["nonce"] {
		t.Error("a nonce was used twice")
	}

	// The core refuses: its status, code and detail.
	core.set(func() {
		core.switchAnswer = func() (int, map[string]any) {
			return http.StatusConflict, map[string]any{"status": 409, "code": "ha.cluster_switchover", "detail": "Node B is active, not standby"}
		}
	})
	_, err = r.svc.ClusterSwitchover(r.ctx, "ims", "b", "pat", "dns-a")
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != "ha.cluster_switchover" || e.Detail != "Node B is active, not standby" {
		t.Fatalf("refusal: %v", err)
	}
	// The core is down: an error that is no problem answer.
	core.set(func() { core.down = true })
	_, err = r.svc.ClusterSwitchover(r.ctx, "ims", "b", "pat", "dns-a")
	if err == nil || errors.As(err, &e) {
		t.Fatalf("down: %v", err)
	}
}
