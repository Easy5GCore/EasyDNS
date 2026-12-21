package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

func TestParseDigYAML(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata", "dig", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	a, err := parseDigYAML(read("aa.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "NOERROR" || !a.AA() {
		t.Errorf("aa.yaml: %+v", a)
	}
	if s, ok := a.SOASerial("example.net."); !ok || s != 2026122102 {
		t.Errorf("serial %d %v", s, ok)
	}
	if _, ok := a.SOASerial("example.org."); ok {
		t.Error("serial of another name")
	}

	a, err = parseDigYAML(read("refused.yaml"))
	if err != nil || a.Status != "REFUSED" || a.AA() || len(a.Answer) != 0 {
		t.Errorf("refused.yaml: %+v %v", a, err)
	}
	// The EDNS flags (nested deeper) are not the header's.
	a, err = parseDigYAML(read("root-noaa.yaml"))
	if err != nil || a.AA() || slices.Contains(a.Flags, "do") {
		t.Errorf("root-noaa.yaml: %+v %v", a, err)
	}
	if s, ok := a.SOASerial("."); !ok || s != 2026122100 {
		t.Errorf("root serial %d %v", s, ok)
	}
	if _, err := parseDigYAML(read("unreachable.yaml")); err == nil || !strings.Contains(err.Error(), "no servers could be reached") {
		t.Errorf("unreachable.yaml: %v", err)
	}
	if _, err := parseDigYAML(";; communications error to 192.0.2.53#53: timed out\n"); err == nil {
		t.Error("garbage parsed")
	}
}

func TestParseZoneStatus(t *testing.T) {
	st := parseZoneStatus(`name: example.net
type: primary
files: /var/lib/bind/easydns/zones/db.example.net
serial: 2026122102
nodes: 6
last loaded: Mon, 21 Dec 2026 22:10:04 GMT
secure: no
dynamic: no
reconfigurable via modzone: no
`)
	if !st.Loaded || st.Serial != 2026122102 || st.Type != "primary" || st.LastLoaded == "" {
		t.Errorf("%+v", st)
	}
	signed := parseZoneStatus("name: example.org\ntype: primary\nserial: 2026122101\nsigned serial: 2026122104\n")
	if signed.Serial != 2026122104 {
		t.Errorf("signed: %+v", signed)
	}
	if st := parseZoneStatus("rndc: 'zonestatus' failed: not found\nno matching zone 'x' in any view\n"); st.Loaded {
		t.Errorf("missing zone loaded: %+v", st)
	}
}

