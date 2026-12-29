---
title: Dynamic routing
summary: Announce the host's service addresses and learn a default route and other prefixes with OSPF and BGP (FRR), behind an always-on import guard, with review, confirm and rollback.
order: 5
routes: [/network]
tags: [OSPF, OSPFv3, BGP, FRR, BFD, transit, advertise, import, guard, max-prefix, ASN, router ID, HMAC, MD5, drift, vtysh, frr.conf, easydnsctl, service address, L3]
---

Dynamic routing lets the EasyDNS host take part in your network's routing: it **announces** its own addresses (typically each service address as a `/32` on a dummy interface) to your routers, and **learns** routes from them, typically a default route and the subnets of your sites. It is set up on the **Dynamic routing** section of the [Network page](/network?tab=routing). For static routes and default gateways, see [Routing](/docs/network/routing).

## Concepts

### When to use it

Static routes are enough for most installations: one or two networks, one gateway. Dynamic routing is worth it when:

- the service addresses are routed (L3): each is a `/32` on a dummy interface that FRR announces, so it doesn't depend on one link or one subnet;
- the network already runs OSPF or BGP, and the service addresses should appear in it without static routes on every router;
- there are two transit links or two routers, and traffic should fail over between them in under a second (with BFD).

### OSPF, BGP and BFD

- **OSPF** (OSPFv2 for IPv4, RFC 2328; OSPFv3 for IPv6, RFC 5340) is an interior protocol: routers on a shared link find each other with multicast hellos, form **adjacencies**, and flood their links to each other. It suits a router in your own network. Both ends of a link must agree on the **area**, the **link type**, the hello and dead **timers**, the **authentication** and the **MTU**.
- **BGP** (RFC 4271) runs sessions to configured **neighbours** over TCP port 179. Each side has an **AS number**; the same AS on both ends is iBGP, different ones eBGP. It suits a provider edge, a data-centre fabric or a router that expects explicit sessions.
- **BFD** (RFC 5880) is a light hello between neighbours, every 300 ms by default. It tells OSPF and BGP that a neighbour is gone in under a second, instead of waiting for the dead interval (40 s) or the BGP hold time (180 s).

### A host, not a router

EasyDNS takes part in routing as a **host**: it announces only its own addresses and uses learned routes for its own traffic. It never forwards traffic for others (IP forwarding stays off), its OSPF router advertisements carry maximum metric so no neighbour computes a path through it, and it never re-announces anything it learned.

## How EasyDNS does it

EasyDNS runs **FRRouting** (FRR, from the Ubuntu archive). The installer puts it on the host and leaves it stopped; it starts when you set up routing and stops when you turn routing off. EasyDNS writes all of FRR's configuration (`/etc/frr/frr.conf` and `/etc/frr/daemons`) from the settings on the section, and starts only the daemons it needs: `zebra` and `staticd`, plus `ospfd`, `ospf6d`, `bgpd` and `bfdd` as configured.

### One change, one review, one rollback

Routing settings are part of the host network model, like interfaces and the firewall. **Review and apply** works as for any network change (see [Changes and rollback](/docs/network/changes-and-rollback)):

1. EasyDNS validates the settings and renders `frr.conf`. FRR itself checks the file (`vtysh -C`), and `frr-reload.py --test` computes what would change in the running configuration.
2. The review shows the `frr.conf` diff with secrets masked, and the routing impact: each change is labelled **hitless**, **resets a BGP session** or **drops an OSPF adjacency until both ends match**. Starting or stopping a protocol daemon restarts FRR, which drops every session; the review says so.
3. The change applies with a confirmation deadline. The pending panel shows the neighbours coming up live. Press **Keep the new settings** once they are up; otherwise the whole change, `frr.conf` included, is reverted at the deadline. If the host reboots inside the window, the boot guard restores the previous files before FRR starts.
4. After applying, EasyDNS checks that FRR's running configuration now matches the file exactly. A leftover difference in EasyDNS's own lines reverts the change at once; one in the Advanced snippet is shown as a warning.

The change is recorded as a **network.apply** job with each step's output and, once kept, as a version under **History** (top right of the Network page).

### What is announced

Only the prefixes you list under **Advertised networks** are announced, through a prefix list; nothing is redistributed unfiltered. Each prefix is announced over OSPF, BGP or both:

