package owner

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
)

// TestLabClaim claims a real EasyDNS node as EasyOpen5GS would: the hello
// and the claim of the shared ownerclaim client (the fake core of the API's
// ownership tests), over HTTPS pinned to the fingerprint in the owner code.
// It runs only when pointed at a node:
//
//	EASYDNS_CLAIM_URL         the node's https base (as the core reaches it)
//	EASYDNS_CLAIM_CODE        the owner code the node shows
//	EASYDNS_CLAIM_TOKEN_FILE  where the owner token is written (mode 0600)
//	EASYDNS_CLAIM_INSTANCE    the core's instance ID (default: a fixed UUID,
//	                          so two nodes claimed in turn have the same owner)
//	EASYDNS_CLAIM_NAME        the core's display name (default lab-core)
//	EASYDNS_CLAIM_CALLERS     the core's caller addresses, comma-separated
//	                          (default: none, the token works from anywhere)
//
// It never prints the code or the token.
func TestLabClaim(t *testing.T) {
	base, code, out := os.Getenv("EASYDNS_CLAIM_URL"), os.Getenv("EASYDNS_CLAIM_CODE"), os.Getenv("EASYDNS_CLAIM_TOKEN_FILE")
	if base == "" || code == "" {
		t.Skip("set EASYDNS_CLAIM_URL and EASYDNS_CLAIM_CODE (and EASYDNS_CLAIM_TOKEN_FILE) to claim a node")
	}
	if out == "" {
		t.Fatal("EASYDNS_CLAIM_TOKEN_FILE: where the owner token goes")
	}
	if !strings.HasPrefix(base, "https://") {
		t.Fatal("EASYDNS_CLAIM_URL: an https base URL")
	}
	instance := envOr("EASYDNS_CLAIM_INSTANCE", "5f0c3a2e-7d1b-4e8a-9c6f-0a1b2c3d4e5f")
	name := envOr("EASYDNS_CLAIM_NAME", "lab-core")
	var callers []string
	for _, a := range strings.Split(os.Getenv("EASYDNS_CLAIM_CALLERS"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			callers = append(callers, a)
		}
	}

	c, err := ownerclaim.EasyDNS.NewClient(code, 20*time.Second)
	if err != nil {
		t.Fatal(errors.New("the owner code does not parse: check EASYDNS_CLAIM_CODE")) // never the code itself
	}
	c.Base = strings.TrimRight(base, "/")
	core := ownerclaim.CoreInfo{InstanceID: instance, Name: name, Product: "easyopen5gs", Version: "lab"}
	o := ownerclaim.Owner{InstanceID: instance, Name: name, Product: "easyopen5gs", Version: "lab",
		// The core's own node: a placeholder (the claim records it; EasyDNS
		// calls nothing there in this test).
		Nodes:           []ownerclaim.OwnerNode{{Name: "a", URL: "https://core.example.net", Fingerprint: strings.Repeat("AB", 32)}},
		CallerAddresses: callers}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := c.Claim(ctx, core, o)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := os.WriteFile(out, []byte(res.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(out, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("claimed %s (EasyDNS instance %s) for core %s (%s): account %s, token prefix %s, token in %s",
		res.Node.Hostname, res.Node.InstanceID, name, instance, res.Account, res.TokenPrefix, out)
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}
