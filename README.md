<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo/easydns-dark.svg">
  <img src="docs/images/logo/easydns-light.svg" alt="EasyDNS" width="340">
</picture>

**A BIND 9 DNS appliance for the Easy5GCore family: central telecom DNS for private LTE and 5G, run entirely from a web GUI, on one server or as an active/standby pair.**

![Ubuntu 26.04](https://img.shields.io/badge/Ubuntu-26.04%20LTS-E95420?logo=ubuntu&logoColor=white)
![BIND 9](https://img.shields.io/badge/DNS-BIND%209-0B7A75)
![HA pair](https://img.shields.io/badge/deploy-single%20node%20or%20HA%20pair-2D7FC1)
![L3 routed](https://img.shields.io/badge/networking-L3%20(OSPF)-2E8B57)
![Status](https://img.shields.io/badge/status-active%20development-orange)

[Install](docs/guides/installation.md) ·
[Install as an HA pair](docs/guides/ha-installation.md) ·
[High availability reference](docs/guides/high-availability.md) ·
[All guides](docs/guides/README.md) ·
[Built-in docs](web/src/docs/README.md)

![EasyDNS overview](docs/images/screenshots/overview.png)

</div>

## What EasyDNS is

EasyDNS turns a plain Ubuntu server into a DNS server for a private mobile network. It installs BIND 9
and the host around it (interfaces, routing, firewall, time, monitoring, TLS), and you run it from a
web GUI and an HTTP API. Every BIND setting is reachable in the GUI, every change is checked with
BIND's own tools before it is deployed, and the last known-good configuration is always kept.

It serves two jobs:

- **Telecom DNS for the stack.** The names the EPC, 5GC, IMS and Wi-Fi calling need are built from the
  DNS manifests of the paired [EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS) and
  [EasyIMS](https://github.com/Easy5GCore/EasyIMS) appliances and served in one place.
- **A normal authoritative and recursive DNS server** for your own zones, with signed (DNSSEC) and
  dynamic zones, views, TSIG keys, forwarders and access lists.

> **Status (December 2026):** under active development and not yet released. There is no package
> repository: you build a release tarball from this repository and install it with `install.sh`.

## Its place in the EasyCore cluster

EasyCore is HA-first: the core, the IMS, the ePDG and DNS each deploy as a **pair** in one cluster.
For DNS that means two EasyDNS servers, **ns1** and **ns2**:

- Both servers run `named` all the time and answer on their own loopback address (ns1 and ns2), so
  a client that holds both name servers never sees a failover.
- One server is **active**: it owns the web UI, the API, every deployment, and the two floating
  service addresses (the **authoritative** and the **recursive** /32). The other is the
  **standby**: it holds a replicated database and takes over if the active server fails (about 40 to
  55 seconds for the floating addresses) or when you switch over (about 20 seconds).
- All service addresses are /32s announced into OSPF, so the pair needs nothing from the network
  but a router running OSPF.
- **EasyOpen5GS adopts the pair.** You make one *owner code* on each EasyDNS server and paste codes
  A and B into EasyOpen5GS. The core claims both servers, pushes their network settings, forms the
  pair, registers itself as a source and runs the handover from its local BIND. A standalone core
  claims a single EasyDNS with one code in the same way.
- **With EasyManager, EasyManager owns it.** The core's ownership is then transferred to
  [EasyManager](https://github.com/Easy5GCore/EasyManager), and the core stays as its scoped
  **delegate**: it keeps feeding the records ([EasyManager ownership](docs/guides/easymanager-ownership.md)).
  Without EasyManager the core stays the owner.

EasyDNS also works with no core at all: a standalone server, or a pair you form by hand from the web
GUI or the command line.

## Highlights

| | |
|---|---|
| **Wizard-driven** | The first run asks whether the server is managed by EasyOpen5GS or standalone. The DNS setup wizard collects listeners, the resolver, zones and appliances, then reviews every file before anything is deployed. |
| **Every BIND setting** | Catalog-driven settings pages for listeners, recursion and forwarders, ACLs, TSIG keys, views, logging and all other options, with every token explained. Advanced mode edits the files in a code editor. |
| **Checked deployments** | `named-checkconf -z` and `named-checkzone` must accept a configuration before it goes live. Deployments are versioned and can be rolled back. |
| **Zones** | Primary, secondary, stub, mirror, forward and static-stub zones, record sets with TTL and origin, the SOA, DNSSEC signing and dynamic updates. |
| **Telecom DNS** | Records generated from paired appliances' DNS manifests, with conflicts, held changes, overrides and notes. Generated records are read-only. |
| **High availability** | Active/standby control with named serving on both nodes, floating service addresses, a pair deploy, switchover, maintenance mode, re-seed, replace, dissolve, and split-brain prevention from the routers' view and the nodes' watchdogs. No hypervisor takes part. |
| **Owned by the core or EasyManager** | One owner code per node. After the claim the core drives network, HA, sources and handover with an owner token; with EasyManager the ownership is transferred and the core becomes EasyManager's delegate. The operator's own zones stay editable. |
| **Routed networking** | Every service address is a /32 on a dummy interface, announced into OSPF by the built-in FRR. Network changes are reverted unless you confirm that the host is still reachable. |
| **Lookup** | A built-in `dig`: ask any listener or another server a question, with DNSSEC, TCP and TSIG options. |
| **Observability** | Prometheus and Grafana dashboards, live logs, health and services pages, crash recording. |
| **Backups and security** | Encrypted full backups, scheduled and copied off the host. Roles, two-factor sign-in and passkeys, API tokens, an audit log and an encrypted secret store. DNSSEC private keys and TSIG secrets are never shown. |

## Screenshots

| | |
|---|---|
| ![Zones](docs/images/screenshots/zones.png)<br>**Zones:** every zone with its type, DNSSEC state and what named serves. | ![A zone's records](docs/images/screenshots/zone-records.png)<br>**A zone:** a core's 5GC zone, its record sets generated from the core's manifest, with settings, DNSSEC and history. |
| ![DNS server](docs/images/screenshots/server-settings.png)<br>**DNS server:** listeners with their node, role and service address. | ![Deployments](docs/images/screenshots/deployments.png)<br>**Deployments:** the draft in force, the last deployment and the last known-good one. |
| ![High availability](docs/images/screenshots/high-availability.png)<br>**High availability:** the pair at a glance, with heartbeats, replication and the pair deploy. | ![Standby page](docs/images/screenshots/standby.png)<br>**The standby page:** the standby node's own page, which points to the active node. |
| ![Appliances](docs/images/screenshots/appliances.png)<br>**Appliances:** the owning EasyOpen5GS core, its owned areas and the linked core source. | ![Telecom DNS](docs/images/screenshots/telecom.png)<br>**Telecom DNS:** the core's zones and records, generated from its manifest. |
| ![Lookup](docs/images/screenshots/lookup.png)<br>**Lookup:** a built-in `dig`, here asking for the SMF's name. | ![Network](docs/images/screenshots/network.png)<br>**Network:** interfaces, routes and OSPF, read-only while a core owns the node. |

## Architecture

EasyCore deploys as one HA cluster on one routed network: an active/standby pair each for the
[EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS) core,
[EasyIMS](https://github.com/Easy5GCore/EasyIMS), the ePDG for Wi-Fi calling
([EasyCore-ePDG](https://github.com/Easy5GCore/EasyCore-ePDG)) and EasyDNS, and
[EasyManager](https://github.com/Easy5GCore/EasyManager), which owns them all: nine hosts, ten with an
EasyManager pair. Every EasyCore repository shows the same two HA diagrams, and EasyManager's
[deployment workflows](https://github.com/Easy5GCore/EasyManager/blob/main/docs/guides/deployment-workflows.md)
give the order to deploy them (EasyDNS right after the core, adopted by it).

**HA, L3 logical.** Every service is a /32 on a dummy interface, announced over OSPF. ns1 and ns2
answer on their own loopbacks, and the authoritative and recursive /32s float on the active node. The
core feeds it its records over HTTPS 8443, as its owner or as EasyManager's delegate. Each EasyDNS node also peers over eBGP
with each core node, loopback to loopback: the core announces the UE pools and accepts nothing back,
as it does with EasyIMS.

![HA L3 logical: four active/standby pairs, OSPF for every service /32, the core owning the EasyDNS pair](docs/images/architecture/ha-l3-logical.png)

**HA, L3 physical.** Every host has a management NIC and a transit NIC.

![HA L3 physical: nine hosts, each with a management NIC and a transit NIC](docs/images/architecture/ha-l3-physical.png)

**Standalone.** A single EasyDNS server, in L3 (service /32s over OSPF) or L2 (static service
addresses on the host's subnet, with the router as gateway). The rest of the stack is drawn as
external boxes. Select an image to see it at full size.

| L3 | L2 |
|---|---|
| ![EasyDNS standalone L3 logical](docs/images/architecture/standalone-l3-logical.png)<br>**L3 logical** | ![EasyDNS standalone L2 logical](docs/images/architecture/standalone-l2-logical.png)<br>**L2 logical** |
| ![EasyDNS standalone L3 physical](docs/images/architecture/standalone-l3-physical.png)<br>**L3 physical** | ![EasyDNS standalone L2 physical](docs/images/architecture/standalone-l2-physical.png)<br>**L2 physical** |

The diagrams are generated and checked in
[EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS/blob/main/docs/diagrams/README.md). The full
design is in its
[reference architecture guide](https://github.com/Easy5GCore/EasyOpen5GS/blob/main/docs/guides/reference-architecture.md).

`easydns-api` serves the GUI and the REST API and runs unprivileged. `easydns-agent` is a small
privileged agent on a Unix socket: it writes only allow-listed files and controls only allow-listed
units. State is kept in MariaDB (replicated between the two nodes of a pair), and secrets are
encrypted with a key sealed by `systemd-creds`. A pair also runs the HA controller.

## Quick start

On a fresh **Ubuntu 26.04 LTS (amd64)** server with at least **4 GB of memory** and **8 GB free on `/`**:

```sh
# On a build machine (Go 1.27+, Node.js 22+)
make dist
scp dist/easydns-*-linux-amd64.tar.gz admin@ns1:

# On the server
tar -xzf easydns-*-linux-amd64.tar.gz && cd easydns-*-linux-amd64
sudo ./install.sh                 # --listen ADDRESS, --port PORT, --yes
```

The installer sets up BIND (stopped until the first deployment), FRR, chrony, nftables, MariaDB,
Prometheus, Grafana and EasyDNS itself, then prints the web GUI's address and a one-time setup
token. Open the address, create the first administrator, and either run the DNS setup wizard
(standalone) or make an owner code and paste it into EasyOpen5GS (managed). Running the installer
again upgrades EasyDNS in place and keeps the configuration, the database and the deployed DNS.

For the cluster, repeat the install on a second server and follow the
**[HA installation guide](docs/guides/ha-installation.md)**. Full single-server walkthrough:
**[Installation guide](docs/guides/installation.md)**. A whole cluster, EasyManager first:
**[Deployment workflows](https://github.com/Easy5GCore/EasyManager/blob/main/docs/guides/deployment-workflows.md)**.

## Guides

| Guide | What it covers |
|---|---|
| [Installation](docs/guides/installation.md) | One server from a base OS to a working DNS server: requirements, building, installing, first sign-in, first setup, being claimed by a standalone EasyOpen5GS core, upgrades, backups, troubleshooting |
| [HA installation](docs/guides/ha-installation.md) | Two servers from a base OS to a working pair: address planning, ports, owner codes, EasyOpen5GS forming the pair (or forming it by hand), verification and a switchover test |
| [High availability](docs/guides/high-availability.md) | The reference: concepts, requirements, pairing, deploys, switchover and failover, split-brain prevention, replace, dissolve, leave, ports, troubleshooting |
| [Upgrade and roll back](docs/guides/upgrading.md) | Updating to a new release, what restarts, rolling back, operating system updates |
| [EasyOpen5GS ownership](docs/guides/easyopen5gs-ownership.md) | The API contract for the core that owns EasyDNS: the owner code, the claim, the owner token and every call the core makes |
| [Built-in documentation](web/src/docs/README.md) | The full manual shipped in the GUI |

## Components

| Component | Role |
|---|---|
| [BIND 9](https://www.isc.org/bind/) | The DNS server and its checkers (Ubuntu 26.04 package) |
| [FRRouting](https://frrouting.org/) | OSPF (and BGP, BFD) for the service /32s |
| MariaDB, chrony, nftables | EasyDNS state (replicated in a pair), time, firewall |
| Prometheus, Grafana | Metrics and dashboards, installed and set up by EasyDNS |
| EasyDNS | Go API, privileged agent and CLI; React/TypeScript GUI (this repository) |

## Repository layout

| Path | Contents |
|---|---|
| `cmd/` | Entry points: the API server (`easydns-api`), the privileged agent (`easydns-agent`, which also runs the HA controller), the `easydnsctl` CLI and the settings-catalog generator |
| `internal/` | Go packages: the DNS plan and its rendering, deployments, zones, telecom DNS, network, routing, HA, ownership, backups, auth, jobs, secrets |
| `migrations/` | MariaDB schema |
| `web/` | The React GUI and the built-in documentation (`web/src/docs`) |
| `packaging/` | The installer, systemd units, default configuration, and how each component is installed |
| `api/openapi.json` | The REST API description (also served by the GUI) |
| `docs/` | Deployment guides (`docs/guides`) and images |

## Development

```sh
make build        # web UI (web/dist) + bin/easydns-{api,agent} + bin/easydnsctl
make test         # go test ./...
make vet          # go vet ./...
make dist         # dist/easydns-<version>-linux-amd64.tar.gz
make openapi      # regenerate api/openapi.json and web/src/api/schema.d.ts
cd web && npm ci && npm run lint && npm run build && npm test   # GUI only
```

## Related projects

- [EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS): the packet core that adopts EasyDNS and feeds it.
- [EasyManager](https://github.com/Easy5GCore/EasyManager): the cluster's manager, EasyDNS's owner when it is used.
- [EasyIMS](https://github.com/Easy5GCore/EasyIMS): the IMS appliance.
- [EasyCore-ePDG](https://github.com/Easy5GCore/EasyCore-ePDG): the ePDG and AAA for Wi-Fi calling.

## Contributing

Work on feature branches and open pull requests into `main`. Use short commit messages of the form
`Area: summary`.

## Licence and credits

EasyDNS installs and drives [BIND 9](https://www.isc.org/bind/) (ISC), [FRRouting](https://frrouting.org/),
[Prometheus](https://prometheus.io/) and [Grafana](https://grafana.com/) from their own packages, under
their own licences. This repository does not yet carry a licence file; one will be added before the
first release.
