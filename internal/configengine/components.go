package configengine

import (
	"path"
	"slices"
	"strings"
)

// Component is a managed component: a set of config files, the units
// that use them, and how changes are validated and applied.
type Component struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Group string `json:"group"` // dns | host
	// Root is a directory whose files are managed (walked recursively).
	Root string `json:"root,omitempty"`
	// Include narrows Root to the files matching one of these patterns
	// (path.Match, relative to Root); empty manages every file under Root.
	Include []string `json:"-"`
	// Exclude removes files from Root (path.Match patterns relative to
	// Root): files the component never shows, such as files of secrets
	// only.
	Exclude []string `json:"-"`
	// Files are additional managed files (absolute paths).
	Files []string `json:"files,omitempty"`
	// Units are restarted or reloaded after a change, in this order.
	Units []string `json:"units"`
	// Apply is "restart", "reload" or "none".
	Apply string `json:"apply"`
	// Disruptive explains what a restart interrupts (shown in review).
	Disruptive string `json:"disruptive,omitempty"`
	// Validator is the native validator ("yaml", "chrony", ...), run on
	// Entry (relative to Root) with the draft overlaid.
	Validator     string   `json:"validator,omitempty"`
	Entry         string   `json:"entry,omitempty"`
	ValidatorArgs []string `json:"-"`
	// SecretKeys are keys whose values are always secrets in this
	// component's files, whatever their names (lower case; the setting's
	// own name, not its section). The settings catalog's secret settings
	// count too; any other key is judged by its name (internal/secretkey).
	SecretKeys []string `json:"-"`
	// Followers are services of other components that read one of this
	// component's files: an apply or rollback that changes the file
	// restarts them after Units, and its review says so.
	Followers []Follower `json:"-"`
}

// includes reports whether rel, a path relative to Root, is one of c's
// files: any file under Root, unless Include narrows them or Exclude
// removes them.
func (c Component) includes(rel string) bool {
	for _, p := range c.Exclude {
		if ok, _ := path.Match(p, rel); ok {
			return false
		}
	}
	if len(c.Include) == 0 {
		return true
	}
	for _, p := range c.Include {
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
	}
	return false
}

// Follower is a service of another component that reads one of a
// component's files.
type Follower struct {
	Path string
	Unit string
	// Why says what its restart does, for the review.
	Why string
}

// followers returns the units that follow the changed paths, each once and
// none of c's own, and why they restart.
func (c Component) followers(paths []string) (units []string, why string) {
	var whys []string
	for _, f := range c.Followers {
		if !slices.Contains(paths, f.Path) || slices.Contains(c.Units, f.Unit) {
			continue
		}
		if !slices.Contains(units, f.Unit) {
			units = append(units, f.Unit)
		}
		if f.Why != "" && !slices.Contains(whys, f.Why) {
			whys = append(whys, f.Why)
		}
	}
	return units, strings.Join(whys, " ")
}

// withFollowers is c as a change of paths applies it: the followers of the
// changed paths restart after c's own units, and Disruptive says why.
func (c Component) withFollowers(paths []string) Component {
	units, why := c.followers(paths)
	if len(units) == 0 {
		return c
	}
	c.Units = append(slices.Clone(c.Units), units...)
	if c.Apply != "restart" && c.Apply != "reload" {
		c.Apply = "restart"
	}
	c.Disruptive = strings.TrimSpace(c.Disruptive + " " + why)
	return c
}

// DefaultComponents are the files EasyDNS manages: BIND (the product),
// host time and monitoring.
func DefaultComponents() []Component {
	return []Component{
		// BIND: the whole /etc/bind directory, the stock files included
		// (named.conf, named.conf.options, named.conf.local,
		// named.conf.default-zones, the root hints and the default zones,
		// keys and zones EasyDNS writes). TSIG secrets are masked wherever
		// they appear ("secret"). The DNS plan's TSIG keys file
		// (easydns/keys.conf) is not one of its files: it holds secrets
		// only, the DNS deployment writes it from the secret store, and its
		// content is never shown (the agent refuses to read it).
		{
			Name: "dns", Title: "DNS (BIND)", Group: "dns",
			Root:    "/etc/bind",
			Exclude: []string{"easydns/keys.conf"},
			Units:   []string{"named.service"}, Apply: "reload",
			Disruptive: "BIND reloads its configuration and zones; queries continue to be answered.",
			Validator:  "named-checkconf", Entry: "named.conf",
			SecretKeys: []string{"secret"},
		},
		// Host time: chrony.conf and the conf.d and sources.d files it
		// includes, Ubuntu's (ubuntu-nts.conf, ubuntu-ntp-pools.sources) and
		// EasyDNS's (easydns.conf and easydns.sources, which the time
		// settings page writes). The key file, the NTS certificates and the
		// READMEs are not settings.
		{
			Name: "chrony", Title: "Chrony", Group: "host",
			Root:    "/etc/chrony",
			Include: []string{"chrony.conf", "conf.d/*.conf", "sources.d/*.sources"},
			Units:   []string{"chrony.service"}, Apply: "restart",
			Disruptive: "chrony restarts and re-synchronises the clock; DNS service is not affected.",
			Validator:  "chrony", Entry: "chrony.conf",
		},
		// Monitoring (packaging/observability): Prometheus's configuration
		// and the exporters' options, checked with promtool. The scrape-target
		// lists in /etc/prometheus belong to the deployments that write them.
		{
			Name: "prometheus", Title: "Prometheus", Group: "host",
			Root:    "/etc/prometheus",
			Include: []string{"prometheus.yml"},
			Files:   []string{"/etc/default/prometheus", "/etc/default/prometheus-node-exporter", "/etc/default/prometheus-bind-exporter"},
			Units:   []string{"prometheus-node-exporter.service", "prometheus-bind-exporter.service", "prometheus.service"}, Apply: "restart",
			Disruptive: "Prometheus restarts: the dashboards show a gap of a few seconds; DNS service is not affected.",
			Validator:  "promtool", Entry: "prometheus.yml",
		},
		// Grafana, served at /grafana/ behind the EasyDNS session.
		{
			Name: "grafana", Title: "Grafana", Group: "host",
			Files: []string{"/etc/grafana/grafana.ini"},
			Units: []string{"grafana-server.service"}, Apply: "restart",
			Disruptive: "Grafana restarts: open dashboards reload; DNS service is not affected.",
		},
	}
}
