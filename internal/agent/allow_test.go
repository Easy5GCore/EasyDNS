package agent

import "testing"

func TestAllowList(t *testing.T) {
	for _, p := range []string{
		"/etc/bind/named.conf",
		"/etc/bind/named.conf.options",
		"/etc/bind/zones/db.example.net",
		"/etc/easydns/easydns.yaml",
		"/etc/chrony/chrony.conf",
		"/etc/hosts",
		"/etc/sysctl.d/90-easydns.conf",
		"/etc/systemd/network/05-easydns-edns0.netdev",
		"/etc/systemd/network/05-easydns-dummy-dns.netdev",
		"/etc/systemd/network/05-easydns-dummy-dns.network",
		"/etc/systemd/system/easydns-firewall.service",
		"/etc/systemd/system/named.service.d/override.conf",
		"/etc/default/prometheus-frr-exporter",
		"/etc/prometheus/easydns-frr-targets.json",
		// The monitoring stack is the appliance's too.
		"/etc/prometheus/prometheus.yml",
		"/etc/default/prometheus",
		"/etc/default/prometheus-bind-exporter",
		"/etc/grafana/grafana.ini",
	} {
		if !pathAllowed(p) {
			t.Errorf("%s not allowed", p)
		}
	}
	for _, p := range []string{
		"/etc/bind",
		"/etc/sysctl.d/99-other.conf",
		"/etc/systemd/system/ssh.service",
		"/etc/systemd/system/chrony.service.d/override.conf",
		"/etc/systemd/system/easydnsx.service",
		"/etc/systemd/resolved.conf.d/x.conf",
		"/etc/default/grub",
		"/etc/grafana/provisioning/datasources/x.yaml",
		"/etc/shadow",
		"/var/lib/mysql/ibdata1",
	} {
		if pathAllowed(p) {
			t.Errorf("%s allowed", p)
		}
	}
	if _, err := checkDir("/etc/bind"); err != nil {
		t.Errorf("checkDir /etc/bind: %v", err)
	}
	for _, u := range []string{"named.service", "bind9.service", "mariadb.service", "frr.service",
		"easydns-api.service", "systemd-networkd.service", "systemd-resolved.service", "nftables.service", "chrony.service",
		"prometheus.service", "prometheus-node-exporter.service", "prometheus-bind-exporter.service", "grafana-server.service"} {
		if !unitAllowed(u) {
			t.Errorf("unit %s not allowed", u)
		}
	}
	for _, u := range []string{"ssh.service", "named.socket", "mariadb@x.timer", "../named.service", "easydnsx.service"} {
		if unitAllowed(u) {
			t.Errorf("unit %s allowed", u)
		}
	}
}
