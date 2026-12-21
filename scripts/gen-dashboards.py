#!/usr/bin/env python3
"""Generates the EasyDNS Grafana dashboards.

The JSON in internal/observability/dashboards is committed and embedded in
easydns-api; `make dist` ships it and packaging/observability installs it.
Edit this script and run it to change the dashboards:

    python3 scripts/gen-dashboards.py internal/observability/dashboards

Then run go test ./internal/observability/: every metric a query uses must be
listed in internal/observability/testdata/metrics.txt, and every panel needs
a description.

Metric names come from the sources, never from guesswork: the exporters' own
/metrics on the installed Ubuntu versions (node 1.10.2, BIND 0.8.0, FRR
1.10.0, Prometheus 2.53.5).
"""
import json
import sys

OUT = sys.argv[1]
DS = {"type": "prometheus", "uid": "easydns-prometheus"}
RI = "$__rate_interval"

# The web UI's palette (web/src/index.css, dark theme), so the dashboards
# read as part of the app in both themes.
C = {
    "accent": "#4f8cff",  # requests, uplink, primary series
    "ok": "#22c55e",      # success, running
    "warn": "#f59e0b",    # rejects, degraded
    "err": "#ef4444",     # failures, down
    "info": "#06b6d4",    # downlink, secondary series
    "violet": "#a78bfa",  # tertiary series
    "muted": "#8a94a6",   # limits, idle
}

# Interfaces that never carry the appliance's traffic.
NETX = 'device!~"lo|veth.*|docker.*|br-.*"'
FSX = 'fstype!~"tmpfs|ramfs|squashfs|overlay"'


def colors(mapping):
    """Overrides pinning series (by legend) to palette colours."""
    return [{"matcher": {"id": "byName", "options": k},
             "properties": [{"id": "color", "value": {"mode": "fixed", "fixedColor": C[v]}}]}
            for k, v in mapping.items()]


