package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyCore-HA/ha"

	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/hajoin"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
)

// haWrites are the ha.write operations with a body that passes validation.
var haWrites = []struct {
	method, path string
	body         any
}{
	{http.MethodPost, "/ha/switchover", nil},
	{http.MethodPost, "/ha/maintenance", map[string]any{"on": true}},
	{http.MethodPost, "/ha/reseed", nil},
	{http.MethodPost, "/ha/force", map[string]any{"action": "release", "confirm": "release node a"}},
	{http.MethodPost, "/ha/dissolve", map[string]any{"dry_run": true}},
	{http.MethodPost, "/ha/rekey", map[string]any{"dry_run": true}},
	{http.MethodPost, "/ha/leave/finish", nil},
	{http.MethodPut, "/ha/settings/upstream", map[string]any{"upstream_rid": "198.51.100.1"}},
	{http.MethodPut, "/ha/settings/transit-bfd", map[string]any{"enabled": true}},
	{http.MethodPost, "/ha/pairing/offer", nil},
	{http.MethodDelete, "/ha/pairing/offer", nil},
	{http.MethodGet, "/ha/pairing/peer-certificate?address=198.51.100.11", nil},
	{http.MethodPost, "/ha/pairing/session", map[string]any{"mode": "pair", "peer_address": "198.51.100.11", "fingerprint": "AB", "code": "x"}},
	{http.MethodPost, "/ha/pairing/session/confirm", nil},
	{http.MethodPost, "/ha/pairing/session/retry", nil},
	{http.MethodDelete, "/ha/pairing/session", nil},
	{http.MethodPost, "/ha/standby/sync", nil},
}

// While an EasyOpen5GS owns the node, every ha.write operation is the owner
// token's alone: a local administrator gets 409 owner.managed; reads stay.
func TestHAOwnedArea(t *testing.T) {
	e := newOwnerEnv(t, nil)
	// Standalone: the administrator passes the owner check.
	for _, w := range haWrites {
		if st, out := e.call(w.method, w.path, e.admin, w.body); out["code"] == "owner.managed" {
			t.Errorf("standalone %s %s: %d %v", w.method, w.path, st, out["_raw"])
		}
	}
	res, err := e.claim(e.makeCode(), e.ownerOf())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range haWrites {
		st, out := e.call(w.method, w.path, e.admin, w.body)
		wantProblem(t, "admin "+w.method+" "+w.path, st, out, http.StatusConflict, "owner.managed")
		if !strings.Contains(out["detail"].(string), "change high availability there") {
			t.Errorf("%s: %v", w.path, out["detail"])
		}
		if st, out := e.call(w.method, w.path, res.Token, w.body); st == http.StatusConflict && out["code"] == "owner.managed" || st == http.StatusForbidden {
			t.Errorf("owner %s %s: %d %v", w.method, w.path, st, out["_raw"])
		}
	}
	for _, p := range []string{"/ha/status", "/ha/role", "/ha/pairing", "/ha/prerequisites"} {
		if st, out := e.call(http.MethodGet, p, e.admin, nil); out["code"] == "owner.managed" {
			t.Errorf("admin GET %s: %d", p, st)
		}
	}
}

// Node b's owner token after the join: node b's database is replaced by
// node a's (the seed), so the token node b's claim made is unknown there
// (401 auth.token_invalid); the core confirms the pair's owner with node
// a's token. envA stands for the pair after the join (both nodes serve its
// database), envB for node b before it.
func TestHAOwnerTokenAfterJoin(t *testing.T) {
	envA, envB := newOwnerEnv(t, nil), newOwnerEnv(t, nil)
	resA, err := envA.claim(envA.makeCode(), envA.ownerOf())
	if err != nil {
		t.Fatal(err)
	}
	resB, err := envB.claim(envB.makeCode(), envB.ownerOf())
	if err != nil {
		t.Fatal(err)
	}
	// Before the join both nodes report the same owner: the pair may form.
	own := func(e *ownerEnv) *hajoin.NodeOwner {
		rec, err := e.owner.Current(context.Background())
		if err != nil || rec == nil {
			t.Fatal(rec, err)
		}
		return &hajoin.NodeOwner{InstanceID: rec.InstanceID, Name: rec.Name}
	}
	if err := hajoin.CheckOwners(own(envA), own(envB)); err != nil {
		t.Fatal(err)
	}
	st, out := envA.call(http.MethodGet, "/owner", resB.Token, nil)
	wantProblem(t, "node b's owner token after the join", st, out, http.StatusUnauthorized, "auth.token_invalid")
	st, out = envA.call(http.MethodGet, "/owner", resA.Token, nil)
	if st != http.StatusOK || out["owned"] != true || out["owner"].(map[string]any)["instance_id"] != testCore.InstanceID {
		t.Fatalf("GET /owner with node a's token: %d %v", st, out["_raw"])
	}
}

// The standby's Leave the pair: an owned node leaves only with the owner
// token.
type ownedVerifier struct {
	fakeVerifier
	rec *owner.Record
}

func (o *ownedVerifier) OwnerRecord(context.Context) (*owner.Record, error) { return o.rec, nil }

func TestStandbyLeaveOwned(t *testing.T) {
	var calls []string
	ov := &ownedVerifier{rec: &owner.Record{InstanceID: "core-1", Name: "core-west", AccountID: 7}}
	r := &leaveRig{v: &ov.fakeVerifier, state: t.TempDir()}
	s := &Server{d: Deps{Log: slog.New(slog.DiscardHandler), HA: haFixture(t, ha.RoleStandby, &calls), StandbyAuth: ov,
		Agent: leaveAgent(t, hajoin.Progress{State: hajoin.StateDone}, &r.agent), Config: appconfig.Config{StateDir: r.state}}}
	s.onAudit = func(e audit.Entry) { r.audits = append(r.audits, e) }
	r.h = s.StandbyHandler()

	w := r.post(goodLeave, r.token(t), nil)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "owner.managed") || len(r.agent) != 0 {
		t.Fatalf("admin on an owned standby: %d %s", w.Code, w.Body)
	}
	if len(r.audits) != 1 || r.audits[0].Error != "owner.managed" {
		t.Fatalf("audits: %+v", r.audits)
	}
	w = r.post(`{}`, "", func(q *http.Request) { q.Header.Set("Authorization", "Bearer edns_good") })
	if w.Code != http.StatusOK || len(r.agent) != 1 {
		t.Fatalf("owner token: %d %s", w.Code, w.Body)
	}
	// Not owned: the administrator leaves.
	ov.rec = nil
	if w := r.post(goodLeave, r.token(t), nil); w.Code != http.StatusOK {
		t.Fatalf("admin, no owner: %d %s", w.Code, w.Body)
	}
}
