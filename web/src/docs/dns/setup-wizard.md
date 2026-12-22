---
title: DNS setup wizard
summary: The guided first DNS configuration: mode, listeners, resolver, a first zone, review and deploy; its defaults, and running it again later.
order: 5
routes: [/dns-setup]
tags: [setup, wizard, first run, DNS setup, standalone, Easy5GCore, integrated, pairing, pairing link, EasyOpen5GS, listeners, resolver, recursion, forwarders, first zone, reverse zone, glue, deploy, start named]
---

The DNS setup (`/dns-setup`) builds a first DNS configuration in a few steps and deploys it. It writes nothing of its own: each step edits the shared DNS draft, the same one the [Zones](/zones), [DNS server](/server) and [DNSSEC](/dnssec) pages edit, and its last two steps are the [Review and Deploy](/docs/dns/deployments-and-rollback) of the Deployments page. BIND starts at that first deployment: until then it is installed, stopped and disabled.

## When it appears

- **Overview card.** While no DNS configuration is deployed, the [Overview](/) shows **Set up your DNS server** with **Set up DNS**. The card goes away at the first deployment.
- **After two-factor setup.** When the sign-in policy requires two-factor sign-in, a user who sets up a passkey or authenticator app at sign-in is taken to the DNS setup next, if they may read DNS and nothing is deployed yet. With the default policy (two-factor not required) you land on the Overview and start it from the card.
- **Deployments.** Before the first deployment, when no draft has been saved, [Pending changes](/deployments?tab=pending) offers **Open the DNS setup**.

Nothing forces you through it: you can build the configuration on the DNS pages instead and deploy from Deployments. The setup isn't in the sidebar; after the first deployment, open `/dns-setup` directly to run it again.

## The page

Before the first deployment it is titled **Set up your DNS server**; afterwards **DNS setup**, with the time of the deployment in force. The six steps are tabs: **1 Mode**, **2 Listeners**, **3 Resolver**, **4 First zone**, **5 Review**, **6 Deploy**; in Integrated mode **Appliances** comes after **Resolver** (seven steps). **Back** and **Next** move through the steps before Review, but you can click any step; no step blocks the next. **History** is at the top right.

The bottom bar shows **deployed** or **not deployed**, **saved, not deployed**, **unsaved changes** or **read-only**, and:

- **Discard**: drop the unsaved answers and go back to the saved draft.
- **Save draft**: save the answers as the DNS draft. On a fresh install it is on before any edit, so you can save the defaults as they are.
- **Review & deploy**: save and open the **Review** step (here it stays in the setup).

The answers are checked when the draft is saved. Problems of the saved draft show above steps 1 to 4, each with **Fix in** and the step's name for those a step can fix (listeners, resolver, the zones this run added) or **Fix in …** to the page that can. Errors stop a deployment; warnings don't. Without `dns.write` the steps are read-only.

The setup starts from the saved draft; without one, from the plan in force; before the first deployment, from the fresh defaults:

| Setting | Fresh default |
|---|---|
| Listeners | `127.0.0.1` and `::1`, port 53, role Both |
| Recursion | On, for `localhost` only; DNSSEC validation Auto |
| Zone transfers | `none` |
| Statistics channel | On, `127.0.0.1:8053` (for the BIND dashboards) |
| Zones | None |

Going straight through and deploying therefore gives a resolver for this host alone.

## 1. Mode

**What is this DNS server for?**

| Mode | Meaning |
|---|---|
| **Standalone DNS server** (default) | EasyDNS is this network's DNS server on its own: authoritative for the zones you add, a resolver for your clients, or both. |
| **Easy5GCore DNS (integrated)** | The central telecom DNS of paired EasyOpen5GS and EasyIMS appliances, which hand their local DNS over to it. |

