package telecom

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// BIND accepts what the merge makes: the golden core's records, with its
// per-appliance view, rendered and checked with named-checkconf -z and
// named-checkzone (on the dev VM: the workstation has no BIND tools).
func TestBINDAcceptsMergedPlan(t *testing.T) {
	for _, tool := range []string{"named-checkconf", "named-checkzone"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed: BIND-backed checks run on the dev VM", tool)
		}
	}
	pl := basePlan()
	r := Merge(pl, []Desired{Generate(KindCore, "core1.example.net", load(t, fixtureL3), AuthAddress(pl))})
	if len(r.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", r.Conflicts)
	}
	out, err := dnsplan.Render(r.Plan, dnsplan.RenderInput{Now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	for _, d := range dnsplan.Directories {
		if err := os.MkdirAll(stage+d.Path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{"/etc/bind/named.conf": "include \"/etc/bind/named.conf.options\";\ninclude \"/etc/bind/named.conf.local\";\ninclude \"/etc/bind/named.conf.root-hints\";\n"}
	for p, c := range out.Files {
		files[p] = c
	}
	for p, c := range files {
		for _, root := range []string{"/etc/bind", "/var/lib/bind", "/var/cache/bind"} {
			c = strings.ReplaceAll(c, `"`+root+`/`, `"`+stage+root+`/`)
			c = strings.ReplaceAll(c, `"`+root+`"`, `"`+stage+root+`"`)
		}
		if err := os.MkdirAll(filepath.Dir(stage+p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(stage+p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if o, err := exec.Command("named-checkconf", "-z", stage+"/etc/bind/named.conf").CombinedOutput(); err != nil {
		t.Fatalf("named-checkconf -z: %v\n%s", err, o)
	}
	views := map[string]bool{}
	for _, zf := range out.Zones {
		views[zf.View] = true
		if o, err := exec.Command("named-checkzone", zf.Zone, stage+zf.Path).CombinedOutput(); err != nil {
			t.Errorf("named-checkzone %s (%s): %v\n%s", zf.Zone, zf.View, err, o)
		}
	}
	if len(views) != 2 {
		t.Errorf("zone files in views %v, want the appliance's and the default", views)
	}
	t.Logf("%d zone files in %d views", len(out.Zones), len(views))
}