- **Service address**: an address on an interface that a service uses, usually a `/32` on a dummy interface;
- **Interface subnet**: a connected subnet;
- **Custom**: anything else, such as an aggregate. A custom prefix that no interface covers needs **Anchor**: a discard route that makes the prefix exist to announce. Traffic to the parts of it that no more specific route covers is dropped. OSPF announces a custom prefix only with **Anchor**.

Loopback, link-local and multicast prefixes and the default route can't be announced. A service address that becomes routed is reachable from beyond the neighbours; the review reminds you to check the firewall's sources for the services on it.

### What is learned: the guard

By default EasyDNS accepts **everything** the neighbours send, except what the always-on **import guard** rejects:

- routes to the management sources (Firewall section) and to your own browser's address at the time of the change, and every route that covers them, down to a `/1`;
- this host's connected subnets and its own announced prefixes, and every route that covers them;
- loopback, link-local, multicast, `0.0.0.0/8` and their IPv6 equivalents.

The guard comes first in the import policy, so neither the import setting nor the Advanced snippet can weaken it. After the guard, and before what you choose to learn, comes an optional rejection of your own: **Also never accept** lists further prefixes, written like the custom list (`192.0.2.0/24 le 32` is the prefix and everything inside it). Validation refuses **Prefer a learned default** when the import policy doesn't accept a default route. A **max-prefix** limit per BGP neighbour (1,000 by default, counting filtered routes) stops a neighbour from flooding the host: the session drops and retries after 15 minutes.

### A neighbour's own import policy

A BGP neighbour can have **its own import policy** (neighbour dialog, **Its own import policy**). Routes from that neighbour then go through it instead of the host's, while OSPF and the other neighbours keep the host's. It offers the same choices, **Also never accept** included, and the guard applies either way. **Prefer a learned default** belongs to the host's policy only. The neighbour list marks such a neighbour with what it accepts, and its **Received** view explains a filtered route with its own lists.

For example, to learn your site's subnets over OSPF but take only a default route from a provider edge over BGP, keep the host's policy at **Everything** and give the provider-edge neighbour its own policy, **Default route only**.

### Static routes stay primary

A static route beats a learned route for the same prefix. In particular, the static default gateway stays in use and a learned default route only takes over if that gateway's link goes down. To prefer a learned default, turn on **Prefer a learned default**: the static default becomes a floating route (distance 250) that applies only while no default is learned. The review warns that this changes the path to your browser if you reach the host through the default route.

### Firewall rules

The firewall opens exactly what routing needs, generated from the settings: OSPF (IP protocol 89) on the transit interfaces, BGP (TCP 179) from the configured neighbours only, and BFD (UDP 3784 and 3785, and 4784 for multihop neighbours) from the neighbours. Turning routing off removes them. See [Firewall](/docs/network/firewall).

### Secrets

OSPF keys and BGP passwords are kept in the secret store, never in the network model. The GUI shows only whether one is **stored**; `frr.conf` as shown in the GUI, the history and the logs has a placeholder instead. A new key or password is held as pending until the change is kept, and discarded if it is reverted. **Rotate** on a link or neighbour (also linked from the [Secrets page](/secrets)) generates or takes a new value; change it on the router within the confirmation window.

### Drift: changes made outside EasyDNS

EasyDNS compares what is running with what it applied, and shows a banner when:

- `frr.conf` was edited, or someone ran `write` in `vtysh`;
- FRR's running configuration differs from the file (someone changed it in `vtysh` without saving).

It never fixes drift by itself. The banner shows the difference and offers two ways forward, both through the normal review: **Re-apply EasyDNS's configuration** (the review says what is discarded), or **Capture into Advanced**, which copies the extra lines into the Advanced snippet as a draft (lines with secrets and removals are left out and listed).

## The setup wizard

**Set up dynamic routing** opens a wizard with four steps and a review. Every value can be changed later in the section.

### 1. Transit link