Integrated mode adds the [Appliances](#appliances-integrated-mode) step, where you pair the EasyOpen5GS cores. EasyIMS pairing, and taking over the appliances' local DNS, come in a later release. The choice isn't stored: you can pair later on [Integrations](/integrations), and the listeners, resolver and zones you set up stay.

When a configuration is already deployed, this step says so: the setup changes the saved draft step by step, and Review shows exactly what changes before anything is deployed.

## 2. Listeners

The addresses named answers on (port 53), and what it answers on each.

| Column | Meaning |
|---|---|
| **Listen** | Tick the addresses to answer on. The loopback addresses `127.0.0.1` and `::1` are always kept (this host's own lookups). No host address is ticked for you. |
| **Address** | The host's addresses with their prefix, from [Network](/network) (IPv4 first; loopback and IPv6 link-local addresses aren't offered). Addresses from DHCP or SLAAC are marked "dynamic: it can change". |
| **Interface** | The interface the address is on. |
| **Role** | **Both** (the default when you tick an address): its own zones, plus resolving for clients allowed to recurse. **Authoritative**: its own zones only; recursion and cached answers are refused there. **Recursive**: the resolver address. |

Listeners in the draft that aren't host addresses now show on their own rows, with a remove button. Without the `network.read` permission (or when the host's addresses can't be read), type each address and **Listen on this address**: they must be addresses of this host. Other ports, service addresses and more listeners are on [DNS server › Listeners](/server?tab=listeners).

## 3. Resolver

**Recursion**

| Field | Meaning |
|---|---|
| **Recursion** | On: this server looks up any name for its clients, from the root servers or through forwarders. Off: it only answers for its own zones. |
| **Who may recurse** | The clients allowed to send any question; the first element that matches decides. One per line: addresses, prefixes (`192.0.2.0/24`), `localhost`, `localnets`, an ACL name, `key <name>`, or `!` before one to refuse it. Empty = BIND's default, `localhost` and `localnets`. **Use localhost and localnets** fills them in. |
| **DNSSEC validation** | **Auto** (default): validate with the root trust anchor BIND ships and keeps up to date. **Yes**: with trust anchors you configure. **No**: don't validate. |

**Forwarders**: resolvers to ask instead of the root servers, such as your provider's (address, and port, empty = 53; **Add forwarder**). None: this server resolves from the root itself. **Forward**: **BIND's default (first)** or **First** (fall back to the root when they don't answer), or **Only** (the query fails when they don't answer).

**Who may query**: the clients allowed to ask this server anything at all, its own zones included. Empty = anyone: right for an authoritative server on the Internet; limit it for a private resolver (**Only localhost and localnets**).

ACLs, zone transfers and every other option are on [DNS server](/server?tab=recursion).

## Appliances (Integrated mode)

In Integrated mode only, after Resolver. Paste one or more pairing links made on EasyOpen5GS (**IMS & voice → Pair → EasyDNS**), choose the policy and pair. Each paired core is listed with its state and the zones and records it brings. The draft is saved before pairing and read again afterwards: the sync merges the cores' zones into it at once, so the next steps and Review include them. Skipping the step is fine: pair later on [Appliances](/integrations). See [Integrations: paired appliances](/docs/dns/integrations) for the link, the states, the policy and high-availability cores.

Give EasyDNS an authoritative listener on an address the cores reach (step 2): the cores' name-server records point there.

## 4. First zone

Optional: a primary zone, ready to answer. **Add a first zone** is on when the draft has no zones, off when it has some (they stay as they are). Turned off, the setup adds no zone.

| Field | Meaning |
|---|---|
| **Zone name** | A domain you run, such as `example.net`: lower case, no trailing dot. A zone already in the draft is kept as it is, not added again. |
| **Name server** | Its name: relative to the zone (`ns1`, the default) or fully qualified with a final dot. |
| **Name server address** | This server's address, usually a listener (prefilled with the first one that isn't loopback). When the name server is inside the zone, its address record (glue) is added, and the address is required. |
| **First address records** | Up to two names (`www`, or `@` for the zone itself) with an IPv4 or IPv6 address; A or AAAA is chosen from the address. Empty rows are ignored. |
| **Also add the reverse zone** | Off by default. Adds the reverse zone of the name server's address (its /24 for IPv4, its /64 for IPv6) with a PTR record back to the name server. |

The zone gets an SOA (the name server as primary, `hostmaster.<zone>` as the mailbox, refresh 3600, retry 900, expire 1209600, negative TTL 300), the apex NS record, the glue and your records. **Added to the draft** lists what goes in; the zone enters the draft as soon as the answers are valid, and leaves it again if they stop being valid. Add more zones and every record type on [Zones](/zones).

## 5. Review

Going to Review saves the draft first. Review is the Deployments page's [Review](/docs/dns/deployments-and-rollback#review): BIND's checks on a staged copy, how named takes it (on the first deployment, **start named**), the listeners, the zones and serials, and every file. Problems link back to the step that fixes them. **Deploy** asks for confirmation and needs the `dns.deploy` permission.

## 6. Deploy

The deployment job, live: BIND checks the configuration again, the files are written, named is enabled and started (the first time) or reloaded, and each changed zone is verified to answer its new serial. If it fails, the previous state comes back (after a failed first deployment, named is stopped and disabled again) and **Back to review** returns to the review. On success, **Zones** and **Overview** take you on. See [Deploy](/docs/dns/deployments-and-rollback#deploy) for every step.

## Running it again

After the first deployment, open `/dns-setup`. It edits the current draft in place:

- **Listeners** shows the deployed host addresses ticked; what you untick is removed.
- **Resolver** shows and changes the draft's values.
- **First zone** never touches zones already in the draft; it only adds the one you describe.
- Nothing is reset to the defaults, and nothing is deployed until you deploy from Review.

For anything the setup doesn't cover, use the DNS pages directly.

## Next steps

- Check the resolver and the first zone with [Lookup](/lookup?name=example.net&type=SOA).
- Add the clients' networks to **Who may recurse**, and the host addresses they reach, if you only kept loopback.
- Add zones and records: [Zones and records](/docs/dns/zones-and-records).
- Sign zones: [DNSSEC](/docs/dns/dnssec).

## See also

- [First setup](/docs/getting-started/first-setup)
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [DNS server](/docs/dns/dns-server)
