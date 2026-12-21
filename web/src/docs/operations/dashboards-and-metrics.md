---
title: Dashboards and metrics
summary: Prometheus and Grafana on the appliance, what each dashboard shows and where every figure comes from, the scrape targets, and how to change retention or add your own dashboards.
order: 5
routes: [/dashboards]
settings: [yaml:global.scrape_interval, yaml:global.scrape_timeout, yaml:global.evaluation_interval, yaml:scrape_configs, env:ARGS, bind:statistics-channels]
tags: [dashboards, metrics, Prometheus, Grafana, monitoring, scrape, scrape target, exporter, node exporter, BIND exporter, FRR exporter, statistics channel, queries, QPS, SERVFAIL, NXDOMAIN, zone serial, PromQL, retention, auth proxy]
---

The **Dashboards** page shows the appliance's metrics over time: BIND's queries, responses and errors, the host, and dynamic routing. Prometheus collects the figures on the appliance and Grafana draws them, inside the EasyDNS web UI and behind its sign-in.

## Concepts

- **Metrics** are numbers sampled over time: a *gauge* is a current value (recursive clients waiting, memory in use), a *counter* only goes up (queries received since `named` started) and is shown as a rate per second or an increase over a window.
- **Prometheus** reads (*scrapes*) each metrics endpoint every 15 seconds and keeps the samples on disk. Each endpoint is a *scrape target*; a target is *up* when the last scrape worked.
- **Exporters** are small programs that turn another program's statistics into Prometheus metrics. BIND publishes its counters on its *statistics channel*, an HTTP endpoint inside `named` set with the `statistics-channels` statement; the BIND exporter reads it.
- **Grafana** turns the samples into dashboards. Its panels are queries in PromQL, Prometheus's query language.

## How EasyDNS does it

- **Installed with the appliance.** The installer adds Prometheus, promtool, the node and BIND exporters (Ubuntu packages) and Grafana OSS (Grafana Labs' repository, signing key checked against a pinned fingerprint, held at major version 13). The FRR exporter comes with FRR. Nothing of it listens beyond `127.0.0.1`; Grafana listens only on a Unix socket.
- **One sign-in.** EasyDNS serves Grafana at `/grafana/` and signs you in with your EasyDNS account. Your Grafana role follows your permissions: whoever manages users (`users.manage`) is a Grafana Admin, whoever may change settings (`config.write`) an Editor, and whoever may view services (`services.read`) a Viewer; anyone else has no access. Grafana's own login form, sign-up, anonymous and basic access, plugin installation, public dashboards and external snapshots are off.
- **Dashboards ship with the release.** They are provisioned read-only in the Grafana folder *EasyDNS* and replaced by every upgrade. To change one, save a copy under another name (Editor or Admin).
- **No invented numbers.** Every panel says where its figure comes from in its description (the **i** beside the title). A panel with no source shows *no data*, never zero.

## Scrape targets

| Target | Endpoint | What it gives |
|---|---|---|
| Host (`node`) | node exporter, `127.0.0.1:9100` | CPU, memory, disks, every network interface, clock sync, and the systemd state of the appliance's services (`named`, `chrony`, `frr`, `grafana-server`, `mariadb`, `nftables`, `systemd-networkd`, the Prometheus units and EasyDNS's own) |
| DNS (`bind`) | BIND exporter, `127.0.0.1:9119` | Queries, responses, response codes, errors, the resolver's upstream queries and every zone's serial, from BIND's statistics channel (`http://127.0.0.1:8053/`, the server and view statistics), and `named`'s memory and CPU |
| Routing (`frr`) | FRR exporter, `127.0.0.1:9342`, only with dynamic routing on | OSPF neighbours and LSAs, BFD peers, the route table |
| Prometheus | `127.0.0.1:9090` | Its own series and storage |

The routing target comes from a list (`/etc/prometheus/easydns-frr-targets.json`) that the network change turning dynamic routing on or off writes; Prometheus re-reads it by itself, nothing restarts.

## The Dashboards page

- **Status cards**: **Prometheus** (running or not answering), **Scrape targets** (*n* of *m* up), **Grafana** (running, with its version, or not answering) and **Your Grafana role** (Viewer: view only; Editor or Admin: may save copies of dashboards).
- **The dashboard**: pick one with the selector above it; it follows the light or dark theme of the web UI. **Open in Grafana** opens it full-size in a new tab, where the time range, zoom and panel menus are available.
- **Scrape targets**: every metrics endpoint Prometheus reads, with its **Source**, **Endpoint**, **State**, **Last scrape** and **Error**.

