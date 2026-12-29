---
title: High availability
summary: A pair of EasyDNS nodes that both serve DNS (ns1 and ns2) with one active control plane, how the floating service addresses move without two nodes ever holding them, the pair deploy and its degraded state, signed and dynamic zones on the standby, the High availability page, the standby page, pairing, replacing a node, dissolving and leaving.
order: 12
routes: [/ha]
tags: [ha, high availability, pair, active, standby, failover, switchover, split brain, fencing, ospf, upstream router, floating, floating cost, term, data term, maintenance, watchdog, softdog, egress guard, alerts, pairing, join code, fingerprint, re-seed, dissolve, replace, leave, transit bfd, ns1, ns2, pair deploy, degraded, standby sync, secondaries, dnssec keys]
---

A pair is two EasyDNS hosts. **Both run named** and answer on their own address: node a is
**ns1**, node b is **ns2**, each on its loopback /32 (its OSPF router ID, always announced). One
node is **active**: it owns the web UI and the API, the database writes, deploys, the appliance
sync and the **floating service addresses** (the authoritative and recursive /32s and adopted
legacy DNS addresses). The **standby** keeps a replicated copy (MariaDB), renders the same DNS
version from it and takes over the active role within seconds when the active node fails, or on
a switchover. A pair needs a routed (L3) installation.

Clients that hold both name servers (NS records, resolvers, two DNS slots) see no failover gap.
Clients that hold one floating address go unanswered for about 20 s on a switchover, 40 to 55 s
when the active node crashes.

## Concepts

| Term | Meaning |
|---|---|
| Active, standby | The node with the control plane and the floating addresses; the node that waits with a replicated copy. Both serve DNS on their own address. |
| Promoting, demoting, fault | Taking the role; giving it up; a node that cannot hold the floating addresses and never promotes until it is healthy again. |
| ns1, ns2 | Node a's and node b's own name server addresses. They never move. |
| Floating | The service /32s only the active node announces; they move with the role. |
| Term | Raised by every promotion. |
| Floating cost | The OSPF cost the active node announces the floating addresses with: `60000 − term`, so the newest active node always has the lowest cost. |
| Upstream router | The router both nodes attach to on the transit network (`upstream_rid` in `/etc/easydns/node.yaml`), ideally the transit network's DR. |
| Attached | The node's own OSPF database has a path from its router-LSA to the upstream router. |
| Exclusive | Attached, and no other router announces a floating address. |
| Data term | The newest term whose data the node holds in full. |
| Maintenance | No automatic failover while you work on the pair; a planned switchover still works. |
| Health | named answers a DNS query on the node's own address within a second (a node with no DNS deployment yet is healthy). |

## Signed and dynamic zones

The standby serves signed (DNSSEC) and dynamic zones as **secondaries of the active node**, over
the pair link, so it never signs or takes updates on its own. The DNSSEC key directory is copied
to the standby, so a promoted node signs with the same keys and the DS records at the parent stay
valid. The other zones are rendered on both nodes from the same plan, with the same serials.

Send dynamic updates to the authoritative floating address, which is always on the active node:
the standby refuses them. The zone's SOA names `ns1` (node a) as its primary, so an updater that
finds its server from the SOA would reach the standby whenever node b is active.

## The pair deploy

A deploy runs on the active node first (deploy and verify, as on a single node). Then the active
node asks the standby, over the pair link, to render the same version once replication has
reached it, and reads its report: the state (started, done, failed), the version, the zones it
serves with their serials, what it did and the error. A standby that fails or lags marks the pair
**degraded**, with the reason and the time: the active node serves on and is never rolled back
for it, but a failover now would serve the standby's older version.

The standby renders the plan, not the active node's files: changes made by hand to `/etc/bind` on
one node are not carried to the other. Make lasting changes in the plan.

The Overview shows a degraded pair in a red banner and in the **Pair deploy** card. Fix the cause,
then **Bring the standby up to date** (Overview or Actions): the standby renders the version in
force now. The standby's own timer (`easydns-ha-render.timer`) also renders every two minutes.

## How split brain is prevented

There is no fencing: no node powers the other one off. The upstream router is the referee: it
forwards a floating address to one node only, the one announcing it at the lowest cost.

1. Each node reads its own OSPF database every second and walks it from its router-LSA. A failed
   or stale reading is *unknown*, and nothing is decided from it.
2. A node takes over only while it is **exclusive**. While it still sees the old active node
   routed with the addresses, it waits, however long the heartbeats have been silent.
3. The trigger, eligibility and exclusivity must hold together for a few seconds, and a fresh
   reading must still show exclusivity just before the addresses come up.
4. A node that is not active cannot send from a floating address: an nftables egress guard
   (`inet easydns-ha-guard`) drops such packets.
5. Every action has a deadline, and a watchdog (systemd and the kernel softdog) restarts a hung
   controller or reboots the host.

An active node gives the floating addresses up by these rules (the reason names the rule):

| Rule | Cause | How |
|---|---|---|
| D1 | The peer is a routed holder at a lower cost (equal: node b yields). | kill |
| D2 | The peer is heard active with a higher term (equal: node b yields). | kill |
| D3 | This node is isolated from the routers while the peer is heard, attached and healthy. | kill |
| D4 | named keeps failing on this node while the peer can take over. | release |
| D5 | The operator asked for a switchover. | release |

A release removes the floating addresses in order; a kill turns the egress guard on first and
removes them by force. Maintenance freezes D3 and D4. named keeps answering on the node's own
address in every case.

## The High availability page