The interface that faces the router: an ethernet, bond or VLAN interface with a static IPv4 address (DHCP isn't allowed on a transit link). Add a VLAN on the Interfaces section first if you need one; a dedicated transit VLAN with a `/30` or `/31` is the usual choice. The wizard shows the interface's address, whether it is a point-to-point or shared segment, and its MTU (OSPF needs the same MTU on both ends). On a `/30` or `/31` it suggests the neighbour's address and a point-to-point link.

> [!WARNING]
> If the interface carries your management session (it holds the default gateway or the address you are connected to), the wizard says so. It is allowed: learned routes can never replace the path to the management sources, and a mistake is reverted at the deadline. A separate transit link or VLAN is still recommended.

### 2. Routing

| Setting | What it does | Default |
|---|---|---|
| **Router ID** | An IPv4 address that names this router in OSPF and BGP | Empty: picked when routing is first applied (an announced `/32` service address first, else the transit address) and kept from then on, because a new router ID resets every session |
| **OSPF** on, then per transit: **Area** | The area of the link, dotted quad or number | `0.0.0.0` (the backbone) |
| **Link type** | **Point-to-point** (one router on the link) or **Broadcast** (a shared segment with a DR election) | From the prefix length |
| **Authentication** | **HMAC-SHA-256** (recommended), HMAC-SHA-384, HMAC-SHA-512, HMAC-SHA-1 (key chains), **MD5 (legacy)** or **None** | HMAC-SHA-256 |
| **Key ID** and **key** | The same ID (1 to 255) and key on both ends; **Generate** makes a random key | ID 1 |
| Advanced: **Cost**, **Hello interval (s)**, **Dead interval (s)**, **BFD**, **Ignore MTU** | Link cost (empty: from the link speed), hello 10 s, dead 40 s, BFD on the adjacency, form the adjacency even when the MTUs differ | BFD on |
| Advanced, broadcast links only: **Priority** | The router priority in the DR election, 0 to 255. 0 keeps EasyDNS from ever becoming the DR or BDR, so the segment's routers keep those roles when EasyDNS restarts. At least one router on the segment needs a priority above 0 | 0 |
| **BGP** on: **Local AS** | This host's AS number: a private one is 64512 to 65534 or 4200000000 to 4294967294 | |
| per neighbour: **Neighbor address**, **Remote AS**, **Description** | The router's address on the transit and its AS. The same AS as the local one makes it iBGP | |
| **Authentication**, **Password** | **None** or a **TCP MD5 password** (RFC 2385), the same on both ends | None |
| Advanced: **Keepalive (s)**, **Hold time (s)** | Seconds | FRR's 60 and 180 |
| Advanced: **BFD**, **BFD strict** | Fast failure detection; strict keeps the session down until BFD is up | |
| Advanced: **eBGP multihop TTL**, **Update source** | For a neighbour that is not on a transit link: how many hops away (2 to 255), and the local address the session comes from | |
| Advanced: **Max prefixes**, **When exceeded**, **Retry after (minutes)** | The limit; **Close the session, retry later** or **Only log a warning**; and the retry time | 1,000, close and retry, 15 min |
| Advanced: **Shut down** | Keep the configuration but bring the session down | Off |

### 3. Advertise

What to announce: the host's service addresses and subnets are listed with what uses them; tick each one and choose **Announce over** OSPF, BGP or both. Add a custom prefix (with **Anchor** when nothing covers it) under **Custom prefixes**.

### 4. Learn

**What to learn**:

| Choice | Accepts |
|---|---|
| **Everything** (default) | Everything the guard and max-prefix allow |
| **Default route only** | A default route only |
| **Nothing (only announce)** | Nothing: this host only announces its addresses |
| **Custom list** | Prefixes you list, each optionally with `le N` or `ge N` |

The step lists what the guard always rejects, in plain words, and has **Also never accept** (one prefix per line) and **Prefer a learned default**.

### Review and apply

A one-line summary of the setup and anything still missing. **Review and apply** opens the normal network review.

## After setup: the section

| Card | What it shows |
|---|---|
| Status strip | FRR running or not, the router ID, the local AS, the OSPF areas, neighbours up, and whether prometheus-frr-exporter is on. An OSPF neighbour is up at **Full**, or at **2-Way** when it is a **DROther** (neither DR nor BDR): two such routers on a broadcast link stop at 2-Way by design (RFC 2328 §10.4) and get each other's routes through the DR. 2-Way toward the DR or BDR is not up yet |
| **Neighbors** | Every OSPF adjacency, BGP session and BFD session, live: state, uptime, prefixes received / accepted / sent, BFD, and the last problem with a hint. Click a BGP neighbour for its routes |
| **Links and neighbors** | The transits and BGP neighbours with **Rotate**, **Edit** and **Remove**; **Settings** (below), **Transit**, **BGP neighbor** |
| **Advertised networks** | What is announced, over which protocols, and to how many neighbours |
| **What this host learns** | The import choice, what is never accepted, and the default route behaviour |
| **Learned routes** | FRR's route table (all, BGP or OSPF), one row per prefix: the route FRR selected, whether it is used and why not, for example "a BGP route wins (distance 20 against 110)" or "filtered by the import policy", and the prefix's other sources under it ("also: ospf (not used), local": hover for why). 50 prefixes a page. And the OSPF database view |
| **Events** | Neighbour state changes since the API started. FRR's own log lines are under Logs, **Dynamic routing** |
| **FRR configuration** | The files EasyDNS writes (secrets masked), the file as applied, the running delta and the exporter settings; the **Advanced snippet** editor |
| **Turn dynamic routing off** | A normal change: FRR stops, learned routes are withdrawn, the routing firewall rules go. Keys and passwords stay in the secret store |

### Routing settings

**Settings** opens **Routing settings**:

| Setting | What it does | Default |
|---|---|---|
| **Router ID** | As in the wizard | Empty: picked once, then kept |
| **OSPF** | Turns OSPF on or off | |
| **Graceful restart** (OSPF) | Neighbours keep this host's routes while FRR restarts (restarting side; helper mode is always on) | Off |
| **BGP** | Turns BGP on or off | |
| **Local AS** | This host's AS number | |
| **Graceful restart** (BGP) | **Helper** (keep a restarting neighbour's routes), **Restart** (also ask neighbours to keep ours) or **Off** | Helper |
| **BFD multiplier**, **BFD receive (ms)**, **BFD transmit (ms)** | The BFD profile every link and neighbour with BFD on uses: missed packets before the peer is down, and the intervals | 3, 300, 300 |

Two settings exist in the API only, for now: OSPFv3 for IPv6 on the same transit links, with the same area, timers and key chain (`ospf.ipv6`), and the source address of this host's traffic to OSPF-learned destinations, usually a service `/32` (`source_address`). See [the API reference](/docs/api).

### A BGP neighbour's routes

The neighbour dialog has three views: **Advertised** (what this host sends), **Received** (everything the neighbour sent, filtered routes marked with the reason, such as the guard or an AS-path loop) and **Accepted**. **Soft refresh in** asks the neighbour to send its routes again; **Soft refresh out** sends this host's routes again. Neither resets the session.

### The Advanced snippet

FRR lines EasyDNS has no setting for (for example a route-map or a BGP neighbour option) can be added in Advanced mode. They are appended after EasyDNS's lines and checked by FRR in the review. Lines that set addresses, link settings, forwarding, the hostname, passwords or keys, or that save the running configuration, are refused: passwords and keys belong in the link and neighbour settings, where they are kept in the secret store. Lines that could weaken the guard or make the host announce more are refused too: anything naming EasyDNS's own route-maps, prefix-lists, key chains or BFD profile (`EASYDNS-...`), a neighbour's `route-map`, `default-originate` or `maximum-prefix`, `ip protocol ... route-map`, `redistribute`, `default-information`, `aggregate-address`, BGP `network` statements and `max-metric`.

## Worked examples

### OSPF to a router

A router at `192.0.2.1` on VLAN 40, area `0.0.0.10`, with HMAC-SHA-256 key ID 1. The service address `198.51.100.53/32` is on a dummy interface.

1. Interfaces section: add VLAN 40 with `192.0.2.2/30`, and a dummy interface with `198.51.100.53/32`; apply and keep.
2. Dynamic routing, **Set up dynamic routing**. Transit link: the VLAN. The wizard suggests point-to-point.
3. Routing: OSPF on, area `0.0.0.10`, HMAC-SHA-256, key ID 1, **Generate** a key and set the same on the router.
4. Advertise: tick `198.51.100.53/32`, over OSPF.
5. Learn: **Everything**.
6. Review and apply. In the pending panel, wait for the OSPF neighbour to reach **Full**, then **Keep the new settings**.

On the router (FRR or similar syntax):

```sh
interface vlan40
 ip ospf area 0.0.0.10
 ip ospf network point-to-point
 ip ospf authentication key-chain TRANSIT
key chain TRANSIT
 key 1
  key-string <the same key>
  cryptographic-algorithm hmac-sha-256
```

### BGP to a provider edge

A provider edge at `203.0.113.0` in AS 64513, this host `203.0.113.1/31` in AS 64512, with a TCP MD5 password, announcing `198.51.100.53/32` and learning a default route.

1. Transit link: the interface with `203.0.113.1/31`.
2. Routing: BGP on, local AS `64512`; neighbour `203.0.113.0`, remote AS `64513`, authentication **TCP MD5 password** with the agreed password. Leave max prefixes at 1,000.
3. Advertise: `198.51.100.53/32` over BGP.
4. Learn: **Default route only** (or **Everything**). The static default gateway stays primary unless you tick **Prefer a learned default**.
5. Review and apply; **Keep the new settings** once the neighbour is **Established** and the received and accepted counts look right.

## Recovery

If a routing change locks you out, wait: an unconfirmed change reverts at its deadline. If routing that was already kept is the problem, turn it off from a console on the host:

```sh
sudo easydnsctl routing disable
```

It stops and disables FRR, removes the routing firewall rules, puts FRR's package files back, and turns routing off in the saved network settings (recorded under **History**, top right of the Network page, and in the audit log). Keys and passwords stay in the secret store. It refuses while another network change waits for confirmation.

## Best practices

- **Use a dedicated transit VLAN** with a `/30` or `/31`, not the management link.
- **Always authenticate**: HMAC-SHA-256 for OSPF, a password for BGP. Rotate them like any other secret.
- **Keep a max-prefix limit.** A host needs a default route and a few subnets; 1,000 is generous.
- **Announce `/32` service addresses on a dummy interface**, so the services stay reachable over any transit that is up.
- **Turn on BFD** when there are two paths, so failover takes under a second.
- **Watch the Received view** after the first apply: filtered routes show what the guard or the policy rejected, and why.
- **Don't edit `frr.conf` or use `vtysh` to configure.** Use the section or the Advanced snippet; drift is shown, never kept silently.

## Common mistakes

| Symptom | Cause |
|---|---|
| OSPF neighbour stuck in **Init** or never seen | Area, link type, hello/dead timers or authentication differ between the ends, or the key ID differs |
| On a broadcast link every neighbour stays in **2-Way** and none reaches **Full** (they all show as DROther, so they count as up) | No router on the segment has a priority above 0, so there is no DR. Give the router a priority of 1 or more, or raise EasyDNS's **Priority** |
| OSPF stuck in **ExStart** or **Exchange** | The MTU differs between the two ends; fix the MTU (or, as a last resort, **Ignore MTU**) |
| BGP in **Active** or **Connect** | No TCP session to port 179: wrong neighbour address or password (a TCP MD5 mismatch drops the connection silently, so FRR can't name it), the router isn't configured for this host, or a firewall in between |
| BGP drops with "Reached received prefix count" | The neighbour sent more routes than max prefixes; raise the limit or filter on the router. It retries after the retry time |
| BGP up but **0 accepted** | The import choice doesn't match what the neighbour sends, or the guard rejects it (see Received) |
| A learned default isn't used | Expected: the static default gateway stays primary unless **Prefer a learned default** is on |
| The routers don't see an advertised prefix | It isn't ticked for that protocol, or a custom prefix has no covering route (tick **Anchor**) |
| A drift banner after someone used `vtysh` | Re-apply EasyDNS's configuration, or capture the lines into Advanced |

## See also

- [Routing](/docs/network/routing): default gateways, static routes and the live routing table
- [Interfaces and addresses](/docs/network/interfaces-and-addresses): dummy interfaces and service addresses
- [Firewall](/docs/network/firewall): management sources and the generated rules
- [Changes and rollback](/docs/network/changes-and-rollback): the confirmation window and the boot guard
- [Logs](/docs/operations/logs): FRR's logs, under **Dynamic routing**
