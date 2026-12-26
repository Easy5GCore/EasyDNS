# High availability

> A host without a node identity (`/etc/easydns/node.yaml`) is a single node and behaves exactly as
> before. A pair needs a routed (L3) installation: the nodes decide from their OSPF database. No
> hypervisor takes part: there is no fencing through a hypervisor API, only the routers' view and
> the nodes' own watchdogs.

EasyDNS can run as a pair of two hosts. The pair is **active/standby for control** and
**active/active for serving**:

- One node is **active**. It owns the API and the web UI, every database write, the deployments,
  the sync of the sources (the linked cores) and their heartbeats, and the floating service
  addresses.
- The other node is the **standby**. It keeps a replicated copy of the database, shows a read-only
  standby page, and takes over the control role if the active node fails or you switch over.
- **named runs on both nodes.** Each node renders the same DNS plan from the replicated database and
  answers on its own address all the time: `ns1` is node a, `ns2` is node b.

> **Who forms the pair.** Pairing from the EasyDNS web UI or with `easydns-agent ha` on the command
> line is the manual path. An EasyOpen5GS that manages EasyDNS forms the pair through the same API
> (`/api/v1/ha/...`, described below).

## Concepts

| Term | Meaning |
|---|---|
| Active | Holds the floating service addresses, runs the API in normal mode, takes writes and deploys. Its named also answers on its own node address. |
| Standby | Holds the replicated database (read-only) and no floating address. Its API runs in standby mode. Its named answers on its own node address. |
| Promoting / demoting | The seconds in which a node takes or gives up the active role. |
| Fault | A node that cannot serve; it never promotes until it is healthy again. |
| Term | A counter raised by every promotion; the higher term wins if two nodes ever disagree. |
| Floating cost | The OSPF cost the active node announces the floating addresses with: `60000 − term`. A newer term means a lower cost, so the upstream router always prefers the newest active node. A node that is not active renders cost 65535. |
| Upstream router | The router both nodes attach to on the transit network (its router ID is `upstream_rid` in each node's `node.yaml`). Ideally the transit network's OSPF DR. |
| Attached | This node's own OSPF database shows a path from its router-LSA to the upstream router. |
| Exclusive | Attached, and no other router (neither the peer nor any router outside the pair) announces a floating address. A node takes over only while it is exclusive. |
| Data term | The newest term whose data this node holds in full. A node whose data term is older than the newest term that served cannot take over on its own. |
| Maintenance | A mode in which the controller makes no automatic failover decisions (used while upgrading a pair). A planned switchover still works. |
| Pair deploy | After a deployment on the active node, the standby renders the same DNS version. A standby that does not follow marks the pair **degraded**. |

### Node addresses and the floating set

A pair has two kinds of service address. Both are /32s on dummy interfaces, announced into OSPF.

| Address | Where | Announced by | Used by |
|---|---|---|---|
| Node address (node loopback) | `dummy-loopback` on each node: node a's is `ns1`, node b's is `ns2`, for example `203.0.113.11` and `203.0.113.12` | Each node, always, in both roles | Clients that hold two name servers: the zones' NS records, core resolvers with both servers, UE DNS with two slots. |
| Floating set | The DNS service /32s, for example the authoritative `203.0.113.30` on `dummy-dns-auth` and the recursive `203.0.113.31` on `dummy-dns-rec`, plus any DNS /32 adopted from a core at the handover | The active node only | Clients that hold a single address (DHCP on Wi-Fi, an adopted core DNS /32). |

named listens on the floating addresses on both nodes, and picks them up when they arrive at a
promotion. While a node is not active, its egress guard drops any packet sent from a floating
address, so the standby can never answer from one.

Each node keeps its own management address, certificate and web UI. There is no shared management
address: sign in on the active node. The standby shows a **standby page** that names its role,
links to the active node and shows the pair's status read-only. API clients can ask any node
`GET /api/v1/ha/role` (no sign-in) to find the active one.

### What makes a node healthy

A node is healthy when named answers a DNS query on its own node address within a second
(`dig +norec @<node address> . SOA`; any answer counts, REFUSED too). A node where named was never
deployed (no DNS deployment yet) counts as healthy, so a fresh pair is never stuck. On the active
node, named not answering for 60 seconds is a failing check: with a standby that can take over,
the active node releases (rule D4 below).

## Requirements

- **A routed (L3) installation on both nodes.** A plan in L2 mode (service addresses that share an
  interface's subnet, with no /32 on a dummy) is refused.
- **The same EasyDNS version** on both nodes.
- **The same interface names** for management and transit on both nodes: the pair shares one
  network configuration, and each node pins those names to its own network cards.
- **One transit link per node, with OSPF in area 0 and priority 0** (the nodes stay out of the DR
  election), and a static IPv4 transit address: it is the node's OSPF router ID.
- **A node loopback** on each node: the dummy interface `dummy-loopback` with one IPv4 /32,
  announced into OSPF.
- **The floating DNS service /32s** on their dummies, announced into OSPF.
- **An upstream router** that both nodes reach on the transit network (see
  [What the upstream router must do](#what-the-upstream-router-must-do)).
- **An HTTPS certificate** (not `http.insecure`): its fingerprint is the pairing's trust anchor.
- **Reachability between the nodes**: WireGuard (UDP 51844) between the transit addresses,
  heartbeats (UDP 7843) between the management addresses, and the web UI's port (`http.listen`,
  8443 by default) on management for pairing from the web UI. See [Ports of the pair](#ports-of-the-pair).

`GET /api/v1/ha/prerequisites` (and the Pairing tab) checks a node before pairing. It answers two
flags: `ready_to_pair` (node a, which makes the pair from its network model) and `ready_to_join`
(node b, which joins with no network of its own: the join brings its transit address up and its
network model is replicated from node a). Each check's `needed_for` says which flag it counts
toward (`pair`, `join` or both):

| Check | Needed for | Passes when |
|---|---|---|
| `not_paired` | both | The node is not in a pair yet. |
| `agent` | both | The agent answers. |
| `certificate` | both | The node serves an HTTPS certificate. |
| `network_confirmed` | both | No network change waits for confirmation. |
| `version` | both | With `version` (the other node's version): this node runs the same. Without it the check holds and names this node's version; the pairing session compares the two. |
| `network` | pair | The network model in force has the transit link with OSPF (area 0, priority 0), the node loopback on `dummy-loopback` and the floating /32s, all announced into OSPF. Apply such a model with `POST /api/v1/network/apply` and `for_pair: true`, so that what a pair needs is a problem rather than a warning. |
| `transit_adjacency` | pair | OSPF is Full on the transit link (with `upstream_rid`: with that router). |
| `transit_interface` | join | The host has the transit interface: with `transit_interface` (node a's transit link, `network.transit_interface` in node a's answer), one of that name; else the network model's; else any interface besides the management one. Node b joins on the same interface name as node a. |

Run it on both nodes: on node a for `ready_to_pair`, on node b (with `transit_interface` and
`version` from node a's answer) for `ready_to_join`. The pairing session runs its own checks
later (the OSPF walk to the upstream router, the four addresses of each node, the owners).

### What the upstream router must do

- Run OSPF with both nodes on the transit network, ideally as its DR (the alert *DR is not the
  upstream router* says when it is not).
- Accept the /32s as stubs from both nodes and prefer the lower cost (any OSPF router does).
- Keep its OSPF graceful-restart helper if you like: the nodes never send grace-LSAs. An HA node's
  `frr.conf` never enables OSPF graceful restart, whatever the routing settings say.
- BFD on the transit link: off on HA nodes until you turn **transit BFD** on for both nodes (then
  the routing settings' BFD applies). Turn it on only after you have measured that your hosts never
  stall longer than its detection time.

## The High availability page

**High availability** (`/ha`) is in the sidebar's System group on every node (it needs `ha.read`).
A node that is paired and not active never shows the app: it serves the
[standby page](#the-standby-page) instead. `easydns-agent ha status` prints the status on the
command line. **History**, at the top right, lists the audit log's HA actions.

On a single node the page has three tabs: Overview (what a pair is, and two buttons: make a pair
from this node, or join a pair as standby), Pairing and History. On a node of a pair it has five:
Overview, Settings, Actions, Pairing and History.

### Overview

Refreshed every two seconds.

| Part | Shows |
|---|---|
| The pair at a glance | The upstream router; node a and node b with their role, `ns1` / `ns2` and their own /32; the floating /32s on the active node; the pair link, the management heartbeat, the replication and the pair deploy. |
| Degraded banner | When the standby does not serve the DNS version in force: the reason, and **Bring the standby up to date**. |
| Pair deploy | The version in force on the active node, and the standby's last render: its state, version and time, its zones and serials, what it did, and the error. |
| Nodes | Both nodes side by side. This node: term and floating cost, data term, health and the failing checks, the watchdog, maintenance mode (with its reason), the action in progress and the longest stall. The peer, from its last heartbeat: term, data term, health, attached in its own view, whether its pair settings match, its management address. |
| Can the standby take over? | Yes, or No with every reason: not heard on either path, not standby, not healthy, not attached, pair settings differ, data behind, not eligible, maintenance on. On a standby: its own eligibility. |
| Routing (OSPF) | Attached, the upstream router, the DR, who announces the floating addresses and at what cost, exclusive, and any router outside the pair that announces one. |
| Heartbeats | The age of the last valid heartbeat on the pair link and on management, and whether they pass authentication. |
| Replication (MariaDB) | Each node's GTID position, how far apart they are, whether the standby is caught up, and the newest served term. |
| Last role change | From, to, when and why. |

Each active alert is shown with what it means and what to do (see [Alerts](#alerts)).

### Settings

| Field | Meaning | Changed |
|---|---|---|
| Identity: hostname, management, transit (the OSPF router ID), node loopback (the name server address: ns1, ns2), pair link address, WireGuard public key of each node | The two nodes' `node.yaml`. | Read-only once paired: a change would change the pair's identity, and neither node would take over from the other. Dissolve and pair again to change them. |
| Upstream router | The OSPF router ID of the router both nodes attach to; this node's value and the peer's, from its heartbeats, with a badge when they differ. | On this page for this node (runs `ha set-upstream`: refuses a router the node's OSPF walk does not reach, restarts the controller, which resumes its role). On the other node, there or as root: `easydns-agent ha set-upstream --upstream-rid ROUTER-ID`. Turn maintenance on while the two differ. |
| Transit BFD | This node's switch (`transit_bfd` in `node.yaml`), the routing settings' BFD on the transit interface with its intervals and detection time, whether BFD runs on this node (both on), and the peer's switch. | This node's switch on this page (runs `ha transit-bfd`; the controller renders `frr.conf` again); the routing setting on Network › Routing; the peer's on that node. |
| Heartbeats and the pair link | Path 1 inside the pair link (`ha0`), path 2 between the management addresses, both UDP 7843. The pair link is WireGuard on UDP 51844 between the transit addresses; it carries the heartbeats, the replication, the key-directory sync, the zone transfers to the standby and the pair deploy. | Fixed. |
| Alert delivery | The alerts are on this page, on the standby page, in the controller's journal (`journalctl -u easydns-ha`, each one logged when raised and cleared) and in `ha status`. | — |
| Fixed timers | Every controller timer with its value, what it does and why it is fixed (see [Fixed timers](#fixed-timers)). | Fixed in the build: together they are the failover's safety argument. |
| Files | What the pairing and the controller write, and whose each file is (see [Files](#files)). | — |

A change of the upstream router or transit BFD waits in the bottom bar: **Review & apply** runs each
as a dry run first and lists its steps, **Apply** runs them. Both are audited.

### Actions

Each asks for a confirmation that says what it does to the service.

| Action | Does | Needs |
|---|---|---|
| Switch over | The active node releases the floating addresses and the API; the standby takes over once it is eligible and exclusive. Both nodes keep answering on their own node addresses throughout; clients of a floating address see a gap of about 20 seconds. Works in maintenance mode too. Disabled, with the reason, while the standby could not take over. | `ha.write` |
| Maintenance mode | Stops automatic failover decisions on both nodes while you work on the pair. Takes a reason, kept in the audit log and shown while maintenance is on. | `ha.write` |
| Bring the standby up to date | Asks the standby to render the DNS version in force now (see [The pair deploy](#the-pair-deploy-and-the-degraded-state)). | `ha.write` |
| Re-seed the standby | From the active node: the standby archives its data and the active node seeds it again. No failover is possible until it is done; the active node keeps serving. | `ha.write` |
| Archives on this node | The data archives taken before re-seeds, and the identity and keys a dissolve or a leave set aside. | `ha.read` |
| Forced release | The active node gives the active role up now, even with no standby able to take over: the floating addresses then go unanswered (each node keeps answering on its own node address). Type `release node <id>` to confirm. | `ha.write` |
| Replace a failed node | Opens Pairing in replace mode (see [Replacing a failed node](#replacing-a-failed-node)). | `ha.write` |
| Dissolve the pair | **Show the steps** runs a dry run; **Dissolve** (type `dissolve the pair`) turns this active node into a single node that keeps serving, while the peer is powered off. See [Dissolving a pair](#dissolving-a-pair). | `ha.write` |

A forced promotion is not offered on the page: the node to promote has no web UI while it is not
active. See [Commands for the exceptional case](#commands-for-the-exceptional-case).

### Pairing

The tab first lists the prerequisites (above), then offers one of two paths:

- **Make a pair** (this node becomes node a). See [Pairing from the web UI](#pairing-from-the-web-ui).
- **Join a pair as standby** (a freshly installed node becomes node b): **Make a join code** shows
  the node's HTTPS certificate fingerprint, its WireGuard public key and a one-time code valid
  15 minutes.

On the active node of a pair, the tab offers **Replace the failed peer** instead.

### History

Role changes with their reasons and the controller's alerts raised and cleared (from its journal on
this node), and the HA actions of the audit log with who, the result and the details, newest first.
Filters: kind (role changes, alerts, actions), text (also alert keys and user names) and how far
back (1 to 90 days, 14 by default).

### The standby page

A node that is paired and not active shows the standby page instead of the app. It has no sign-in.
It shows:

- the node's role, and the active node's address, to sign in there;
- the join's steps, while a join is running or just finished;
- the same status as the Overview, read-only;
- **Leave the pair** (see [Leaving a pair](#leaving-a-pair)): an administrator's username, password
  and one-time code, **Check first** for a dry run, and, when the other node is silent or reports
  this node lost, a forced leave with the typed confirmation `leave the pair`.

### Alerts

| Alert | Level | Means |
|---|---|---|
| A router outside the pair announces a floating address | critical | Neither node takes over while it does: remove the address there. |
| Isolated | critical | The active node is not attached to the upstream router. After 30 s, with the peer attached, it gives the floating addresses up. |
| Own cost | warning, critical after 30 s | The active node's router-LSA does not carry every floating address at `60000 − term`; the controller corrects `frr.conf` and logs it. |
| Peer silent but routed | warning | No heartbeat from the peer on either path, but the upstream router still reaches it: no takeover while it is routed. |
| Pair degraded | warning | For 2 minutes the standby could not take over (not eligible, not attached, or not heard). This is the controller's alert; the pair deploy's own degraded state is shown separately on the Overview. |
| Waiting for the routers | warning | A node that is not active is not attached to the upstream router. |
| DR is not the upstream router | warning | The transit network's DR is another router; check its OSPF priority. |
| Identity differs | critical | The two nodes' pair settings (floating set, upstream router, router IDs) differ: neither takes over from the other. |
| Heartbeats fail authentication | critical | The two nodes' pair keys differ. |
| Promoted with data behind, data archived before a re-seed, archive failed | critical / warning | See [Data after a failover](#data-after-a-failover). |
| Floating address outside the active node | critical | A node that is not active still had a floating address up, or still announced one: it removed it at once. |
| Watchdog not fed, reboot-loop guard, node rebooted itself | critical | See [Watchdogs](#watchdogs). |
| Maintenance for over an hour, term over 50000 | warning | |
| One heartbeat path down | warning | The peer is heard on one path only: failover still works, but a second fault would leave the pair blind. |
| Replication broken | warning | The standby's replication from the active node fails; it falls behind and cannot take over. Re-seed it if it does not recover. |

## Pairing

Node **a** is the node the pair is made from; it keeps serving throughout. Node **b** is a freshly
installed host with the same version and interface names. Adopt and join record each node's own
network cards (name and MAC address) in its `node.yaml`, so each node pins the shared interface
names to its own cards.

### Pairing from the web UI

1. **On node b** (fresh install, signed in as an admin): High availability › Pairing › **Join a
   pair as standby** › **Make a join code**. The page shows node b's HTTPS certificate fingerprint
   (SHA-256), its WireGuard public key and a one-time join code: valid 15 minutes, used once,
   burnt after five wrong attempts. The code is shown once; a new code replaces an open one.
2. **On node a**: High availability › Pairing › **Make a pair**.
   - *The joining node*: node b's management IPv4 address (no port: node a always connects to the
     web UI's port, `http.listen`), **Read its certificate**, the fingerprint node b's page shows
     (pasted and compared: the page says whether they match) and the join code.
   - **Read its certificate** is a bounded probe: node a's agent connects to that address on the
     web UI's port, runs the TLS handshake only (without trusting the certificate), sends nothing
     after it and closes. It gives up after 5 seconds. It refuses anything but an IPv4 address;
     loopback, link-local, multicast, unspecified and broadcast addresses; node a's own addresses
     and its DNS service addresses. Each session may probe 10 times a minute, and every probe is
     audited (`ha.pairing.peer_certificate`, with its target).
   - *Addresses*: the upstream router ID, and the management, transit, loopback and pair link
     addresses of both nodes (the same fields as `ha adopt`; all IPv4 and distinct).
   - **Check the pairing**: node a greets node b over HTTPS pinned to the confirmed fingerprint and
     proves the code, then runs the pre-checks (same product and version, node b's WireGuard key,
     node a carries its transit address, node b has the transit interface of the same name, the
     management address node b's page was opened at) and `ha adopt --dry-run`, and lists every
     step. Nothing has changed yet.
   - **Start** runs adopt on node a, makes the pair bundle in memory, sends it to node b and follows
     node b's join. Both pages show the steps; node b's web UI restarts into the standby page at
     the end and shows the join's steps there too.
3. If a step fails, the session stops there and shows the error; **Retry** goes on from that stage
   (a failed join on node b runs again there, within 24 hours of the bundle). **Cancel** forgets a
   session that is not running.

How the bundle travels: both nodes derive two keys from the code and node b's certificate
fingerprint. Node a's messages carry an HMAC under the first key, so the code itself never crosses
the network; node b answers with its own proof and a one-time nonce. The bundle (the same content as
`ha bundle`, with the secrets) is sealed with AES-256-GCM under the second key, bound to that nonce
and to node b's fingerprint, and sent over HTTPS pinned to that fingerprint. Replays, messages more
than two minutes off node b's clock and a second bundle are refused, and the endpoints are rate
limited per source address. Node b writes the opened bundle only under
`/var/lib/easydns/ha/pairing/` (root, 0600) for the join. No secret is shown or logged. Each step is
audited (`ha.pairing.offer`, `ha.pairing.check`, `ha.pairing.start`, `ha.pairing.retry`, and on
node b `ha.pairing.peer_hello`, `ha.pairing.peer_bundle`). The pairing runs in the agent, as root,
so it survives the web UI restarts that adopt and join cause.

The API operations behind these steps:

| Step | Operation |
|---|---|
| Node b: make or cancel the join code | `POST` / `DELETE /api/v1/ha/pairing/offer` |
| Node a: read the joining node's certificate | `GET /api/v1/ha/pairing/peer-certificate` |
| Node a: check, start, retry, cancel | `POST /api/v1/ha/pairing/session`, `POST /api/v1/ha/pairing/session/confirm`, `POST /api/v1/ha/pairing/session/retry`, `DELETE /api/v1/ha/pairing/session` |
| Either node: the wizard's state | `GET /api/v1/ha/pairing` |
| Node b: the join's progress (no sign-in, also on the standby) | `GET /api/v1/ha/pairing/progress` |

### Pairing on the command line

As root, with `easydns-agent ha`. The pairing commands, replace, dissolve, leave and transit-bfd
take `--dry-run`, which changes nothing and prints every step. Each is idempotent: run it again
after a failure and it goes on from where it stopped. No command prints a secret: the files that
hold one are named, never shown.

| # | Where | Command | What it does |
|---|---|---|---|
| 1 | node b | `easydns-agent ha keygen` | Makes node b's WireGuard key and prints its public key. |
| 2 | node a | `easydns-agent ha adopt --upstream-rid 198.51.100.1 --management 192.0.2.11 --transit 198.51.100.11 --loopback 203.0.113.11 --link 203.0.113.251 --peer-management 192.0.2.12 --peer-transit 198.51.100.12 --peer-loopback 203.0.113.12 --peer-link 203.0.113.252 --peer-wireguard-key KEY` | Converts the live single node into node a while it keeps serving (below). `--loopback` is the node's own DNS address (`ns1` here); `--link` the node's /32 inside the pair link. Asks for confirmation unless `--yes`. |
| 3 | node a | `easydns-agent ha bundle --out /root/easydns-ha-bundle.yaml` | Writes the pair bundle for node b (mode 0600): the pair key, the MariaDB replication passwords, the key-encryption key of the secret store, both identities, the transit interface, the upstream router and the floating /32s. |
| 4 | | `scp /root/easydns-ha-bundle.yaml root@<node b>:` | The bundle travels only over SSH. |
| 5 | node b | `easydns-agent ha join --bundle /root/easydns-ha-bundle.yaml` | Makes node b the standby (below). Delete every copy of the bundle afterwards. |
| 6 | both | `easydns-agent ha status` | Shows the role, the peer, health, the OSPF reading, the watchdog, alerts and the replication position. |

Other commands:

| Command (root) | Does |
|---|---|
| `easydns-agent ha set-upstream --upstream-rid ROUTER-ID` | Changes this node's upstream router (run on both nodes, maintenance mode on). It refuses a router the node's OSPF walk does not reach. Until both nodes carry the same value, neither takes over from the other. |
| `easydns-agent ha transit-bfd --enable\|--disable` | This node's OSPF BFD switch on the transit interface (set it on both nodes). |
| `easydns-agent ha render` | (Standby) renders this node's files from the replicated data now. |
| `easydns-agent ha reseed` | Re-seeds the standby: it archives its data, then the active node rebuilds it (run on either node). |
| `easydns-agent ha archives` | Lists what this node set aside: re-seed archives, and the identity and keys a dissolve or a leave took off it. |
| `easydns-agent ha replace --peer-wireguard-key KEY [--peer-hostname H]` | (Active node, peer gone) prepares for the replacement of the failed peer. |
| `easydns-agent ha dissolve [--yes]` | (Active node, peer gone) turns this node back into a single node. |
| `easydns-agent ha leave [--force] [--yes]` | (A node that is not active) takes this node out of its pair. |

**`ha adopt`** converts a node that serves, in this order:

1. Checks the host: the addresses given are its own, the network model is one a pair can serve, no
   network change waits for **Keep**, its OSPF walk reaches the upstream router, and no router
   outside the pair announces a floating address.
2. Writes the node identity, the WireGuard key and the pair key, the softdog files and the
   unattended-upgrades blacklist.
3. Writes the floating addresses under `/run` exactly as the persistent files carry them, and the
   active marker, before anything takes them out of the persistent files; brings up the pair link.
   Nothing goes down.
4. Configures MariaDB for the pair (binary log, GTID) and creates the replication accounts for the
   peer's link address. MariaDB restarts once, for a few seconds; named keeps answering.
5. Makes MariaDB writable (this node alone).
6. Starts the HA controller, which resumes as active (term 1): an active node without a peer stays
   active.
7. Restarts the web UI in paired mode, which applies the network and deploys the DNS plan in force
   through the normal deployment: the persistent files lose the floating addresses, and FRR takes
   the HA rendering through its reload delta. A network change with risks waits for **Keep** on the
   Network page, as every deployment does.

**`ha join`** makes a fresh node the standby:

1. Checks the bundle and the host; refuses while a router outside the pair announces a floating
   address.
2. Writes the identity, the keys and the host settings from the bundle, and seals the pair's
   key-encryption key for this host.
3. Brings up its transit address and the pair link.
4. Configures MariaDB as a replica (binary log, GTID, read-only).
5. Starts the controller as standby, unseeded.
6. Waits until the active node has seeded its database (a joined node asks for its first seed in
   its heartbeats; it never promotes before it has the data).
7. Renders its network and DNS files from the replicated data (`easydns-ha-render.service`), so
   named on node b serves the pair's plan on node b's own address, and waits up to a minute for its
   OSPF to reach the upstream router.

A promotion stops a rendering that is running before the node takes the floating addresses, and
none starts while the node is active.

## DNS on a pair

- **One plan, rendered per node.** The plan is saved once, on the active node, and replicated. Each
  node renders it for itself, with its own addresses. The renderer is deterministic and the serials
  come from the replicated deploy state, so both nodes serve identical unsigned zones with the same
  serial.
- **Listeners have a node.** On the DNS server page, each listener's **Node** is **Both nodes**,
  **Node a**, **Node b**, **Floating** or **Node loopback**. Give every node a listener of its own,
  usually **Node loopback**, and put the floating addresses on **Floating** listeners.
- **Name servers (HA pair).** The same page lists the pair's name servers, normally `ns1` on node a
  and `ns2` on node b. Every primary zone's apex NS set lists them, each name gets an address record
  at its node's loopback, and every zone's SOA names the first node a name server as the primary.
- **A single node refuses the pair's constructs**: listeners on **Node a**, **Node b** or **Node
  loopback**, and the HA name servers, are errors on a standalone server. See
  [Dissolving a pair](#dissolving-a-pair).
- **Each node's recursive cache is its own.** A switchover moves the recursive floating address to a
  node whose cache was already warm from its own clients.

### Signed and dynamic zones

Only one node may write a signed or a dynamic zone. The active node serves them as primaries. The
standby serves them as **secondaries of the active node**, transferred over the pair link with an
internal TSIG key (`easydns-ha`, hmac-sha256, generated for the pair and never shown).

Send dynamic updates to the authoritative floating address: it is always on the active node, and the
standby's copy follows by zone transfer. The standby refuses updates (it holds the zone as a
secondary and does not forward them). The zone's SOA names node a's name server (`ns1`) as its
primary, so an updater that finds its server from the SOA reaches the standby whenever node b is
active: give it the floating address. The updates made on the active node stay across a switchover
or a failover: the promoted node serves the zone from its own copy, and it signs a signed zone with
the same keys and a serial above its copy's. The node that steps down makes its standby copies from
its own current data (the zone with its journal, the signed copy for a signed zone) before named
loads them, so its own address keeps answering with the current data, never an older copy, until the
new active node's next transfer.

The DNSSEC key directory (`/var/lib/bind/easydns/keys`) is copied from the active node to the
standby over the pair link every 30 seconds (file sync, TCP 7845, a token derived from the pair key).
A promoted node therefore signs with the same keys, and the DS records in the parent zones stay
valid. A key that vanished on the active node goes to the standby's trash
(`/var/lib/easydns/ha/trash`, kept 30 days), never deleted outright; a pass that would trash a large
part of the directory is refused and alerted. The keys never leave the pair link, and no API, page
or log shows them.

## The pair deploy and the degraded state

A deployment on the active node works as on a single node: it deploys and verifies there first.
Then the active node asks the standby, over the pair link, to render the same version:

1. The request carries the version and the MariaDB GTID position it was written at.
2. The standby waits until replication reaches that position (60 seconds at most; otherwise the
   render fails with "replication is behind"), applies its network as it renders it, and renders
   BIND for its own view. The files go through the agent, which checks them with BIND's own tools
   as a deployment does: a set named rejects is never applied, and named keeps its last good files.
3. The standby reports: the state (`started`, `done` or `failed`), the version, the zones it serves
   with their serials, one line per step, and the error. The active node waits up to 180 seconds
   for the report.

The standby renders the plan, not the active node's files: changes made by hand to the files in
`/etc/bind` on one node (the configuration history's merged edits) are not carried to the other
node, and the standby's render replaces its own `/etc/bind` files whole. Make lasting changes in the
plan, so both nodes serve them.

A standby that fails or lags marks the pair **degraded**, with the reason and since when. The
active node is never rolled back: it serves the new version, and the standby serves the version it
had. Clients that hold both name servers may then see two versions until the standby catches up.

- `GET /api/v1/ha/status` carries `pair` on the active node: `degraded`, `reason`, `since`,
  `version` (deployed on the active node) and `standby` (the last render's report).
- **Bring the standby up to date** (Overview or Actions), or `POST /api/v1/ha/standby/sync`, asks the
  standby to render the version in force now and answers the pair deploy's state. It needs
  `ha.write` and is audited as `ha.standby.sync`. A node with no pair deploy answers 501
  `ha.not_available`.
- On the standby, `easydns-ha-render.timer` also renders from the replicated data on its own: 3
  minutes after boot, then 2 minutes after each run ends. The service skips itself on the active
  node.

The standby's render endpoint (`POST` and `GET /api/v1/ha/standby/render`) is for the active node
only: it is accepted only over the pair link, from the peer's link address, with the pair's render
token (derived from the pair key on both nodes, never shown). Elsewhere it answers 403
`ha.forbidden`; a wrong token 401 `ha.unauthorized`; before the first render, `GET` answers 404
`ha.no_render`; the active node answers 409 `ha.not_standby`.

## Switchover and failover

| Event | The floating addresses | Each node's own address |
|---|---|---|
| Planned switchover (Actions › Switch over, `POST /api/v1/ha/switchover`) | Move to the standby; a gap of about 20 seconds. | Answer throughout. |
| The active node crashes | Move to the standby once it is eligible and exclusive; a gap of about 40 to 55 seconds. | The failed node's address goes silent; the other node's answers throughout. |
| Forced release with no successor | Go unanswered. | Answer throughout. |

So clients that hold both name servers (the zones' NS records, core resolvers with `ns1` and `ns2`,
UE DNS with two slots) see no failover gap: they ask the other node. Clients of a single floating
address see the gap above.

There is no automatic failback. After a role change:

- **The web UI** of the new active node is at its own management address: sign in there. Each
  node's API restarts itself in the other mode when its role changes.
- **Configuration, users, roles, settings, the deploy history and the audit log** are replicated,
  so the new active node has them as of the last replicated change.
- **The DNSSEC keys** are those of the last file-sync pass (every 30 seconds).
- Anything held only in memory (live counters, recent samples of the old node) is not carried over.

## How the API behaves on the standby

The standby's database is a read-only replica, so its API runs in a reduced **standby mode**: it
runs no migrations, seeds nothing, writes nothing, has no sessions and starts no background job (no
deployment, no sources sync). It serves the web UI's standby page and these paths, none with a
sign-in:

| Path | Why |
|---|---|
| `GET /healthz` | Liveness. |
| `GET /api/v1/ha/role` | This node's role (nothing secret). |
| `GET /api/v1/ha/status` | The read-only status (roles, terms, health, heartbeat ages, replication positions, the peer's management address). |
| `GET /api/v1/ha/endpoint` | This node's API URL and CA certificate, with a MAC under a key both nodes derive from the pair key. The active node reads its peer's record and pins the CA it vouches for. |
| `GET /api/v1/ha/pairing/progress`, `POST /api/v1/ha/pairing/peer/retry` | The end of a pairing (the join's steps; a retry authenticated by the join code). |
| `GET /api/v1/ha/leave/token`, `POST /api/v1/ha/leave` | Leave the pair (the token is the browser's CSRF token). |
| `GET` / `POST /api/v1/ha/standby/render` | The pair deploy, for the active node over the pair link only. |

Every other `/api/` path answers 503 with the code `ha.standby`, except the **standby node scope**
below. An API client that stores both nodes' addresses asks `GET /api/v1/ha/role` and uses the node
that answers `active`.

### The standby node scope (the owner token)

An owned node's owner (EasyManager) manages a standby node directly, without a switchover. The
standby accepts **only the owner's API token** as a bearer token (no session, no cookie, no other
token however privileged), and only from the caller addresses in the owner record. The
operations are the active node's own, run on this node's agent; an operation outside the list
stays `503 ha.standby`, whoever asks. `x-standby: true` marks them in the OpenAPI document.

| Area | Operations |
|---|---|
| Status | `GET /system`, `GET /system/versions` |
| Services and logs | `GET /services`, `GET /services/{unit}/logs`, `POST /services/{unit}/action` (**restart only**, and never a unit of the active target: a standby runs none of those) |
| Time, host name, reboot | `GET`/`PUT /system/time`, `POST /system/time/sync`, `POST /system/time/set`, `GET /system/timezones`, `PUT /system/host`, `POST /system/reboot`, `GET /system/os-updates` |
| TLS | `GET`/`PUT /system/tls`, `POST /system/tls/issue`, `GET /system/tls/ca.pem` |

Refusals: `401 standby.auth_required` / `standby.invalid_token`, `403 standby.not_owner` (another
account's token) / `standby.source_not_allowed` / `standby.forbidden`, `409 standby.not_owned` (an
unowned node), `429 standby.rate_limited`, `503 standby.unavailable` (the replica did not answer).

The standby writes nothing to its replica. Each refusal and each change is written to the audit
queue `standby-audit.jsonl` in the state directory and sent to the active node over the pair
(`POST /api/v1/ha/peer/audit`: a batch signed with a MAC under the pair's endpoint key, accepted
only from the peer, within ten minutes, each entry once). The active node writes the entries to
its audit log with `details.at` (when it happened), `details.standby` (the node) and
`details.forwarded`. While the pair link is down the queue only grows; the backlog is sent when it
is back (every 15 s, oldest first). A standby that is promoted before that imports its own queue.
The time settings' configuration-history entry is not written for a change made on a standby.

## How split brain is prevented without fencing

A pair must never have two nodes serving the same floating addresses. EasyDNS does not power off
the other node through a hypervisor or a power switch. Each node decides only from what it can check
itself, and the upstream router acts as the referee: it forwards traffic for a floating address to
only one node, the one announcing it at the lowest cost.

1. **Each node reads its own OSPF database** every second and walks it from its own router-LSA:
   through each transit network to the routers the DR's network-LSA lists (both directions must
   list each other), and over point-to-point links. A router the walk reaches is *routed*; a router
   whose router-LSA carries one of the floating /32s is a *holder*. A failed or stale reading is
   *unknown*, and a node never decides anything from an unknown reading.
2. **A node takes over only while it is exclusive**: attached to the upstream router, the peer not
   a routed holder, and no router outside the pair announcing a floating address. If it can still
   see the old active node routed with the addresses, it waits, however long the heartbeats have
   been silent. In a partition, the side that keeps the upstream router keeps the service.
3. **The trigger, eligibility and exclusivity must hold together for 6 seconds.** The trigger is
   that the peer released, or was lost on both heartbeat paths for 3 seconds, or has not been a
   routed holder for 30 seconds while this node was attached; or that there is no active node (after
   a start, 60 seconds on node a and 90 seconds on node b). Just before the addresses come up, a
   fresh reading must still show this node exclusive.
4. **The newest term wins at the router.** A promotion raises the term and announces the addresses
   at `60000 − term`. If two nodes ever announce them at once (a partition heals), the upstream
   router already forwards to the lower cost, and the node with the older term stops at once.
5. **A node that is not active cannot send from a floating address.** Every node that is not active
   carries an nftables egress guard (table `inet easydns-ha-guard`) that drops any packet from a
   floating address leaving through any interface but loopback. Only the controller writes it: it
   removes the guard as the last step of a promotion and puts it back first whenever a node stops
   being active. The product's firewall never touches it.
6. **An active node that loses its routers stops.** Not attached for 30 seconds while the peer is
   attached, it removes the floating addresses. A node that is not active but still holds a
   floating address, or whose own router-LSA still carries one, does the same at once.
7. **A hung controller cannot hold the addresses.** See [Watchdogs](#watchdogs).

When an active node gives the role up:

| Rule | Cause | How |
|---|---|---|
| D1 | The peer is a routed holder with a lower cost (equal cost: node b yields). | kill |
| D2 | The peer is heard active with a higher term (equal: node b yields). | kill |
| D3 | This node is isolated from the routers while the peer is heard, attached and healthy. | kill |
| D4 | A critical check keeps failing (named not answering for 60 s) while the peer can take over. | release |
| D5 | The operator asks for a switchover. | release |

A release removes the floating addresses in order and turns the egress guard on. A kill turns the
guard on first and removes everything by force, for when the peer may already serve. Every step
that changes the host runs under a deadline: a promotion 90 seconds, a release 45 seconds, a kill
10 seconds. A promotion or release past its deadline is abandoned for a kill; a kill past its
deadline reboots the host (sysrq).

### Data after a failover

MariaDB replicates the whole server by GTID over the pair link, asynchronously. MariaDB starts
read-only on both nodes; the controller makes the active node's database writable when it promotes,
and re-asserts both roles every 5 seconds.

The data term protects against taking over with old data. A node whose data term is older than the
newest term known to have served is not eligible (`ha promote --force` can still promote it, with
an alert). A standby whose peer stopped holding waits up to 30 seconds (data grace) for replication
to catch up before it promotes anyway, with an alert.

When a node's data cannot follow the active node any more, it archives its own data before it asks
for a re-seed: a MariaDB dump of the `easydns` database goes to
`/var/lib/easydns/ha/archive/<UTC time>/` with the reason, and the newest three archives are kept.
If the archive fails, no re-seed is asked for and the node alerts.

### Watchdogs

The controller (`easydns-ha.service`) runs under systemd's unit watchdog (`WatchdogSec=10s`) and
arms the kernel's softdog (45 seconds). It feeds both only while its decision loop is ticking, its
action is inside its deadline, and its OSPF and health readers keep finishing their attempts. A hung
controller is killed and restarted in about 15 seconds and resumes its role; if no controller feeds
the softdog for 45 seconds, the host reboots. A clean stop disarms the softdog. After three unclean
reboots within 30 minutes the controller does not arm it again, stays in Fault and alerts
(reboot-loop guard).

`ha adopt` and `ha join` write `/etc/modules-load.d/easydns-ha-softdog.conf` and
`/etc/modprobe.d/easydns-ha-softdog.conf` (the unit also loads the module at every start, since
Ubuntu blacklists it), and keep unattended-upgrades away from the packages the pair upgrades itself
(`/etc/apt/apt.conf.d/51easydns-ha-no-auto-upgrade`: FRR, BIND, MariaDB, Galera and EasyDNS).

### Rotating the pair link keys

`POST /api/v1/ha/rekey` (`ha.write`, owner token for an owned node) runs `easydns-agent ha rekey` on
this node, either role: new WireGuard keys are made and staged on both nodes (`node`: `both`, the
default, `this` or `peer`), the public keys are exchanged over the management network between the
two APIs (`POST /ha/pairing/peer/rekey`, each message with a proof made with the pair key), then
both nodes switch together. `ha0` is down for about 2 to 5 seconds; the management heartbeat
keeps the pair up and nothing fails over. Each node keeps its old keys until the other confirmed
the new link and puts them back if it does not (a node left alone does so after 90 seconds).
`dry_run` lists the steps. It runs in the background (`GET /ha/operation`) and is audited as
`ha.rekey`. The command line equivalent is `easydns-agent ha rekey [--node both|this|peer] [--yes]`.

### Commands for the exceptional case

| Command (root, on the node) | Does |
|---|---|
| `easydns-agent ha release --force` | The active node releases now, even with no successor (the floating addresses go unanswered if none takes over). |
| `easydns-agent ha promote --force` | Promotes this node now, past eligibility (old data, failing checks), but never while another node holds the floating addresses. |
| `easydns-agent ha promote --force --override-routing --confirm "override routing"` | Also past exclusivity: only for an upstream router that keeps a dead node's router-LSA routed. Make sure the other node is off first. |

A forced promotion is refused through the API: only root on the node can run it. A forced release is
also offered on the Actions tab (admin, typed confirmation; `POST /api/v1/ha/force`). The controller
logs each with the caller, and an overriding promotion raises a critical alert.

## Maintenance and upgrades

Maintenance mode (Actions, or `POST /api/v1/ha/maintenance` with a reason) freezes the promotion
triggers and rules D3 and D4 on both nodes. D1, D2 and the safety nets always apply, and a planned
switchover still works. Maintenance on for over an hour raises an alert.

To upgrade a pair, run the installer (`sudo ./install.sh` from the new release) on one node at a
time:

- On a node of a pair, the installer puts the pair in maintenance mode for the upgrade and lifts it
  at the end. A pair you had already put in maintenance mode stays in it. If the installer fails, it
  tells you the pair is still in maintenance mode and how to lift it.
- It restarts the EasyDNS API and agent only; named is not touched. The HA controller restarts only
  when its binary or unit changed.
- Before the second node, check `easydns-agent ha status` on both nodes: the peer heard on both
  paths, the standby caught up, and the Overview's pair deploy not degraded.

See [Upgrade and roll back](upgrading.md) for the rest of the upgrade.

## Re-seed and archives

**Re-seed the standby** (Actions, `POST /api/v1/ha/reseed`, or `easydns-agent ha reseed` on either
node) rebuilds the standby's database from the active node. The standby archives its data first
(newest three kept); no failover is possible until the re-seed is done; the active node keeps
serving. The request travels in the heartbeats.

**Archives on this node** (Actions, `GET /api/v1/ha/archives`, or `easydns-agent ha archives`) lists:

| Directory | Holds |
|---|---|
| `/var/lib/easydns/ha/archive/<UTC time>/` | A MariaDB dump taken before a re-seed, with the reason. |
| `/var/lib/easydns/ha/dissolved/<UTC time>/` | The identity and the pair's keys and passwords a dissolve set aside (root only). |
| `/var/lib/easydns/ha/left/<UTC time>/` | The identity, the pair's keys and passwords and the controller's state a leave set aside, with a `REASON` (root only). |

Nothing deletes the dissolve and leave directories.

## Replacing a failed node

When one node is gone for good, the active node takes a freshly installed replacement, which takes
the failed node's identity: its node letter and its four addresses (management, transit, loopback,
pair link).

1. Power the failed node off. Install EasyDNS on the replacement with the failed node's management
   and transit addresses and the same interface names. To reuse the failed node itself, take it out
   of the pair first: **Leave the pair** on its standby page, or `easydns-agent ha leave --force`
   (see [Leaving a pair](#leaving-a-pair)); it then offers a join code like a fresh node.
2. On the replacement: Pairing › Join a pair as standby › **Make a join code**.
3. On the active node: Actions › **Replace a failed node** (or Pairing › Replace the failed peer):
   the replacement's address, fingerprint and code. The check refuses unless the peer is gone (a
   fresh status, this node active and attached, no action running, the peer announcing nothing and
   silent on both heartbeat paths for 10 seconds), then runs `ha replace --dry-run`. **Start**
   records the replacement's WireGuard key and recreates the pair link for it (DNS keeps being
   served), makes the bundle and sends it; the replacement joins as the standby and is seeded.

While the failed node is gone, its own address (`ns1` or `ns2`) is unanswered: clients that hold
both name servers use the other one.

On the command line: `easydns-agent ha keygen` on the replacement; on the active node
`easydns-agent ha replace --peer-wireguard-key KEY` and `easydns-agent ha bundle --out FILE`; copy
it over; `easydns-agent ha join --bundle FILE` on the replacement.

## Dissolving a pair

Actions › **Dissolve the pair**, `POST /api/v1/ha/dissolve`, or `easydns-agent ha dissolve` as root,
turns the active node back into a single node that keeps serving. It runs only on the active node
while the peer is powered off (the same checks as for a replacement: the peer silent on both paths
for 10 seconds and announcing nothing).

A single node refuses the pair's constructs in the DNS plan: listeners on **Node a**, **Node b**
or **Node loopback**, and the **Name servers (HA pair)** list. The single-node redeploy (step 6)
converts the plan in force first, with this node's identity in the pair that ended (from the
dissolve archive): the **Node loopback** listener becomes a listener on this node's own loopback
address; the other node's listeners are removed and this node's lose their node role; **Floating**
listeners stay; the **Name servers (HA pair)** list is removed, and what it gave the zones is
written into them for this node: its name servers stay in every primary zone's apex NS set with an
address record at its loopback (so a zone's own NS record naming them keeps its glue), and the
other node's names leave the NS sets. The converted plan is deployed as the plan in force
(source `ha-single` in the history, the conversion first in the version's summary); the draft
becomes it too, or, when it had changes of its own, is converted the same way.

In order, each step safe to run again (a `DISSOLVING` marker lets a failed run resume):

1. Checks this node and the peer.
2. Stops and disables the controller and the rendering timer (the node keeps serving), deletes the
   egress guard table, and removes the softdog and unattended-upgrades files.
3. Moves the identity and the pair's keys aside into `/var/lib/easydns/ha/dissolved/<UTC time>/`
   (nothing is deleted): `node.yaml`, `/etc/easydns/ha/` and the WireGuard key.
4. Removes the pair link's networkd files and deletes `ha0`.
5. Releases the database: MariaDB stops replicating, is writable, and no longer binds to or waits
   for the pair link. Nothing restarts; the data stays.
6. Redeploys the network and the DNS plan in force as a single node (the web UI restarts, about 5
   seconds): the persistent files carry the floating addresses again (the same addresses: nothing
   goes down). A network change with risks waits for **Keep** on the Network page.
7. Clears the role's files under `/run`, and prints a summary.

A dissolve that stops after step 3 leaves a node that already reads as a single node. Its High
availability page then shows **The dissolve stopped half-way** with the steps and **Finish the
dissolve**, which is the same as running `easydns-agent ha dissolve` again (or `POST
/api/v1/ha/dissolve` with the confirmation `dissolve the pair`). Reboot at a quiet moment
afterwards, so nothing of the pair remains under `/run`.

The other node still holds a copy of the DNS configuration and the database. Before you use it
again, take it out of the pair (next section) or reinstall it. To pair again, make a new pair from
the web UI or the command line.

## Leaving a pair

Dissolve runs on the node that stays; **leave** runs on the node that goes. On a node that is not
active, its standby page's **Leave the pair**, `POST /api/v1/ha/leave`, or `easydns-agent ha leave`
as root, takes it out of its pair. It never redeploys: afterwards the node serves nothing (named is
stopped and disabled, since its files are the pair's), starts nothing at boot, and offers a join
code again, for a new pair or as the replacement in a Replace.

It refuses while this node is active, promoting or demoting, while an action is in progress, while
the node still holds the active marker (even with the controller stopped), and while a network
change waits for confirmation. Then it asks the other node's `GET /api/v1/ha/role` on the
management path and on the pair link:

| The other node answers | Leave |
|---|---|
| A single node (it dissolved the pair), or paired with another WireGuard key (it replaced this node) | Runs. |
| It counts this node as its peer and reports it lost on both paths for 10 s or more (this node is the failed one) | Only with `--force` (on the page: type `leave the pair`); then Replace this node from it, or dissolve the pair there. |
| No answer on either path | Only with `--force`: the pair is left with no standby, and the other node, when it returns, runs alone (dissolve the pair on it, or Replace this node from it). |
| It counts this node as its peer and hears it, or its controller publishes no status | Refused, also with `--force`: stop this node's controller (`systemctl stop easydns-ha`) and dissolve the pair on the other node, or wait until it reports this node lost. |

In order, each step safe to run again (a `LEAVING` marker lets a failed run resume):

1. Checks this node and the peer (above).
2. Stops and disables the controller and the rendering timer, deletes the egress guard table,
   removes the softdog and unattended-upgrades files, and stops and disables named. This node's own
   address stops answering: clients use the other node's.
3. Moves the identity, the pair's keys and passwords, the controller's state and the record of the
   view named served (`bind-role.json`) aside into `/var/lib/easydns/ha/left/<UTC time>/` with a
   `REASON` (nothing is deleted). A later pairing therefore transfers the signed and dynamic zones
   from its new active node again, whatever copies this node kept.
4. Removes the pair link's networkd files and deletes `ha0`.
5. Releases the database as dissolve does: MariaDB stops replicating and is writable, so the node's
   web UI signs administrators in again as a single node. The contents stay; a new pairing or a
   Replace re-seeds them from the active node.
6. Clears the role's files under `/run`, and prints a summary.

A leave that stops after step 3 leaves a node that already serves its web UI as a single node (sign
in as usual). Its High availability page then shows **The leave stopped half-way** with the steps
and **Finish the leave**, the same as `POST /api/v1/ha/leave/finish` or running `easydns-agent ha
leave` again; the other node is not asked again.

The standby page has no sign-in, so `POST /api/v1/ha/leave` authenticates each call:

- **From a browser**: an administrator's username, password and one-time code, checked against the
  node's read-only copy of the users with the sign-in's rules (rate limits per address and per user,
  the lockout, one generic error, a one-time code used once), plus a CSRF token from
  `GET /api/v1/ha/leave/token` (single use, 10 minutes) in `X-CSRF-Token`. A passkey-only account
  uses the command line.
- **From an API client**: an API token with `ha.write` (for example a service account's) as the
  bearer token; no credentials and no CSRF token.

`dry_run` lists the steps. `force` needs `confirm: "leave the pair"`; a refusal that only a forced
leave may pass answers `needs_force`. The active node answers 409 `ha.leave`: switch over first. The
leave and every refused sign-in are audited (`ha.leave`, `ha.leave.auth_failed`): to the journal at
once, and into the audit log when the node can write it again (after the leave).

## Ports of the pair

On a node of a pair, the firewall (`/etc/easydns/firewall.nft`) opens these ports to the peer.
Everything else arriving on `ha0` is dropped.

| From | To this node | Port | For |
|---|---|---|---|
| The peer's transit address | Any | UDP 51844 | The pair link (WireGuard `ha0`). |
| The peer's management address | This node's management address | UDP 7843 | Heartbeat, path 2 (management). |
| The peer's link address, on `ha0` | Any | UDP 7843 | Heartbeat, path 1. |
| The peer's link address, on `ha0` | Any | TCP 3306 | MariaDB replication. |
| The peer's link address, on `ha0` | Any | TCP 7845 | File sync (the DNSSEC key directory). |
| The peer's link address, on `ha0` | Any | UDP 53, TCP 53 | DNS between the nodes: NOTIFY, queries and zone transfers to the standby. |
| The peer's link address, on `ha0` | Any | TCP, the web UI's port (`http.listen`, 8443 by default) | The pair deploy (the standby render). |

Pairing from the web UI also needs the web UI's port between the management addresses. The pair
link's addresses are /32s inside `ha0` and are never announced.

## Fixed timers

| Timer | Value | Does |
|---|---|---|
| Heartbeat interval | 0.3 s | Each node sends a heartbeat on both paths this often. |
| Peer lost | 3 s | No valid heartbeat on either path for this long: the peer counts as lost. |
| Confirmation | 6 s | Eligibility, exclusivity and a trigger must hold together this long before a node promotes. |
| Peer not routed | 30 s | The peer not a routed holder this long, while this node is attached: the peer is gone. |
| Isolated active | 30 s | An active node not attached this long, while the peer is attached, gives the role up. |
| Start-up wait, node a / node b | 60 s / 90 s | After a start, how long each node waits for a peer it has not heard. |
| Data grace | 30 s | How long a standby waits for replication before it promotes anyway (with an alert). |
| Unit failure | 60 s | A critical check failing this long counts as unhealthy. |
| Flap hold | 10 min | A node that gave the role up for its health does not get it back within this time. |
| Liveness | 15 s | Both nodes alive and neither holding this long: the first-ranked node promotes. |
| Own cost critical | 30 s | The own-cost alert turns critical. |
| Pair degraded | 2 min | No standby that could take over for this long raises the alert. |
| Maintenance alert | 1 h | Maintenance on this long raises an alert. |
| Reconcile | 5 s | The controller re-applies the role (addresses, cost, database). |
| Promotion / release / kill deadline | 90 s / 45 s / 10 s | See [How split brain is prevented](#how-split-brain-is-prevented-without-fencing). |
| Unit watchdog / softdog | 10 s / 45 s | See [Watchdogs](#watchdogs). |

## Files

| Path | Whose | Note |
|---|---|---|
| `/etc/easydns/node.yaml` | Pairing | This node's identity. The upstream router and transit BFD change on the page or with `ha set-upstream` / `ha transit-bfd`; the addresses are fixed once paired. |
| `/etc/easydns/ha/` | Pairing | The pair key and the replication passwords (root only, never shown). |
| `/etc/frr/frr.conf` | Shared | Hand edits win, except the `ip ospf cost` lines of the floating addresses: the controller puts `60000 − term` back and logs it. |
| `/run/easydns/ha/` | Controller | The active marker, the applied role and the published status (gone at reboot: a node always boots as standby). |
| `/run/systemd/network/*.network.d/ha.conf` | Controller | The floating addresses, on the active node only. Each node's own address stays in its persistent files. |
| nftables table `inet easydns-ha-guard` | Controller | The egress guard on every node that is not active. |
| `/var/lib/easydns/ha/` | Pairing, controller | The standby render's request and report, the archives, the trash, and the dissolve and leave directories. |
| `/etc/modules-load.d/easydns-ha-softdog.conf`, `/etc/modprobe.d/easydns-ha-softdog.conf` | Pairing | The softdog and its 45 s margin. |
| `/etc/apt/apt.conf.d/51easydns-ha-no-auto-upgrade` | Pairing | Keeps unattended-upgrades away from the packages the pair upgrades itself. |

## Permissions

| Permission | Roles |
|---|---|
| `ha.read` | viewer, operator, admin, automation-readonly |
| `ha.write` | admin |

`ha.read` shows the page and the status; every action needs `ha.write`. An API token of a service
account with the admin role works the same way. Every action is written to the audit log
(`ha.switchover`, `ha.maintenance`, `ha.standby.sync`, `ha.reseed`, `ha.force_release`,
`ha.dissolve`, `ha.leave`, `ha.settings.*`, `ha.pairing.*`) and appears in the page's History.

### Error codes

| Code | Means |
|---|---|
| `ha.standby` (503) | This node is the standby: use the active node. |
| `ha.not_paired` | This node is not part of a pair. |
| `ha.not_standby` (409) | Only the standby renders. |
| `ha.no_controller` (503) | The HA controller is not running on this node (`easydns-ha.service`). |
| `ha.not_available` (501) | This node has no pair deploy. |
| `ha.standby_sync` (502) | Bringing the standby up to date failed. |
| `ha.forbidden` (403) | A standby render off the pair link. |
| `ha.unauthorized` (401) | A wrong or missing render token. |
| `ha.no_render` (404) | The standby has not rendered yet. |
| `ha.render` | The standby render could not run. |
| `ha.invalid` | A malformed request. |
| `ha.csrf` (403) | A browser leave without a valid CSRF token. |
| `ha.leave` | The leave was refused or failed (409 on the active node). |
| `ha.agent` (503) | The agent is not available. |
| `ha.pairing`, `ha.rate_limited` (429) | A pairing call refused, or too many from one address. |
| `auth.invalid` (401), `auth.rate_limited` (429), `auth.locked`, `auth.forbidden` (403) | Administrator credentials refused on the standby's leave (wrong, too many attempts, a locked or disabled account, or one the standby cannot check, such as passkey-only). |
| `auth.token_invalid`, `auth.token_expired`, `auth.token_revoked`, `auth.source_not_allowed` (401) | An API token refused on the standby's leave. |

## Troubleshooting

| Look at | For |
|---|---|
| `easydns-agent ha status` | Role, term, health, the OSPF reading, the peer on both paths, eligibility, the action in progress, the watchdog, alerts and replication. `single node` when there is no `node.yaml`. |
| `journalctl -u easydns-ha` | The controller: role changes with their reasons, alerts raised and cleared, corrections (cost, database role), forced commands. |
| `journalctl -u easydns-ha-render` | The standby's renders (network and DNS), with what each did. |
| The Overview's Pair deploy card, or `GET /api/v1/ha/status` (`pair`) | Why the standby does not serve the version in force. |
| `GET /api/v1/ha/operation` | The steps and result of the last dissolve, upstream router or transit BFD change. |

Common cases:

- **The standby cannot take over: data behind.** Check Replication on the Overview; if it does not
  recover, re-seed the standby.
- **The pair deploy is degraded with "replication is behind".** Replication was slower than 60
  seconds; once it catches up, **Bring the standby up to date**.
- **Neither node takes over: identity differs.** Compare the two nodes' `node.yaml` on the Settings
  tab (upstream router, floating set, router IDs).
- **A router outside the pair announces a floating address.** Remove it there; no node promotes
  while it does.
- **The standby's own address does not answer.** Check that named runs on it and that the DNS server
  page has a listener for that node (usually **Node loopback**).
