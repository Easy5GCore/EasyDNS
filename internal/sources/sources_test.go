package sources

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/deploy"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

var admin = audit.Actor{Type: "user", ID: 1, Name: "admin"}

const zone5GC = "5gc.mnc001.mcc001.3gppnetwork.org"

func TestParsePairingLink(t *testing.T) {
	pin := "sha256:3q2-7wQ9uYdM0kW1Z1o1n7b6q6m1e9cX0kq2b3b4d5c"
	ok := "eo5glink://core.example.net:8443?v=1&code=K7QF-9MZD&pin=" + pin + "&exp=2026-12-17T08:15:00Z&kind=easydns"
	p, err := ParsePairingLink("  " + ok + "\n")
	if err != nil || p.Host != "core.example.net:8443" || p.Code != "K7QF-9MZD" || p.Pin != pin || p.Kind != "easydns" || p.Exp.IsZero() {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{
		"https://core.example.net:8443?code=x&pin=" + pin + "&kind=easydns",
		"eo5glink://core.example.net:8443?v=2&code=x&pin=" + pin + "&kind=easydns",
		"eo5glink://core.example.net:8443?v=1&pin=" + pin + "&kind=easydns",
		"eo5glink://core.example.net:8443?v=1&code=x&kind=easydns",
		"eo5glink://core.example.net:8443?v=1&code=x&pin=" + pin, // an EasyIMS link
		"eo5glink://core.example.net:8443?v=1&code=x&pin=" + pin + "&kind=other",
	} {
		if _, err := ParsePairingLink(bad); !errors.Is(err, ErrPairingLink) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// Pairing pins the CA, sends peer kind easydns, keeps the token in the
// secret store only, fetches the manifest and deploys its records with a
// reason; the long poll then sends the ETag (304 while unchanged) and a
// revision bump on the core is deployed within the poll; heartbeats,
// token rotation and unpairing on both sides follow.
func TestPairSyncRotateUnpair(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	link := core.link()
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: link}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if src.State != StateLinked || src.InstanceID != core.instance || src.Policy != PolicyAuto || src.Revision != 3 || src.AcceptedRevision != 3 ||
		src.LinkID != "lnk_test" || src.Name != "127.0.0.1" {
		t.Fatalf("source %+v", src)
	}
	if core.peer.Kind != "easydns" || core.peer.Name != "dns1.example.net" || !slices.Equal(core.peer.LinkAPI, []int{1}) {
		t.Errorf("peer %+v", core.peer)
	}
	tok, err := r.secrets.Get(r.ctx, src.TokenSecret)
	if err != nil || tok != "eo5g_test_1" {
		t.Fatalf("token %q %v", tok, err)
	}
	// The token appears in no stored or shown field.
	raw, _ := json.Marshal(src)
	view, _ := json.Marshal(r.svc.ViewOf(r.ctx, src))
	tv, _ := r.svc.Telecom(r.ctx)
	tvRaw, _ := json.Marshal(tv)
	for _, b := range [][]byte{raw, view, tvRaw} {
		if strings.Contains(string(b), "eo5g_test") {
			t.Fatal("the link token leaked")
		}
	}
	// Deployed with a reason.
	if r.dns.deployCount() != 1 {
		t.Fatalf("%d deployments", r.dns.deployCount())
	}
	d := r.dns.lastDeploy()
	if d.Source != deploy.SourceTelecom || !d.KeepDraft || !strings.Contains(d.Reason, "revision 3") || !strings.Contains(d.Reason, "sets added") {
		t.Errorf("deployment %+v", d)
	}
	if got := r.dns.records(zone5GC, "amf", "A"); !slices.Equal(got, []string{"192.0.2.104"}) {
		t.Fatalf("amf %v", got)
	}
	if got := r.dns.records(zone5GC, "ns", "A"); !slices.Equal(got, []string{"198.51.100.53"}) {
		t.Errorf("glue %v", got)
	}
	st, _ := r.dns.Load(r.ctx)
	if len(st.Plan.Zones) != 5 || len(st.Plan.Views) != 2 {
		t.Errorf("draft: %d zones, %d views", len(st.Plan.Zones), len(st.Plan.Views))
	}

	// The long poll holds the ETag and gets 304 while nothing changes.
	eventually(t, "a 304 on the ETag", func() bool {
		core.mu.Lock()
		defer core.mu.Unlock()
		for _, p := range core.polls {
			if p.status == 304 && p.ifNoneMatch == core.etag() && p.wait == "1" {
				return true
			}
		}
		return false
	})
	if r.dns.deployCount() != 1 {
		t.Fatalf("a 304 deployed: %d", r.dns.deployCount())
	}

	// A core deployment wakes the long poll: deployed at once.
	core.bump(func(m map[string]any) { setRecord(m, "amf."+zone5GC+".", "192.0.2.204") })
	eventually(t, "the new AMF address deployed", func() bool {
		return slices.Equal(r.dns.records(zone5GC, "amf", "A"), []string{"192.0.2.204"})
	})
	if s := r.source(src.ID); s.Revision != 4 || s.AcceptedRevision != 4 {
		t.Errorf("revision %d accepted %d", s.Revision, s.AcceptedRevision)
	}
	if d := r.dns.lastDeploy(); !strings.Contains(d.Reason, "revision 4") || !strings.Contains(d.Reason, "1 changed") {
		t.Errorf("reason %q", d.Reason)
	}

	// Heartbeats reach the core and its answer is kept.
	eventually(t, "a heartbeat", func() bool { s := r.source(src.ID); return s.LastHeartbeatAt != nil && len(s.PeerStatus) > 0 })
	if v := r.svc.ViewOf(r.ctx, r.source(src.ID)); v.PeerLinkState != "linked" || v.Zones != 5 || v.HostLocalView != "core-8d0c5a8e" {
		t.Errorf("view %+v", v)
	}
	if ls, err := r.svc.LinkStatus(r.ctx, src.ID); err != nil || ls.LinkState != "linked" {
		t.Errorf("status %+v %v", ls, err)
	}

	// Rotation: the new token is stored and used.
	if _, err := r.svc.Rotate(r.ctx, src.ID, admin); err != nil {
		t.Fatal(err)
	}
	if tok, _ := r.secrets.Get(r.ctx, src.TokenSecret); tok != "eo5g_test_2" {
		t.Fatalf("rotated token %q", tok)
	}
	eventually(t, "the new token in use", func() bool { core.mu.Lock(); defer core.mu.Unlock(); return core.usedTokens["eo5g_test_2"] })

	// Unpair: the core is told, the token and the row go, the records go.
	res, err := r.svc.Unpair(r.ctx, src.ID, admin)
	if err != nil || res.Note != "" || res.JobID == 0 {
		t.Fatalf("unpair %+v %v", res, err)
	}
	if !core.unpaired {
		t.Error("the core was not told")
	}
	if _, err := r.secrets.Get(r.ctx, src.TokenSecret); err == nil {
		t.Error("the token stayed")
	}
	if l, _ := r.svc.List(r.ctx); len(l) != 0 {
		t.Errorf("sources %v", l)
	}
	st, _ = r.dns.Load(r.ctx)
	if len(st.Applied.Zones) != 0 || len(st.Applied.Views) != 0 || len(st.Plan.Zones) != 0 {
		t.Errorf("after unpairing: applied %d zones %d views, draft %d zones", len(st.Applied.Zones), len(st.Applied.Views), len(st.Plan.Zones))
	}
	if _, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: link}, admin); Code(err) != "link.code_invalid" {
		t.Errorf("a spent code: %v", err)
	}
}

