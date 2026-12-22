---
title: Integrations: paired appliances
summary: Pairing EasyOpen5GS cores with EasyDNS from a pairing link, how the sync follows their DNS, the link states, the auto and hold policies, rotating the link token and unpairing.
order: 7
routes: [/integrations]
tags: [integrations, appliances, high availability, HA, active, standby, failover, switchover, node, api_nodes, ha.standby, full resync, pin state, verified, mismatch, pairing, pair appliance, pairing link, eo5glink, EasyOpen5GS, core, Easy5GCore, link, link token, rotate, unpair, sync, sync now, heartbeat, manifest, revision, accepted revision, held, policy, auto, hold, linked, unreachable, unlinked, trust_failed, error, pin, CA, sources.read, sources.write]
---

**Appliances** (under Integrations in the sidebar, `/integrations`) lists the EasyOpen5GS cores paired with EasyDNS. A paired core sends EasyDNS the DNS its network needs: its PLMN zones, its network functions' names, the delegation of the IMS subdomain and its local records. EasyDNS turns them into records in the DNS plan and serves them, and follows every change the core makes. What they bring, and the conflicts and held changes, are on [Telecom DNS](/docs/dns/telecom-dns).

The core keeps its own BIND: EasyDNS serves the same names in parallel. Handing the core's local DNS over to EasyDNS comes in a later release.

## Pairing a core

1. On EasyOpen5GS, make a pairing link for EasyDNS: **IMS & voice → Pair → EasyDNS**. The link is valid for 15 minutes and works once.
2. On EasyDNS, **Pair appliance**: paste the link, choose the [policy](#policy) (**auto** by default) and pair.
3. EasyDNS reads the core's public certificate authority and checks it against the fingerprint in the link before it sends anything. It then exchanges the link's code for a link token, which it keeps in its secret store.
4. EasyDNS fetches the core's DNS manifest and merges it into the DNS plan: into the draft at once, and under **auto** into the plan in force through a deployment.

The setup wizard's Integrated mode has the same step, **Appliances** (see [DNS setup wizard](/docs/dns/setup-wizard#appliances-integrated-mode)).

### The pairing link

A link looks like `eo5glink://core.example.net:8443?v=1&code=…&pin=sha256:…&exp=…&kind=easydns`.

| Part | Meaning |
|---|---|
| `eo5glink://` | An EasyOpen5GS pairing link. |
| `core.example.net:8443` | The core's link API: its address and port. |
| `v` | The link format's version (1). |
| `code` | The one-time pairing code, exchanged for the link token. |
| `pin` | The SHA-256 fingerprint of the core's certificate authority: EasyDNS trusts only that CA for this core. |
| `exp` | When the link expires (15 minutes after it was made). |
| `kind` | Which appliance the link is for. EasyDNS takes only `easydns`; a link made for EasyIMS is refused. |

Pairing is refused when the link is malformed, expired or for another appliance (`sources.link_invalid`), when the core's CA doesn't match the pin (`sources.pin_mismatch`), when the core is already paired (`sources.already_paired`), or when the core refuses the code (`link.code_invalid`: the code was used, or a newer link replaced it; make a new link). A core pairs with one EasyDNS at a time.

## The list

| Column | Meaning |
|---|---|
| **Name** | The core's name and product version. |
| **State** | The link's state (below), with the last error. |
| **Policy** | **auto** or **hold**. |
| **Revision** | The core's revision of the last DNS manifest received, and of the one the DNS plan serves (**accepted**). A change is **held** (by the policy, or by a conflict) while their records differ; the numbers are shown, not trusted (see [High-availability cores](#high-availability-cores)). |
| **Last heartbeat**, **Last sync** | When the core last answered a heartbeat, and when EasyDNS last fetched its manifest. |
| **Zones**, **Records** | How many zones and records the accepted manifest brings. |
| **Overrides** | The core's sets pinned in the DNS plan: an administrator's version stands instead. |

### States

| State | Meaning | What EasyDNS does |
|---|---|---|
| `linked` | The core answers and the token is valid. | Follows its changes. |
| `unreachable` | The core doesn't answer (network error, timeout, server error). | Keeps serving its records and tries again. |
| `unlinked` | The core revoked the link token (it was unpaired there). | Keeps serving its records and stops asking. Pair again, or unpair here to remove them. |
| `trust_failed` | The core's certificate (on a pair, every node's) no longer verifies against the pinned CA. | Keeps serving its records and stops asking. **Sync now** tries again; pair again if the core's CA was replaced. |
| `error` | The core answered with an error, or a manifest EasyDNS can't read. | Keeps serving the records it accepted and tries again. |

