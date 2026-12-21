---
title: EasyDNS overview
summary: What EasyDNS is, what runs on the appliance, where everything is in the web interface, and how a change reaches the host.
order: 1
routes: [/]
tags: [overview, introduction, architecture, BIND, named, easydns-api, easydns-agent, sidebar, pages, DNS plan, zones, DNS server, DNSSEC, deployments, Lookup, DNS setup, draft, review, apply, deploy, jobs, history, rollback, API, Easy5GCore]
---

EasyDNS is a DNS appliance: one Ubuntu host running BIND 9, managed entirely from a web interface and an API. It is the DNS member of the Easy5GCore family, next to EasyOpen5GS (the 4G/5G packet core) and EasyIMS (voice), and shares their design: the same web interface, the same API and permission model, the same installer.

This page describes what the appliance has today: the DNS server itself (zones and records, the server's settings, DNSSEC, deployments with rollback, lookups), the host, its network and routing, the services, monitoring, users and security. The Easy5GCore integration (pairing with EasyOpen5GS and EasyIMS, telecom DNS generated from their facts, and the handover of their local DNS) comes in a later release; until then EasyDNS is a standalone DNS server.

## What runs on the host

| Unit | Role |
|---|---|
| `easydns-api` | The web interface and the REST API (`/api/v1`), sign-in and permissions, the audit log, jobs and live updates. Runs as the unprivileged user `easydns`. |
| `easydns-agent` | The only privileged process. It writes the files EasyDNS manages, runs the configuration checkers, starts and stops services, applies network changes and makes backups, and only what its allow-list names. |
| `named` | BIND 9 from the Ubuntu archive. Installed stopped and disabled: the first DNS deployment enables and starts it, once BIND's checks accept the configuration. |
| `easydns-firewall` | Loads the appliance's nftables firewall at boot. |
| `easydns-net-guard` | Puts the previous network settings back if a network change was not confirmed before a restart. |
| Host services | MariaDB (EasyDNS's users, settings and history), chrony (time), FRR (OSPF and BGP), Prometheus with the node, BIND and FRR exporters, and Grafana. |

## Where things are

The sidebar groups the pages by what they are for.

| Group | Page | What it does |
|---|---|---|
| Monitoring | [Overview](/) | The DNS server (named, zones served, the last deployment, the draft), the host, the services, the latest jobs and configuration changes. Before the first deployment, the card that starts the DNS setup. |
| | [Health](/health) | Problems first: failed or stopped services, the database or agent not answering, the clock not synchronised; then every service by group. |
| | [Lookup](/lookup) | Ask a DNS server one question from the appliance, as `dig` would, and read the answer. |
| | [Dashboards](/dashboards) | Grafana, inside the web interface, with the host, routing and DNS boards. |
| | [Logs](/logs) | The journal of every managed service, filtered and exported; log shipping to other hosts. |
| | [Jobs](/jobs) | Every long-running change, with its steps, its log and the files it changed. |
| DNS | [Zones](/zones) | The zones this server answers for: their records, settings, DNSSEC signing and history. |
| | [DNS server](/server) | Listeners, recursion and forwarders, ACLs and transfers, TSIG keys, views, logging and every other BIND option. |
| | [DNSSEC](/dnssec) | Signing policies, and which zones use them. |
| | [Deployments](/deployments) | What the DNS draft changes, BIND's checks, the deployment, what named serves now; history and rollback. |
| System | [Network](/network) | Interfaces and addresses, the firewall, routes, OSPF and BGP; every change is confirmed or rolled back. |
| | [Services](/services) | Every managed systemd unit: start, stop, restart, reload, start at boot. |
| | [System](/system) | Host name, OS updates and reboot, versions, the web interface's certificate, backup and restore. |
| Administration | [Users](/users), [Service accounts](/service-accounts), [Secrets](/secrets), [Audit log](/audit) | People, roles and API tokens; accounts for other systems; the secret store; who did what. |
| Components | [DNS (BIND)](/config/dns), [Chrony](/config/chrony), [Prometheus](/config/prometheus), [Grafana](/config/grafana) | Each managed service's configuration files: **Settings** (every option from the service's own documentation) and **Advanced** (the files in an editor). |

A group folds and unfolds; the one holding the current page is always open. Pages you lack the permission for are left out (the DNS pages need `dns.read`). Your [Profile](/profile) (password, passkeys, authenticator app) is at the bottom of the sidebar. These guides are behind the book icon in the top bar, and the [API reference](/docs/api) next to them. The [DNS setup](/dns-setup) isn't in the sidebar: the Overview offers it until the first deployment.

## How a change reaches the host

### DNS: the plan, reviewed and deployed

The DNS pages ([Zones](/zones), [DNS server](/server), [DNSSEC](/dnssec) and the setup) edit one structured **DNS plan**, from which EasyDNS renders BIND's files (`named.conf.options`, `named.conf.local`, the TSIG keys, the DNSSEC policies and the zone files):

1. **Draft.** Edits go into one DNS draft, shared by every page and user. **Save draft** stores and checks it; nothing changes in BIND.
2. **Review.** **Review & deploy** opens [Deployments](/deployments?tab=review): every zone, record set, serial, listener and file that changes, how named reloads, and BIND's own checks (`named-checkconf -z`, `named-checkzone`) on a staged copy.
3. **Deploy.** A job writes the files, reloads named and verifies that every changed zone answers its new serial; if not, the previous files come back.
4. **History.** Each verified deployment is a version; **History** on every DNS page rolls back to one, through the same checks.

See [Deployments and rollback](/docs/dns/deployments-and-rollback).

### Components: files and settings

The component pages and the network follow one path, whatever the page:

1. **Draft.** Edits are kept in a draft, per component or page. Nothing changes on the host yet; **Discard** drops the draft.
2. **Review.** **Review & deploy** shows every file the change touches as a diff, the services it restarts or reloads, and what that interrupts.
3. **Check.** The files are checked with the service's own tool (`named-checkconf` for BIND, `chronyd` for chrony, `promtool` for Prometheus) before anything is written. A file the checker refuses is never applied.
4. **Apply.** The agent writes the files and restarts or reloads the services, as a job you can follow live.
5. **History.** Every applied version is kept: **History** at the top right of the page compares versions and rolls back to one, through the same checks.

Network changes add a safety net: the new settings must be confirmed within a few minutes from the web interface, or the previous ones come back on their own. See [Changes and rollback](/docs/network/changes-and-rollback).

## The API

Everything the web interface does goes through the same REST API, with the same permissions. The [API reference](/docs/api) lists every operation, with examples and a console to try them. Scripts and other systems use API tokens (`edns_…`) of a [service account](/service-accounts) or a user, sent as `Authorization: Bearer`.

## Security in brief

- Every person signs in with their own account; roles grant permissions, and two-factor sign-in can be required.
- Every change is in the [audit log](/audit), whose entries are chained so tampering shows.
- Passwords and keys live in the encrypted secret store. The API, the web interface and the logs never show private keys or TSIG secrets.
- The web interface listens on one address only, behind the appliance's firewall.

## See also

- [Install](/docs/getting-started/install)
- [First setup](/docs/getting-started/first-setup)
- [DNS setup wizard](/docs/dns/setup-wizard)
- [Zones and records](/docs/dns/zones-and-records)
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [Configuration and deploy](/docs/operations/configuration-and-deploy)
- [Components](/docs/operations/components)
- [Users, roles and tokens](/docs/operations/users-roles-and-tokens)