// A pin that doesn't match the CA stops before anything is sent.
func TestPairWrongPin(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	link := strings.Replace(core.link(), "pin=sha256:", "pin=sha256:AAAA", 1)
	if _, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: link}, admin); !errors.Is(err, ErrPin) {
		t.Fatalf("%v", err)
	}
	if core.peer.Kind != "" {
		t.Error("the code was sent")
	}
}

// The core goes away: the source is unreachable and keeps serving; it
// comes back: linked again, and what changed meanwhile is deployed.
func TestUnreachableThenRecovered(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	core.set(func() { core.down = true })
	eventually(t, "unreachable", func() bool { s := r.source(src.ID); return s.State == StateUnreachable && s.LastError != "" })
	if got := r.dns.records(zone5GC, "amf", "A"); !slices.Equal(got, []string{"192.0.2.104"}) {
		t.Errorf("records changed while unreachable: %v", got)
	}
	core.bump(func(m map[string]any) { setRecord(m, "nrf."+zone5GC+".", "192.0.2.205") })
	core.set(func() { core.down = false })
	eventually(t, "linked again with the new NRF", func() bool {
		s := r.source(src.ID)
		return s.State == StateLinked && s.LastError == "" && slices.Equal(r.dns.records(zone5GC, "nrf", "A"), []string{"192.0.2.205"})
	})
}

