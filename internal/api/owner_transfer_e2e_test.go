package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

// The owner transfer: the core hands EasyDNS to EasyManager, which claims
// it directly; the core stays as a scoped delegate; a release by the
// manager hands the node back to the core.

var testManager = ownerclaim.CoreInfo{InstanceID: "mgr-1", Name: "manager-east", Product: "easymanager", Version: "1.0.0"}

func (e *ownerEnv) managerOwner() ownerclaim.Owner {
	return ownerclaim.Owner{InstanceID: "mgr-1", Name: "manager-east", Product: "easymanager", Version: "1.0.0",
		Nodes:           []ownerclaim.OwnerNode{{Name: "a", URL: "https://198.51.100.20:8443", Fingerprint: e.fp}},
		CallerAddresses: []string{"127.0.0.1"}}
}

// claimAsManager is the fake EasyManager: the same proof, the claimer's
// product "easymanager".
func (e *ownerEnv) claimAsManager(code string) (*ownerclaim.Result, error) {
	c, err := ownerclaim.EasyDNS.NewClient(code, 10*time.Second)
	if err != nil {
		return nil, err
	}
	return c.Claim(context.Background(), testManager, e.managerOwner())
}

func (e *ownerEnv) transferCode(token string) string {
	e.t.Helper()
	st, out := e.call("POST", "/owner/transfer", token, map[string]any{"to_product": "easymanager", "address": "127.0.0.1"})
	if st != http.StatusCreated {
		e.t.Fatalf("transfer: %d %v", st, out["_raw"])
	}
	if out["info"].(map[string]any)["transfer_to"] != "easymanager" {
		e.t.Fatalf("transfer info: %v", out["_raw"])
	}
	return out["code"].(string)
}

