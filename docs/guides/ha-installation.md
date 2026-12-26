# HA installation guide

This guide takes **two servers** from a base operating system to a working EasyDNS **active/standby
pair**: **ns1** (node a) and **ns2** (node b), with a floating authoritative address and a floating
recursive address. It is the primary way to deploy EasyDNS in an EasyCore cluster, where
EasyOpen5GS claims both servers with owner codes and forms the pair. A secondary path forms the
pair by hand, with no core.

For the reference detail (every alert, timer, command and failure mode) see
[High availability](high-availability.md); this guide links to it instead of repeating it. For one
server, see the [Installation guide](installation.md).

![The EasyDNS pair at a glance](../images/screenshots/high-availability.png)

## Contents

- [What you build](#what-you-build)
- [Plan the addresses](#plan-the-addresses)
- [What the network must provide](#what-the-network-must-provide)
- [Ports to open](#ports-to-open)
- [Step 1: install both servers](#step-1-install-both-servers)
- [Step 2: make an owner code on each server](#step-2-make-an-owner-code-on-each-server)
- [Step 3: let EasyOpen5GS claim the servers and form the pair](#step-3-let-easyopen5gs-claim-the-servers-and-form-the-pair)
- [Secondary path: form the pair by hand](#secondary-path-form-the-pair-by-hand)
- [Verify the pair](#verify-the-pair)
- [Test a switchover](#test-a-switchover)
- [Day two](#day-two)
- [Troubleshooting](#troubleshooting)

## What you build

```mermaid
flowchart LR
  R["Upstream router<br/>OSPF area 0"]
  subgraph PAIR["EasyDNS pair"]
    A["Node a = ns1<br/>10.10.57.32"]
    B["Node b = ns2<br/>10.10.58.30"]
  end
  F["Floating /32s (active node only)<br/>authoritative 10.10.57.30<br/>recursive 10.10.57.31"]
  R --- A
  R --- B
  A <-- "ha0 pair link" --> B
  F -.-> A
```

- **Both nodes run `named` all the time.** Each answers on its own loopback address: ns1 on node a,
  ns2 on node b. Clients that hold both name servers never see a failover.
- **One node is active.** It holds the floating authoritative and recursive /32s, the web GUI and
  API, and every deployment. The standby holds a replicated database and shows a read-only standby
  page.
- **Every service address is a /32 on a dummy interface announced into OSPF.** The floating /32s
  are announced by the active node only, with a cost that falls with every promotion, so the router
  always prefers the newest active node.
- **No hypervisor takes part.** Split brain is prevented by each node's view of OSPF and by
  watchdogs, not by a fencing API.

## Plan the addresses

Plan these before you install. The values below are the documentation values used throughout this
guide; replace them with yours. The `10.10.57.x` and `10.10.58.x` service addresses are the reference
plan's.

| Address | Interface | Node a (ns1) | Node b (ns2) | Announced into OSPF |
|---|---|---|---|---|
| Management (web GUI, SSH) | the management interface | 192.0.2.20 | 192.0.2.21 | no |
| Transit (OSPF to the router; the node's OSPF router ID) | the transit interface, the same name on both nodes | 198.51.100.20 | 198.51.100.21 | the connected network |
| Node loopback: the node's own name server address | `dummy-loopback` (a /32) | 10.10.57.32 | 10.10.58.30 | always, by each node |
| Pair link `ha0` (WireGuard, inside the pair only) | `ha0` (a /32) | 10.10.57.33 | 10.10.58.31 | never |
| Floating authoritative | `dummy-dns-auth` (a /32) | 10.10.57.30, on the active node | | by the active node only |
| Floating recursive | `dummy-dns-rec` (a /32) | 10.10.57.31, on the active node | | by the active node only |
| Upstream router (its OSPF router ID) | | 198.51.100.1 | | |

Rules:

- All four addresses of each node are IPv4 and distinct. The floating addresses are not on either
  node's persistent configuration: the active node adds them at run time.
- Use **two interfaces** per node: management and transit. A routing mistake on the transit link
  then cannot cut off the web GUI. Name them the same on both nodes (for example `eth0` and
  `ens19`): the pair shares one network model, and each node pins the names to its own network
  cards.
- Both nodes must run the **same EasyDNS version**.
- The nodes' clocks must agree (chrony, installed by EasyDNS, handles this).

Keep `ns1` and `ns2` in your zones' NS records, and give clients that hold a single resolver
address the floating recursive address (they see a gap of about 20 seconds in a switchover; clients
with both name servers see none).

## What the network must provide

An upstream router (or a router pair) that:

- has an interface on the **transit** network shared with both nodes, and runs **OSPF area 0** on
  it as a broadcast network (the nodes run with priority 0 and never become the designated router;
  ideally the upstream router is the DR);
- accepts each node's /32s as stubs and prefers the lower cost (any OSPF router does);
- carries a matching MTU on the transit network;
- reaches your clients and your upstream resolvers, and forwards DNS from your clients to the
  floating and node addresses it learns over OSPF.

BFD on the transit link is off until you turn **transit BFD** on for both nodes. The reference
detail is in [What the upstream router must do](high-availability.md#what-the-upstream-router-must-do).

## Ports to open

| From | To | Port | For |
|---|---|---|---|
| Your admin computers, and EasyOpen5GS | Each node's management address | TCP 8443 | The web GUI and API (set by `--port`). The core claims and drives the nodes here, and the pairing between the nodes uses it too |
| Each node's transit address | The other node's transit address | UDP 51844 | The pair link (WireGuard `ha0`) |
| Each node's management address | The other node's management address | UDP 7843 | Heartbeat, path 2 |
| Each node's management address | The other node's management address | TCP 8443 | Pairing from the web UI (node a reads node b's certificate and sends the bundle) |
| Your clients, the core, the IMS | The floating and node addresses | UDP and TCP 53 | DNS |
| Both nodes | The upstream router | OSPF (IP protocol 89) | Routing |

Inside `ha0` the nodes also use UDP 7843, TCP 3306 (MariaDB replication), TCP 7845 (key file sync),
DNS and the web port. The nodes' own firewall opens those to the peer's link address and drops the
rest; the full list is in [Ports of the pair](high-availability.md#ports-of-the-pair). The pair's
transit addresses must reach each other over the routed network, so allow UDP 51844 through any
firewall on that path.

## Step 1: install both servers

Do this on **each** server, node a and node b, with the [Installation guide](installation.md):

1. [Prepare the base operating system](installation.md#prepare-the-base-operating-system):
   Ubuntu Server 26.04 LTS, a management interface and a second interface for the transit network,
   hostnames `ns1` and `ns2`.
2. Build the release once (`make dist`) and copy the same tarball to both servers.
3. Run the installer, with the management address of that server:

   ```sh
   tar -xzf easydns-*-linux-amd64.tar.gz && cd easydns-*-linux-amd64
   sudo ./install.sh --yes --listen 192.0.2.20      # node b: --listen 192.0.2.21
   ```

   It prints the web address and a one-time setup token.
4. Open `https://<management address>:8443/` and create the first administrator.
   - **For the cluster path**, choose **Managed by EasyOpen5GS** on **What is this server for?**: the
     page then makes the owner code right after the administrator (step 2).
   - **For the manual path**, choose **Standalone DNS server** on node a, and also on node b (node
     b's own setup is replaced when it joins).

Check that both servers show the same version at the bottom of the sidebar.

## Step 2: make an owner code on each server

An owner code is one pasteable string, `edns-owner1:…`, that names a server's management address,
port and certificate fingerprint, with a one-time secret. It is valid for **1 hour**, works once,
and is burnt after 5 wrong attempts.

On **each** node:

1. Sign in as an administrator at the node's own address.
2. If you chose **Managed by EasyOpen5GS** at first sign-in, the code is already on the screen. Else
   open **Integrations → Appliances**, find the **EasyOpen5GS owner** card and choose **Make owner
   code**. (**Other address** puts a different management address in the code, for example when you
   came in on a loopback address.)
3. Copy the code with **Copy code**. It is shown only now: lost it? **New code** replaces it.

Call them **code A** (node a, ns1) and **code B** (node b, ns2). Do not let more than an hour pass
before the core claims them.

> The card sits on **Integrations → Appliances** (`/integrations`). Once a core owns the node, the
> page shows **Managed by EasyOpen5GS** and the owner's details instead of the code.

## Step 3: let EasyOpen5GS claim the servers and form the pair

In EasyOpen5GS open the **IMS & Voice** page, choose **Pair with EasyDNS**, and paste the codes into
the owner-code dialog: **EasyDNS A** takes code A and **EasyDNS B** takes code B (a single core
shows one box instead, for a single EasyDNS). Nothing else is done on the EasyDNS servers. The core
then, in this order (the calls are in [EasyOpen5GS ownership](easyopen5gs-ownership.md#the-orchestration-step-by-step)):

1. **Claims each node.** It connects to each address pinned to the certificate fingerprint in the
   code, proves it knows the code without sending it, and receives an owner token per node. Each
   server's header then says **Managed by EasyOpen5GS** and the core's name.
2. **Pushes the network.** On each node: the management and transit interfaces, OSPF (area 0,
   priority 0), the node loopback on `dummy-loopback` (ns1, ns2) and the floating authoritative and
   recursive /32s on their dummies, all announced into OSPF. Each change is applied and reverted
   unless the core confirms that it still reaches the node.
3. **Forms the pair.** It checks both nodes, makes a join code on node b, and makes node a pair with
   it: node a keeps serving throughout, node b becomes the standby, and its web UI restarts into the
   standby page. The pair takes about a minute to form.
4. **Registers itself as a DNS source**, approves deployments, and runs the handover from the core's
   local BIND to EasyDNS (one confirmation on the core, with automatic rollback).

Follow the progress in EasyOpen5GS, in the **EasyDNS Servers** card of the IMS & Voice page, or on
either EasyDNS server: **System → High availability** shows the pairing's steps. When it is
done, go to [Verify the pair](#verify-the-pair). While a core owns the nodes, the HA, network and
appliance pages are read-only on EasyDNS: change them in the core. Releasing ownership from the core
(or `sudo easydnsctl owner release` on a node, in an emergency) leaves the pair running with every
setting intact.

When it is done, **Integrations → Appliances** on the EasyDNS nodes shows the owning core, its owned
areas and the linked core source, and **Telecom DNS** lists the core's zones and records. The EasyDNS
side of the contract is described in [EasyOpen5GS ownership](easyopen5gs-ownership.md).

![The owning core, its owned areas and the linked source](../images/screenshots/appliances.png)

![The core's zones and records in Telecom DNS](../images/screenshots/telecom.png)

## Secondary path: form the pair by hand

Use this when no core is involved, or to understand what the core does. The reference is
[Pairing](high-availability.md#pairing). **Node a** is the node the pair is made from and keeps
serving throughout; **node b** is the fresh install that joins it.

### A. Give node a its routed network

On node a, as a standalone server:

1. **Network**: confirm the management interface, and set the **transit interface** with its static
   address and **OSPF area 0, priority 0**.
2. Add the **node loopback**: the dummy interface `dummy-loopback` with one IPv4 /32 (ns1's
   address), announced into OSPF.
3. Add the **floating service /32s** on their dummies (`dummy-dns-auth`, `dummy-dns-rec`), announced
   into OSPF.
4. Apply and **confirm** (every network change reverts unless you confirm it).
   Check that OSPF is **Full** with the upstream router.

Node b needs only its management address and the transit interface (the same name, no address
needed): the join brings its transit address up, and node a's network model is replicated to it.

### B. Check both nodes

**System → High availability → Pairing** lists the prerequisites. On node a, `ready_to_pair` must be
true; on node b, `ready_to_join`. The API's
`GET /api/v1/ha/prerequisites` returns the same checks (see
[Requirements](high-availability.md#requirements) for each one).

### C. Pair from the web UI

1. **On node b**: **High availability → Pairing → Join a pair as standby → Make a join code**. The
   page shows node b's certificate fingerprint (SHA-256), its WireGuard public key and a one-time
   code (valid 15 minutes).
2. **On node a**: **High availability → Pairing → Make a pair**. Enter node b's management address,
   choose **Read its certificate**, paste the fingerprint from node b's page (the page says whether
   they match), enter the join code, then the upstream router ID and the four addresses of each
   node (management, transit, loopback, pair link). **Check the pairing** runs every pre-check and a
   dry run and changes nothing; **Start** runs it.
3. Both pages show the steps. Node b's web UI restarts into the standby page.

![The standby node's page after the join](../images/screenshots/standby.png)

If a step fails, **Retry** goes on from that stage; **Cancel** forgets a session that is not
running.

### D. Or pair on the command line

As root, using the addresses from the plan (every command takes `--dry-run`, and a rerun goes on
from where it stopped):

```sh
# node b
sudo easydns-agent ha keygen                       # prints node b's WireGuard public key

# node a
sudo easydns-agent ha adopt --upstream-rid 198.51.100.1 \
  --management 192.0.2.20 --transit 198.51.100.20 --loopback 10.10.57.32 --link 10.10.57.33 \
  --peer-management 192.0.2.21 --peer-transit 198.51.100.21 --peer-loopback 10.10.58.30 --peer-link 10.10.58.31 \
  --peer-wireguard-key <node b's key>
sudo easydns-agent ha bundle --out /root/easydns-ha-bundle.yaml
scp /root/easydns-ha-bundle.yaml root@192.0.2.21:      # over SSH only

# node b
sudo easydns-agent ha join --bundle /root/easydns-ha-bundle.yaml

# both
sudo easydns-agent ha status
```

Delete every copy of the bundle afterwards. The details of each command are in
[Pairing on the command line](high-availability.md#pairing-on-the-command-line).

### E. Give each node a DNS listener, and the name servers

The plan is saved once, on the active node, and each node renders it for itself. On **DNS server →
Listeners**, give every node an address of its own: a listener with the **Node loopback** node (it
resolves to ns1's address on node a and ns2's on node b), and listeners on the floating addresses
with the **Floating** node (authoritative role on `10.10.57.30`, recursive on `10.10.57.31`). The
**Name servers (HA pair)** list on the same page names `ns1` and `ns2`; they go into every primary
zone's NS set. Then review and deploy: the standby renders the same version (the pair deploy).

![The DNS server page with node, role and floating listeners](../images/screenshots/server-settings.png)

## Verify the pair

1. **System → High availability** on the active node shows both nodes: one **Active**, one
   **Standby**, each **healthy**, both attached to the upstream router, the pair link and the
   management heartbeat **ok** (heard within a second or two), replication in step and the pair
   deploy **in step**. The floating /32s are on the active node only.
2. The pair is not **degraded**, and the Overview card **Can the standby take over?** says **Yes**.
3. On either node, as root: `sudo easydns-agent ha status` prints the role, the peer, health, the
   OSPF reading and the replication position. No node should list an alert.
4. From a client, query every address:

   ```sh
   dig +short @10.10.57.32 www.example.net A     # ns1 (node a)
   dig +short @10.10.58.30 www.example.net A     # ns2 (node b)
   dig +short @10.10.57.30 www.example.net A     # the floating authoritative address
   dig +short @10.10.57.31 www.example.net A     # the floating recursive address
   ```

   All four answer, with the same serial: `dig +short @10.10.57.32 example.net SOA` and
   `dig +short @10.10.58.30 example.net SOA` match.
5. On the router, the floating /32s are learned from one node (the active one, at cost
   `60000 − term`), and each node's loopback from its own node.
6. `GET https://<node>:8443/api/v1/ha/role` (no sign-in) names the node's role on either node, so a
   script can find the active one. The standby answers 503 to the rest of the API.

7. Ask for a name the core generated, from the **Lookup** page or `dig`, for example the SMF's
   name `smf.5gc.mnc001.mcc001.3gppnetwork.org` (type A): it answers with the SMF's service address.

![The Lookup page answering for a core name](../images/screenshots/lookup.png)

![The zone list, with the core's generated zones](../images/screenshots/zones.png)

## Test a switchover

Do this once before you rely on the pair.

1. On the active node, open **High availability → Actions → Switch over** and confirm. Or from the
   active node: `POST /api/v1/ha/switchover`.
2. While it runs, ask the floating authoritative address and both node addresses repeatedly
   (`while sleep 0.5; do dig +time=1 +tries=1 +short @10.10.57.30 www.example.net; done`). The node
   addresses answer throughout; the floating address goes quiet for about 20 seconds, then answers
   from the other node.
3. Sign in on the **new** active node's own address: the roles have changed. There is no automatic
   failback and no shared management address.
4. Switch back the same way if you want node a active.

To test a failure, power off the active node (not a clean stop): the floating addresses return on the
standby after about 40 to 55 seconds, and the node addresses of the surviving node never stop. When the
failed node boots again it rejoins as the standby and catches up before it can take over.

## Day two

- **Deployments** are made on the active node and rendered on the standby by the pair deploy. A
  standby that lags shows **degraded**; **Bring the standby up to date** fixes it.
- **Upgrade one node at a time** by rerunning `install.sh` ([Maintenance and
  upgrades](high-availability.md#maintenance-and-upgrades)); the installer puts the pair in
  maintenance mode and lifts it.
- **Replace a failed node**, **dissolve** the pair back to one server, or **leave** it:
  [Replacing a failed node](high-availability.md#replacing-a-failed-node),
  [Dissolving a pair](high-availability.md#dissolving-a-pair),
  [Leaving a pair](high-availability.md#leaving-a-pair).
- **Back up** each node's configuration ([Backups](installation.md#backups)); the replicated
  database means the standby holds a copy, but a backup is still a backup.

## Troubleshooting

| Symptom | Look at |
|---|---|
| The core says the code is not valid, burnt or expired | Codes live 1 hour, work once and burn after 5 wrong attempts. Make a new one (**Integrations → Appliances → New code**). |
| The core reports a certificate mismatch | The node's HTTPS certificate was renewed since the code was made. Make a new code. |
| A prerequisite fails (`transit_adjacency`, `network`, `transit_interface`, `version`) | **High availability → Pairing**, or `GET /api/v1/ha/prerequisites`; each check says what it needs. Both nodes must run the same version and have the same interface names. |
| Pairing fails at a step | The session stops there and shows the error. **Retry** goes on from that stage. See [Pairing](high-availability.md#pairing). |
| Neither node takes over | [Troubleshooting](high-availability.md#troubleshooting): identity differs, a router outside the pair announces a floating address, or no node is attached to the upstream router. |
| The standby does not serve the version in force | The pair is **degraded**; **Bring the standby up to date**, or see the pair deploy card on the Overview. |
| The standby's own address does not answer | named on that node, and a **Node loopback** listener on the DNS server page. |
| You cannot reach a node after a network change | An unconfirmed change reverts at its deadline. On the console, `sudo easydnsctl routing disable` turns dynamic routing off. |

More: `journalctl -u easydns-ha` (the controller) and `journalctl -u easydns-ha-render` (the standby's
renders), and the installer's log in `/var/log/easydns-install.log`.
