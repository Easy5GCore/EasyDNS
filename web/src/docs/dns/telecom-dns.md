---
title: Telecom DNS
summary: The records the paired EasyOpen5GS cores bring into the DNS plan, by core, zone and rule with their reasons; name-server glue and per-core views; conflicts and how to resolve them; held changes and approval.
order: 8
routes: [/telecom]
tags: [telecom, telecom DNS, generated, rule, reason, manifest, 3gppnetwork.org, PLMN, 5GC, EPC, IMS, ePDG, APN, GUAMI, GUMMEI, NS, glue, host-local, view, match-clients, client addresses, conflict, resolve, keep, override, pin, held change, approve, waiting, served, pending, overridden, covered, zone.ns, zone.child, nf.address, nf.ran-binding, nf.metrics, mme.gummei, amf.guami, epc.apn, epc.gw-alias, ims.delegation, epdg.name, local.record, core-5gc, core-epc, plmn-parent, plmn-pub-parent, local]
---

**Telecom DNS** (under DNS in the sidebar, `/telecom`) shows what the [paired cores](/docs/dns/integrations) bring into the DNS plan: every record set, the rule that made it and why, and whether named serves it. It is also where conflicts are resolved and held changes approved.

The records are **generated**: they belong to the core and change when it changes. On the [Zones](/zones) pages they are read-only; **Override** pins one so you can edit it (see [Zones and records](/docs/dns/zones-and-records#record-sets)).

## How a core's DNS becomes records

1. The core describes its DNS in a manifest: its zones, each record with the rule that made it and the reason (the setting it comes from).
2. EasyDNS makes record sets of them: one per name and type, the rules and reasons joined.
3. It merges them into the DNS plan: new zones are created, changed sets are updated, sets the core no longer makes are removed. Sets the administrator made or imported are never removed or changed.
4. The draft gets them at once. The plan in force gets them through a deployment: at once under the **auto** policy, after approval under **hold** (see [Policy](/docs/dns/integrations#policy)).

Zones the sync created are marked generated. When the core stops making one, it is removed, unless it still holds sets of yours (then it stays, with a note).

### Name servers

A core names its own BIND as its zones' name server, with a loopback address (`127.0.0.1`) as the glue. EasyDNS points that glue at its own **authoritative address**: the first authoritative listener that isn't loopback (IPv4 first), shown at the top of the page. Add an authoritative listener on an address the network reaches (see [DNS server](/docs/dns/dns-server#listeners)): the glue follows it when the draft is saved.

### Per-core views

Some of a core's records are **host-local**: loopback addresses only the core itself can use (its network functions' metrics, for example). EasyDNS serves them only to that core, in a view of its own named after it (`core-` and the start of its instance ID) whose match-clients are the core's client addresses (on a high-availability pair, both nodes' addresses). Every other view serves the **global** records.

- A plan without views gets a `default` view (match-clients `any`) after the cores' views; with your own views, the cores' views come first and serve the zones of your last view.
- When the last core leaves, the cores' views go, and a lone `default` view goes with them.

## Records

The records are grouped by core, zone and rule. Each set shows its name, type, TTL, data, reason, scope and status.

### Zone purposes

| Purpose | The zone |
|---|---|
| `core-5gc` | The 5G core's zone, `5gc.mnc<MNC>.mcc<MCC>.3gppnetwork.org`. |
| `core-epc` | The EPC's zone, `epc.mnc<MNC>.mcc<MCC>.3gppnetwork.org`. |
| `plmn-parent` | The PLMN's zone, `mnc<MNC>.mcc<MCC>.3gppnetwork.org`: its children are delegated. |
| `plmn-pub-parent` | The PLMN's public zone, `mnc<MNC>.mcc<MCC>.pub.3gppnetwork.org` (the ePDG's name). |
| `local` | A zone of the core's own local records. |

### Rules

| Rule | Makes |
|---|---|
| `zone.ns` | The zone's name server and its glue, pointed at EasyDNS's authoritative address. |
| `zone.child` | The delegation of a child zone served by the same core (5GC, EPC) in its parent. |
| `nf.address` | A network function's address (AMF, SMF, NRF…). |
| `nf.ran-binding` | A network function's address on a RAN interface (the UPF's N3). |
| `nf.metrics` | A network function's metrics address; loopback ones are host-local. |
| `amf.guami` | The AMF's name from its GUAMI (region, set, pointer), TS 23.003 §28.3.2.5. |
| `mme.gummei` | The MME's node name from its GUMMEI (group ID and code), TS 23.003 §19.4.2.4. |
| `epc.apn` | An APN's name, pointing at the gateway that serves it, TS 23.003 §19.4.2.2. |
| `epc.gw-alias` | A gateway's EPC name (the SMF's Diameter identity). |
| `ims.delegation` | The delegation of the IMS subdomain to EasyIMS's DNS. |
| `epdg.name` | The ePDG's name, TS 23.003 §19.4.2.9. |
| `local.record` | A record the core's administrator added. |

### Scope

| Scope | Served |
|---|---|
| `global` | In every view. |
| `host-local` | Only in the core's own view, to the core. |

### Status

| Status | Meaning |
|---|---|
| `served` | The plan in force has it as the core sends it. |
| `pending` | Accepted, in the draft, not deployed yet (see **Waiting**). |
| `overridden` | A pinned set stands instead: an administrator's version, or a resolution. |
| `conflict` | Another version clashes with it: not served until resolved. |
| `covered` | An administrator's set with the same data already serves it. |

## Conflicts

A conflict is a name and type for which two origins want different data: two cores, or a core and an administrator's (or imported) set, or a global set and another core's host-local one. EasyDNS never picks one by itself:

- A conflict in a change that isn't accepted yet holds that change (**held**), and the plan keeps the version it served.
- A conflict in the draft (**holds deployment**) stops every deployment until it is resolved: the draft's problems say so on every page.

**Resolve** keeps one of the versions:

| Keep | Effect |
|---|---|
| `admin` | Pins the administrator's (or imported) set: it stands, the core's version is an override. |
| a core (`instance_id`) | Serves that core's version. An administrator's set it clashes with is removed; while other cores disagree, it is pinned. |
| `all` | Serves every version's data in one pinned set (only when every version is global). |

The resolution changes the draft and, through a deployment, the plan in force. A pinned set stays until you **Unpin** it on the zone's Records page, which hands it back to the sync.

## Held changes

A held change is a core's newer manifest that isn't served yet: by the **hold** policy, or because it conflicts. Each shows the core, the revisions (offered and accepted) and what changes, zone by zone and record by record, as Review shows it. Held changes also show on [Deployments](/deployments).

**Approve** (needs `dns.deploy`) accepts the core's newest revision and deploys it. A change that conflicts can't be approved: resolve its conflicts first.

## Waiting

Accepted records that aren't in the plan in force yet, and why:

| Reason | Meaning |
|---|---|
| `not_deployed` | Nothing is deployed yet: the records are in the draft; deploy it from Deployments. |
| `conflicts` | Conflicts in the draft hold the deployment: resolve them. |
| `deploy_failed` | The sync's deployment was refused or failed (the error is shown); it tries again when something changes. |
| `busy` | Another deployment is running: the sync tries again after it. |
| `pending` | The sync deploys them now. |

**Last telecom deployment** shows the sync's last deployment job, its reason and result (`running`, `verified`, `failed` or `refused`).

## Overrides and notes

- **Overrides** lists the cores' sets that a pinned set replaces: the core's data and the pinned data, and whether they differ. Unpin on the zone's Records page to serve the core's version again.
- **Notes** are things the merge did that you may want to know: a generated zone kept because it holds your sets, a name with both loopback and routable addresses (the routable ones are served).

## Permissions

| Permission | Allows |
|---|---|
| `sources.read` | This page. |
| `dns.deploy` | **Approve**. |
| `dns.write` and `dns.deploy` | **Resolve**. |

## Best practices

- Give every core its own service addresses; two cores of the same PLMN sharing a zone conflict on every name they both make.
- Resolve conflicts in favour of the core that owns the name; keep `admin` only for a deliberate exception, and unpin it when the exception ends.
- Prefer **Override** on the zone's Records to deleting a core's set: a pin is visible here, a deletion comes back.

## Common mistakes

| Mistake | Instead |
|---|---|
| No authoritative listener off loopback | The glue stays `127.0.0.1`, which only EasyDNS itself can use: add an authoritative listener. |
| Editing a generated set | It is read-only: **Override** first. Through the API, an edited set that isn't pinned comes back as the core sends it when the draft is saved. |
| Expecting the core to stop using its own BIND | EasyDNS serves in parallel for now; the handover comes in a later release. |

## API

| Call | Permission | Does |
|---|---|---|
| `GET /api/v1/telecom` | `sources.read` | The records by core, zone and rule; the conflicts; the held and waiting changes; the overrides, notes and last deployment. |
| `POST /api/v1/telecom/held/{id}/approve` | `dns.deploy` | Approves a core's held change (`id`: the core's); answers the deployment's `job_id` (409 `telecom.conflicts`, `telecom.nothing_held`). |
| `POST /api/v1/telecom/conflicts/resolve` | `dns.write`, `dns.deploy` | Resolves the conflict at `zone`, `owner`, `type` with `keep`; answers the deployment's `job_id`. |

See the [API reference](/docs/api).

## See also

- [Integrations: paired appliances](/docs/dns/integrations)
- [Zones and records](/docs/dns/zones-and-records)
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [DNS server](/docs/dns/dns-server): listeners and views