**High availability** (sidebar, System group) is on the active node and on a single node; a node
that is not active shows the standby page instead. History (top right) lists the audit log's HA
actions.

| Section | Shows or does |
|---|---|
| Overview | A picture of the upstream router, both nodes (ns1, ns2, their own /32), the floating addresses on the node that announces them, the pair link, heartbeat, replication and pair deploy; the degraded banner; the Pair deploy card (version in force, the standby's last render, its zones and serials); both nodes side by side; whether the standby can take over now and why not; the OSPF reading; heartbeats; replication; the last role change; the alerts with what they mean. Refreshed every 2 s. |
| Settings | Both nodes' identity (read-only); the upstream router; transit BFD; heartbeat paths (UDP 7843) and the pair link (WireGuard, UDP 51844); alert delivery; the controller's fixed timers; the files HA writes. **Review & apply** shows the dry run first. |
| Actions | Switch over; maintenance on/off with a reason; bring the standby up to date; re-seed the standby; this node's archives; force release (type `release node <id>`); replace a failed node; dissolve the pair (type `dissolve the pair`). |
| Pairing | On a single node: what pairing needs, then **Make a pair** (this node becomes node a) or **Join a pair as standby** (a fresh node becomes node b). On the active node: replace the failed peer. |
| History | Role changes and alerts (the controller's journal) and the HA actions of the audit log; filter by kind, text and period. |

**Make Active** is on every node card of the cluster diagram (Overview), between the node's rows
and its floating addresses, for every pair (the core, EasyIMS, the ePDG and EasyDNS) and on every
host. On a standby it switches that pair over to the node: it asks first (what the switchover does
to the pair's users), then follows the pair until the node reports active (it says so after 90 s
if the node has not). The button asks this node's own API (POST `/ha/cluster/switchover` with the
pair and the node, the admin role), which forwards it to the pair. On the active node it reads
**Active Now**; otherwise it is disabled with the reason beside it (hover for what it means): this
host cannot reach the pair now (the reason its API gives; **Not Known** from an older version),
the admin role missing, the node down or not a standby, its copy behind, or, on this product's own
pair, the standby not healthy, attached or eligible.

`ha.read` (viewer and up) shows the page; every action needs `ha.write` (admin). A forced
promotion is never offered on the page: run `easydns-agent ha promote --force` as root on the node
to promote.

## The standby page

On the standby the API is read-only: it answers `503 ha.standby` on everything but its role and
status, the pairing's last steps, Leave the pair and, for the owner's API token only, the standby
node scope (status, services and logs with restart only, time, host name, reboot and TLS; its
audit entries go to the active node over the pair, and wait there if the link is down), and the
web UI shows the standby page: the
node's role, the active node's address (sign in there), the join's steps and the same status. An
app open on a node that steps down moves to the standby page by itself.

## Pairing from the web UI

1. On the fresh node (node b): Pairing › Join a pair as standby › **Make a join code**. It shows its
   certificate fingerprint, its WireGuard public key and a code valid 15 minutes, once, burnt
   after five wrong attempts.
2. On node a: Pairing › Make a pair. Enter node b's management IPv4 address, **Read its
   certificate**, paste the fingerprint node b shows (the page compares them) and the code; then
   the upstream router ID and both nodes' management, transit, loopback and pair link addresses.
3. **Check the pairing**: node a proves the code to node b over HTTPS pinned to that fingerprint
   (the code never crosses the network), runs the pre-checks and the dry run of every step.
4. **Start**: adopt on node a (it keeps serving), the sealed bundle, node b's join. Both pages show
   the steps; a failure stops there and **Retry** resumes.

The same works on the command line (`easydns-agent ha keygen`, `ha adopt`, `ha bundle`, `ha join`)
and through the API.

## Rotating the pair link keys

`POST /api/v1/ha/rekey` (or `easydns-agent ha rekey` as root) replaces the WireGuard keys of the
pair link on both nodes, or one (`node`: `both`, `this`, `peer`). The nodes exchange the new public
keys over the management network, each message proved with the pair key, and switch together:
`ha0` is down for about 2 to 5 seconds, the management heartbeat keeps the pair up and nothing
fails over. The old keys are put back if the other node does not confirm the new link. A dry run
lists the steps. The pair key, the replication passwords and the certificates do not change.

## Leaving a pair

On a node that is not active, the standby page's **Leave the pair** (or `easydns-agent ha leave` as
root) takes the node out of its pair: after the other node dissolved the pair or replaced it, or
(forced, type `leave the pair`) when the other node is silent or reports this node lost. It asks
the other node first and refuses while it still hears this node. named stops and is disabled; the
identity and keys go to `/var/lib/easydns/ha/left/`. The page has no sign-in: enter an
administrator's username, password and one-time code.

## Alerts

| Alert | What to do |
|---|---|
| A router outside the pair announces a floating address | Remove the address on that router: no node takes over while it is there. |
| Isolated | Check the active node's transit link and OSPF adjacency. |
| Pair degraded, waiting for the routers | The standby cannot take over: see why on the page. |
| DR is not the upstream router | Give the other routers on the transit network OSPF priority 0. |
| Identity differs | The nodes' pair settings differ (`node.yaml`). |
| Watchdog, reboot-loop guard | See `journalctl -u easydns-ha`. |
| One heartbeat path down | Fix the path named; failover still works on the other. |
| Replication broken | The standby falls behind; re-seed it from Actions if it does not recover. |

## See also

- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [DNSSEC](/docs/dns/dnssec)
- [Dynamic routing](/docs/network/dynamic-routing)
- [Backup and restore](/docs/operations/backup-and-restore)