// The core revoked the link: the source shows it, keeps its records and
// stops asking.
func TestRevokedToken(t *testing.T) {
	r := newRig(t)
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	src, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	core.set(func() { core.revoked = true })
	eventually(t, "unlinked", func() bool { return r.source(src.ID).State == StateUnlinked })
	if s := r.source(src.ID); !strings.Contains(s.LastError, "link.token_revoked") {
		t.Errorf("error %q", s.LastError)
	}
	if got := r.dns.records(zone5GC, "amf", "A"); len(got) != 1 {
		t.Errorf("records dropped: %v", got)
	}
	if _, err := r.svc.SyncNow(r.ctx, src.ID, admin); Code(err) != "link.token_revoked" {
		t.Errorf("sync now: %v", err)
	}
	core.mu.Lock()
	n := len(core.polls)
	core.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.polls) != n {
		t.Error("an unlinked source kept polling")
	}
}

// Two cores of one PLMN disagree on the AMF: the second core's revision
// is held with the conflict, nothing of it is deployed; the conflict holds
// a draft that carries it; keeping the first core's version pins it and
// lets the second core in. Under hold, a revision waits for approval.
func TestConflictBetweenTwoCores(t *testing.T) {
	r := newRig(t)
	a := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	srcA, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: a.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	b := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", func(m map[string]any) {
		m["instance_id"] = "5e1f2a3b-0c4d-4e5f-8a6b-7c8d9e0f1a2b"
		m["client_addresses"] = []any{"198.51.100.21"}
		setRecord(m, "amf."+zone5GC+".", "192.0.2.204")
	})
	srcB, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: b.link()}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if srcB.Revision != 3 || srcB.AcceptedRevision != 0 {
		t.Fatalf("core B accepted despite the conflict: %+v", srcB)
	}
	if got := r.dns.records(zone5GC, "amf", "A"); !slices.Equal(got, []string{"192.0.2.104"}) {
		t.Fatalf("amf %v", got)
	}
	tv, err := r.svc.Telecom(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tv.Conflicts) != 1 || !tv.Conflicts[0].Held || tv.Conflicts[0].Owner != "amf" || len(tv.Held) != 1 || tv.Held[0].Reason != "conflict" ||
		tv.Held[0].Conflicts != 1 || !slices.Contains(tv.Conflicts[0].Keep, srcA.InstanceID) || !slices.Contains(tv.Conflicts[0].Keep, "all") {
		t.Fatalf("telecom view: conflicts %+v held %+v", tv.Conflicts, tv.Held)
	}
	if v := r.svc.ViewOf(r.ctx, r.source(srcB.ID)); !v.Held || v.HeldReason != "conflict" {
		t.Errorf("B view %+v", v)
	}
	if _, err := r.svc.Approve(r.ctx, srcB.ID, admin); !errors.Is(err, ErrConflicts) {
		t.Errorf("approve with a conflict: %v", err)
	}

	// The conflict in a draft (an administrator's set) holds its
	// deployment.
	st, _ := r.dns.Load(r.ctx)
	draft := cloneP(st.Plan)
	for i := range draft.Zones {
		if draft.Zones[i].Name == "epc.mnc001.mcc001.3gppnetwork.org" {
			draft.Zones[i].Records = append(draft.Zones[i].Records, dnsplan.RRSet{Owner: "pgw", Type: "A", Data: []string{"192.0.2.9"}})
		}
	}
	ps := r.svc.Checks(r.ctx, draft)
	if len(ps) != 1 || ps[0].Severity != dnsplan.SeverityError || !strings.Contains(ps[0].Message, "Conflict on the A set of pgw.epc") {
		t.Fatalf("checks %+v", ps)
	}
	// An edited generated set is refused too.
	edited := cloneP(st.Plan)
	for i := range edited.Zones {
		for j := range edited.Zones[i].Records {
			if edited.Zones[i].Records[j].Owner == "nrf" {
				edited.Zones[i].Records[j].Data = []string{"192.0.2.9"}
			}
		}
	}
	if ps := r.svc.Checks(r.ctx, edited); len(ps) != 1 || !strings.Contains(ps[0].Message, "read-only") {
		t.Errorf("edited generated set: %+v", ps)
	}

	// Keep core A's AMF: pinned; core B is accepted and deployed.
	job, err := r.svc.Resolve(r.ctx, ResolveConflictRequest{Zone: zone5GC, Owner: "amf", Type: "A", Keep: srcA.InstanceID}, admin)
	if err != nil || job == 0 {
		t.Fatalf("resolve: job %d %v", job, err)
	}
	if s := r.source(srcB.ID); s.AcceptedRevision != 3 {
		t.Fatalf("B not accepted after the resolution: %d", s.AcceptedRevision)
	}
	if got := r.dns.records(zone5GC, "amf", "A"); !slices.Equal(got, []string{"192.0.2.104"}) {
		t.Fatalf("amf after the resolution %v", got)
	}
	st, _ = r.dns.Load(r.ctx)
	if len(st.Applied.Views) != 3 {
		t.Errorf("views %+v", st.Applied.Views)
	}
	tv, _ = r.svc.Telecom(r.ctx)
	if len(tv.Conflicts) != 0 || len(tv.Held) != 0 || len(tv.Overrides) != 2 || tv.Waiting != nil {
		t.Errorf("after the resolution: conflicts %+v held %+v overrides %+v waiting %+v", tv.Conflicts, tv.Held, tv.Overrides, tv.Waiting)
	}
	if v := r.svc.ViewOf(r.ctx, r.source(srcB.ID)); len(v.Overrides) != 1 || !v.Overrides[0].Differs {
		t.Errorf("B overrides %+v", v.Overrides)
	}

	// Hold: core A's next revision waits for approval.
	if _, err := r.svc.SetPolicy(r.ctx, srcA.ID, PolicyHold, admin); err != nil {
		t.Fatal(err)
	}
	n := r.dns.deployCount()
	a.bump(func(m map[string]any) { addRecord(m, zone5GC, "chf."+zone5GC+".", "192.0.2.120") })
	eventually(t, "revision 4 received", func() bool { return r.source(srcA.ID).Revision == 4 })
	time.Sleep(200 * time.Millisecond)
	if r.dns.deployCount() != n || r.dns.records(zone5GC, "chf", "A") != nil {
		t.Fatal("a held revision was deployed")
	}
	tv, _ = r.svc.Telecom(r.ctx)
	if len(tv.Held) != 1 || tv.Held[0].SourceID != srcA.ID || tv.Held[0].Reason != "policy" || len(tv.Held[0].Changes) != 1 ||
		len(tv.Held[0].Changes[0].Added) != 1 {
		t.Fatalf("held %+v", tv.Held)
	}
	job, err = r.svc.Approve(r.ctx, srcA.ID, admin)
	if err != nil || job == 0 {
		tv, _ = r.svc.Telecom(r.ctx)
		t.Fatalf("approve: %d %v (deploys %d→%d, chf %v, last %+v, conflicts %+v)", job, err, n, r.dns.deployCount(),
			r.dns.records(zone5GC, "chf", "A"), tv.LastDeploy, tv.Conflicts)
	}
	if got := r.dns.records(zone5GC, "chf", "A"); !slices.Equal(got, []string{"192.0.2.120"}) {
		t.Fatalf("chf %v", got)
	}
	if !strings.Contains(r.dns.lastDeploy().Reason, "approved by admin") {
		t.Errorf("reason %q", r.dns.lastDeploy().Reason)
	}
}

