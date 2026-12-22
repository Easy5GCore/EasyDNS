package agent

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// A standby copy is synced, compiled to text (raw first, as named writes
// secondaries) and returned with its serial; a missing copy is no copy;
// the path is derived from the zone and view only.
func TestBindZoneCopy(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	text := "example.net. 3600 IN SOA ns1.example.net. hostmaster.example.net. 2026122207 3600 900 1209600 300\n" +
		"www.example.net. 300 IN A 192.0.2.80\n"
	run := f.ops.run
	f.ops.run = func(ctx context.Context, argv ...string) (string, error) {
		if argv[0] == "named-compilezone" {
			f.cmds = append(f.cmds, strings.Join(argv, " "))
			var out string
			for i, a := range argv {
				if a == "-o" {
					out = argv[i+1]
				}
			}
			if argv[2] == "raw" && strings.Contains(argv[len(argv)-1], "db.text.example") {
				return "dns_master_load: not a raw file", errors.New("exit status 1")
			}
			return "zone example.net/IN: loaded serial 2026122207 (DNSSEC signed)\ndump zone to " + out + "...done\nOK\n", os.WriteFile(out, []byte(text), 0o600)
		}
		return run(ctx, argv...)
	}

	got, err := f.ops.ZoneCopy(ctx, agentapi.BindZoneRef{Zone: "example.net", View: "internal"})
	if err != nil || got.Exists {
		t.Fatalf("missing copy: %+v %v", got, err)
	}
	if f.commands() != "" {
		t.Error("commands ran for a missing copy")
	}

	p := standbyCopyPath("example.net", "internal")
	if p != dnsplan.StandbyDir+"/db.example.net.internal" || standbyCopyPath(".", "") != dnsplan.StandbyDir+"/db.root" {
		t.Errorf("paths %s %s", p, standbyCopyPath(".", ""))
	}
	if err := writeNew(f.ops.root+p, []byte("raw bytes")); err != nil {
		t.Fatal(err)
	}
	got, err = f.ops.ZoneCopy(ctx, agentapi.BindZoneRef{Zone: "example.net", View: "internal"})
	if err != nil || !got.Exists || got.Serial != 2026122207 || got.Text != text || got.Note != "" {
		t.Fatalf("copy: %+v %v", got, err)
	}
	cmds := f.commands()
	if !strings.HasPrefix(cmds, "rndc sync -clean example.net IN internal\nnamed-compilezone -f raw -F text -s full") ||
		!strings.HasSuffix(cmds, "example.net "+f.ops.root+p) {
		t.Errorf("commands:\n%s", cmds)
	}
	if ents, _ := os.ReadDir(f.ops.root + "/run/easydns/stage"); len(ents) != 0 {
		t.Errorf("the conversion's temporary files stayed: %v", ents)
	}

	// A text copy (masterfile-format text) after a refused raw read; a
	// failed sync is a note, not a failure.
	if err := writeNew(f.ops.root+standbyCopyPath("text.example", ""), []byte("text")); err != nil {
		t.Fatal(err)
	}
	f.fail["rndc sync"] = "rndc: 'sync' failed: not found"
	got, err = f.ops.ZoneCopy(ctx, agentapi.BindZoneRef{Zone: "text.example"})
	if err != nil || !got.Exists || !strings.Contains(got.Note, "not found") {
		t.Fatalf("text copy: %+v %v", got, err)
	}
	if cmds := f.commands(); !strings.Contains(cmds, "-f raw") || !strings.Contains(cmds, "-f text") {
		t.Errorf("formats tried:\n%s", cmds)
	}

	for _, bad := range []agentapi.BindZoneRef{{Zone: "../etc"}, {Zone: "example.net", View: "a/b"}, {Zone: ""}} {
		if _, err := f.ops.ZoneCopy(ctx, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if copySerialOK("", "x. 3600 IN SOA a. b. 7 1 2 3 4\n") != 7 {
		t.Error("the SOA in the text is the fallback serial")
	}
}

func copySerialOK(msg, text string) uint32 {
	s, _ := copySerial(msg, text)
	return s
}

// Fresh zone files lose their journal and signed copies on apply (and get
// them back on restore); a fresh path must be a zone file of the set.
func TestBindFreshZoneCompanions(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	f.active, f.enabled = true, true
	zf := dnsplan.ZoneDir + "/db.example.net"
	for _, x := range []string{zf + ".jnl", zf + ".signed", zf + ".signed.jnl"} {
		if err := writeNew(f.ops.root+x, []byte("stale")); err != nil {
			t.Fatal(err)
		}
	}
	req := testSet("options {\n};\n", "$TTL 1\n", 2026122201, true)
	bad := req
	bad.Fresh = []string{dnsplan.ZoneDir + "/db.other"}
	if _, err := f.ops.Stage(bad); err == nil {
		t.Error("staged a fresh file outside the set")
	}
	req.Fresh = []string{zf}
	st, err := f.ops.Stage(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ops.Validate(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	res, err := f.ops.Apply(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 3 {
		t.Errorf("removed %v", res.Removed)
	}
	for _, x := range []string{zf + ".jnl", zf + ".signed", zf + ".signed.jnl"} {
		if _, err := os.Stat(f.ops.root + x); err == nil {
			t.Errorf("%s stayed", x)
		}
	}
	if _, err := os.Stat(f.ops.root + zf); err != nil {
		t.Error("the fresh zone file itself was removed")
	}
	if _, err := f.ops.Restore(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	if c := f.read(t, zf+".jnl"); c != "stale" {
		t.Errorf("restore: %q", c)
	}
}

// TestBindSeedStandbyCopy: a demotion's standby copies are made from this
// node's own data (the signed copy for a signed zone, the zone file for a
// dynamic one, each with its journal) in raw format, the old copy's
// journal goes; a missing source leaves the old copy, and a seed outside
// ZoneDir is refused.
func TestBindSeedStandbyCopy(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	f.active, f.enabled = true, true
	zf := dnsplan.ZoneDir + "/db.example.net"
	for p, c := range map[string]string{zf + ".signed": "signed", dnsplan.StandbyDir + "/db.example.net": "old copy",
		dnsplan.StandbyDir + "/db.example.net.jnl": "old journal"} {
		if err := writeNew(f.ops.root+p, []byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	run := f.ops.run
	f.ops.run = func(ctx context.Context, argv ...string) (string, error) {
		if argv[0] == "named-compilezone" {
			f.cmds = append(f.cmds, strings.Join(argv, " "))
			for i, a := range argv {
				if a == "-o" {
					return "OK\n", os.WriteFile(argv[i+1], []byte("seeded"), 0o600)
				}
			}
		}
		return run(ctx, argv...)
	}
	req := testSet("options {\n};\n", "$TTL 1\n", 2026122201, true)
	bad := req
	bad.Seed = []agentapi.BindSeed{{Zone: "example.net", From: "/etc/passwd"}}
	if _, err := f.ops.Stage(bad); err == nil {
		t.Error("staged a seed outside the zone directory")
	}
	req.Seed = []agentapi.BindSeed{{Zone: "example.net", From: zf, Signed: true}, {Zone: "dyn.example.net", From: dnsplan.ZoneDir + "/db.dyn.example.net"}}
	st, err := f.ops.Stage(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ops.Validate(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	res, err := f.ops.Apply(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c := f.read(t, dnsplan.StandbyDir+"/db.example.net"); c != "seeded" {
		t.Errorf("the standby copy is %q", c)
	}
	if _, err := os.Stat(f.ops.root + dnsplan.StandbyDir + "/db.example.net.jnl"); err == nil {
		t.Error("the old copy's journal stayed")
	}
	cmds := strings.Join(f.cmds, "\n")
	if !strings.Contains(cmds, "named-compilezone -j -f raw -F raw") || !strings.Contains(cmds, zf+".signed") {
		t.Errorf("commands:\n%s", cmds)
	}
	all := strings.Join(res.Actions, "\n")
	if !strings.Contains(all, "seed "+dnsplan.StandbyDir+"/db.dyn.example.net from "+dnsplan.ZoneDir+"/db.dyn.example.net: skipped") {
		t.Errorf("actions:\n%s", all)
	}
}

func TestBindRetransfer(t *testing.T) {
	f := newFakeBind(t)
	f.fail["rndc retransfer b.example"] = "rndc: 'retransfer' failed: not a secondary zone"
	res, err := f.ops.Retransfer(context.Background(), agentapi.BindRetransferRequest{Zones: []agentapi.BindZoneRef{
		{Zone: "a.example", View: "internal"}, {Zone: "b.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Zones) != 2 || !res.Zones[0].OK || res.Zones[1].OK || !strings.Contains(res.Zones[1].Error, "not a secondary") {
		t.Errorf("%+v", res)
	}
	if got := f.commands(); got != "rndc retransfer a.example IN internal\nrndc retransfer b.example" {
		t.Errorf("commands:\n%s", got)
	}
	if _, err := f.ops.Retransfer(context.Background(), agentapi.BindRetransferRequest{Zones: []agentapi.BindZoneRef{{Zone: "a b"}}}); err == nil {
		t.Error("accepted a bad zone name")
	}
}
