package dnsplan

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

// goldenSet is everything a case renders, keyed by path under the case dir:
// the files (without the leading "/"), the zone files' serials, the plan.
func goldenSet(t *testing.T, p Plan, n Node) map[string]string {
	t.Helper()
	out, err := Render(p, RenderInput{Secrets: testSecrets, Now: fixedNow, Node: n})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	set := map[string]string{}
	var index strings.Builder
	paths := make([]string, 0, len(out.Files))
	for path := range out.Files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		set[strings.TrimPrefix(path, "/")] = out.Files[path]
		fmt.Fprintf(&index, "%s %04o secret=%v\n", path, FileMode(path), IsSecretFile(path))
	}
	set["_files.txt"] = index.String()
	var zs strings.Builder
	for _, z := range out.Zones {
		fmt.Fprintf(&zs, "%s view=%q serial=%d changed=%v %s\n", z.Path, z.View, z.Serial, z.Changed, z.Hash)
	}
	for _, z := range out.Secondaries {
		fmt.Fprintf(&zs, "%s view=%q secondary of the active\n", z.Path, z.View)
	}
	set["_zones.txt"] = zs.String()
	if n.Paired() {
		j, err := json.MarshalIndent(n, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		set["_node.json"] = string(j) + "\n"
	}
	j, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	set["_plan.json"] = string(j) + "\n"
	return set
}

func TestGolden(t *testing.T) {
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			p := c.make()
			if ps := ValidateNode(p, testCatalog, c.node); len(ps) > 0 {
				t.Fatalf("fixture has problems: %+v", ps)
			}
			got := goldenSet(t, p, c.node)
			dir := filepath.Join("testdata", "golden", c.name)
			if *update {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				for path, content := range got {
					fp := filepath.Join(dir, filepath.FromSlash(path))
					if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(fp, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			seen := map[string]bool{}
			err := filepath.WalkDir(dir, func(fp string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(dir, fp)
				rel = filepath.ToSlash(rel)
				seen[rel] = true
				want, err := os.ReadFile(fp)
				if err != nil {
					return err
				}
				g, ok := got[rel]
				switch {
				case !ok:
					t.Errorf("%s: no longer rendered", rel)
				case g != string(want):
					t.Errorf("%s differs from the golden file (run go test -update):\n%s", rel, firstDiff(string(want), g))
				}
				return nil
			})
			if err != nil {
				t.Fatalf("reading %s: %v (run go test -update)", dir, err)
			}
			for rel := range got {
				if !seen[rel] {
					t.Errorf("%s: rendered but has no golden file (run go test -update)", rel)
				}
			}
		})
	}
}

// TestGoldenPlansRoundTrip proves every fixture survives its JSON document
// form unchanged (the plan is stored as a versioned JSON document).
func TestGoldenPlansRoundTrip(t *testing.T) {
	for _, c := range goldenCases {
		p := c.make()
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var back Plan
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		b2, _ := json.Marshal(back)
		if string(b) != string(b2) {
			t.Errorf("%s: the JSON form changes on a round trip", c.name)
		}
	}
}

// firstDiff shows the first differing line.
func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return fmt.Sprintf("line %d:\n  want %q\n  got  %q", i+1, a, b)
		}
	}
	return "(no difference)"
}
