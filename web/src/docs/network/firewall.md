---
title: Firewall
summary: EasyDNS's nftables firewall, its appliance and scoped modes, the management sources, generated service and routing rules, and custom rules.
order: 2
routes: [/network]
tags: [firewall, nftables, nft, appliance mode, scoped mode, management sources, allow-list, exposure, SSH, ping, drop log, ufw, firewalld, OSPF, BGP, BFD]
---

EasyDNS generates the host firewall from what it runs. Every service it exposes gets an allow rule limited to the kind of peer that should reach it, and in the default mode everything else is dropped. You decide who belongs to each kind of peer, and you add custom rules for anything else.

## Concepts

An appliance has audiences with different trust. Administrators should reach the web UI and SSH, and nobody else should. The routers that exchange routes with the host should reach its routing protocols, and nobody else should. The appliance's internal services (its database, the metrics stack, the privileged agent) listen on loopback or on Unix sockets and should be reachable by nobody outside the host.

The firewall expresses this with **address sets** (who a kind of peer is) and **service rules** that say "this port, from this set". When a service moves to another address, its rules follow automatically.

## How EasyDNS does it

- **Its own table.** The rules live in an nftables table of their own, `inet easydns`, loaded by `easydns-firewall.service` from `/etc/easydns/firewall.nft`. EasyDNS never flushes the whole ruleset, so other software's nftables tables keep working.
- **Priority.** The input chain runs just before the standard filter priority. A drop in it is final. An accept is not final across tables, so other tables still apply their own rules.
- **Base rules**, always: established and related traffic, loopback, invalid packets dropped, the ICMP and ICMPv6 messages IPv4 and IPv6 need to work (including IPv6 neighbour discovery), and DHCP client replies.
- **Service rules**, generated from the addresses and ports EasyDNS's services listen on, and shown read-only on the Firewall section with their service, protocol, ports, address and allowed sources. Today they are SSH and the web UI, both from the management sources. Loopback-only services get no rule; loopback traffic is always allowed and can't come from outside.
- **Routing rules**, generated from the [dynamic routing](/docs/network/dynamic-routing) settings when routing is on: OSPF (IP protocol 89) on the transit interfaces, BGP (TCP 179) from the configured neighbours only, and BFD (UDP 3784 and 3785, and 4784 for multihop neighbours) from the neighbours. Everyone else is dropped on those ports, in scoped mode too. Turning routing off removes them.
- **Applied like any network change.** Firewall edits go through the same review, apply and confirm-or-revert flow, so a rule that blocks your own browser is undone automatically (see [Changes and rollback](/docs/network/changes-and-rollback)).

![Network zones and firewall sets](img/network-zones.svg "Each kind of peer reaches only its own services")

## Firewall settings

Network page, [Firewall section](/network?tab=firewall). While EasyDNS doesn't manage the firewall, the section says so and offers **Manage the firewall**, which starts from the defaults below.

### Mode

| Mode | What it does | When to use it |
|---|---|---|
| **Appliance** (default) | Everything is dropped unless a rule allows it | A dedicated EasyDNS host. Recommended |
| **Scoped** | Only EasyDNS's own ports are restricted to their sources; other ports are left as they are | A host that also runs other services you firewall some other way |
| **Off** | EasyDNS loads no rules | Only behind a separate firewall that does the same job |

The card shows whether the ruleset is loaded. If ufw or firewalld is active, a warning says so: packets must pass both rule sets, so disable the other tool.

### General

| Setting | What it does | Default |
|---|---|---|
| **SSH port** | The SSH port allowed from the management sources | `22`. `0` blocks SSH |
| **Answer ping** | Answers ICMP echo, rate-limited to 20 per second | On |
| **Log dropped packets** | Logs dropped packets (5 per second at most) with the prefix `easydns-drop:`. Appliance mode only | Off |

Dropped-packet logs appear in the central logs under the **Firewall** function. See [Logs](/docs/operations/logs).

### Address sets

| Set | Who it is | Used for | Empty means |
|---|---|---|---|
| **Management sources** (`@mgmt`) | Administrators' networks, such as `192.0.2.0/24` | Web UI and SSH | Anywhere |

Entries are addresses or CIDRs, IPv4 or IPv6. The import guard of [dynamic routing](/docs/network/dynamic-routing#what-is-learned-the-guard) also uses this set: no learned route can ever replace the path to it.

### Service rules

Read-only: the rules generated from what EasyDNS runs, the routing rules included. They change when the services do.

### Custom rules

Checked after the service rules, in the order listed.

| Setting | What it does |
|---|---|
| **Action** | Accept or drop |
| **Protocol** | TCP, UDP, TCP and UDP, SCTP, ICMP, or any |
| **Ports** | Such as `161`, `8000-8100`, `80,443`; empty for all |
| **Incoming interface** | Limit the rule to one interface; empty for any |
| **From** | Addresses or CIDRs, or `@mgmt`; empty for anywhere |
| **Description** | Shown in the ruleset as the rule's comment |

### Exposure and ruleset

- **Exposure** lists every TCP, UDP and SCTP port a program on the host listens on, by the program's full name, the EasyDNS service it belongs to, and whether it is reachable under the rules in force: only from the host, from anywhere, restricted to a set, or blocked. Check it after every change.
- **Ruleset in force** shows the nftables ruleset as loaded.

## Best practices

- **Use appliance mode** on a dedicated host.
- **Always fill in Management sources.** Empty means the web UI and SSH are open to anyone who can route to the host. Never let client networks reach management.
- **Avoid broad custom accepts.** A custom rule that accepts a port from anywhere opens it to every network that can route to the host. Scope it with **From** and **Incoming interface**.
- **Turn on Log dropped packets** while you bring up a new peer, then off again.
- **Check Exposure** after every change: it shows what is reachable, not what you meant to open.
- **Don't run ufw or firewalld alongside.** Two rule sets make failures hard to diagnose.

## Common mistakes

| Mistake | Effect |
|---|---|
| Management sources that don't include your own address | The review warns that the firewall will block the page; without a confirm the change is reverted |
| Changing the SSH port to 0 without another way in | SSH is blocked. The web UI still works from the management sources |
| A custom accept from anywhere | The port is open to every network that can route to the host; scope it with **From** |
| Scoped mode on a dedicated host | Ports EasyDNS doesn't use stay open; Exposure shows them as reachable from anywhere |

## See also

- [Changes and rollback](/docs/network/changes-and-rollback)
- [Dynamic routing](/docs/network/dynamic-routing): the OSPF, BGP and BFD rules
- [Interfaces and addresses](/docs/network/interfaces-and-addresses)
- [Security best practices](/docs/operations/security-best-practices)