Nothing that happens on the core's side removes records: only unpairing here does.

### Policy

| Policy | A validated change from the core… |
|---|---|
| `auto` (default) | Is deployed at once, as a deployment job whose reason names the core and revision (see [History and rollback](/docs/dns/deployments-and-rollback#history-and-rollback)). |
| `hold` | Waits on [Telecom DNS](/telecom) and Deployments until someone with `dns.deploy` approves it. |

A change that conflicts with another core's records or an administrator's set is held under either policy until the conflict is resolved. Switching a held core to **auto** lets its change through unless it conflicts.

## Actions

| Action | Does |
|---|---|
| **Sync now** | Fetches the core's manifest now and merges it. Also how a core marked `unlinked` or `trust_failed` is tried again. |
| **Link now** (in the details) | Asks the core for the link's state as it sees it (its last heartbeat, the manifest revision it offers). |
| **Rotate token** | The core issues a new link token, which replaces the old one in EasyDNS's secret store. The old token works on the core for 10 more minutes. |
| **Unpair** | Tells the core (it revokes the token), deletes the token, and removes the core's records from the DNS plan through a deployment. Sets you pinned stay. If the core can't be reached, EasyDNS unpairs on its side and says so: unpair it on the core too. |

## How the sync runs

- EasyDNS keeps a request open to the core (`GET /link/dns?wait=50`) with the ETag of the manifest it has: the core answers `304 Not Modified` when nothing changed, or the new manifest as soon as its DNS changes.
- A heartbeat every minute reports EasyDNS's state to the core and reads the core's manifest revision; a newer one wakes the sync.
- Every 5 minutes EasyDNS merges every core's accepted manifest again, so a missed change or a changed draft is caught up.
- A failure is retried with a growing delay, up to a minute.

Each manifest is checked first: a core whose configuration isn't deployed, or a manifest EasyDNS can't read, changes nothing.

## High-availability cores

An EasyOpen5GS high-availability pair (two nodes, one active, one standby) is one appliance here: pair it with a link made on the active node. The appliance's details list its **nodes**.

- **Each node has its own API address and its own certificate authority.** EasyDNS learns the nodes from the core itself (its `api_nodes`), and only over a connection it already trusts: one to a node whose pinned CA verified. The pair vouches for each node's CA (each node signs its record with the pair's key), and EasyDNS pins that CA for that node's address. A node it was not told about this way is never trusted.
- **Only the active node serves the link**; the standby answers `503 ha.standby`. EasyDNS asks the node that answered last first, and moves to the other node on a standby answer, a connection or certificate failure, or a long poll cut by a role change (the core's API restarts when its role changes). The address the pairing link named is the last resort.
- **Roles** are what EasyDNS saw: the node that answers is `active`, a `503 ha.standby` means `standby`; the heartbeat also asks the other node its role (`GET /ha/role`, over that node's own pinned connection), which can be `promoting`, `demoting`, `fault` or `unknown` during a switchover.
- **Client addresses.** Each node reports its own; the core's [view](/docs/dns/telecom-dns#per-core-views) matches every node's, so the standby's addresses stay in it when the active node changes.
- **Revisions aren't trusted.** After a failover the new active node's replica can repeat a revision with other records, or be at a lower revision. EasyDNS tells changes by the content of the records, not by the revision number: a revision that goes back, or comes back with other records, makes a **full resync** (shown with its reason, and in the deployment's reason). The zones' SOA serials are always EasyDNS's own, never the core's.

| Column | Meaning |
|---|---|
| **Node** | `a` or `b`; empty for a single core, or for the address paired with when it is neither node's. |
| **URL** | The node's API address, with the client addresses it reports. |
| **Role** | `active`, `standby`, `promoting`, `demoting`, `fault` or `unknown` (empty on a single core), and when it was seen. **Answering** marks the node the link follows now: it answered last. |
| **Last answer** | When the node last answered (a standby's `503` counts). |
| **Certificate** | `verified`: its certificate chained to the CA pinned for it. `mismatch`: it did not; the node is refused, gets no token and nothing is taken from it. `unknown`: not reached yet. |
| **Last error** | The node's last failure. |

A pair whose nodes are all down or standby is `unreachable` (EasyDNS keeps trying); it is `trust_failed` only when no node's certificate verifies.

## Security

- The link token is never shown in the UI, the API or the logs. It is stored encrypted in the secret store and sent only to a node whose certificate verified against the CA pinned for it.
- EasyDNS trusts only the CA pinned for each node, never the system's CAs.
- Pairing, unpairing, rotating, policy changes, approvals, resolutions and the sync's deployments are in the [audit log](/audit): `sources.pair`, `sources.unpair`, `sources.rotate`, `sources.policy`, `telecom.approve`, `telecom.resolve`, `telecom.deploy`.

## Permissions

| Permission | Allows |
|---|---|
| `sources.read` | This page, and [Telecom DNS](/telecom). |
| `sources.write` | Pairing, unpairing, **Sync now**, **Rotate token** and the policy. |
| `dns.deploy` | Approving a held change. Resolving a conflict needs `dns.write` too. |

The built-in `admin` and `operator` roles have both `sources` permissions; `viewer` has `sources.read`.

## Best practices

- Pair from the setup wizard's Integrated mode on a new EasyDNS, or from this page later; the zones you made yourself stay.
- Use **auto** for a core whose changes you trust to go live, and **hold** where every DNS change needs a second pair of eyes.
- Give EasyDNS an authoritative listener on an address the cores reach: the cores' name-server records point there (see [Telecom DNS](/docs/dns/telecom-dns#name-servers)).
- Rotate link tokens on the same schedule as your other secrets.

## Common mistakes

| Mistake | Instead |
|---|---|
| Pasting a link made for EasyIMS | Make the link on EasyOpen5GS with **Pair → EasyDNS**: it ends in `kind=easydns`. |
| Pasting a link twice | A code works once: make a new link. |
| Unpairing on the core only | EasyDNS keeps the records (`unlinked`): unpair here too, or pair again. |
| Deleting a core's records by hand | Sync adds them back when the draft is saved. Override (pin) the set to change it, or unpair the core. |

## API

| Call | Permission | Does |
|---|---|---|
| `GET /api/v1/sources` | `sources.read` | The paired cores: state, revisions, policy, errors. Never a token. |
| `GET /api/v1/sources/{id}` | `sources.read` | One core, with its overrides and notes. |
| `GET /api/v1/sources/{id}/status` | `sources.read` | The link's state as the core reports it now (502 when it can't answer). |
| `POST /api/v1/sources/pair` | `sources.write` | Pairs from `link` (and `policy`); 201 with the core. |
| `DELETE /api/v1/sources/{id}` | `sources.write` | Unpairs on both sides and removes the core's records (`job_id`, `note`). |
| `POST /api/v1/sources/{id}/rotate` | `sources.write` | Rotates the link token. |
| `POST /api/v1/sources/{id}/sync` | `sources.write` | Syncs now. |
| `PUT /api/v1/sources/{id}/policy` | `sources.write` | Sets `policy`: `auto` or `hold`. |

See the [API reference](/docs/api).

## See also

- [Telecom DNS](/docs/dns/telecom-dns): the records, conflicts and held changes
- [Zones and records](/docs/dns/zones-and-records): generated sets, Override and Unpin
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [DNS setup wizard](/docs/dns/setup-wizard)
