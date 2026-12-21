package catalog

import (
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/cfgformat"
)

func mustDefault(t *testing.T) *Catalog {
	t.Helper()
	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHostCatalogs(t *testing.T) {
	c := mustDefault(t)
	for _, tc := range []struct{ project, component, key, want string }{
		{Chrony, "chrony", "chrony:server#1", "chrony:server"},
		{Chrony, "chrony", "chrony:makestep", "chrony:makestep"},
		{Bind, "dns", "bind:options.recursion", "bind:options.recursion"},
		{Bind, "dns", "bind:zone.file#3", "bind:zone.file"},
		{Prometheus, "prometheus", "yaml:scrape_configs[2].static_configs[0].targets[1]", "yaml:scrape_configs[].static_configs[].targets"},
		{Prometheus, "prometheus", "yaml:scrape_configs[0].static_configs[0].labels.site", "yaml:scrape_configs[].static_configs[].labels.*"},
		{Prometheus, "prometheus", "yaml:global.scrape_interval", "yaml:global.scrape_interval"},
		{Prometheus, "prometheus", "env:ARGS", "env:ARGS"},
		{NodeExporter, "prometheus", "env:ARGS", "env:ARGS"},
		{BindExporter, "prometheus", "env:ARGS", "env:ARGS"},
		{Grafana, "grafana", "ini:server.http_port", "ini:server.http_port"},
		{Grafana, "grafana", "ini:auth.anonymous.enabled", "ini:auth.anonymous.enabled"},
		{Grafana, "grafana", "ini:.app_mode", "ini:.app_mode"},
	} {
		p := c.Project(tc.project)
		if p == nil {
			t.Fatalf("no %s catalog", tc.project)
		}
		if got := p.Resolve(tc.component, tc.key); got != tc.want {
			t.Errorf("%s: Resolve(%s) = %q, want %q", tc.project, tc.key, got, tc.want)
		}
		if e, _ := p.Lookup(tc.component, tc.key); e.Description == "" {
			t.Errorf("%s: %s has no description", tc.project, tc.key)
		}
	}
	for path, want := range map[string]string{
		"/etc/chrony/sources.d/lab.sources":     Chrony,
		"/etc/bind/named.conf.options":          Bind,
		"/etc/bind/zones/db.example.net":        "",
		"/etc/prometheus/prometheus.yml":        Prometheus,
		"/etc/default/prometheus":               Prometheus,
		"/etc/default/prometheus-node-exporter": NodeExporter,
		"/etc/default/prometheus-bind-exporter": BindExporter,
		"/etc/grafana/grafana.ini":              Grafana,
		"/etc/prometheus/rules/dns.yml":         "",
	} {
		if got := ProjectFor("", path); got != want {
			t.Errorf("ProjectFor(%s) = %q, want %q", path, got, want)
		}
	}
}

func TestMergeListsUnsetPerListItem(t *testing.T) {
	c := mustDefault(t)
	y := cfgformat.YAML{}
	content := "scrape_configs:\n  - job_name: a\n  - job_name: b\n"
	st, err := y.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/etc/prometheus/prometheus.yml"
	fc, _ := c.Merge(MergeInput{Component: "prometheus", Path: path, Entry: path,
		Files: []FileSettings{{Path: path, Settings: st}}})
	if fc == nil {
		t.Fatal("no catalog view")
	}
	got := map[string]UnsetItem{}
	for _, u := range fc.Unset {
		got[u.Key] = u
	}
	for _, k := range []string{"yaml:scrape_configs[0].scrape_interval", "yaml:scrape_configs[1].scrape_interval", "yaml:global.scrape_interval"} {
		u, ok := got[k]
		if !ok {
			t.Errorf("%s not listed as unset", k)
			continue
		}
		if strings.Contains(k, "[") && u.Doc != YAMLPattern(k) {
			t.Errorf("%s: doc = %q", k, u.Doc)
		}
	}
	if _, ok := got["yaml:scrape_configs[0].job_name"]; ok {
		t.Error("a set key is listed as unset")
	}
}

func TestJSONSchema(t *testing.T) {
	p := mustDefault(t).Project(Prometheus)
	s := p.JSONSchema("prometheus")
	props, _ := s["properties"].(map[string]any)
	global, _ := props["global"].(map[string]any)
	if global == nil {
		t.Fatalf("no global property: %v", keysOf(props))
	}
	if _, ok := props["scrape_configs"]; !ok {
		t.Error("no scrape_configs section")
	}
	gp, _ := global["properties"].(map[string]any)
	si, _ := gp["scrape_interval"].(map[string]any)
	if si == nil || si["description"] == nil && si["markdownDescription"] == nil {
		t.Errorf("global.scrape_interval undocumented: %v", si)
	}
}

func keysOf(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestMergeHostFormats(t *testing.T) {
	c := mustDefault(t)
	unset := func(component, path string, f cfgformat.Format, content string) map[string]UnsetItem {
		t.Helper()
		st, err := f.Parse(content)
		if err != nil {
			t.Fatal(err)
		}
		fc, out := c.Merge(MergeInput{Component: component, Path: path, Files: []FileSettings{{Path: path, Settings: st}}})
		if fc == nil {
			t.Fatalf("%s: no catalog view", path)
		}
		for _, s := range out {
			if s.Doc == "" {
				t.Errorf("%s: %s has no catalog entry", path, s.Key)
			}
		}
		m := map[string]UnsetItem{}
		for _, u := range fc.Unset {
			m[u.Key] = u
		}
		return m
	}
	named := unset("dns", "/etc/bind/named.conf.options", cfgformat.Bind{}, "options {\n\tdirectory \"/var/cache/bind\";\n};\n")
	if !named["bind:options.recursion"].Addable {
		t.Error("bind:options.recursion should be addable")
	}
	for _, k := range []string{"bind:zone.file", "bind:logging.channel", "bind:acl"} {
		if _, ok := named[k]; ok {
			t.Errorf("%s listed for a file without that block", k)
		}
	}
	ch := unset("chrony", "/etc/chrony/chrony.conf", cfgformat.Chrony{}, "pool 2.debian.pool.ntp.org iburst\nrtcsync\n")
	if !ch["chrony:makestep"].Addable {
		t.Error("chrony:makestep should be addable")
	}
}

func TestMergePrometheusConfigAndCommandLine(t *testing.T) {
	// prometheus.yml and /etc/default/prometheus share a catalog: each
	// lists only its own kind of setting.
	c := mustDefault(t)
	yml := "global:\n  scrape_interval: 15s\nscrape_configs:\n  - job_name: node\n    static_configs:\n      - targets: ['127.0.0.1:9100']\n        labels:\n          site: lab\n"
	ys, err := cfgformat.YAML{}.Parse(yml)
	if err != nil {
		t.Fatal(err)
	}
	es, err := cfgformat.Env{}.Parse("ARGS=\"--web.listen-address=127.0.0.1:9090\"\n")
	if err != nil {
		t.Fatal(err)
	}
	files := []FileSettings{{Path: "/etc/prometheus/prometheus.yml", Settings: ys}, {Path: "/etc/default/prometheus", Settings: es}}
	fc, st := c.Merge(MergeInput{Component: "prometheus", Path: "/etc/prometheus/prometheus.yml", Files: files})
	if fc == nil || fc.Project != Prometheus {
		t.Fatalf("catalog view = %+v", fc)
	}
	for _, s := range st {
		if s.Doc == "" {
			t.Errorf("%s has no catalog entry", s.Key)
		}
	}
	for _, u := range fc.Unset {
		if strings.HasPrefix(u.Key, "env:") {
			t.Errorf("prometheus.yml lists %s", u.Key)
		}
	}
	fc, st = c.Merge(MergeInput{Component: "prometheus", Path: "/etc/default/prometheus", Files: files})
	if fc == nil || len(st) != 1 || st[0].Doc != "env:ARGS" {
		t.Fatalf("ARGS not documented: %+v", st)
	}
	if len(fc.Unset) != 0 {
		t.Errorf("/etc/default/prometheus lists %d unset settings, first %s", len(fc.Unset), fc.Unset[0].Key)
	}
}
