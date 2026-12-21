package deploy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
	"github.com/Easy5GCore/EasyDNS/internal/jobs"
)

const zoneFile = dnsplan.ZoneDir + "/db.example.net"
const reverseFile = dnsplan.ZoneDir + "/db.2.0.192.in-addr.arpa"

func fileOf(pv *Preview, path string) *PreviewFile {
	for i := range pv.Files {
		if pv.Files[i].Path == path {
			return &pv.Files[i]
		}
	}
	return nil
}

func zoneDiffOf(pv *Preview, zone string) *ZoneDiff {
	for i := range pv.Zones {
		if pv.Zones[i].Zone == zone {
			return &pv.Zones[i]
		}
	}
	return nil
}

// withKey adds a TSIG key (created through the API's path) that allows
// transfers of example.net.
func withKey(t *testing.T, e *env) string {
	t.Helper()
	ctx := context.Background()
	k, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "xfr", Algorithm: "hmac-sha256"})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Zones[0].AllowTransfer = []string{"key xfr"}
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	return e.secrets.m[k.SecretRef]
}

func TestPreviewDiffsAndSecretRedaction(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	secret := withKey(t, e)
	if b, err := base64.StdEncoding.DecodeString(secret); err != nil || len(b) != 32 {
		t.Fatalf("generated secret: %d bytes, %v", len(b), err)
	}
	pv, err := e.p.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dnsplan.HasErrors(pv.Problems) {
		t.Fatalf("problems: %+v", pv.Problems)
	}
	b, _ := json.Marshal(pv)
	if strings.Contains(string(b), secret) {
		t.Fatal("the preview holds the TSIG secret")
	}
	k := fileOf(pv, dnsplan.KeysPath)
	if k == nil || !k.Secret || k.Status != StatusNew || k.Modified != "" || k.Original != "" || k.Diff != "" {
		t.Errorf("keys.conf in the preview: %+v", k)
	}
	o := fileOf(pv, dnsplan.OptionsPath)
	if o == nil || o.Status != StatusChanged || o.Diff == "" || o.Added == 0 || !strings.Contains(o.Original, "directory") {
		t.Errorf("options in the preview: %+v", o)
	}
	z := fileOf(pv, zoneFile)
	if z == nil || z.Status != StatusNew || !strings.Contains(z.Modified, "192.0.2.80") {
		t.Errorf("zone file in the preview: %+v", z)
	}
	if len(pv.Serials) != 2 || pv.Reload != ReloadStart || pv.Expect == "" {
		t.Errorf("serials %+v reload %s expect %q", pv.Serials, pv.Reload, pv.Expect)
	}
	if d := zoneDiffOf(pv, "example.net"); d == nil || d.Status != "new" || len(d.Added) != 4 {
		t.Errorf("zone diff: %+v", d)
	}
	if len(pv.Listeners) != 3 || pv.Listeners[2].Address != "192.0.2.53" || pv.Listeners[2].Status != "added" {
		t.Errorf("listeners: %+v", pv.Listeners)
	}
	// The preview's BIND check ran in a stage it removed, and wrote nothing.
	if w := e.agent.writes(); len(w) != 0 {
		t.Errorf("the preview wrote: %v", w)
	}
	if c := e.agent.calls; len(c) != 3 || !strings.HasPrefix(c[2], "discard ") {
		t.Errorf("agent calls: %v", c)
	}
	// keys.conf travels to the agent with placeholders only.
	for _, req := range e.agent.staged {
		for _, f := range req.Files {
			if strings.Contains(f.Content, secret) {
				t.Errorf("%s staged with the secret in it", f.Path)
			}
			if f.Path == dnsplan.KeysPath && !strings.Contains(f.Content, "«secret:tsig.xfr»") {
				t.Errorf("keys.conf without its placeholder:\n%s", f.Content)
			}
		}
		if req.Secrets["tsig.xfr"] != secret {
			t.Error("the stage did not get the secret's value")
		}
	}

	// Deployed: the host has the secret in keys.conf, nothing else does.
	if _, j := e.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("job %s: %s", j.Status, j.Error)
	}
	if !strings.Contains(e.agent.files[dnsplan.KeysPath], secret) {
		t.Error("keys.conf was installed without the secret")
	}
	st, _ := e.p.Load(ctx)
	vs, _ := e.p.Versions(ctx, 10)
	_, vpl, _ := e.p.Version(ctx, vs[0].ID)
	ks, _ := e.p.TSIGKeys(ctx)
	status, _ := e.p.Status(ctx)
	for what, v := range map[string]any{"state": st, "versions": vs, "version": vpl, "keys": ks, "status": status, "deploys": e.store.deploys} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), secret) {
			t.Errorf("%s holds the secret", what)
		}
	}
	if slices.ContainsFunc(e.store.deploys[0].Files, func(f FileHash) bool { return f.Path == dnsplan.KeysPath }) {
		t.Error("keys.conf's hash was recorded")
	}

	// A record change: the zone file's diff, its serial only, the set's
	// origin and reason.
	pl := st.Plan
	pl.Zones[0].Records[2].Data = []string{"192.0.2.82"}
	pl.Zones[0].Records = append(pl.Zones[0].Records, dnsplan.RRSet{Owner: "mail", Type: "A", Data: []string{"192.0.2.25"}})
	pl.Zones[0].Records = slices.DeleteFunc(pl.Zones[0].Records, func(s dnsplan.RRSet) bool { return s.Owner == "smf" })
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	pv, err = e.p.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range pv.Files {
		want := StatusUnchanged
		if f.Path == zoneFile {
			want = StatusChanged
		}
		if f.Status != want {
			t.Errorf("%s: %s, want %s", f.Path, f.Status, want)
		}
	}
	if z := fileOf(pv, zoneFile); !strings.Contains(z.Diff, "-www.example.net.") || !strings.Contains(z.Diff, "+www.example.net.") || z.Added != 3 || z.Removed != 3 {
		t.Errorf("zone diff (+serial, www, mail; -serial, www, smf):\n%s", z.Diff)
	}
	if len(pv.Serials) != 1 || pv.Serials[0].Zone != "example.net" || pv.Serials[0].From != 2026122101 || pv.Serials[0].To != 2026122102 {
		t.Errorf("serials: %+v", pv.Serials)
	}
	d := zoneDiffOf(pv, "example.net")
	if d.Status != "changed" || len(d.Added) != 1 || len(d.Changed) != 1 || len(d.Removed) != 1 || d.SettingsChanged {
		t.Fatalf("record diff: %+v", d)
	}
	if c := d.Changed[0]; c.Owner != "www" || c.Before[0] != "192.0.2.80" || c.After[0] != "192.0.2.82" || c.Origin.Reason != "the web site" {
		t.Errorf("changed set: %+v", c)
	}
	if r := d.Removed[0]; r.Owner != "smf" || r.Origin.Kind != dnsplan.OriginGenerated || r.Origin.Source != "core-1" || r.Origin.Reason == "" {
		t.Errorf("removed set: %+v", r)
	}
	if d := zoneDiffOf(pv, "2.0.192.in-addr.arpa"); d.Status != "unchanged" {
		t.Errorf("reverse zone: %+v", d)
	}
	if pv.Reload != ReloadZones {
		t.Errorf("reload %s", pv.Reload)
	}
}