If the host was installed without the monitoring stack, the page says "Monitoring is not installed": run the installer again to add it.

## The dashboards

| Dashboard | Shows |
|---|---|
| **DNS: BIND** | Whether the exporter and BIND answer; queries per second; failures in the last hour; recursive clients; when BIND last started; queries by record type; responses (success, referral, NXDOMAIN, NXRRSET, SERVFAIL, FORMERR, other); response codes; query errors by reason; requests by opcode (QUERY, NOTIFY, UPDATE); the resolver's upstream queries and their median and 95th-percentile time; each zone's SOA serial; `named`'s memory and CPU |
| **Host** | CPU, load, memory, file systems, disk I/O and how busy the disks are; traffic, packets, errors and drops and link state per interface; clock synchronisation and uptime; the appliance's services and their restarts; Prometheus itself (scrape targets, series in memory, storage). Grafana opens on this one |
| **Routing: OSPF and BFD** | FRR and its exporter; OSPF neighbours in Full state, their state, adjacency changes and LSAs; BFD peers; the routes in the kernel. Empty while dynamic routing is off |

## What the figures mean, and what they don't

- **The DNS panels need BIND and its statistics channel.** While `named` isn't running (as before its first deployment), or its configuration has no `statistics-channels` statement for `127.0.0.1` port 8053, **BIND answering** is down and the DNS panels show *no data*.
- **Counters restart with `named`.** Rates and increases handle a restart; a stat such as **Failures (1 h)** may read low just after one. A reload (`rndc reload`) doesn't reset them.
- **Some series appear only after the first event.** A response code, opcode or query-error reason shows only once it has happened in the time range; the upstream-query panels only on a server that resolves for its clients.
- **Failures are not all faults.** NXDOMAIN (no such name) and NXRRSET (no such record) are normal answers; a rising SERVFAIL rate is the one to look at first.
- **Memory grows with the cache.** On a resolving server `named`'s memory follows the size of its cache (bounded by `max-cache-size`), so a slow rise after a restart is expected.

## Settings

| Setting | Where | Default |
|---|---|---|
| Retention (how long samples are kept) | `--storage.tsdb.retention.time` in `ARGS` of `/etc/default/prometheus` (component **Prometheus**, [/config/prometheus](/config/prometheus)) | 15 days; add `--storage.tsdb.retention.size=20GB` to cap the disk space too |
| Scrape and evaluation interval, scrape timeout | `scrape_interval`, `evaluation_interval` and `scrape_timeout` under `global` in `/etc/prometheus/prometheus.yml` | 15 s, 15 s, 10 s |
| Scrape targets | `scrape_configs` in `/etc/prometheus/prometheus.yml`; the FRR list is written by network changes | as in the table above |
| Which services the host exporter reports | `--collector.systemd.unit-include` in `/etc/default/prometheus-node-exporter` | the appliance's units |
| Where the BIND exporter reads | `--bind.stats-url` and `--bind.stats-groups` in `/etc/default/prometheus-bind-exporter` | `http://127.0.0.1:8053/`, `server,view` |
| Grafana | `/etc/grafana/grafana.ini` (component **Grafana**, [/config/grafana](/config/grafana)) | socket only, `auth.proxy` from EasyDNS, nothing public |

Changes to the Prometheus files are checked with `promtool check config` before they are applied (see [Components](/docs/operations/components)). The installer keeps your edits: on an upgrade, a file you changed stays and the release's version is left next to it as `FILE.easydns-new`.

## Permissions

| What | Permission |
|---|---|
| Grafana as a Viewer | `services.read` |
| Grafana as an Editor (save copies of dashboards) | `config.write` |
| Grafana as an Admin | `users.manage` |
| Changing the Prometheus and Grafana files | `config.write` (`config.advanced` in Advanced mode) |

## Best practices

- **Keep the retention within the disk**: watch **Host → File systems** after the first week, and add a size cap if the disk is small.
- **Watch SERVFAIL and query errors** on **DNS: BIND** after every configuration change; a step change points at the change.
- **Use Open in Grafana** and the time picker to look back at an incident; *Save as* a copy to keep a variant of a dashboard.
- **When a panel says *no data***, check the scrape target in the table first, then whether the event has happened yet (see above).
- **Don't scrape the appliance from outside**: everything listens on loopback. Federate from this Prometheus through an SSH tunnel, or ship the logs instead.

## See also

- [Health](/docs/operations/health): the live state without history
- [Logs and log shipping](/docs/operations/logs)
- [Dynamic routing](/docs/network/dynamic-routing)
- [Components](/docs/operations/components): the Prometheus and Grafana files
