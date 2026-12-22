package dnsplan

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// BIND-backed checks: every golden plan's rendering is staged in a temp
// tree mirroring /etc/bind, /var/lib/bind and /var/cache/bind (absolute
// paths rewritten, as the agent's stage does) and must pass
// named-checkconf -z and named-checkzone; named-compilezone -s full output
// of each zone must read back through ParseCanonical into the plan's sets.
// The tests skip where BIND's tools are absent: BIND is never installed on
// the workstation, they run on the dev VM (go test -c, copy, run).

func needBIND(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"named-checkconf", "named-checkzone", "named-compilezone"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed: BIND-backed checks run on the dev VM", tool)
		}
	}
}

// stockNamedConf is Ubuntu's named.conf without its comments.
const stockNamedConf = `include "/etc/bind/named.conf.options";
include "/etc/bind/named.conf.local";
include "/etc/bind/named.conf.root-hints";
`

var stageRoots = []string{"/etc/bind", "/var/lib/bind", "/var/cache/bind"}

// rewritePaths points quoted absolute paths under the BIND roots at the
// stage.
func rewritePaths(s, stage string) string {
	for _, r := range stageRoots {
		s = strings.ReplaceAll(s, `"`+r+`/`, `"`+stage+r+`/`)
		s = strings.ReplaceAll(s, `"`+r+`"`, `"`+stage+r+`"`)
	}
	return s
}

// stageOutput writes a rendering (plus Ubuntu's named.conf) into a temp
// tree and returns its root.
func stageOutput(t *testing.T, out *Output) string {
	t.Helper()
	stage := t.TempDir()
	for _, d := range Directories {
		if err := os.MkdirAll(stage+d.Path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{"/etc/bind/named.conf": stockNamedConf}
	for p, c := range out.Files {
		files[p] = c
	}
	for p, c := range files {
		fp := stage + p
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fp, []byte(rewritePaths(c, stage)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return stage
}

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
}

// logWarnings logs what a BIND tool said beyond its "loaded serial" and
// "OK" lines (seen with -v).
func logWarnings(t *testing.T, what, out string) {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && l != "OK" && !strings.Contains(l, ": loaded serial ") {
			t.Logf("%s: %s", what, l)
		}
	}
}

func TestBINDAcceptsGoldenPlans(t *testing.T) {
	needBIND(t)
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			p := c.make()
			out, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: c.node})
			if err != nil {
				t.Fatal(err)
			}
			lp := localize(p, c.node)
			stage := stageOutput(t, out)
			o, err := run("named-checkconf", "-z", stage+"/etc/bind/named.conf")
			if err != nil {
				t.Fatalf("named-checkconf -z: %v\n%s", err, o)
			}
			logWarnings(t, "named-checkconf -z", o)
			for _, zf := range out.Zones {
				file := stage + zf.Path
				o, err := run("named-checkzone", zf.Zone, file)
				if err != nil {
					t.Errorf("named-checkzone %s: %v\n%s", zf.Path, err, o)
					continue
				}
				logWarnings(t, "named-checkzone "+zf.Zone, o)
				o, err = output("named-compilezone", "-s", "full", "-o", "-", zf.Zone, file)
				if err != nil {
					t.Errorf("named-compilezone %s: %v", zf.Path, err)
					continue
				}
				got, err := ParseCanonical(zf.Zone, o)
				if err != nil {
					t.Errorf("ParseCanonical(named-compilezone %s): %v", zf.Path, err)
					continue
				}
				compareSets(t, c.name+" "+zf.Path, findZone(&lp, zf.Zone, zf.View), zf.View, got, zf.Serial)
			}
		})
	}
}

// TestBINDCatchesWhatValidateMisses: plans the pure validation passes
// (their Extra values are BIND syntax it does not parse) and BIND refuses.
// This is why nothing is deployed before named-checkconf -z accepts it.
func TestBINDCatchesWhatValidateMisses(t *testing.T) {
	needBIND(t)
	cases := []struct {
		name   string
		mutate func(p *Plan)
	}{
		{"size option with a word", func(p *Plan) { p.Server.Extra = []Option{{Name: "max-cache-size", Value: "lots"}} }},
		{"server statement with an unknown key", func(p *Plan) {
			p.Server.Statements = []Option{{Name: "server", Value: `192.0.2.1 { keys "no-such-key"; }`}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := minimalPlan()
			c.mutate(&p)
			if ps := Validate(p, testCatalog); HasErrors(ps) {
				t.Fatalf("the pure validation now catches it (move the case to TestValidate): %+v", ps)
			}
			out, err := Render(p, RenderInput{Now: fixedNow})
			if err != nil {
				t.Fatal(err)
			}
			stage := stageOutput(t, out)
			if o, err := run("named-checkconf", "-z", stage+"/etc/bind/named.conf"); err == nil {
				t.Fatalf("named-checkconf accepted it:\n%s", o)
			} else {
				t.Logf("named-checkconf refuses it: %s", strings.TrimSpace(o))
			}
		})
	}
}