class Board:
    def __init__(self, uid, title, description, tags):
        self.d = {
            "uid": uid, "title": title, "description": description,
            "tags": ["easydns"] + tags, "timezone": "browser", "editable": False,
            "graphTooltip": 1, "schemaVersion": 39, "version": 1,
            "time": {"from": "now-6h", "to": "now"}, "refresh": "30s",
            "fiscalYearStartMonth": 0, "liveNow": False,
            "annotations": {"list": []},
            "links": [{"title": "EasyDNS dashboards", "type": "dashboards", "tags": ["easydns"],
                       "asDropdown": True, "includeVars": False, "keepTime": True,
                       "targetBlank": False, "icon": "external link", "tooltip": "", "url": ""}],
            "templating": {"list": []}, "panels": [],
        }
        self.id = 0
        self.x = 0
        self.y = 0
        self.rowh = 0

    def _place(self, w, h):
        if self.x + w > 24:
            self.y += self.rowh
            self.x, self.rowh = 0, 0
        pos = {"h": h, "w": w, "x": self.x, "y": self.y}
        self.x += w
        self.rowh = max(self.rowh, h)
        return pos

    def row(self, title):
        if self.x:
            self.y += self.rowh
        self.x, self.rowh = 0, 0
        self.id += 1
        self.d["panels"].append({"type": "row", "title": title, "collapsed": False, "id": self.id,
                                 "gridPos": {"h": 1, "w": 24, "x": 0, "y": self.y}, "panels": []})
        self.y += 1

    def _targets(self, targets, instant=False):
        out = []
        for i, t in enumerate(targets):
            expr, legend = t if isinstance(t, tuple) else (t, "")
            out.append({"refId": chr(65 + i), "datasource": DS, "expr": expr, "legendFormat": legend or "__auto",
                        "range": not instant, "instant": instant, "editorMode": "code"})
        return out

    def ts(self, title, desc, targets, unit="short", w=12, h=8, stack=False, bars=False, minv=0, maxv=None,
           overrides=None, decimals=None, palette=None):
        self.id += 1
        custom = {"drawStyle": "bars" if bars else "line", "lineWidth": 2 if not bars else 1,
                  "fillOpacity": 80 if bars else 10, "gradientMode": "opacity", "showPoints": "never",
                  "spanNulls": False, "lineInterpolation": "smooth", "axisBorderShow": False,
                  "axisPlacement": "auto", "stacking": {"mode": "normal" if stack else "none", "group": "A"},
                  "thresholdsStyle": {"mode": "off"}}
        defaults = {"unit": unit, "custom": custom, "color": {"mode": "palette-classic"},
                    "thresholds": {"mode": "absolute", "steps": [{"color": C["ok"], "value": None}]}}
        if minv is not None:
            defaults["min"] = minv
        if maxv is not None:
            defaults["max"] = maxv
        if decimals is not None:
            defaults["decimals"] = decimals
        ov = list(overrides or [])
        if palette:
            ov = colors(palette) + ov
        self.d["panels"].append({
            "type": "timeseries", "title": title, "description": desc, "id": self.id, "datasource": DS,
            "gridPos": self._place(w, h),
            "fieldConfig": {"defaults": defaults, "overrides": ov},
            "options": {"legend": {"displayMode": "list", "placement": "bottom", "showLegend": True, "calcs": []},
                        "tooltip": {"mode": "multi", "sort": "desc"}},
            "targets": self._targets(targets),
        })

    # A stat panel's title is cut beyond about 45.5 * w - 99 pixels in a
    # 1440-pixel browser (Grafana keeps room for the info and menu icons):
    # 83 px at w=4, 174 at w=6, 265 at w=8. Stats are w=8 (three a row)
    # unless their titles are short; dashboards_test.go checks every title.
    def stat(self, title, desc, expr, unit="short", w=8, h=4, mappings=None, steps=None, color="value",
             graph=False, decimals=None, legend="", text="auto", sizes=None):
        self.id += 1
        defaults = {"unit": unit, "noValue": "no data", "mappings": mappings or [],
                    "color": {"mode": "thresholds"},
                    "thresholds": {"mode": "absolute", "steps": steps or [{"color": C["accent"], "value": None}]}}
        if decimals is not None:
            defaults["decimals"] = decimals
        targets = expr if isinstance(expr, list) else [(expr, legend)]
        self.d["panels"].append({
            "type": "stat", "title": title, "description": desc, "id": self.id, "datasource": DS,
            "gridPos": self._place(w, h),
            "fieldConfig": {"defaults": defaults, "overrides": []},
            "options": {"reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
                        "colorMode": color, "graphMode": "area" if graph else "none", "textMode": text,
                        "justifyMode": "auto", "orientation": "auto", "wideLayout": True,
                        "showPercentChange": False, **({"text": sizes} if sizes else {})},
            "targets": self._targets(targets, instant=not graph),
        })

    def bargauge(self, title, desc, targets, unit="short", w=12, h=8):
        self.id += 1
        self.d["panels"].append({
            "type": "bargauge", "title": title, "description": desc, "id": self.id, "datasource": DS,
            "gridPos": self._place(w, h),
            "fieldConfig": {"defaults": {"unit": unit, "noValue": "none", "min": 0,
                                         "color": {"mode": "fixed", "fixedColor": C["accent"]},
                                         "thresholds": {"mode": "absolute", "steps": [{"color": C["accent"], "value": None}]}},
                            "overrides": []},
            "options": {"reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
                        "orientation": "horizontal", "displayMode": "gradient", "showUnfilled": True,
                        "valueMode": "color", "namePlacement": "top", "sizing": "auto", "minVizHeight": 16,
                        "minVizWidth": 8, "maxVizHeight": 300},
            "targets": self._targets(targets, instant=True),
        })

    def save(self, name):
        with open(f"{OUT}/{name}", "w") as f:
            json.dump(self.d, f, indent=2, ensure_ascii=False)
            f.write("\n")


def vmap(options):
    """A value mapping: {value: (text, colour key)}."""
    return [{"type": "value", "options": {str(k): {"text": t, "color": C[c], "index": i}
                                          for i, (k, (t, c)) in enumerate(options.items())}}]