func TestRewriteBindPaths(t *testing.T) {
	in := `include "/etc/bind/named.conf.options";
options { directory "/var/cache/bind"; key-directory "/var/lib/bind/easydns/keys"; };
zone "example.net" { file "/var/lib/bind/easydns/zones/db.example.net"; };
// /etc/bind/ unquoted stays
`
	got := rewriteBindPaths(in, "/run/easydns/stage/dns-1/root")
	for _, want := range []string{
		`include "/run/easydns/stage/dns-1/root/etc/bind/named.conf.options";`,
		`directory "/run/easydns/stage/dns-1/root/var/cache/bind";`,
		`key-directory "/run/easydns/stage/dns-1/root/var/lib/bind/easydns/keys";`,
		`file "/run/easydns/stage/dns-1/root/var/lib/bind/easydns/zones/db.example.net";`,
		"// /etc/bind/ unquoted stays",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestSetPathAllowed(t *testing.T) {
	for p, want := range map[string]bool{
		dnsplan.OptionsPath:                    true,
		dnsplan.KeysPath:                       true,
		dnsplan.ZoneDir + "/db.example.net":    true,
		dnsplan.KeyDir + "/Kexample.net.+013":  false,
		dnsplan.ZoneDir + "/../keys/K":         false,
		"/etc/passwd":                          false,
		"/etc/bind":                            false,
		"relative/etc/bind/x":                  false,
		"/var/cache/bind/easydns/db.secondary": false,
	} {
		if got := setPathAllowed(p); got != want {
			t.Errorf("setPathAllowed(%q) = %v", p, got)
		}
	}
	if isZonePath(dnsplan.ZoneDir+"/sub/db.x") || !isZonePath(dnsplan.ZoneDir+"/db.x") {
		t.Error("isZonePath")
	}
}

func TestParseBindOutput(t *testing.T) {
	out := `zone example.net/IN: loaded serial 2026122101
/etc/bind/named.conf.options:14: unknown option 'max-cache-sizes'
zone example.org/IN/internal: NS 'ns1.example.org' has no address records (A or AAAA)
dns_master_load: /var/lib/bind/easydns/zones/db.example.org:9: unknown RR type 'AAA'
zone ./IN: not loaded due to errors.
OK
`
	ps := parseBindOutput("named-checkconf", out, true)
	if len(ps) != 4 {
		t.Fatalf("%d problems: %+v", len(ps), ps)
	}
	if p := ps[0]; p.File != dnsplan.OptionsPath || p.Line != 14 || p.Message != "unknown option 'max-cache-sizes'" || p.Severity != "error" {
		t.Errorf("file line: %+v", p)
	}
	if p := ps[1]; p.Zone != "example.org" || p.View != "internal" || !strings.HasPrefix(p.Message, "NS ") {
		t.Errorf("zone view: %+v", p)
	}
	if p := ps[2]; p.File != dnsplan.ZoneDir+"/db.example.org" || p.Line != 9 {
		t.Errorf("master load: %+v", p)
	}
	if p := ps[3]; p.Zone != "." {
		t.Errorf("root zone: %+v", p)
	}
	if ws := parseBindOutput("named-checkconf", "/etc/bind/named.conf.local:3: warning: something\n", false); len(ws) != 1 || ws[0].Severity != "warning" {
		t.Errorf("warnings: %+v", ws)
	}
}

// fakeBind is a host for bindOps: a temp root, recorded commands, and
// named's state.
type fakeBind struct {
	ops     *bindOps
	cmds    []string
	active  bool
	enabled bool
	// fail makes the next command starting with the prefix fail with the
	// output.
	fail map[string]string
}

const testSecret = "c2VjcmV0LXZhbHVlLW5ldmVyLXNob3duLTEyMzQ1Ng=="

func newFakeBind(t *testing.T) *fakeBind {
	t.Helper()
	root := t.TempDir()
	f := &fakeBind{fail: map[string]string{}}
	f.ops = &bindOps{
		root: root, stageBase: "/run/easydns/stage", prevBase: "/var/lib/easydns-agent/bind-previous",
		run: func(_ context.Context, argv ...string) (string, error) {
			cmd := strings.Join(argv, " ")
			f.cmds = append(f.cmds, cmd)
			for pre, out := range f.fail {
				if strings.HasPrefix(cmd, pre) {
					delete(f.fail, pre) // once
					return out, errors.New("exit status 1")
				}
			}
			return "", nil
		},
		named: func(_ context.Context, action string) error {
			f.cmds = append(f.cmds, "systemctl "+action+" named")
			switch action {
			case "start":
				f.active = true
			case "stop":
				f.active = false
			case "enable":
				f.enabled = true
			case "disable":
				f.enabled = false
			}
			return nil
		},
		namedState: func(context.Context) (bool, bool, string, error) {
			s := "inactive/dead"
			if f.active {
				s = "active/running"
			}
			return f.active, f.enabled, s, nil
		},
		ids:   func(string, string) (int, int, error) { return os.Getuid(), os.Getgid(), nil },
		chown: func(string, int, int) error { return nil },
	}
	// Ubuntu's stock /etc/bind.
	for p, c := range map[string]string{
		"/etc/bind/named.conf":            "include \"/etc/bind/named.conf.options\";\ninclude \"/etc/bind/named.conf.local\";\ninclude \"/etc/bind/named.conf.root-hints\";\n",
		"/etc/bind/named.conf.options":    "options {\n\tdirectory \"/var/cache/bind\";\n};\n",
		"/etc/bind/named.conf.local":      "// stock\n",
		"/etc/bind/named.conf.root-hints": "// stock hints\n",
	} {
		if err := writeNew(root+p, []byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fakeBind) read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(f.ops.root + p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fakeBind) commands() string {
	s := strings.Join(f.cmds, "\n")
	f.cmds = nil
	return s
}

// testSet is a rendered set: options, keys (a placeholder), local and a
// zone.
func testSet(options, zone string, serial uint32, changed bool) agentapi.BindStageRequest {
	return agentapi.BindStageRequest{
		Files: []agentapi.BindFile{
			{Path: dnsplan.OptionsPath, Content: options},
			{Path: dnsplan.KeysPath, Content: "key \"xfr\" {\n\talgorithm hmac-sha256;\n\tsecret \"«secret:tsig.xfr»\";\n};\n", Mode: 0o640},
			{Path: dnsplan.LocalPath, Content: "zone \"example.net\" {\n\ttype primary;\n\tfile \"" + dnsplan.ZoneDir + "/db.example.net\";\n};\n"},
			{Path: dnsplan.ZoneDir + "/db.example.net", Content: zone},
		},
		Zones:   []agentapi.BindZone{{Zone: "example.net", Path: dnsplan.ZoneDir + "/db.example.net", Serial: serial, Changed: changed}},
		Secrets: map[string]string{"tsig.xfr": testSecret},
	}
}

func noSecret(t *testing.T, what string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), testSecret) {
		t.Errorf("%s holds the secret: %s", what, b)
	}
}

func TestBindDeployCycle(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	opts := "options {\n\tdirectory \"/var/cache/bind\";\n\tinclude \"/etc/bind/easydns/keys.conf\";\n};\n"
	zone1 := "$TTL 3600\nexample.net. 3600 IN SOA ns1.example.net. hostmaster.example.net. 2026122101 3600 900 1209600 300\n"

	// The first deployment: everything is new; named starts.
	st, err := f.ops.Stage(testSet(opts, zone1, 2026122101, true))
	if err != nil {
		t.Fatal(err)
	}
	noSecret(t, "stage", st)
	if len(st.Changed) != 4 {
		t.Errorf("changed %v", st.Changed)
	}
	tree := f.ops.stageDir(st.ID) + "/root"
	if c, _ := os.ReadFile(tree + dnsplan.OptionsPath); !strings.Contains(string(c), `"`+tree+`/etc/bind/easydns/keys.conf"`) {
		t.Errorf("staged options not rewritten:\n%s", c)
	}
	if c, _ := os.ReadFile(tree + "/etc/bind/named.conf"); !strings.Contains(string(c), `"`+tree+`/etc/bind/named.conf.local"`) {
		t.Errorf("stock named.conf not rewritten:\n%s", c)
	}
	if _, err := f.ops.Apply(ctx, st.ID); err == nil {
		t.Fatal("applied a set that was not validated")
	}
	v, err := f.ops.Validate(ctx, st.ID)
	if err != nil || !v.OK {
		t.Fatalf("validate: %+v %v", v, err)
	}
	if cmds := f.commands(); !strings.Contains(cmds, "named-checkconf -z "+tree+"/etc/bind/named.conf") ||
		!strings.Contains(cmds, "named-checkzone example.net "+tree+dnsplan.ZoneDir+"/db.example.net") {
		t.Errorf("checks run:\n%s", cmds)
	}
	res, err := f.ops.Apply(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	noSecret(t, "apply", res)
	if res.Reload != "start" || !res.Started || len(res.Written) != 4 {
		t.Errorf("first apply: %+v", res)
	}
	if got := f.commands(); got != "systemctl enable named\nsystemctl start named" {
		t.Errorf("first apply commands:\n%s", got)
	}
	if k := f.read(t, dnsplan.KeysPath); !strings.Contains(k, testSecret) {
		t.Error("keys.conf was written without its secret")
	}
	if fi, _ := os.Stat(f.ops.root + dnsplan.KeysPath); fi.Mode().Perm() != 0o640 {
		t.Errorf("keys.conf mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(f.ops.root + dnsplan.KeyDir); fi == nil || fi.Mode().Perm() != 0o750 {
		t.Errorf("key directory %v", fi)
	}
	if _, err := f.ops.Apply(ctx, st.ID); err == nil {
		t.Error("applied twice")
	}
	first := st.ID

	// A record change: only that zone reloads.
	zone2 := strings.Replace(zone1, "2026122101", "2026122102", 1) + "www.example.net. 3600 IN A 192.0.2.80\n"
	st, err = f.ops.Stage(testSet(opts, zone2, 2026122102, true))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Changed, []string{dnsplan.ZoneDir + "/db.example.net"}) {
		t.Errorf("changed %v", st.Changed)
	}
	if _, err := f.ops.Validate(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	f.commands()
	res, err = f.ops.Apply(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reload != "zones" || res.Unchanged != 3 {
		t.Errorf("zone apply: %+v", res)
	}
	if got := f.commands(); got != "rndc reload example.net" {
		t.Errorf("zone apply commands:\n%s", got)
	}
	second := st.ID

	// An options change: a full reload.
	st, err = f.ops.Stage(testSet(strings.Replace(opts, "};", "\tnotify no;\n};", 1), zone2, 2026122102, false))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ops.Validate(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	f.commands()
	if res, err = f.ops.Apply(ctx, st.ID); err != nil || res.Reload != "full" {
		t.Fatalf("options apply: %+v %v", res, err)
	}
	if got := f.commands(); got != "rndc reload" {
		t.Errorf("options apply commands:\n%s", got)
	}
	// Restore: the options as they were, reloaded.
	rr, err := f.ops.Restore(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rr.Restored, []string{dnsplan.OptionsPath}) || f.read(t, dnsplan.OptionsPath) != opts {
		t.Errorf("restore: %+v", rr)
	}
	if got := f.commands(); got != "rndc reload" {
		t.Errorf("restore commands:\n%s", got)
	}

	// Restoring the first deployment stops and disables named again and
	// removes the files it created.
	if err := f.ops.Discard(second); err != nil {
		t.Fatal(err)
	}
	rr, err = f.ops.Restore(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if !rr.Stopped || f.active || f.enabled {
		t.Errorf("first restore: %+v active=%v enabled=%v", rr, f.active, f.enabled)
	}
	if _, err := os.Stat(f.ops.root + dnsplan.KeysPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("keys.conf left behind: %v", err)
	}
	if f.read(t, dnsplan.OptionsPath) != "options {\n\tdirectory \"/var/cache/bind\";\n};\n" {
		t.Error("stock options not restored")
	}
}

func TestBindValidateRefusesAndRedacts(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	st, err := f.ops.Stage(testSet("options { max-cache-size lots; };\n", "$TTL 1\n", 1, true))
	if err != nil {
		t.Fatal(err)
	}
	tree := f.ops.stageDir(st.ID) + "/root"
	f.fail["named-checkconf"] = tree + dnsplan.OptionsPath + ":1: expected size near 'lots'\n" +
		tree + dnsplan.KeysPath + ":3: bad secret '" + testSecret + "'\n"
	f.fail["named-checkzone"] = "zone example.net/IN: has 0 SOA records\nzone example.net/IN: not loaded due to errors.\n"
	v, err := f.ops.Validate(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	noSecret(t, "validation", v)
	if v.OK || len(v.Problems) != 4 {
		t.Fatalf("validation: %+v", v)
	}
	for _, p := range v.Problems {
		if strings.Contains(p.File+p.Message, "/run/easydns") {
			t.Errorf("stage path leaked: %+v", p)
		}
	}
	if p := v.Problems[0]; p.File != dnsplan.OptionsPath || p.Line != 1 || p.Tool != "named-checkconf" {
		t.Errorf("first problem: %+v", p)
	}
	if p := v.Problems[1]; !strings.Contains(p.Message, "«secret:tsig.xfr»") {
		t.Errorf("secret not replaced by its placeholder: %+v", p)
	}
	if p := v.Problems[2]; p.Zone != "example.net" || p.File != dnsplan.ZoneDir+"/db.example.net" {
		t.Errorf("zone problem: %+v", p)
	}
	for _, c := range v.Checks {
		if strings.Contains(c.Command, "/run/easydns") {
			t.Errorf("stage path in command: %s", c.Command)
		}
	}
	if _, err := f.ops.Apply(ctx, st.ID); err == nil {
		t.Fatal("applied a set BIND refused")
	}
	if _, err := os.Stat(f.ops.root + dnsplan.KeysPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused set wrote files")
	}
	if f.read(t, dnsplan.OptionsPath) != "options {\n\tdirectory \"/var/cache/bind\";\n};\n" {
		t.Error("a refused set changed the live options")
	}
}

func TestBindApplyFailurePutsBack(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	f.active, f.enabled = true, true
	st, err := f.ops.Stage(testSet("options { notify no; };\n", "$TTL 1\n", 1, true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ops.Validate(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	f.fail["rndc reload"] = "rndc: 'reload' failed: failure\n"
	if _, err := f.ops.Apply(ctx, st.ID); err == nil || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("apply: %v", err)
	}
	if f.read(t, dnsplan.OptionsPath) != "options {\n\tdirectory \"/var/cache/bind\";\n};\n" {
		t.Error("the options were not put back")
	}
	if _, err := os.Stat(f.ops.root + dnsplan.ZoneDir + "/db.example.net"); !errors.Is(err, os.ErrNotExist) {
		t.Error("a new zone file was left behind")
	}
}

func TestBindStageRefusesPaths(t *testing.T) {
	f := newFakeBind(t)
	for _, req := range []agentapi.BindStageRequest{
		{Files: []agentapi.BindFile{{Path: "/etc/shadow", Content: "x"}}},
		{Files: []agentapi.BindFile{{Path: dnsplan.KeyDir + "/Kx.private", Content: "x"}}},
		{Remove: []string{dnsplan.OptionsPath}},
		{Files: []agentapi.BindFile{{Path: dnsplan.OptionsPath}}, Zones: []agentapi.BindZone{{Zone: "-x", Path: dnsplan.ZoneDir + "/db.x"}}},
	} {
		if _, err := f.ops.Stage(req); err == nil {
			t.Errorf("staged %+v", req)
		}
	}
}

func TestBindVerify(t *testing.T) {
	ctx := context.Background()
	f := newFakeBind(t)
	f.active = true
	aa, _ := os.ReadFile("testdata/dig/aa.yaml")
	f.ops.run = func(_ context.Context, argv ...string) (string, error) {
		switch argv[0] {
		case "rndc":
			return "name: example.net\ntype: primary\nserial: 2026122102\n", nil
		case "dig":
			return string(aa), nil
		}
		return "", errors.New("unexpected")
	}
	req := agentapi.BindVerifyRequest{Listeners: []agentapi.BindListener{{Address: "192.0.2.53"}, {Address: "2001:db8::53", Port: 5353}},
		Zones: []agentapi.BindZone{{Zone: "example.net", Serial: 2026122102}}, WaitSec: 1}
	v, err := f.ops.Verify(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !v.OK || len(v.Checks) != 3 || v.Checks[2].Via != "2001:db8::53#5353" {
		t.Errorf("verify: %+v", v)
	}
	req.Zones[0].Serial = 2026122103
	v, _ = f.ops.Verify(ctx, req)
	if v.OK || len(v.Problems) != 3 {
		t.Errorf("wrong serial accepted: %+v", v)
	}
	f.active = false
	if v, _ := f.ops.Verify(ctx, req); v.OK || v.NamedActive {
		t.Errorf("stopped named accepted: %+v", v)
	}
	if _, err := f.ops.Verify(ctx, agentapi.BindVerifyRequest{Listeners: []agentapi.BindListener{{Address: "-p 1"}}}); err == nil {
		t.Error("bad listener accepted")
	}
}
