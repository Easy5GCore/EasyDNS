---
title: Services
summary: Every systemd unit EasyDNS manages, grouped by role, with its state, uptime, automatic restarts and memory, and how to start, stop, restart, reload and enable each one safely.
order: 4
routes: [/services]
tags: [services, systemd, unit, start, stop, restart, reload, enable, disable, start at boot, active, inactive, failed, activating, auto-restart, NRestarts, memory, named, BIND, rndc, chrony, FRR, Prometheus, Grafana, exporter, agent, service.restart]
---

The **Services** page (System → **Services**) lists every systemd unit that EasyDNS manages: BIND, the host services the appliance relies on, and EasyDNS itself. For each it shows what systemd reports, and it lets you start, stop, restart, reload and enable or disable it.

## Concepts

**Units.** On Linux, systemd starts and supervises long-running programs, each described by a *unit* (`named.service`, `chrony.service`). For every unit systemd tracks whether it is installed, whether it runs (its *active state* and a more detailed *sub-state*), whether it starts at boot (its *unit file state*), since when it runs, how often it restarted itself and how much memory it uses.

**Restart versus reload.** A *restart* stops the program and starts it again: it re-reads its configuration and drops whatever it held in memory. For BIND that means the cache of a resolving server is emptied, and queries go unanswered for the moment `named` is down. A *reload* asks the running program to re-read its configuration without stopping; what that covers depends on the program. Ubuntu's `named.service` reloads with `rndc reload`: BIND re-reads its configuration and the zones that changed and keeps answering meanwhile. Configuration changes are best applied through the component pages, which validate them first, restart or reload what is needed and check that it comes back healthy (see [Configuration and deploy](/docs/operations/configuration-and-deploy)).

## How EasyDNS does it

- **Which units.** The list is fixed by EasyDNS: the units of every managed component (`named`; `chrony`; `prometheus`, `prometheus-node-exporter` and `prometheus-bind-exporter`; `grafana-server`), plus `frr` and `prometheus-frr-exporter` (dynamic routing), and EasyDNS's own `easydns-api` and `easydns-agent`. Every listed unit is always shown, even when it isn't installed or not in use, so the page looks the same on every appliance.
- **How it reads them.** The privileged agent (EasyDNS's root helper) asks systemd directly over D-Bus (the system's message bus), not by running `systemctl`. The page reads the list every 5 seconds, again when you return to the browser tab, and right after every action.
- **How it acts.** An action goes from the API to the agent, which asks systemd to start, stop, restart, reload, enable or disable the unit and waits for the result (up to 120 seconds). It is not a job: the page waits for the answer, and nothing appears under [Jobs](/jobs).
- **What is used.** BIND is installed stopped and not enabled at boot, until a DNS configuration is first deployed. FRR and its exporter stay off until dynamic routing is turned on (see [Dynamic routing](/docs/network/dynamic-routing)).
- **Audit.** Every action that reaches systemd is written to the [audit log](/audit), successful or not, as `service.start`, `service.stop`, `service.restart`, `service.reload`, `service.enable` or `service.disable`, with the unit, the result and any error.

## Using the page

### Title row

**Refresh** reads the list again at once; it shows as busy during each automatic 5-second refresh too. The book icon opens this guide. If the list can't be read, a red box says why, for example that the EasyDNS agent is not running.

### Groups

Units are grouped by what they do, in the same groups as the [Health](/health) page. Each group's header shows how many of its units are running out of all of them, and one line on what the group does.

| Group | Units |
|---|---|
| **DNS** | `named` (BIND, the name server itself: it answers queries for the zones it holds and, when allowed, resolves other names for its clients) |
| **Platform** | `chrony` (the time service), `frr` (FRR, the routing daemon for OSPF, BGP and BFD) and its exporter `prometheus-frr-exporter`, `grafana-server` (Grafana dashboards), `prometheus` (the metrics database) and its exporters `prometheus-bind-exporter` and `prometheus-node-exporter` (programs that turn BIND's and the host's statistics into Prometheus metrics) |
| **EasyDNS** | `easydns-api` (the API and this web interface) and `easydns-agent` (the root helper that applies changes) |

Within a group, units are in alphabetical order.

### Columns