UPMAP = vmap({0: ("DOWN", "err"), 1: ("UP", "ok")})
UPSTEPS = [{"color": C["err"], "value": None}, {"color": C["ok"], "value": 1}]
# 2 * active + failed (see unit_state): running, failed, or stopped.
UNITMAP = vmap({2: ("running", "ok"), 1: ("FAILED", "err"), 0: ("stopped", "muted")})
UNITSTEPS = [{"color": C["muted"], "value": None}, {"color": C["err"], "value": 1}, {"color": C["ok"], "value": 2}]
COUNT = [{"color": C["accent"], "value": None}]


def up(b, title, sel, desc, w=8):
    b.stat(title, desc, f"max(up{{{sel}}})", mappings=UPMAP, steps=UPSTEPS, color="background", w=w)


def rate(m, by=""):
    grp = f" by ({by})" if by else ""
    return f"sum{grp}(rate({m}[{RI}]))"


def active_rate(m, by):
    """rate() by a label, keeping only the label values that changed in the
    dashboard's time range (an exporter that lists every possible value, such
    as all 24 DNS response codes, would otherwise fill the legend with zeros)."""
    return f"{rate(m, by)} and on ({by}) (sum by ({by}) (increase({m}[$__range])) > 0)"


def total(m, by=""):
    grp = f" by ({by})" if by else ""
    return f"sum{grp}({m})"


def inc1h(m):
    return f"sum(increase({m}[1h]))"


def unit_state(units_re, label="unit", strip="(.+).service"):
    """One series per unit: 2 running, 1 failed, 0 stopped (node exporter's
    systemd collector)."""
    a = f'max by (name) (node_systemd_unit_state{{state="active",name=~"{units_re}"}})'
    f = f'max by (name) (node_systemd_unit_state{{state="failed",name=~"{units_re}"}})'
    return f'label_replace(2 * {a} + {f}, "{label}", "$1", "name", "{strip}")'


# ---------------------------------------------------------------- routing
BGPSTATE = vmap({0: ("DOWN", "err"), 1: ("ESTABLISHED", "ok"), 2: ("ADMIN DOWN", "warn")})
OSPFSTATE = vmap({1: ("DOWN", "err"), 2: ("INIT", "warn"), 3: ("2-WAY", "accent"), 4: ("EXSTART", "warn"),
                  5: ("EXCHANGE", "warn"), 6: ("LOADING", "warn"), 7: ("FULL", "ok")})
PEER = "{{peer}} {{peer_desc}}"
b = Board("edns-routing", "Routing: OSPF and BFD",
          "Dynamic routing through FRR (Network → Dynamic routing): OSPF carries the DNS service addresses' /32s, BFD "
          "speeds up failure detection. Empty while dynamic routing is off (L2 networking).",
          ["routing", "frr", "ospf"])
b.row("FRR")
up(b, "FRR exporter", 'job="frr"', "Prometheus can read prometheus-frr-exporter. No data means dynamic routing is off.")
b.stat("FRR running", "The exporter can reach FRR's daemons.", "max(frr_status_up)", mappings=UPMAP, steps=UPSTEPS,
       color="background")
b.stat("OSPF neighbors Full", "OSPF adjacencies in state Full.", "count(frr_ospf_neighbor_state == 7) or vector(0)")
b.stat("BFD sessions up", "BFD sessions up, of all BFD sessions.",
       [("sum(frr_bfd_peer_state) or vector(0)", "up"), ("max(frr_bfd_peer_count)", "sessions")])
b.stat("Routes in the kernel", "Routes zebra installed in the kernel (FIB), IPv4 and IPv6.", "sum(frr_route_total_fib)")
b.row("OSPF (service addresses)")
b.stat("Neighbor state", "Each OSPF neighbor's adjacency state (Full is up).",
       [("max by (neighbor, iface) (frr_ospf_neighbor_state)", "{{neighbor}} on {{iface}}")],
       mappings=OSPFSTATE, steps=[{"color": C["err"], "value": None}, {"color": C["ok"], "value": 7}],
       color="background", w=24, h=5)
