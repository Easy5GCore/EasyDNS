// Package diagenv tells the shared diagnostics package (EasyCore-HA diag) what EasyDNS is: its
// units, configuration files, secrets and state. The agent (root) registers the diag kinds from
// it and the API builds the Manager from the same Config.
package diagenv

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyCore-HA/diag"

	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/version"
)

// Units are the units whose journal and status the diagnostics may read.
var Units = []string{
	"easydns-api.service", "easydns-agent.service", "easydns-ha.service", "easydns-ha-render.service", "easydns-firewall.service",
	"easydns-net-guard.service",
	"named.service", "bind9.service", "mariadb.service", "chrony.service", "frr.service", "nftables.service",
	"systemd-networkd.service", "systemd-resolved.service", "systemd-sysctl.service",
	"prometheus.service", "prometheus-node-exporter.service", "prometheus-bind-exporter.service",
	"prometheus-frr-exporter.service", "grafana-server.service",
}

// Rules are the product's own redaction rules, added to the shared ones: BIND key blocks (TSIG, rndc)
// and the encryption key's credential are not configuration, but a bundle must not leak them.
var Rules = []diag.Rule{
	// secret "base64";  (TSIG and rndc key blocks)
	{Pattern: regexp.MustCompile(`(?i)(\bsecret\s+)"[^"]*"`), Replace: `${1}"` + diag.Mask + `"`},
	// rndc-key and TSIG secrets given as key=value or in YAML
	{Pattern: regexp.MustCompile(`(?i)(\b(?:tsig[-_ ]?secret|rndc[-_ ]?secret|kek)\b["']?\s*[:=]\s*)\S+`), Replace: "${1}" + diag.Mask},
	// a TSIG key given on a command line: -y hmac-sha256:name:secret
	{Pattern: regexp.MustCompile(`(-y\s+[A-Za-z0-9-]+:[^:\s]+:)\S+`), Replace: "${1}" + diag.Mask},
}

// Redactor is the product's redactor.
var Redactor diag.Redactor = diag.NewRedactor("easydns", Rules...)

// Files are the configuration files of a bundle. The key files (/etc/bind/easydns/keys.conf, the
// DNSSEC keys under /var/lib/bind/easydns/keys, *.key) are never listed; a key block that sits in
// another file is masked by Rules.
func Files() []diag.FileSpec {
	return []diag.FileSpec{
		{Path: "/etc/easydns/easydns.yaml"}, {Path: "/etc/easydns/node.yaml"}, {Path: "/etc/easydns/*.yaml"},
		{Path: "/etc/easydns/firewall.nft"},
		{Path: "/etc/bind/named.conf"}, {Path: "/etc/bind/named.conf.local"}, {Path: "/etc/bind/named.conf.options"},
		{Path: "/etc/bind/easydns/policies.conf"},
		{Path: "/var/lib/bind/easydns/zones/*"},
		{Path: "/etc/frr/frr.conf"}, {Path: "/etc/frr/daemons"}, {Path: "/etc/chrony/chrony.conf"},
		{Path: "/etc/systemd/network/*.network"}, {Path: "/etc/systemd/network/*.netdev"},
		{Path: "/etc/sysctl.d/*easydns*.conf"}, {Path: "/run/easydns/ha/*"},
		{Path: "/etc/systemd/system/easydns*.service.d/*.conf"}, {Path: "/etc/systemd/system/named.service.d/*.conf"},
	}
}

// New is the Config for a node.
func New(cfg appconfig.Config, gid int) *diag.Config {
	state := cfg.StateDir
	if state == "" {
		state = "/var/lib/easydns"
	}
	return &diag.Config{
		Product: "easydns", JobsDir: filepath.Join(state, "hostjobs"), Dir: filepath.Join(state, "diag"), GID: gid,
		Units: Units, Packages: []string{"bind9", "frr", "mariadb-server", "chrony"},
		Versions: func(ctx context.Context) map[string]string {
			v := map[string]string{"easydns": version.Version, "commit": version.Commit}
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(ctx, "/usr/bin/easydns-agent", "-version").Output(); err == nil {
				v["agent"] = strings.TrimSpace(string(out))
			}
			return v
		},
		Files: Files(), DiskPaths: []string{state, "/var/lib/bind", "/var/log"}, Redactor: Redactor,
	}
}
