package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
	"github.com/Easy5GCore/EasyDNS/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

const fp = "AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89"

// The emergency release: easydnsctl owner release, audited; the node is
// standalone afterwards with the owner's account and token gone.
func TestOwnerCLIRelease(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	box, _ := secrets.New(kek)
	as := auth.NewService(d, box, appconfig.Auth{})
	if err := as.SeedBuiltinRoles(ctx); err != nil {
		t.Fatal(err)
	}
	svc := owner.New(owner.Options{DB: d, Box: box, Accounts: as, Audit: audit.New(d)})

	// A core claims the node (the real proof, in process).
	nc, err := svc.MakeCode(ctx, netip.MustParseAddrPort("192.0.2.10:443"), fp, audit.Actor{Type: "user", Name: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := ownerclaim.EasyDNS.NewClaimer(nc.Code)
	if err != nil {
		t.Fatal(err)
	}
	core := ownerclaim.CoreInfo{InstanceID: "core-1", Name: "core-west", Product: "easyopen5gs"}
	h := c.Hello(core, time.Now())
	hr, err := svc.Hello(ctx, "198.51.100.5", h)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CheckHelloReply(h, *hr); err != nil {
		t.Fatal(err)
	}
	cl, _ := c.Claim(h, *hr, ownerclaim.Owner{InstanceID: "core-1", Name: "core-west", Product: "easyopen5gs",
		Nodes: []ownerclaim.OwnerNode{{URL: "https://198.51.100.5", Fingerprint: fp}}, CallerAddresses: []string{"198.51.100.5"}}, time.Now())
	cr, err := svc.Claim(ctx, "198.51.100.5", cl)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := c.OpenClaimReply(cl, *cr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := as.AuthenticateAPITokenFrom(ctx, tok, "198.51.100.5"); err != nil {
		t.Fatalf("owner token: %v", err)
	}

	actor := audit.Actor{Type: "system", Name: "easydnsctl (ops)"}
	run := func(in string, tty bool, args ...string) (string, error) {
		var out bytes.Buffer
		err := ownerRun(ctx, svc, args, actor, strings.NewReader(in), &out, tty)
		return out.String(), err
	}

	out, err := run("", false, "status")
	if err != nil || !strings.Contains(out, "Managed by EasyOpen5GS core-west") || !strings.Contains(out, "198.51.100.5/32") ||
		strings.Contains(out, tok) {
		t.Fatalf("status: %q %v", out, err)
	}
	// No terminal and no --confirm; a wrong name: nothing changes.
	if _, err := run("", false, "release"); err == nil || !strings.Contains(err.Error(), "--confirm") {
		t.Errorf("no confirmation: %v", err)
	}
	if _, err := run("core-east\n", true, "release"); err == nil {
		t.Error("wrong name accepted")
	}
	if rec, _ := svc.Current(ctx); rec == nil {
		t.Fatal("released without confirmation")
	}
	// Confirmed on the terminal.
	out, err = run("core-west\n", true, "release")
	if err != nil || !strings.Contains(out, "Released") {
		t.Fatalf("release: %q %v", out, err)
	}
	if rec, _ := svc.Current(ctx); rec != nil {
		t.Fatal("still owned")
	}
	if _, err := as.AuthenticateAPITokenFrom(ctx, tok, "198.51.100.5"); err == nil {
		t.Error("the owner token works after the release")
	}
	var by, name string
	if err := d.QueryRow(`SELECT JSON_UNQUOTE(JSON_EXTRACT(details, '$.by')), actor_name FROM audit_log WHERE action = 'owner.release'`).Scan(&by, &name); err != nil ||
		by != "cli" || name != "easydnsctl (ops)" {
		t.Errorf("audit: %q %q %v", by, name, err)
	}
	out, _ = run("", false, "status")
	if !strings.Contains(out, "Standalone") {
		t.Errorf("status after release: %q", out)
	}
	if _, err := run("", false, "release", "--confirm", "core-west"); err == nil {
		t.Error("released twice")
	}
}