func TestSerialBumpsOnlyOnChange(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	if _, j := e.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatalf("first: %s %s", j.Status, j.Error)
	}
	before := e.agent.files[zoneFile]
	// Redeploying the same plan, days later, changes nothing.
	e.now = e.now.AddDate(0, 0, 3)
	pv, j := e.deploy(t)
	if j.Status != jobs.StatusSucceeded || len(pv.Serials) != 0 || pv.Reload != ReloadNone {
		t.Fatalf("same plan: %s serials %+v reload %s", j.Status, pv.Serials, pv.Reload)
	}
	if e.agent.files[zoneFile] != before {
		t.Error("an unchanged zone was rewritten")
	}
	// A change to one zone bumps that zone only, from today's date.
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Zones[1].Records = append(pl.Zones[1].Records, dnsplan.RRSet{Owner: "53", Type: "PTR", Data: []string{"ns1.example.net."}})
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	pv, j = e.deploy(t)
	if j.Status != jobs.StatusSucceeded || len(pv.Serials) != 1 || pv.Serials[0].Zone != "2.0.192.in-addr.arpa" || pv.Serials[0].To != 2026122401 {
		t.Fatalf("one zone: %s %+v", j.Status, pv.Serials)
	}
	if e.agent.files[zoneFile] != before {
		t.Error("the other zone was rewritten")
	}
	last := e.agent.calls[len(e.agent.calls)-2]
	if last != "verify 2.0.192.in-addr.arpa@2026122401" {
		t.Errorf("verified %q", last)
	}
}

func TestInvalidPlanRefusedBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	// The pure validation refuses: BIND isn't even asked.
	bad := testPlan()
	bad.Zones[0].Records[1].Data = []string{"not-an-address"}
	if _, err := e.p.SaveDraft(ctx, bad); err != nil {
		t.Fatal(err)
	}
	_, err := e.p.Deploy(ctx, DeployRequest{})
	var pe *ProblemsError
	if !errors.As(err, &pe) || !strings.HasPrefix(pe.Problems[0].Field, "zones[0].records[1]") {
		t.Fatalf("deploy: %v", err)
	}
	if len(e.agent.calls) != 0 {
		t.Errorf("agent calls: %v", e.agent.calls)
	}
	// BIND refuses what the pure validation can't judge: nothing is
	// written, the stage is removed, and no job runs.
	good := testPlan()
	good.Server.Extra = []dnsplan.Option{{Name: "max-cache-size", Value: "lots"}}
	if _, err := e.p.SaveDraft(ctx, good); err != nil {
		t.Fatal(err)
	}
	e.agent.refuse = "max-cache-size lots"
	_, err = e.p.Deploy(ctx, DeployRequest{})
	if !errors.As(err, &pe) {
		t.Fatalf("deploy: %v", err)
	}
	if p := pe.Problems[len(pe.Problems)-1]; p.Field != "server" || !strings.Contains(p.Message, "named-checkconf: /etc/bind/named.conf.options:3: unknown option") {
		t.Errorf("BIND's problem: %+v", p)
	}
	if w := e.agent.writes(); len(w) != 0 {
		t.Errorf("writes: %v", w)
	}
	if c := e.agent.calls[len(e.agent.calls)-1]; !strings.HasPrefix(c, "discard ") {
		t.Errorf("the stage was not removed: %v", e.agent.calls)
	}
	if len(e.jobs.jobs) != 0 || len(e.store.deploys) != 0 {
		t.Error("a job ran")
	}
	if e.agent.files[dnsplan.OptionsPath] != "options {\n\tdirectory \"/var/cache/bind\";\n};\n" {
		t.Error("the live options changed")
	}
}

