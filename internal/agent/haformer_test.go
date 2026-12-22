package agent

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/hapair"
)

// After a dissolve the API reads this node's identity in the pair that
// ended from the newest dissolve or leave archive (no secret in it).
func TestHAFormerNode(t *testing.T) {
	old := hap
	t.Cleanup(func() { hap = old })
	root := t.TempDir()
	hap = &haPairing{root: root, now: time.Now}
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	get := func() *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		s.handleHAFormerNode(rr, httptest.NewRequest(http.MethodGet, "/v1/ha/former-node", nil))
		return rr
	}
	if rr := get(); rr.Code != http.StatusNotFound {
		t.Fatalf("no archive: %d %s", rr.Code, rr.Body)
	}
	write := func(base, name, yaml string) {
		dir := filepath.Join(root, base, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "node.yaml"), []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(hapair.LeftDir, "20261201T100000Z", haNodeYAML)
	write(hapair.DissolvedDir, "20261222T100000Z", haNodeYAML+"wireguard_public_key: x\n")
	rr := get()
	var f agentapi.HAFormerNode
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &f) != nil {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if f.Kind != "dissolve" || f.Archive != "20261222T100000Z" || f.Self.ID != "b" || f.Self.Loopback != "203.0.113.30" || f.Peer.Loopback != "203.0.113.47" {
		t.Fatalf("former node: %+v", f)
	}
}
