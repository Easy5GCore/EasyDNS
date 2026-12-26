# Installation guide

This guide takes **one** server from a base operating system to a working EasyDNS appliance:
requirements, preparing the host, building the release, running the installer, the first sign-in,
the first setup (standalone, or claimed by an EasyOpen5GS core), checking it works, upgrades, file
locations and troubleshooting.

> [!TIP]
> EasyCore deploys DNS as an **active/standby pair** (ns1 and ns2). To build the pair, install both
> servers with this guide and then follow the [HA installation guide](ha-installation.md). A single
> server is the simpler path for a lab or a small site.

EasyDNS installs and runs everything a DNS appliance needs: BIND 9, the host's network
configuration and firewall, dynamic routing (FRR), time (chrony), its database (MariaDB) and
monitoring (Prometheus and Grafana). After the installer finishes, everything else is done in the
web GUI.

> [!NOTE]
> **Status (December 2026):** EasyDNS is under active development. There is no package
> repository: you build a release tarball from this repository (or use one built the same way) and
> install it with `install.sh`.

## Contents

- [How installation works](#how-installation-works)
- [Requirements](#requirements)
- [Prepare the base operating system](#prepare-the-base-operating-system)
- [Get the release tarball](#get-the-release-tarball)
- [Run the installer](#run-the-installer)
- [What the installer installs](#what-the-installer-installs)
- [First sign-in and the setup token](#first-sign-in-and-the-setup-token)
- [Trust the appliance CA](#trust-the-appliance-ca)
- [First setup](#first-setup)
- [Let an EasyOpen5GS core claim the server](#let-an-easyopen5gs-core-claim-the-server)
- [Check that it works](#check-that-it-works)
- [Upgrading](#upgrading)
- [Where things live on disk](#where-things-live-on-disk)
- [Backups](#backups)
- [Removing EasyDNS](#removing-easydns)
- [Troubleshooting the installation](#troubleshooting-the-installation)

## How installation works

```mermaid
flowchart LR
  A["make dist"] -->|"easydns-VERSION-linux-amd64.tar.gz"| B["Target host<br/>sudo ./install.sh"]
  B --> C["Installer prints<br/>web UI address + setup token"]
  C --> D["Browser: create the<br/>first administrator"]
  D --> E["Network, certificate,<br/>users and backups"]
```

The installer does no DNS configuration of its own. It installs and bootstraps the software, starts
the EasyDNS API and agent, and prints the web address and a one-time setup token. BIND is installed
stopped and disabled: it starts only once a DNS configuration that `named-checkconf` accepts has been
deployed. Everything else (networking, the firewall, users) is done in the web GUI.

## Requirements

### The host

| Item | Requirement | Notes |
|---|---|---|
| Operating system | **Ubuntu 26.04 LTS** with systemd | The installer refuses any other release unless you pass `--force-os` (unsupported). |
| Architecture | **amd64** | The installer refuses other architectures. |
| Memory | **4 GB** minimum | The installer stops below about 3.5 GB of `MemTotal`. |
| Disk | **8 GB free on `/`** at install time | The installer checks this. Logs, metrics, backups and crash dumps need room afterwards. |
| Virtualisation | A VM is fine | |
| Internet access during install | Required | The installer uses the Ubuntu archive and Grafana's package repository (`apt.grafana.com`). |
| Host role | A dedicated host | EasyDNS takes over the host's network configuration, its nftables firewall, BIND, chrony, MariaDB and FRR. Treat it as an appliance. |

### Network addresses

| Address | Purpose | Requirement |
|---|---|---|
| Management address | Web GUI and API (HTTPS, port 8443 by default), SSH | One explicit address. EasyDNS never listens on `0.0.0.0` or `::`. |
| Service addresses | The addresses clients and other servers use | Static addresses on the host's interfaces (L2), or `/32`s on a dummy interface announced over OSPF or BGP (L3). |
| Transit address (L3 only) | OSPF or BGP to your router | A dedicated interface or VLAN: a routing mistake then can't cut off your access to the GUI. |

Interfaces, addresses, routing and the firewall are all set in the GUI after installation; the
in-app [Network guides](../../web/src/docs/network/interfaces-and-addresses.md) explain every
setting.

## Prepare the base operating system

Start from a minimal **Ubuntu Server 26.04 LTS (amd64)** install, as a VM or on bare metal.

1. Install Ubuntu Server with OpenSSH. Give the host one network interface with a static address
   (or a DHCP reservation) for management. That address is the one the web GUI will listen on; in a
   routed (L3) deployment you add the OSPF transit interface later, in the GUI.
2. Set the hostname, for example `ns1`:

   ```sh
   sudo hostnamectl set-hostname ns1
   ```

3. Bring the system up to date, then reboot if the kernel changed:

   ```sh
   sudo apt update && sudo apt full-upgrade -y
   sudo reboot
   ```

4. Check the host meets the [requirements](#the-host): `lsb_release -d` says Ubuntu 26.04,
   `dpkg --print-architecture` says `amd64`, `free -g` shows 4 GB or more, `df -h /` shows 8 GB free,
   and `ip -br addr` shows the management address you intend to use.
5. Make sure the host reaches the Ubuntu archive and `apt.grafana.com` (the installer needs both),
   and that your computer reaches the management address on TCP 8443 (the web GUI's default port).

Do not install BIND, FRR, chrony, MariaDB or a firewall yourself: the installer does it and EasyDNS
then owns their configuration.

## Get the release tarball

### Build it from source

On a build machine with **Go 1.27 or later** and **Node.js 22 or later**, from a checkout of this
repository:

```sh
make dist
```

`make dist` builds the web GUI and the three binaries, then assembles
`dist/easydns-<version>-linux-amd64.tar.gz` (the version comes from `git describe --tags --match "v*"`).
It contains the binaries, the installer, the systemd units, the default configuration, the database
bootstrap and the packaging scripts for FRR, BIND, crash recording and the monitoring stack, with
its dashboards.

Copy the tarball to the target host:

```sh
scp dist/easydns-*-linux-amd64.tar.gz admin@192.0.2.30:
```

### A tarball built elsewhere

A tarball built by someone else must be the output of `make dist` as well. If it comes with a
`SHA256SUMS` file, check it before extracting, and don't install it unless `sha256sum` prints `OK`:

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

## Run the installer

Extract the tarball on the target and run the installer as root from the extracted directory:

```sh
tar -xzf easydns-*-linux-amd64.tar.gz
cd easydns-*-linux-amd64
sudo ./install.sh
```

For an unattended install on a given address:

```sh
sudo ./install.sh --yes --listen 192.0.2.30
```

### Options

| Option | Default | What it does |
|---|---|---|
| `--listen ADDRESS` | The address of the interface that holds the default route (IPv4 first, then IPv6) | The one address the web GUI listens on. `0.0.0.0`, `::` and `[::]` are refused, and the address must exist on the host. On a rerun without it, the address already configured is kept. |
| `--port PORT` | `8443` | The web GUI's HTTPS port. |
| `--yes`, `-y` | Off | Doesn't ask for confirmation. Without a terminal the installer doesn't ask anyway. |
| `--force-os` | Off | Installs on a release other than Ubuntu 26.04. Unsupported; it skips only the OS release check. |
| `--answers FILE` | None | Unattended install from a JSON answer file (address, host name, time zone, a preseeded setup token hash, the owner preseed for claim at birth). Implies `--yes`; flags win. See [Unattended install](unattended-install.md). |
| `--keep-answers` | Off | Keeps the answer file; by default one with an owner preseed is shredded once its contents are in place. |
| `-h`, `--help` | | Prints the options. |

The installer logs every command it runs to `/var/log/easydns-install.log`. When a command fails, it
stops and shows the end of the log. It waits up to 900 seconds for the dpkg lock, for example while
unattended-upgrades runs on a freshly booted host.

### What you see

The installer prints one line per stage:

1. **Checking the host**: root, systemd, Ubuntu 26.04, amd64, memory, free disk, the web GUI address.
2. **Setting the OS update policy (updates install, nothing restarts or reboots by itself)**: see
   [OS updates](upgrading.md#os-updates).
3. **Installing host services (MariaDB, chrony, nftables)**.
4. **Setting up crash recording (systemd-coredump, size caps)**.
5. **Installing FRR (L3 networking, off until set up)**.
6. **Installing BIND (off until the first DNS deployment)**.
7. **Installing EasyDNS `<VERSION>`**.
8. **Installing Prometheus and Grafana (dashboards)**.
9. **Waiting for the web UI**: up to 60 seconds for `https://<listen>/api/v1/setup/status` to answer.

It ends with:

```text
EasyDNS is installed.
  Web UI:  https://192.0.2.30:8443/
  Setup token (enter it in the web UI to create the first administrator):
           <token>
  It is also in /var/lib/easydns/setup-token and is removed once the administrator exists.
  The browser warns about the certificate until you trust the appliance CA:
  download it from System > Certificate after signing in.
  Install log: /var/log/easydns-install.log
  Next: sign in and follow the setup wizard (L2 or L3 networking, then the DNS service).
```

The last line announces the setup wizard: see [first setup](#first-setup).

## What the installer installs

| What | Where it comes from | Purpose |
|---|---|---|
| `mariadb-server`, `chrony`, `nftables`, `iproute2`, `ca-certificates`, `curl`, `gnupg`, `tcpdump`, `software-properties-common`, `sqlite3` | Ubuntu archive | EasyDNS's database, time, firewall and tools. `sqlite3` makes consistent copies of Grafana's database in full backups. |
| `systemd-coredump` setup | Ubuntu archive | Crashes recorded in the journal, cores kept compressed within size caps. |
| FRR (`frr`, `frr-pythontools`) and `prometheus-frr-exporter` | Ubuntu archive | OSPF, BGP and BFD. Installed stopped; they start when dynamic routing is set up. |
| BIND 9 (`bind9`, `bind9-utils`, `bind9-dnsutils`) | Ubuntu archive | The DNS server, its checkers (`named-checkconf`, `named-checkzone`) and `dig`. Installed stopped and disabled until the first DNS deployment. |
| Prometheus, `promtool`, the node and BIND exporters | Ubuntu archive | Metrics. They listen on `127.0.0.1` only. |
| Grafana OSS and the dashboards | `apt.grafana.com` (signing key checked against a pinned fingerprint; held at one major version) | Dashboards. Grafana listens on a Unix socket only; the GUI serves it at `/grafana/` behind its own login. |
| OS update policy | The tarball | `/etc/needrestart/conf.d/50-easydns.conf` and `/etc/apt/apt.conf.d/52easydns-os-updates`: see [OS updates](upgrading.md#os-updates). |
| EasyDNS | The tarball | See below. |

### EasyDNS itself

| What | Where |
|---|---|
| `easydns-api`, `easydns-agent`, `easydnsctl` | `/usr/bin/` |
| `easydns-api.service` | The API and web GUI, as the unprivileged `easydns` user |
| `easydns-agent.service` | The privileged agent: writes allow-listed files and controls allow-listed units, over a Unix socket |
| `easydns-net-guard.service` | At boot, reverts a network change that wasn't confirmed before a restart |
| `easydns-firewall.service` | Loads EasyDNS's nftables table (`inet easydns`) once a ruleset exists |
| `/etc/easydns/easydns.yaml` | The few settings the API needs before it reaches its database: listen address, TLS paths, database socket, agent socket, the encryption key's credential name, log level |
| `/etc/easydns/credentials/easydns-kek.cred` | The key that encrypts secrets in the database, sealed with `systemd-creds` (to the TPM when there is one) |
| MariaDB database `easydns` | Created by the installer; the `easydns` user signs in over the local socket, with no password |

The API applies its database migrations itself when it starts.

## First sign-in and the setup token

1. Open the address the installer printed, for example `https://192.0.2.30:8443/`.
2. The certificate is self-signed on first start, so the browser warns. [Trust the appliance
   CA](#trust-the-appliance-ca) after signing in, or accept the warning for now.
3. While no user exists, the page is **Welcome to EasyDNS** and asks **What is this server for?**
   Pick one:

   | Choice | Means |
   |---|---|
   | **Standalone DNS server** | You set this server up yourself with the DNS setup wizard. You can pair EasyOpen5GS cores as sources later, or give the server to a core then. |
   | **Managed by EasyOpen5GS** | An EasyOpen5GS core sets the server up and runs it. You create the administrator here, and the page then makes this server's **owner code** for you to paste into the core. |

   Then fill in the administrator's details:

   | Field | Rule |
   |---|---|
   | Setup token | The token the installer printed |
   | Username | At least 2 characters; `admin` is proposed |
   | Display name | Optional |
   | Password | At least 12 characters |
   | Repeat password | Must match |

4. **Create administrator** signs you in. The token file is deleted once the user exists.

If you lost the token, it is in a root-only file until the first administrator exists:

```sh
sudo cat /var/lib/easydns/setup-token
```

**Change the password later** under your profile (**Profile & security → Change password**: current
password, new password, repeat; it signs out your other sessions). If you are locked out, reset it
from the host with `sudo easydnsctl user reset-password USER`.

## Trust the appliance CA

The appliance makes its own certificate authority and serves the GUI with a certificate it issues.
After signing in, open **System → Certificate**, find **Appliance CA**, download the CA and install it
as a trusted authority on your computer or browser. The browser warning then goes away. On the same
page you can issue a certificate for more DNS names or IP addresses (**Issue from the appliance CA**)
or **Upload your own** certificate and key.

## First setup

This is the path from a new installation to a managed appliance. The in-app guide
[First setup](../../web/src/docs/getting-started/first-setup.md) covers every field.

1. **The administrator** (above). If the sign-in policy requires two-factor sign-in (**Users →
   Require two-factor sign-in**; off by default), every user without a second factor is asked to
   **Set up two-factor sign-in** at the next sign-in: a passkey (recommended) or an authenticator
   app. Turning it on for yourself is a good idea either way (**Profile & security**); see
   [Users, roles and tokens](../../web/src/docs/operations/users-roles-and-tokens.md).
2. **Network** (recommended next). On a fresh host the Network page says **EasyDNS doesn't manage
   this host's network yet** and shows what it read from netplan. Review and apply: it writes
   equivalent systemd-networkd files. Then set the firewall's management sources. Every network
   change is confirmed or reverted
   ([Changes and rollback](../../web/src/docs/network/changes-and-rollback.md)).
3. **Certificate**: trust the appliance CA, or issue or upload the GUI's certificate (above).
4. **DNS setup** (standalone servers): open **DNS → Zones** or the setup page (`/dns-setup`, **Set up
   your DNS server**). The wizard walks through the mode, the listeners (the addresses BIND answers
   on), the resolver, your first zone and any EasyOpen5GS appliances, then reviews every file and
   deploys. BIND starts only when a configuration that `named-checkconf` accepts is deployed.
5. **Backups**: schedule encrypted full backups and copy them off the host ([Backups](#backups)).

A server that is [managed by a core](#let-an-easyopen5gs-core-claim-the-server) skips steps 2 and 4:
the core pushes the network and the DNS plan.

## Let an EasyOpen5GS core claim the server

A standalone EasyOpen5GS core claims one EasyDNS with **one owner code**. After the claim the core
owns the server: it sets its network, registers itself as a DNS source, approves deployments and runs
the handover from its local BIND. The operator's own extra zones stay editable on EasyDNS. (For two
servers and a core pair, see the [HA installation guide](ha-installation.md).)

1. **Make the code on the server.**
   - A server installed with **Managed by EasyOpen5GS** at first sign-in shows the owner code as soon
     as the administrator exists.
   - Any other server: sign in as an administrator (the **users.manage** permission), open
     **Integrations → Appliances**, find the **EasyOpen5GS owner** card and choose **Make owner code**. If
     the page came in on a loopback address, it asks which management address to put in the code.
2. **Copy the code.** It looks like `edns-owner1:…`, is shown once, is valid for **1 hour** and works
   once. **New code** replaces an open one, and the card can revoke the open code. The card also shows the
   address, port and certificate fingerprint the code names, so you can compare them with the page.
3. **Paste it into EasyOpen5GS**: on its **IMS & Voice** page choose **Pair with EasyDNS** and paste
   the code into the owner-code dialog (one box on a single core). The core connects to the address in the code, pinned to the
   certificate fingerprint in it, proves it knows the code without ever sending it, and receives an
   owner token. The progress shows in the core's **EasyDNS Servers** card; the exact calls are in
   [EasyOpen5GS ownership](easyopen5gs-ownership.md).
4. **Check the claim.** The server's header now says **Managed by EasyOpen5GS** and the core's name;
   **Integrations → Appliances** lists the owner, the owned areas (network, high availability,
   appliances and telecom DNS, handover) and the owner token's prefix. Network, HA and source
   controls are read-only in the GUI: change them in the core. **Telecom DNS** then lists the core's
   zones and records.

   ![A claimed server: the owning core, its owned areas and the linked source](../images/screenshots/appliances.png)

To take the server back, release it from the core. In an emergency run `sudo easydnsctl owner release`
on the server: it leaves EasyDNS standalone with every setting intact (`easydnsctl owner status` shows
the owner).

## Check that it works

After the setup (or after the core's first deployment):

1. **Overview** shows **named** as **active**, the zones served as `N/N`, and the last deployment as
   verified.
2. On the server, ask BIND directly (use one of the listener addresses of your DNS plan):

   ```sh
   dig +short @192.0.2.30 www.example.net A
   dig +norec @192.0.2.30 . SOA
   ```

   The **Lookup** page does the same from the GUI.
3. **Health** and **Services** show no failed units, and **Dashboards** opens Grafana.

## Upgrading

The way to upgrade is by API: push the release to the node and start the install
([Upgrade by API](upgrade.md); EasyManager does it standby first). Running the installer again from
the extracted release is the break-glass way, for a node whose API is down (build or fetch the
release, see [Get the release tarball](#get-the-release-tarball)). The short version, with
rollback, is in [Upgrade and roll back](upgrading.md).

```sh
tar -xzf easydns-NEW-linux-amd64.tar.gz && cd easydns-NEW-linux-amd64
sudo ./install.sh --yes --upgrade
```

- It upgrades EasyDNS in place. The configuration, the database, the encryption key and the deployed
  DNS configuration are kept.
- It restarts the EasyDNS API and agent, and the monitoring stack. A running `named` is not touched.
- Database migrations are applied automatically when the API starts.
- Back up first ([Backups](#backups)) if the appliance is in use.

## Where things live on disk

| Path | Contents |
|---|---|
| `/etc/easydns/` | EasyDNS's settings, the sealed encryption key and the firewall ruleset (`firewall.nft`) |
| `/var/lib/easydns/` | State: TLS certificates, the setup token (until used), the network change state |
| `/var/lib/easydns-backups/` | Full backups made on the host |
| `/etc/systemd/network/05-easydns-*` | The host network, written by network changes |
| `/etc/frr/frr.conf`, `/etc/frr/daemons` | FRR's configuration, written while dynamic routing is on |
| `/etc/needrestart/conf.d/50-easydns.conf`, `/etc/apt/apt.conf.d/52easydns-os-updates` | The OS update policy |
| `/var/log/easydns-install.log` | The installer's log |

Configuration is changed in the GUI, not in these files; hand edits are shown as drift or overwritten
by the next change.

## Backups

**System → Backup & restore** makes encrypted full backups of the appliance, schedules them and copies
them off the host. The command line does the same:

```sh
sudo easydnsctl backup create             # asks for a passphrase; stored in /var/lib/easydns-backups
sudo easydnsctl backup inspect FILE       # decrypt, verify every checksum, show what it holds
sudo easydnsctl backup restore FILE       # restore on this or a new host
```

See [Backup and restore](../../web/src/docs/operations/backup-and-restore.md) for what a backup holds,
scheduled and off-host targets, and restoring onto a new host.

## Removing EasyDNS

There is no uninstaller. EasyDNS is built to own its host: reinstall the operating system, or
stop and disable `easydns-api`, `easydns-agent`, `easydns-net-guard`, `easydns-firewall`, `named`
and `frr`, and remove the packages and files listed above by hand. Make a full backup first if you
may want the configuration back.

## Troubleshooting the installation

| Symptom | Cause and fix |
|---|---|
| `EasyDNS supports Ubuntu 26.04; this is …` | Wrong release. Use Ubuntu 26.04 LTS, or `--force-os` at your own risk. |
| `EasyDNS supports amd64; this host is …` | Use an amd64 host. |
| `at least 4 GB of memory is needed` or `8 GB free on / is needed` | The host is too small. |
| `no default route to pick the web UI address from` | Pass `--listen ADDRESS`. |
| `<address> is not an address of this host` | `--listen` must be an address the host holds. |
| `listening on all addresses is not allowed` | Give one address to `--listen`, not `0.0.0.0` or `::`. |
| A package fails to install | Read `/var/log/easydns-install.log`. The host needs the Ubuntu archive and `apt.grafana.com`. Rerun `sudo ./install.sh --yes`. |
| `Prometheus is not ready` or `Grafana is not answering` | `journalctl -u prometheus` or `journalctl -u grafana-server`, then rerun the installer. |
| `the web UI did not come up` | `journalctl -u easydns-api -u easydns-agent`. |
| Locked out after a network or routing change | An unconfirmed change reverts at its deadline. For routing that was kept, run `sudo easydnsctl routing disable` on the host console. |
| Forgot the administrator's password | `sudo easydnsctl user reset-password USER`. |
| Locked out by two-factor sign-in | `sudo easydnsctl user disable-mfa USER` removes the user's passkeys and authenticator app. |