func TestExpectMismatchIsStale(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	pv, err := e.p.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The same preview gives the same expect (BIND's timings aside).
	again, _ := e.p.Preview(ctx)
	if again.Expect != pv.Expect {
		t.Fatal("expect is not stable")
	}
	// Someone edits the live options: the preview no longer holds.
	e.agent.files[dnsplan.OptionsPath] += "// edited\n"
	if _, err := e.p.Deploy(ctx, DeployRequest{Expect: pv.Expect}); !errors.Is(err, ErrStale) {
		t.Fatalf("deploy: %v", err)
	}
	if w := e.agent.writes(); len(w) != 0 || e.p.Running() != 0 {
		t.Errorf("writes %v running %d", w, e.p.Running())
	}
	// A rotated TSIG secret changes only keys.conf, which the preview
	// doesn't show: the expect still catches it.
	withKey(t, e)
	pv, _ = e.p.Preview(ctx)
	if _, err := e.p.RotateTSIGKey(ctx, "xfr", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.p.Deploy(ctx, DeployRequest{Expect: pv.Expect}); !errors.Is(err, ErrStale) {
		t.Fatalf("deploy after a rotation: %v", err)
	}
}

func TestFailedVerificationPutsThePreviousSetBack(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	if _, j := e.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatal(j.Error)
	}
	good := e.agent.files[zoneFile]
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Zones[0].Records[2].Data = []string{"192.0.2.90"}
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	e.agent.failVerify = true
	pv, j := e.deploy(t)
	if j.Status != jobs.StatusRolledBack || !strings.Contains(j.Error, "does not serve") {
		t.Fatalf("job %s: %s", j.Status, j.Error)
	}
	if e.agent.files[zoneFile] != good {
		t.Error("the previous zone file is not back")
	}
	if c := e.agent.calls[len(e.agent.calls)-2]; c != "verify example.net@2026122101" {
		t.Errorf("the restored set was not verified: %v", e.agent.calls)
	}
	d := e.store.deploys[len(e.store.deploys)-1]
	if d.Status != DeployRestored || d.Error == "" {
		t.Errorf("deployment record: %+v", d)
	}
	st, _ = e.p.Load(ctx)
	if st.Applied.Zones[0].Records[2].Data[0] != "192.0.2.80" || !st.Pending {
		t.Error("the plan in force changed")
	}
	lkg, _ := e.store.LastVerified(ctx)
	if lkg.ID != 1 {
		t.Errorf("last known-good %d", lkg.ID)
	}
	// The serial the failed attempt used is never reused.
	if pv.Serials[0].To != 2026122102 {
		t.Fatalf("failed serial %+v", pv.Serials)
	}
	pv, j = e.deploy(t)
	if j.Status != jobs.StatusSucceeded || pv.Serials[0].From != 2026122101 || pv.Serials[0].To != 2026122103 {
		t.Errorf("retry: %s %+v", j.Status, pv.Serials)
	}
}

func TestRollback(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	v1 := e.agent.files[zoneFile]
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Zones[0].Records[2].Data = []string{"192.0.2.90"}
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	vs, _ := e.p.Versions(ctx, 10)
	if len(vs) != 2 || vs[1].ID != 1 {
		t.Fatalf("versions %+v", vs)
	}
	rp, err := e.p.PreviewRollback(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d := zoneDiffOf(rp.Preview, "example.net"); d.Status != "changed" || d.Changed[0].After[0] != "192.0.2.80" {
		t.Errorf("rollback record diff: %+v", d)
	}
	// Going back still moves the serial forward.
	if len(rp.Preview.Serials) != 1 || rp.Preview.Serials[0].To != 2026122103 {
		t.Errorf("rollback serials %+v", rp.Preview.Serials)
	}
	if _, _, err := e.p.Rollback(ctx, RollbackRequest{ID: 1, Expect: "nope"}); !errors.Is(err, ErrStale) {
		t.Errorf("stale rollback: %v", err)
	}
	job, _, err := e.p.Rollback(ctx, RollbackRequest{ID: 1, Expect: rp.Expect})
	if err != nil {
		t.Fatal(err)
	}
	if j := e.wait(t, job); j.Status != jobs.StatusSucceeded || j.Kind != JobRollback {
		t.Fatalf("rollback job: %+v", j)
	}
	if strings.Replace(e.agent.files[zoneFile], "2026122103", "2026122101", 1) != v1 {
		t.Error("the zone is not version 1's again")
	}
	st, _ = e.p.Load(ctx)
	if st.Applied.Zones[0].Records[2].Data[0] != "192.0.2.80" {
		t.Error("the plan in force is not version 1's")
	}
	vs, _ = e.p.Versions(ctx, 10)
	if vs[0].Source != SourceRollback || !strings.HasPrefix(vs[0].Summary, "rollback to version 1") {
		t.Errorf("rollback version: %+v", vs[0])
	}
}

func TestHandEditsInBindFilesMerge(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	if e.engine.base[dnsplan.OptionsPath] == "" {
		t.Fatal("the rendering was not recorded as the merge base")
	}
	// An edit in Advanced: a comment at the end of the options.
	e.agent.files[dnsplan.OptionsPath] += "// note from the administrator\n"
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Server.Recursion.Enabled = false
	pl.Server.Recursion.AllowRecursion = nil
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	pv, j := e.deploy(t)
	if j.Status != jobs.StatusSucceeded {
		t.Fatal(j.Error)
	}
	if f := fileOf(pv, dnsplan.OptionsPath); f.Edits != EditsMerged {
		t.Errorf("options edits: %+v", f)
	}
	if !strings.Contains(e.agent.files[dnsplan.OptionsPath], "// note from the administrator") || !strings.Contains(e.agent.files[dnsplan.OptionsPath], "recursion no;") {
		t.Errorf("merged options:\n%s", e.agent.files[dnsplan.OptionsPath])
	}
}

func TestTSIGKeys(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	var ke *KeyError
	if _, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "Bad Name", Algorithm: "hmac-sha256"}); !errors.As(err, &ke) || ke.Field != "body.name" {
		t.Errorf("bad name: %v", err)
	}
	if _, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "imp", Algorithm: "hmac-sha256", Secret: "not base64!"}); !errors.As(err, &ke) || ke.Field != "body.secret" {
		t.Errorf("bad import: %v", err)
	}
	imported := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	k, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "imp", Algorithm: "hmac-sha512", Secret: imported})
	if err != nil {
		t.Fatal(err)
	}
	if !k.InDraft || k.InForce || !k.SecretSet || k.SecretBits != 256 || k.SecretRef != "dns.tsig.imp" || e.secrets.m["dns.tsig.imp"] != imported {
		t.Errorf("imported key: %+v", k)
	}
	if _, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "imp", Algorithm: "hmac-sha256"}); !errors.Is(err, ErrKeyExists) {
		t.Errorf("duplicate: %v", err)
	}
	gen, err := e.p.CreateTSIGKey(ctx, TSIGKeyRequest{Name: "gen", Algorithm: "hmac-sha384"})
	if err != nil || gen.SecretBits != 384 {
		t.Fatalf("generated: %+v %v", gen, err)
	}
	old := e.secrets.m["dns.tsig.gen"]
	if _, err := e.p.RotateTSIGKey(ctx, "gen", ""); err != nil || e.secrets.m["dns.tsig.gen"] == old {
		t.Errorf("rotate: %v", err)
	}
	// Referenced from a zone, deployed: in force, refused deletion.
	st, _ := e.p.Load(ctx)
	pl := st.Plan
	pl.Zones[0].AllowTransfer = []string{"key gen"}
	pl.Zones[0].AlsoNotify = []dnsplan.Remote{{Address: "198.51.100.53", Key: "gen"}}
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	if _, j := e.deploy(t); j.Status != jobs.StatusSucceeded {
		t.Fatal(j.Error)
	}
	ks, _ := e.p.TSIGKeys(ctx)
	for _, k := range ks {
		if k.Name == "gen" && (!k.InForce || !slices.Equal(k.UsedBy, []string{"zones[0].also_notify[0].key", "zones[0].allow_transfer[0]"})) {
			t.Errorf("gen: %+v", k)
		}
	}
	if err := e.p.DeleteTSIGKey(ctx, "gen"); !errors.Is(err, ErrKeyInUse) {
		t.Errorf("delete in force: %v", err)
	}
	// imp is declared but unused: deleted from the draft and the store.
	// (It is in force too, so first a plan without it.)
	st, _ = e.p.Load(ctx)
	pl = st.Plan
	pl.Server.Keys = slices.DeleteFunc(pl.Server.Keys, func(k dnsplan.TSIGKey) bool { return k.Name == "imp" })
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	if err := e.p.DeleteTSIGKey(ctx, "imp"); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.secrets.m["dns.tsig.imp"]; ok {
		t.Error("the secret was kept")
	}
	// A plan may not point a key at another secret.
	st, _ = e.p.Load(ctx)
	pl = st.Plan
	pl.Server.Keys[0].SecretRef = "core.l3.auth_key"
	st, _ = e.p.SaveDraft(ctx, pl)
	if !slices.ContainsFunc(st.Problems, func(p dnsplan.Problem) bool { return p.Field == "server.keys[0].secret_ref" }) {
		t.Errorf("foreign secret ref accepted: %+v", st.Problems)
	}
}