func TestOwnerTransferToManager(t *testing.T) {
	e := newOwnerEnv(t, nil)
	core, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}

	// Only the owner token asks for a transfer; the fields are checked.
	st, out := e.call("POST", "/owner/transfer", e.admin, map[string]any{"to_product": "easymanager", "address": "127.0.0.1"})
	wantProblem(t, "admin transfers", st, out, 409, "owner.managed")
	if st, _ := e.call("POST", "/owner/transfer", core.Token, map[string]any{"to_product": "easyims", "address": "127.0.0.1"}); st != 422 {
		t.Errorf("transfer to another product: %d", st)
	}
	st, out = e.call("POST", "/owner/transfer", core.Token, map[string]any{"to_product": "easymanager"})
	wantProblem(t, "transfer without a routable address", st, out, 422, "owner.address_needed")

	code := e.transferCode(core.Token)
	// The transfer is open, the core still owns the node, and the code can
	// be withdrawn by the owner alone.
	st, out = e.call("GET", "/owner", core.Token, nil)
	if st != 200 || out["owner"].(map[string]any)["product"] != "easyopen5gs" || out["code"].(map[string]any)["transfer_to"] != "easymanager" {
		t.Fatalf("open transfer: %v", out["_raw"])
	}
	// Another core cannot use it: it is a transfer to EasyManager.
	if _, err := e.claim(code, e.ownerOf()); !isPeer(err, 422, "owner.invalid") {
		t.Errorf("a core claims a manager transfer: %v", err)
	}
	st, out = e.call("DELETE", "/owner/transfer", e.admin, nil)
	wantProblem(t, "admin withdraws", st, out, 409, "owner.managed")

	mgr, err := e.claimAsManager(code)
	if err != nil {
		t.Fatal(err)
	}
	if mgr.Account != owner.ManagerAccountName || !strings.HasPrefix(mgr.Token, "edns_"+mgr.TokenPrefix+"_") {
		t.Fatalf("manager result: %+v", mgr)
	}

	// The manager is the owner; the core is the delegate.
	st, out = e.call("GET", "/owner", mgr.Token, nil)
	o, _ := out["owner"].(map[string]any)
	d, _ := out["delegate"].(map[string]any)
	if st != 200 || o["product"] != "easymanager" || o["name"] != "manager-east" || d["name"] != "core-west" ||
		out["manager_url"] != "https://198.51.100.20:8443" || len(out["areas"].([]any)) != 4 {
		t.Fatalf("after the claim: %d %v", st, out["_raw"])
	}
	if strings.Contains(out["_raw"].(string), mgr.Token) || strings.Contains(out["_raw"].(string), core.Token) {
		t.Fatal("a token is in GET /owner")
	}
	st, out = e.call("GET", "/owner/role", mgr.Token, nil)
	if st != 200 || out["role"] != "owner" || len(out["manages"].([]any)) != 4 {
		t.Fatalf("manager role: %v", out["_raw"])
	}

	// The core's token still works (no rotation) and says it is a delegate.
	st, out = e.call("GET", "/owner/role", core.Token, nil)
	if st != 200 || out["role"] != "delegate" || out["owner_product"] != "easymanager" || out["manager_url"] != "https://198.51.100.20:8443" ||
		len(out["manages"].([]any)) != 1 || out["manages"].([]any)[0] != "sources" || len(out["managed_by_owner"].([]any)) != 3 {
		t.Fatalf("delegate role: %d %v", st, out["_raw"])
	}
	if st, out := e.call("GET", "/owner/role", e.admin, nil); st != 200 || out["role"] != "none" {
		t.Errorf("admin role: %v", out["_raw"])
	}
	_, out = e.call("GET", "/service-accounts", e.admin, nil)
	raw := out["_raw"].(string)
	if !strings.Contains(raw, `"core-delegate"`) || !strings.Contains(raw, owner.ManagerAccountName) {
		t.Fatalf("accounts: %s", raw)
	}

	// The manager's account holds the manager role (every permission: full backups, reboots, Advanced mode); the core's
	// stays core-delegate. An older claim (the narrower owner role) is corrected at start, no re-claim.
	st, out = e.call("GET", "/service-accounts", e.admin, nil)
	if raw := out["_raw"].(string); !strings.Contains(raw, `"easymanager-owner"`) || strings.Contains(raw, `"roles":["owner"]`) {
		t.Errorf("roles after the claim: %s", raw)
	}
	if st, _ := e.call("GET", "/backups/full", mgr.Token, nil); st == 403 {
		t.Errorf("the manager is refused full backups: %d", st)
	}
	if st, _ := e.call("GET", "/backups/full", core.Token, nil); st != 403 {
		t.Errorf("the delegate holds backup.full: %d", st)
	}
	cur, err := e.owner.Current(context.Background())
	if err != nil || cur == nil {
		t.Fatal(cur, err)
	}
	if err := e.auth.SetServiceAccountRoles(context.Background(), cur.AccountID, []string{auth.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.call("GET", "/backups/full", mgr.Token, nil); st != 403 {
		t.Errorf("an older claim (owner role) lacks backup.full: %d", st)
	}
	if err := e.owner.EnsureOwnerRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.call("GET", "/backups/full", mgr.Token, nil); st == 403 {
		t.Errorf("after EnsureOwnerRole the manager is still refused: %d", st)
	}

	// The delegate's allowed writes: the DNS plan and the sources.
	if st, out := e.call("PUT", "/dns/plan", core.Token, map[string]any{}); st == 409 || st == 403 {
		t.Errorf("delegate writes the DNS plan: %d %v", st, out["_raw"])
	}
	st, out = e.call("POST", "/sources/pair", core.Token, map[string]any{"link": "not-a-link"})
	wantProblem(t, "delegate pairs a source", st, out, 422, "sources.link_invalid")
	st, out = e.call("PUT", "/sources/core-1/policy", core.Token, map[string]any{"policy": "hold"})
	wantProblem(t, "delegate sets a policy", st, out, 404, "sources.not_found")

	// Make Active is an operation, not configuration: the delegate switches the pair over (it reaches the HA
	// controller: the test environment has none, so the answer is not 409/403), and so does the owner.
	for who, tok := range map[string]string{"delegate": core.Token, "manager": mgr.Token} {
		if st, out := e.call("POST", "/ha/switchover", tok, nil); st == 409 || st == 403 {
			t.Errorf("%s switches over: %d %v", who, st, out["_raw"])
		}
	}
	// An administrator signed in on EasyDNS may not.
	st, out = e.call("POST", "/ha/switchover", e.admin, nil)
	wantProblem(t, "admin switches over", st, out, 409, "managed_by_easymanager")
	if st, out := e.call("GET", "/owner/role", core.Token, nil); st != 200 || len(out["operations"].([]any)) != 1 || out["operations"].([]any)[0] != "switchover" {
		t.Errorf("delegate operations: %v", out["_raw"])
	}

	// The delegate's denied writes: network and HA answer 409
	// managed_by_easymanager with the manager's URL; the owner's own
	// operations too; user administration is 403.
	for _, c := range []struct{ method, path string }{
		{"POST", "/network/apply"},
		{"DELETE", "/network/restored"},
		{"POST", "/history/network/versions/1/rollback"},
		{"POST", "/ha/maintenance"},
		{"POST", "/ha/reseed"},
		{"POST", "/ha/standby/sync"},
		{"PUT", "/owner"},
		{"POST", "/owner/token/rotate"},
		{"POST", "/owner/release"},
		{"POST", "/owner/transfer"},
		{"POST", "/owner/sso"},
	} {
		body := bodyFor(c.path, e)
		switch c.path {
		case "/ha/maintenance":
			body = map[string]any{"on": true}
		case "/owner/transfer":
			body = map[string]any{"to_product": "easymanager", "address": "127.0.0.1"}
		case "/owner/sso":
			body = map[string]any{"user": "paul", "role": "operator", "return_to": "/zones"}
		}
		st, out := e.call(c.method, c.path, core.Token, body)
		wantProblem(t, "delegate "+c.method+" "+c.path, st, out, 409, "managed_by_easymanager")
		if out["manager_url"] != "https://198.51.100.20:8443" || !strings.Contains(out["detail"].(string), "managed by EasyManager manager-east") {
			t.Errorf("%s %s: %v", c.method, c.path, out["_raw"])
		}
	}
	for _, c := range []struct{ method, path string }{{"GET", "/service-accounts"}, {"POST", "/owner/code"}} {
		st, out := e.call(c.method, c.path, core.Token, map[string]any{"address": "127.0.0.1"})
		wantProblem(t, "delegate "+c.path, st, out, 403, "forbidden")
	}
	// The delegate's account and token belong to the ownership too.
	rec, _ := e.owner.Delegate(context.Background())
	st, out = e.call("DELETE", "/service-accounts/"+strconv.FormatUint(rec.AccountID, 10), e.admin, nil)
	wantProblem(t, "admin deletes the delegate", st, out, 409, "managed_by_easymanager")
	// An administrator is managed too, with the same answer.
	st, out = e.call("POST", "/network/apply", e.admin, bodyFor("/network/apply", e))
	wantProblem(t, "admin changes the network", st, out, 409, "managed_by_easymanager")

	// The manager is the owner: no second transfer, no new code.
	st, out = e.call("POST", "/owner/transfer", mgr.Token, map[string]any{"to_product": "easymanager", "address": "127.0.0.1"})
	wantProblem(t, "second transfer", st, out, 409, "owner.transfer_unavailable")
	st, out = e.call("POST", "/sources/pair", mgr.Token, map[string]any{"link": "not-a-link"})
	wantProblem(t, "manager pairs", st, out, 422, "sources.link_invalid")
	st, out = e.call("POST", "/owner/sso", mgr.Token, map[string]any{"user": "paul", "role": "operator", "return_to": "/zones"})
	if st != 200 || !strings.HasPrefix(out["url"].(string), "/sso?ticket=") {
		t.Fatalf("manager SSO: %d %v", st, out["_raw"])
	}

	// A release by the manager hands the node back to the core: the same
	// token, the role owner, no manager account.
	st, out = e.call("POST", "/owner/release", mgr.Token, nil)
	if st != 200 || out["product"] != "easymanager" {
		t.Fatalf("release: %d %v", st, out["_raw"])
	}
	if st, _ := e.call("GET", "/owner", mgr.Token, nil); st != 401 {
		t.Errorf("the manager token after release: %d", st)
	}
	st, out = e.call("GET", "/owner", core.Token, nil)
	if st != 200 || out["owned"] != true || out["owner"].(map[string]any)["name"] != "core-west" || out["delegate"] != nil || out["manager_url"] != nil {
		t.Fatalf("handed back: %d %v", st, out["_raw"])
	}
	if st, out := e.call("GET", "/owner/role", core.Token, nil); st != 200 || out["role"] != "owner" {
		t.Errorf("role after hand-back: %v", out["_raw"])
	}
	_, out = e.call("GET", "/service-accounts", e.admin, nil)
	raw = out["_raw"].(string)
	if strings.Contains(raw, owner.ManagerAccountName) || strings.Contains(raw, `"core-delegate"`) {
		t.Fatalf("accounts after hand-back: %s", raw)
	}
	// The core is the owner again: its owned writes pass the check.
	st, out = e.call("PUT", "/sources/core-1/policy", core.Token, map[string]any{"policy": "hold"})
	wantProblem(t, "owner again", st, out, 404, "sources.not_found")
	if st, out := e.call("POST", "/owner/transfer", core.Token, map[string]any{"to_product": "easymanager", "address": "127.0.0.1"}); st != 201 {
		t.Errorf("transfer again: %d %v", st, out["_raw"])
	}
	for _, a := range []string{"owner.transfer_code", "owner.claim", "owner.release"} {
		if len(e.audits(a)) == 0 {
			t.Errorf("%s not audited", a)
		}
	}
}

// A transfer code works only while the owner that made it still owns the
// node.
func TestOwnerTransferCodeDiesWithItsOwner(t *testing.T) {
	e := newOwnerEnv(t, nil)
	core, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	code := e.transferCode(core.Token)
	if _, err := e.owner.Release(context.Background(), "owner", audit.Actor{Type: "system"}); err != nil {
		t.Fatal(err)
	}
	// Released: the code is gone with the ownership.
	if _, err := e.claimAsManager(code); !isPeer(err, 404, "owner.no_code") {
		t.Errorf("claim after release: %v", err)
	}
}

// A manager claims an unowned EasyDNS with a local code (the fresh-install
// path): no delegate; its release leaves the node standalone; the emergency
// release ends a transferred ownership entirely.
func TestOwnerManagerClaimsFresh(t *testing.T) {
	e := newOwnerEnv(t, nil)
	mgr, err := e.claimAsManager(e.makeCode())
	if err != nil {
		t.Fatal(err)
	}
	st, out := e.call("GET", "/owner/role", mgr.Token, nil)
	if st != 200 || out["role"] != "owner" || out["owner_product"] != "easymanager" {
		t.Fatalf("role: %v", out["_raw"])
	}
	if st, out := e.call("GET", "/owner", mgr.Token, nil); out["delegate"] != nil || out["manager_url"] != "https://198.51.100.20:8443" {
		t.Fatalf("fresh claim: %d %v", st, out["_raw"])
	}
	st, out = e.call("POST", "/network/apply", e.admin, bodyFor("/network/apply", e))
	wantProblem(t, "admin on a manager-owned node", st, out, 409, "managed_by_easymanager")
	// No transfer from a manager.
	st, out = e.call("POST", "/owner/transfer", mgr.Token, map[string]any{"to_product": "easymanager", "address": "127.0.0.1"})
	wantProblem(t, "transfer from the manager", st, out, 409, "owner.transfer_unavailable")
	st, out = e.call("POST", "/owner/release", mgr.Token, nil)
	if st != 200 {
		t.Fatalf("release: %d %v", st, out["_raw"])
	}
	if st, out := e.call("GET", "/owner", e.admin, nil); out["owned"] != false {
		t.Fatalf("standalone: %d %v", st, out["_raw"])
	}

	// A transferred node released by the emergency path ends both.
	core, err := e.claim(e.makeCode(), e.ownerOf("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.claimAsManager(e.transferCode(core.Token)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.owner.Release(context.Background(), "cli", audit.Actor{Type: "system"}); err != nil {
		t.Fatal(err)
	}
	_, out = e.call("GET", "/owner", e.admin, nil)
	if out["owned"] != false || out["delegate"] != nil {
		t.Fatalf("after the emergency release: %v", out["_raw"])
	}
	if st, _ := e.call("GET", "/owner", core.Token, nil); st != 401 {
		t.Errorf("the delegate's token after the emergency release: %d", st)
	}
}