b.ts("Adjacency changes", "OSPF neighbor state changes per hour: a flapping adjacency shows as repeated changes.", [
    ("sum by (neighbor, iface) (changes(frr_ospf_neighbor_state[1h]))", "{{neighbor}} on {{iface}}"),
], w=8, bars=True)
b.ts("Adjacencies", "Neighbors seen and adjacencies formed per interface.", [
    ("max by (area, iface) (frr_ospf_neighbors)", "seen {{iface}} area {{area}}"),
    ("max by (area, iface) (frr_ospf_neighbor_adjacencies)", "formed {{iface}} area {{area}}"),
], w=8)
b.ts("LSAs", "Link-state advertisements in each area's database.", [
    ("max by (area) (frr_ospf_area_lsa_number)", "area {{area}}"),
], w=8)
b.row("BFD and routes")
b.stat("BFD peers", "Each BFD session's state.", [("max by (peer, iface) (frr_bfd_peer_state)", "{{peer}} on {{iface}}")],
       mappings=UPMAP, steps=UPSTEPS, color="background", w=12, h=5)
b.ts("Route table", "Routes zebra knows (RIB) and installed (FIB), per address family.", [
    ("max by (afi) (frr_route_total)", "RIB {{afi}}"),
    ("max by (afi) (frr_route_total_fib)", "FIB {{afi}}"),
], w=12)
b.save("50-routing.json")


# ---------------------------------------------------------------- DNS
b = Board("edns-dns", "DNS: BIND",
          "The appliance's BIND: queries by type, responses, errors and the zones' serials. From BIND's statistics "
          "channel through prometheus-bind-exporter.",
          ["dns", "bind"])
b.row("BIND")
up(b, "BIND exporter", 'job="bind"', "Prometheus can read prometheus-bind-exporter.")
b.stat("BIND answering", "The exporter can read BIND's statistics channel (bind_up).", "max(bind_up)",
       mappings=UPMAP, steps=UPSTEPS, color="background")
b.stat("Queries now", "Queries per second BIND receives, all types.", rate("bind_incoming_queries_total"), unit="reqps",
       graph=True)
b.stat("Failures (1 h)", "Queries that ended in SERVFAIL, NXDOMAIN or another failure in the last hour.",
       inc1h('bind_responses_total{result!="Success"}'), steps=[{"color": C["ok"], "value": None}, {"color": C["warn"], "value": 1}])
b.stat("Recursive clients", "Clients waiting for a recursive answer (bind_recursive_clients).", "max(bind_recursive_clients)")
b.stat("Up since", "When BIND last started (bind_boot_time_seconds).", "max(bind_boot_time_seconds) * 1000", unit="dateTimeFromNow")
b.ts("Queries by type", "Queries received per record type: NAPTR and SRV (3GPP service discovery), A and AAAA.", [
    (rate("bind_incoming_queries_total", "type"), "{{type}}"),
], unit="reqps", w=12, stack=True)
b.ts("Responses", "Query outcomes: success, referral, NXDOMAIN (no such name), NXRRSET (no such record), SERVFAIL, "
     "FORMERR, other failures.", [
    (rate("bind_responses_total", "result"), "{{result}}"),
], unit="reqps", w=12, stack=True)
b.ts("Response codes", "Responses sent by DNS response code (only the codes sent in the time range).", [
    (active_rate("bind_response_rcodes_total", "rcode"), "{{rcode}}"),
], unit="reqps", w=8)
b.ts("Query errors", "Queries rejected or failed inside BIND, by reason (Rejected, Failure, Duplicate, Dropped...), and "
     "queries that needed recursion.", [
    (rate("bind_query_errors_total", "error"), "{{error}}"),
    (rate("bind_query_recursions_total"), "recursions"),
], unit="reqps", w=8)
b.ts("Requests by opcode", "Requests by DNS opcode: QUERY, NOTIFY, UPDATE (only the opcodes seen in the time range).", [
    (active_rate("bind_incoming_requests_total", "opcode"), "{{opcode}}"),
], unit="reqps", w=8)
b.row("Resolver and zones")
b.ts("Upstream queries", "Queries BIND's resolver sent to other servers, per view, and their errors.", [
    (rate("bind_resolver_queries_total", "view"), "{{view}}"),
    (rate("bind_resolver_query_errors_total", "view, error"), "{{view}} {{error}}"),
    (rate("bind_resolver_response_errors_total", "view, error"), "{{view}} response {{error}}"),
], unit="reqps", w=12)
b.ts("Upstream query time", "Median and 95th percentile of the resolver's upstream query time.", [
    (f"histogram_quantile(0.5, sum by (le) (rate(bind_resolver_query_duration_seconds_bucket[{RI}])))", "median"),
    (f"histogram_quantile(0.95, sum by (le) (rate(bind_resolver_query_duration_seconds_bucket[{RI}])))", "95th percentile"),
], unit="s", w=12)
b.bargauge("Zone serials", "Each zone's SOA serial: it changes when EasyDNS rewrites the zone (a DNS deployment).",
           [("max by (zone_name, view) (bind_zone_serial)", "{{zone_name}} ({{view}})")], unit="none", w=12, h=7)