func TestStatus(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	s, err := e.p.Status(ctx)
	if err != nil || s.Deployed || s.LastKnownGood != nil || !s.Pending {
		t.Fatalf("fresh: %+v %v", s, err)
	}
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	s, err = e.p.Status(ctx)
	if err != nil || !s.Deployed || s.Pending || !s.Named.Active || s.LastKnownGood == nil || s.LastDeploy.Status != DeployVerified || len(s.Zones) != 2 {
		t.Fatalf("deployed: %+v %v", s, err)
	}
	for _, z := range s.Zones {
		if z.Serial != 2026122101 || z.LiveSerial != z.Serial || !z.Loaded {
			t.Errorf("zone %+v", z)
		}
	}
}

// The telecom checks (SetChecks) hold a deployment and show in the draft's
// problems; a rollback is not held by them. A telecom deployment records
// its reason in the version.
func TestChecksHoldDeploymentButNotRollback(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.p.SaveDraft(ctx, testPlan()); err != nil {
		t.Fatal(err)
	}
	e.deploy(t)
	e.p.SetChecks(func(context.Context, dnsplan.Plan) []dnsplan.Problem {
		return []dnsplan.Problem{{Field: "zones[0].records[1]", Message: "Conflict on the A set of www.example.net.", Severity: dnsplan.SeverityError}}
	})
	st, _ := e.p.Load(ctx)
	if len(st.Problems) != 1 || !strings.HasPrefix(st.Problems[0].Message, "Conflict") {
		t.Fatalf("problems %+v", st.Problems)
	}
	pl := st.Plan
	pl.Zones[0].Records[2].Data = []string{"192.0.2.90"}
	if _, err := e.p.SaveDraft(ctx, pl); err != nil {
		t.Fatal(err)
	}
	var pe *ProblemsError
	if _, err := e.p.Deploy(ctx, DeployRequest{}); !errors.As(err, &pe) || !strings.Contains(pe.Error(), "Conflict") {
		t.Fatalf("deploy with a conflict: %v", err)
	}
	rp, err := e.p.PreviewRollback(ctx, 1)
	if err != nil || dnsplan.HasErrors(rp.Preview.Problems) {
		t.Fatalf("rollback preview: %v %+v", err, rp)
	}
	e.p.SetChecks(nil)
	job, err := e.p.Deploy(ctx, DeployRequest{Plan: &pl, KeepDraft: true, Source: SourceTelecom, Reason: "Telecom sync: core1 revision 4"})
	if err != nil {
		t.Fatal(err)
	}
	if j := e.wait(t, job); j.Status != jobs.StatusSucceeded {
		t.Fatalf("telecom job %+v", j)
	}
	vs, _ := e.p.Versions(ctx, 1)
	if len(vs) == 0 || vs[0].Source != SourceTelecom || !strings.HasPrefix(vs[0].Summary, "Telecom sync: core1 revision 4; ") {
		t.Errorf("versions %+v", vs)
	}
}