// A saved draft gets the accepted records for its own listeners (the
// glue follows a new authoritative address) and an edited generated set
// comes back; a plan the sync never touched stays as it is.
func TestDraftHook(t *testing.T) {
	r := newRig(t)
	// Nothing paired: an administrator's lone catch-all view stays.
	st, _ := r.dns.Load(r.ctx)
	own := cloneP(st.Plan)
	own.Views = []dnsplan.View{{Name: "default", MatchClients: []string{"any"}}}
	if got := r.svc.DraftHook(r.ctx, own); len(got.Views) != 1 {
		t.Fatalf("an untouched plan changed: %+v", got.Views)
	}
	core := newFakeCore(t, "easyopen5gs-l3-dns-clients.json", nil)
	if _, err := r.svc.Pair(r.ctx, PairSourceRequest{Link: core.link()}, admin); err != nil {
		t.Fatal(err)
	}
	st, _ = r.dns.Load(r.ctx)
	draft := cloneP(st.Plan)
	draft.Server.Listeners = append([]dnsplan.Listener{{Address: "203.0.113.30", Port: 53, Role: dnsplan.RoleAuth}}, draft.Server.Listeners...)
	for i := range draft.Zones {
		for j := range draft.Zones[i].Records {
			if draft.Zones[i].Records[j].Owner == "nrf" {
				draft.Zones[i].Records[j].Data = []string{"192.0.2.9"}
			}
		}
	}
	saved, err := r.dns.SaveDraft(r.ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range saved.Plan.Zones {
		for _, s := range z.Records {
			if s.Owner == "ns" && s.Type == "A" && s.Origin.Rule == "zone.ns" && s.Data[0] != "203.0.113.30" {
				t.Errorf("%s glue %v", z.Name, s.Data)
			}
			if s.Owner == "nrf" && s.Data[0] != "192.0.2.105" {
				t.Errorf("edited generated set kept: %v", s.Data)
			}
		}
	}
	if ps := r.svc.Checks(r.ctx, saved.Plan); len(ps) != 0 {
		t.Errorf("checks %+v", ps)
	}
}