# BIND 9.20 has no task statistics (the exporter's "tasks" group answers
# 404), so named's own process figures stand in for them.
b.ts("named memory", "Resident memory of the named process, read by the exporter from BIND's PID file "
     "(/run/named/named.pid). Grows with the cache when recursion is on.", [
    ("max(bind_process_resident_memory_bytes)", "resident"),
], unit="bytes", w=6, h=7)
b.ts("named CPU", "CPU time the named process uses, in cores (1 = one core fully busy).", [
    (f"max(rate(bind_process_cpu_seconds_total[{RI}]))", "named"),
], unit="none", w=6, h=7)
b.save("60-dns.json")


# ---------------------------------------------------------------- host
b = Board("edns-host", "Host",
          "The appliance itself: CPU, memory, disks, every network interface, clock synchronisation, the "
          "appliance's systemd services and Prometheus.",
          ["host"])
b.row("Host")
up(b, "Host metrics", 'job="node"', "Prometheus can read the host metrics (node exporter).")
b.stat("CPU busy", "CPU in use, all cores.", f'100 * (1 - avg(rate(node_cpu_seconds_total{{mode="idle"}}[{RI}])))',
       unit="percent", graph=True, steps=[{"color": C["ok"], "value": None}, {"color": C["warn"], "value": 70}, {"color": C["err"], "value": 90}])
b.stat("Memory used", "Memory in use (total minus available).",
       "100 * (1 - sum(node_memory_MemAvailable_bytes) / sum(node_memory_MemTotal_bytes))", unit="percent", graph=True,
       steps=[{"color": C["ok"], "value": None}, {"color": C["warn"], "value": 80}, {"color": C["err"], "value": 95}])
b.stat("Root file system", "Space used on /.",
       f'100 * (1 - sum(node_filesystem_avail_bytes{{mountpoint="/",{FSX}}}) / sum(node_filesystem_size_bytes{{mountpoint="/",{FSX}}}))',
       unit="percent", steps=[{"color": C["ok"], "value": None}, {"color": C["warn"], "value": 80}, {"color": C["err"], "value": 90}])
b.stat("Clock synchronised", "Whether the kernel clock is synchronised (chrony). DNSSEC signature validity, TSIG and "
       "the logs' timestamps rely on it.", "max(node_timex_sync_status)",
       mappings=vmap({0: ("NO", "err"), 1: ("YES", "ok")}), steps=UPSTEPS, color="background")
