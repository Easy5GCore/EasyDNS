---
title: Routing
summary: Default gateways, static routes, return paths, the live routing table, and where dynamic routing fits.
order: 4
routes: [/network]
tags: [routing, static route, default route, default gateway, metric, on-link, routing table, return path, asymmetric routing, floating route]
---

The host must reach the networks it serves and the networks its administrators come from, and every reply must find its way back. This page covers default gateways, static routes and the live routing table; [Dynamic routing](/docs/network/dynamic-routing) covers OSPF and BGP.

![Routing: static routes, and OSPF or BGP neighbours](img/network-routing.svg "Static routing on top; dynamic routing over a transit link below")

## Concepts

### Every path works both ways

A request that reaches the host is only half the path. The host answers from the routing table: if it has no route back to the sender's subnet, the reply goes to the default gateway; if that gateway can't reach the sender, or the reply leaves through another interface than the request came in on, the reply is lost or dropped by a stateful firewall on the other path. The sender sees a timeout, not an error.

### Default gateway and specific routes

The **default route** carries everything the host has no more specific route for. Each address family has one default gateway, set on the interface that leads to it. Networks that sit behind another router (a management network on its own VLAN, client subnets reached through a site router) need a **static route** via that router, unless the default gateway already reaches them.

### Static and dynamic routing

Static routes are simple and predictable, and enough for most installations: one or two networks, one gateway. Dynamic routing lets the host learn routes from your routers and announce its service addresses, with failover across two links. A routed (L3) design, with each service address as a `/32` on a dummy interface, relies on it: the `/32`s are announced over OSPF or BGP (see [Interfaces and addresses](/docs/network/interfaces-and-addresses#concepts)).

## How EasyDNS does it

Default gateways are interface settings (see [Interfaces and addresses](/docs/network/interfaces-and-addresses#addresses)). Routes are part of the same host network model, written as systemd-networkd files and applied through the [confirm-or-rollback transaction](/docs/network/changes-and-rollback). The [Routes section](/network?tab=routes) on the Network page holds the static routes and the live routing table.

### Static routes

"Routes EasyDNS configures. Default gateways are set on each interface."

| Setting | What it does | Notes |
|---|---|---|
| **Destination** | The network, in CIDR form, such as `198.51.100.0/24` | `0.0.0.0/0` or `::/0` is a default route |
| **Gateway** | The next hop | Empty for a directly connected route |
| **Interface** | The interface to send through | |
| **Metric** | Preference among routes to the same destination | Lower wins; empty for the default |
| **Routing table** | The table the route goes in | Empty for the main table. Other tables need policy rules |
| **Description** | Free text | |
| **Gateway is on-link (not in a local subnet)** | The gateway is reachable without a matching subnet | For point-to-point and provider setups |

Validation refuses:

- a gateway that isn't in a subnet of the route's interface, unless **Gateway is on-link** is ticked;
- a gateway of the other address family than the destination;
- two default gateways of the same family in the main table without metrics (an interface's default gateway counts), and two routes to the same destination with the same table and metric.

### Routing table (live)

What the kernel is using now, from every source: connected subnets, static routes, DHCP and router advertisements, and routing protocols. Use it to check that a route you added is in place and has the next hop you expect.

## Dynamic routing: OSPF and BGP

EasyDNS can also learn routes (a default route, your client and management subnets) over OSPF or BGP, and announce its service addresses, with FRR. It stays a host: it never forwards traffic for others, never re-announces what it learns, and an always-on guard rejects any learned route toward the management network, the host's subnets or its own prefixes. Static routes stay primary unless you choose otherwise. Set it up on the [Dynamic routing section](/network?tab=routing); [Dynamic routing](/docs/network/dynamic-routing) explains every setting.

## Best practices

- **Make every path work both ways.** For each network the host serves or is managed from, check that the host has a route back, through the interface the traffic arrives on.
- **Prefer explicit routes** to known subnets over relying on the default gateway; they are easier to read and to debug.
- **Use metrics, not duplicate routes**, when you have a primary and a backup path.
- **Keep the management path simple.** A static route to the management network over its own interface keeps working whatever dynamic routing learns.
- **For dynamic routing, use authentication** (HMAC-SHA-256 for OSPF, a password for BGP) and a maximum-prefix limit, and keep the management link separate from the transit link.
- **Check the live routing table** after every change.

## Common mistakes

| Symptom | Cause |
|---|---|
| Clients in one subnet time out, others are answered | No route back to that subnet, or a route via the wrong interface |
| Replies leave through another interface than the requests came in on | The default gateway is on another network than the clients; add a specific route via the right interface |
| A gateway "not in any of its subnets" | Use **Gateway is on-link**, or add the right address to the interface |
| "Two default gateways" | Keep one default per family, or give the routes different metrics |
| (Dynamic) a neighbour stays down | See [Dynamic routing: common mistakes](/docs/network/dynamic-routing#common-mistakes) |

## See also

- [Interfaces and addresses](/docs/network/interfaces-and-addresses)
- [Firewall](/docs/network/firewall)
- [Changes and rollback](/docs/network/changes-and-rollback)
- [Dynamic routing](/docs/network/dynamic-routing): OSPF, BGP and BFD with FRR
