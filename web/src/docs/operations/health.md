---
title: Health
summary: The live state of the host and of every service EasyDNS manages (systemd state, automatic restarts, the clock, the database and the root agent) on one page, and the Overview that sums it up.
order: 3
routes: [/health, /]
tags: [health, status, overview, problems, systemd, unit, failed, stopped, restarts, auto-restart, NRestarts, BIND, named, chrony, time sync, offset, stratum, MariaDB, database, agent, load, memory, disk, uptime, kernel]
---

The **Health** page (Monitoring → **Health**) answers one question: is everything EasyDNS needs running right now? It shows the host (load, memory, disk, uptime and the clock), a list of problems, and every service EasyDNS manages, grouped by role, with its systemd state and how often it restarted by itself. The [Overview](/) sums the same up in one screen, with the latest jobs and configuration changes.

## Concepts

**Services are systemd units.** BIND (`named`), Chrony, Prometheus and its exporters, Grafana, FRR and EasyDNS's own API and agent each run as a systemd unit. systemd knows whether each one is installed, whether it runs, whether it starts at boot and how often it restarted itself after exiting.

**Stopped is not always a problem.** Some units are meant to be off: BIND is installed stopped and not started at boot until a DNS configuration is first deployed, and FRR and its exporter stay off until dynamic routing is turned on. The page tells these apart from a unit that should run but doesn't by the boot setting: a stopped unit that isn't enabled at boot is *idle (not in use)* and doesn't count; a stopped unit that is enabled at boot is a problem.

**Automatic restarts hide crashes.** A service that crashes and is restarted by systemd looks fine a few seconds later. Its restart counter is how you notice: a number that keeps growing is a unit that keeps crashing.

**The clock is part of health.** DNSSEC signatures carry inception and expiry times that resolvers check, TSIG-signed zone transfers and updates are refused when the clocks differ too much, and logs from several hosts only line up with a common time.

## How EasyDNS does it