| Column | What it shows |
|---|---|
| **Service** | A status dot (it pulses while the unit is starting), the unit name, and the unit's own description from systemd |
| **State** | The state badge (below) |
| **Since** | How long ago the unit last became active ("just now", "5m ago", "3h ago"); "—" when it isn't running. A reload doesn't reset it |
| **Restarts** | How many times systemd restarted the unit by itself, under its restart policy (after a crash or an unexpected exit). Amber when above 0. Restarts you make from this page don't count |
| **Memory** | Memory the unit uses now (its control group's current memory), for example `22 MiB`; "—" when it isn't running |
| **Boot** | Whether it starts at boot, as systemd says: `enabled`, `disabled`, `static` (started only as a dependency of another unit), `masked` (blocked from starting at all) or `enabled-runtime` (enabled until the next reboot); "—" when not installed |
| **Actions** | The **Logs** icon opens [Logs](/logs) filtered to this unit (needs `logs.read`). The **⋯** menu holds the actions below (needs `services.control`, and only for installed units) |

### State badges

| Badge | Meaning | Colour |
|---|---|---|
| **active (running)** | Running normally. **active (exited)** is a one-shot unit that finished its work | green |
| **activating (auto-restart)** | It stopped and systemd is waiting to start it again: a service crashing in a loop shows this | amber, dot pulsing |
| **activating**, **deactivating**, **reloading** (with a sub-state) | In the middle of starting, stopping or reloading | amber |
| **failed** | It exited with an error or crashed too often; systemd gave up | red |
| **inactive (dead)** | Stopped, although it is enabled at boot: someone stopped it, or it isn't started yet | grey |
| **idle (not in use)** | Stopped and not enabled at boot: off by design, such as BIND before its first deployment, or FRR without dynamic routing | grey |
| **not installed** | systemd doesn't know the unit on this host | grey |

A stopped unit that should be running is grey **inactive (dead)**, not red: the [Health](/health) page lists it as a problem ("starts at boot but isn't running").

### Actions

| Item | Shown when | Asks first? | What systemd does |
|---|---|---|---|
| **Start** | The unit isn't active | No | Starts it |
| **Restart** | Always (on a stopped unit it just starts it) | Yes | Stops and starts it |
| **Reload** | The unit is active and supports reloading (never for FRR) | No | Asks it to reload; for BIND, `rndc reload` |
| **Stop** | The unit is active (never for EasyDNS's own units) | Yes | Stops it; it stays stopped until started again, or until the next boot if it is enabled |
| **Don't start at boot** | The unit is `enabled` (never for EasyDNS's own units) | Yes ("Disable *name*?") | Disables it at boot; it keeps running now |
| **Start at boot** | Any other boot state | No | Enables it at boot; it doesn't start it now |

The confirmation for **Restart** and **Stop** names the unit and warns that the work it does (for BIND: answering queries) is interrupted meanwhile. After an action a message says "*action unit*: done", or the result systemd gave instead: `failed`, `canceled`, `timeout`, `dependency` or `skipped`. "done" means systemd finished the job: a program that crashes right after starting shows "done" and turns amber or red on the next refresh, so look at the badge a few seconds later.

The API refuses two actions even when asked directly:

- **Stop** or **Don't start at boot** on `easydns-api` or `easydns-agent` ("EasyDNS can't stop its own services from the UI"): you would lose the interface you need to start them again. Restart is allowed.
- **Reload** of `frr` ("FRR is never reloaded (it can drop routes); restart it instead").

## What a restart or a stop affects

A stop lasts until you start the unit again; a restart lasts a few seconds. Either way, these are the effects to plan for:

| Unit | Effect |
|---|---|
| BIND (`named`) | Queries to this server go unanswered while it is down; clients retry or fall back to another server. A restart empties the resolver cache, so the first answers afterwards are slower. A reload keeps answering |
| Chrony | The clock re-synchronises; DNS service is not affected. While it is stopped, devices that take their time from this host lose it |
| FRR | The OSPF adjacencies, BGP sessions and BFD sessions drop and are rebuilt: the service addresses EasyDNS advertises are withdrawn from the neighbouring routers until they are up again. With dynamic routing on, stopping it makes those addresses unreachable |
| Prometheus and its exporters | The dashboards show a gap; DNS service is not affected |
| Grafana | Open dashboards reload; DNS service is not affected |
| EasyDNS API | This page loses its connection for a few seconds; DNS service is not affected |
| EasyDNS agent | Actions and live status fail for a few seconds; DNS service is not affected |

## Permissions

| Action | Permission |
|---|---|
| See the page | `services.read` |
| Start, stop, restart, reload, start or don't start at boot | `services.control` |
| The Logs icon | `logs.read` |

The built-in **operator** role has all three; **viewer** can see the page and the logs but has no **⋯** menu.

## Best practices

- **Change configuration on the component pages, not by restarting here.** Applying a change there validates it, restarts or reloads exactly what is needed, checks that it comes back healthy and restores the previous files if not; a restart here does none of that.
- **Reload BIND rather than restart it** when you only need it to re-read its configuration or zones: a reload keeps answering and keeps the cache.
- **Restart, don't stop**, when a service misbehaves. A stopped service stays down until someone starts it.
- **Read the log before restarting** a failed unit: the reason it failed is in its last lines.
- **Watch Restarts.** A number above 0 means a service exited unexpectedly and systemd restarted it; its log says why.

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| **activating (auto-restart)** that keeps coming back | The service fails at start, usually on a configuration value or an address it can't bind | Open its **Logs**; fix the setting on its component page (the last apply can be rolled back from **History**) |
| **failed** | It crashed too often in a short time and systemd stopped trying | Read the log, fix the cause, then **Start** |
| "reload named.service: failed" | `rndc` can't reach `named` (the `controls` statement or `rndc.key` changed), or `named` refused the new configuration | Read the DNS (BIND) log; check the files on the [DNS (BIND)](/config/dns) page |
| "restart …: timeout" | The unit didn't stop or start within 120 seconds | It may still finish: check the badge after a refresh, then the log |
| "the EasyDNS agent is not running" | The agent is down; nothing can be read or changed | On the host, as root: `systemctl start easydns-agent` |
| The Logs icon of the FRR exporter opens an error | Not every unit is a source of the central log | On the host: `journalctl -u prometheus-frr-exporter` |

## See also

- [Health](/docs/operations/health): the problems at a glance, with the host and the clock
- [Logs and log shipping](/docs/operations/logs): what a unit said before it stopped
- [Configuration and deploy](/docs/operations/configuration-and-deploy): applying configuration changes safely
- [Audit log](/docs/operations/audit): every service action is recorded