b.stat("Uptime", "Time since the host booted.", "time() - max(node_boot_time_seconds)", unit="s")
b.ts("CPU by mode", "CPU time by mode, all cores.", [
    (f"sum by (mode) (rate(node_cpu_seconds_total{{mode!=\"idle\"}}[{RI}])) / scalar(count(count by (cpu) (node_cpu_seconds_total)))", "{{mode}}"),
], unit="percentunit", w=8, stack=True)
b.ts("Load", "Load averages.", [
    ("max(node_load1)", "1 min"), ("max(node_load5)", "5 min"), ("max(node_load15)", "15 min"),
], w=8, palette={"1 min": "accent", "5 min": "info", "15 min": "violet"})
b.ts("Memory", "Memory in use and available, and swap in use.", [
    ("sum(node_memory_MemTotal_bytes) - sum(node_memory_MemAvailable_bytes)", "used"),
    ("sum(node_memory_MemAvailable_bytes)", "available"),
    ("sum(node_memory_SwapTotal_bytes) - sum(node_memory_SwapFree_bytes)", "swap used"),
], unit="bytes", w=8, palette={"used": "accent", "available": "ok", "swap used": "warn"})
b.ts("File systems", "Space used on each file system.", [
    (f"100 * (1 - node_filesystem_avail_bytes{{{FSX}}} / node_filesystem_size_bytes{{{FSX}}})", "{{mountpoint}}"),
], unit="percent", w=8, maxv=100)
b.ts("Disk I/O", "Bytes read and written per second, per disk (written below the axis).", [
    (f"sum by (device) (rate(node_disk_read_bytes_total[{RI}]))", "{{device}} read"),
    (f"-sum by (device) (rate(node_disk_written_bytes_total[{RI}]))", "{{device}} written"),
], unit="Bps", w=8, minv=None)
b.ts("Disk busy", "Share of time each disk was busy.", [
    (f"sum by (device) (rate(node_disk_io_time_seconds_total[{RI}]))", "{{device}}"),
], unit="percentunit", w=8)
b.row("Network interfaces")
b.ts("Traffic per interface", "Bits per second per interface, the service, transit and management links included: "
     "received above the axis, sent below.", [
    (f"sum by (device) (rate(node_network_receive_bytes_total{{{NETX}}}[{RI}])) * 8", "{{device}} in"),
    (f"-sum by (device) (rate(node_network_transmit_bytes_total{{{NETX}}}[{RI}])) * 8", "{{device}} out"),
], unit="bps", w=12, h=9, minv=None)
b.ts("Packets per interface", "Packets per second per interface, received above the axis, sent below.", [
    (f"sum by (device) (rate(node_network_receive_packets_total{{{NETX}}}[{RI}]))", "{{device}} in"),
    (f"-sum by (device) (rate(node_network_transmit_packets_total{{{NETX}}}[{RI}]))", "{{device}} out"),
], unit="pps", w=12, h=9, minv=None)
b.ts("Errors and drops", "Receive errors and drops per interface.", [
    (f"sum by (device) (rate(node_network_receive_errs_total{{{NETX}}}[{RI}]))", "{{device}} errors"),
    (f"sum by (device) (rate(node_network_receive_drop_total{{{NETX}}}[{RI}]))", "{{device}} drops"),
], unit="pps", w=12)
b.stat("Link state", "Whether each interface is up (operational state), the service addresses' dummy "
       "interface included.", [(f"max by (device) (node_network_up{{{NETX}}})", "{{device}}")],
       mappings=UPMAP, steps=UPSTEPS, color="background", w=12, h=8)
b.row("Services (systemd)")
b.stat("Services", "Each service's systemd state: running, failed or stopped (EasyDNS, BIND, FRR, chrony, "
       "MariaDB, the monitoring stack).",
       [(unit_state(".+", label="unit", strip="(.+).service"), "{{unit}}")],
       mappings=UNITMAP, steps=UNITSTEPS, color="background", w=24, h=7,
       sizes={"titleSize": 13, "valueSize": 18})
b.ts("Service restarts", "systemd state changes of each service (started or stopped), per interval: a "
     "crash-looping service shows as a steady run of bars; a deployment as one burst across the appliance.", [
    (f'sum by (name) (changes(node_systemd_unit_state{{state="active"}}[{RI}])) > 0', "{{name}}"),
], w=24, h=7, bars=True)
b.row("Prometheus")
b.ts("Scrape targets", "Scrape targets Prometheus reached on its last scrape (up) and those it could not (down). The "
     "table on the Dashboards page names each target and its last error.", [
    ("count(up == 1)", "up"),
    ("count(up == 0) or vector(0)", "down"),
], w=8, palette={"up": "ok", "down": "err"})
b.ts("Series in memory", "Time series in Prometheus's head block.", [("sum(prometheus_tsdb_head_series)", "series")], w=8)
b.ts("Storage", "Size of the persisted blocks, and the size limit (0: no limit).", [
    ("sum(prometheus_tsdb_storage_blocks_bytes)", "blocks"),
    ("sum(prometheus_tsdb_retention_limit_bytes)", "limit"),
], unit="bytes", w=8, palette={"blocks": "accent", "limit": "muted"})
b.save("80-host.json")