- **systemd state.** The privileged agent (EasyDNS's root helper) asks systemd over D-Bus for each managed unit: whether it is loaded, its state and sub-state, whether it starts at boot, when it last became active and its restart counter (`NRestarts`).
- **Which units.** The units of every component ([DNS (BIND), Chrony, Prometheus, Grafana](/docs/operations/components)), plus FRR and its exporter, and `easydns-api` and `easydns-agent`: the same list as the [Services](/docs/operations/services) page.
- **The host and the links.** The API reports the host's load, memory, disks, uptime and kernel, whether its database (MariaDB) answers and whether the root agent answers. chrony reports whether the clock is synchronised, its offset and its stratum.
- **Refresh.** The services are read every 5 seconds, the host every 10 seconds and the clock every 15 seconds. Nothing is stored: every figure is the value at the last refresh. Trends over time are in [Dashboards](/dashboards).

## Using the page

### Title row

**Refresh** reads everything again at once. The book icon opens this guide.

### Summary cards

Hover a card for its explanation.

| Card | Shows | Colour |
|---|---|---|
| **Services running** | Units that run, out of those that should (for example `8/8`): units not installed, not enabled at boot (BIND before its first deployment) or started on demand are not counted. Below: "every expected unit runs" or "see the problems below" | Green when all run, red when one has failed, amber otherwise |
| **Problems** | How many problems the page found (the **Problems** list below), and the first one underneath | Red if any is an error, amber if any is a warning, green for none ("no problems found") |
| **Automatic restarts** | How many times systemd restarted the units by itself, counted since each unit was last started by hand or at boot; underneath, the unit with the most | Amber when above 0 |
| **Last start** | How long ago the most recently started unit started, and which (for example "Grafana started"). A unit restarting by itself shows up here first | |

### Host

Shown to users with `system.read`; **System** at the top right opens the [System](/system) page.

| Cell | Shows |
|---|---|
| **Load** | The 1-minute load average (processes running or waiting for the CPU), then the 5- and 15-minute averages and the number of CPUs. A load steadily near or above the CPU count means the host is fully busy |
| **Memory** | Memory in use (total minus what the kernel reports as available), with a bar |
| **Disk** | Space used on the first file system the host reports, with a bar; "not reported" if none. The database, the logs, the zones and Prometheus's data live there unless they have their own file system |
| **Uptime** | Time since the host booted, and the kernel version |
| **Time sync** | **Synchronised** (green), **Not synced** (amber: chrony runs but hasn't locked onto a source) or **chrony off** (amber), with the current offset from the time source and its stratum (the number of hops from a reference clock). Select the cell to open [Chrony](/config/chrony), where the time is set |

Bars turn amber above 75 % and red above 90 %.

### Problems

Shown only when there is at least one, errors first. Each row names where the problem is (select a unit to jump to its card, or **Time** to open Chrony), what is wrong and, for a unit, a **Logs** link (needs `logs.read`):

| Where | Text | Meaning | Colour |
|---|---|---|---|
| **Database** | MariaDB doesn't answer: sign-ins, jobs and history fail | EasyDNS's own database is down or unreachable | red |
| **Agent** | the root agent doesn't answer: *reason* | `easydns-agent` is down: nothing can be read from or changed on the host | red |
| *unit* | **failed** (with the sub-state) | systemd marked the unit failed: it exited with an error or kept crashing | red |
| *unit* | **not installed** | systemd doesn't know the unit on this host | amber |
| *unit* | **starts at boot but isn't running** | Enabled at boot, but stopped now | amber |
| **Time** | chrony isn't running: the clock is not kept in step | chrony is stopped | amber |
| **Time** | the clock isn't synchronised to any time source | chrony runs but no server is usable | amber |

### Services

The heading line counts the running units per group, and **Start, stop and restart on Services** opens the [Services](/services) page. Below, one card per group:

| Group | Units |
|---|---|
| **DNS** | `named` (BIND, the name server) |
| **Platform** | `chrony` (time), `frr` and `prometheus-frr-exporter` (dynamic routing), `prometheus`, `prometheus-node-exporter` and `prometheus-bind-exporter` (metrics), `grafana-server` (dashboards) |
| **EasyDNS** | `easydns-api` (the API and this web interface) and `easydns-agent` (the root helper that applies changes) |

Each card's title counts the units running out of all of them. Each row shows the unit's name, a status dot, the state badge (as on the Services page: **active (running)**, **activating (auto-restart)**, **failed**, **inactive (dead)**, **idle (not in use)**, **not installed**…), how long ago it started, and, when above 0, its automatic restarts. Actions are on the Services page.

## The Overview

The [Overview](/) (Monitoring → **Overview**) is the first page after signing in:

- the same **Host** card;
- **Services** (needs `services.read`): units **Running** out of those expected, **Failed**, **Stopped** (expected to run but stopped) and automatic **Restarts**;
- **Recent jobs** (needs `jobs.read`): the latest jobs with their state, each linked to its page on [Jobs](/jobs);
- **Configuration changes** (needs `config.read`): the latest component changes, with who made them and why.

## Permissions

| What | Permission |
|---|---|
| The service cards, the summary and unit problems | `services.read` |
| The Host card, the database, agent and time problems | `system.read` |
| The **Logs** links | `logs.read` |
| Starting, stopping and restarting (on the Services page) | `services.control` |

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| `named` shows **idle (not in use)** | BIND hasn't been deployed yet: it is installed stopped and not enabled at boot | Expected on a fresh appliance |
| A unit **failed** right after a configuration change | The new file has a value the service refuses | The apply job restores the previous files on a failed health check; see the job on [Jobs](/jobs) and the unit's log |
| **Automatic restarts** keeps growing | A unit crashes and systemd restarts it | Open its **Logs** around the restart times; fix the cause on its component page |
| **Agent** problem, and the page shows little else | `easydns-agent` is down | On the host, as root: `systemctl start easydns-agent` |
| **Database** problem | MariaDB is stopped or out of disk | Check the **Disk** cell, then `systemctl status mariadb` on the host |
| **Time sync** amber | chrony is off or has no usable source | Open [Chrony](/config/chrony) and check **Time servers** |
| **Disk** bar red | Logs, backups or Prometheus data fill the disk | Delete old backups (System, **Backup & restore**) or shorten Prometheus's retention (see [Dashboards and metrics](/docs/operations/dashboards-and-metrics)) |

## Alerts API

`GET /api/v1/alerts/active` returns what is wrong on this node now, the same alerts EasyManager reads from every node to raise notifications. Each alert has a rule, a key, a title, a detail, a severity (info, warning, critical) and the time this node first saw it. The rules are `service_down` (a service failed, or is stopped although it starts at boot), `health_warn` (the root agent does not answer), `ha_state` (peer not seen, node isolated or unseeded, the pair's health checks failing, alerts of the pair controller), `disk_low` (warning at 85 percent, critical at 95 percent), `cert_expiry` (warning under 30 days, critical under 7 days or expired) and `os_restart_pending` (a reboot or restarts wait). The node sends no notifications itself: EasyManager holds the channels (Telegram, email, webhook), acknowledgements and silences. A standby answers it to EasyManager's owner token.

## See also

- [Services](/docs/operations/services): start, stop and restart every unit
- [Dashboards and metrics](/docs/operations/dashboards-and-metrics): the same figures over time
- [Logs and log shipping](/docs/operations/logs): what a unit said before it went down
- [Components](/docs/operations/components): each service's configuration
