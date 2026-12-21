// Package observability connects EasyDNS to the monitoring stack the
// installer sets up (packaging/observability): Prometheus scrapes the host,
// BIND and FRR, and Grafana shows the dashboards. Grafana is reached only through easydns-api,
// which reverse-proxies /grafana/ and signs the user in with Grafana's
// auth.proxy headers, so the app's session is the only login.
package observability

// These values are shared by the installed grafana.ini and provisioning
// files (packaging/observability) and the proxy: they must agree.
const (
	// SubPath is where Grafana is served (root_url and serve_from_sub_path).
	SubPath = "/grafana/"
	// GrafanaSocket is Grafana's listener. A Unix socket, not a TCP port:
	// auth.proxy trusts whoever can reach Grafana, and only members of the
	// grafana group (easydns-api) can open this socket.
	GrafanaSocket = "/run/grafana/grafana.sock"
	// GrafanaOrigin is the origin of Grafana's root_url. The proxy presents
	// it as the Origin and Host of the requests it forwards, so Grafana's
	// CSRF and Live (WebSocket) origin checks see a same-origin request.
	GrafanaOrigin = "http://localhost"
	// GrafanaHost is the host part of GrafanaOrigin.
	GrafanaHost = "localhost"

	// HeaderUser, HeaderName and HeaderRole are the auth.proxy headers.
	HeaderUser = "X-WEBAUTH-USER"
	HeaderName = "X-WEBAUTH-NAME"
	HeaderRole = "X-WEBAUTH-ROLE"

	// DashboardsDir holds the provisioned dashboard JSON files.
	DashboardsDir = "/etc/grafana/dashboards/easydns"
	// DatasourceUID is the provisioned Prometheus data source.
	DatasourceUID = "easydns-prometheus"
	// FolderUID is the Grafana folder of the provisioned dashboards.
	FolderUID = "easydns"

	// PrometheusURL is where the local Prometheus answers (loopback only).
	PrometheusURL = "http://127.0.0.1:9090"
	// PrometheusConfig is Prometheus's configuration file; it is written by
	// the installer and exists only when the monitoring stack is installed.
	PrometheusConfig = "/etc/prometheus/prometheus.yml"
	// FRRTargetsFile is the FRR exporter's target list, written by the
	// network change that turns dynamic routing on or off.
	FRRTargetsFile = "/etc/prometheus/easydns-frr-targets.json"
)

// The provisioned dashboards' UIDs. Link to one with DashboardURL; the web
// UI has the same map in web/src/lib/dashboards.ts.
const (
	DashRouting = "edns-routing"
	DashDNS     = "edns-dns"
	DashHost    = "edns-host"
)

// HomeDashboardUID is Grafana's home dashboard.
const HomeDashboardUID = DashHost

// DashboardURL is a dashboard's path behind the proxy.
func DashboardURL(uid string) string { return SubPath + "d/" + uid }
