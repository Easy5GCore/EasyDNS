# EasyOpen5GS ownership: the API contract for the core

This guide is the contract between EasyDNS and an EasyOpen5GS core that owns it. It is written for whoever
builds the core's side: the owner code the operator pastes, the claim that proves it, the EasyDNS API calls
the core makes afterwards and in what order, and what changes when EasyDNS runs as an HA pair. The OpenAPI
spec (`api/openapi.json`, tag `owner`) has every operation and field; this guide says how they fit together.

The high-availability operations are in [the HA guide](high-availability.md) (`api/openapi.json`, tag
`ha`); this guide gives the calls the core makes and their request shapes.

## Contents

- [The model](#the-model)
- [The owner code](#the-owner-code)
- [The claim](#the-claim)
- [After the claim: the owner token and the owned areas](#after-the-claim-the-owner-token-and-the-owned-areas)
- [The orchestration, step by step](#the-orchestration-step-by-step)
- [An EasyDNS HA pair and the owner token](#an-easydns-ha-pair-and-the-owner-token)
- [Operating the pair](#operating-the-pair)
- [Later changes](#later-changes)
- [Signing a person in (EasyManager's console)](#signing-a-person-in-easymanagers-console)
- [Problem codes](#problem-codes)
- [Security notes](#security-notes)

## The model

Everything happens from EasyOpen5GS. In both cases EasyOpen5GS owns EasyDNS:

| Core | EasyDNS | The operator pastes into the core |
|---|---|---|
| Standalone | one node | one owner code |
| HA pair | an HA pair (node a and node b) | two owner codes: A and B |

On each fresh EasyDNS node the operator picks **Managed by EasyOpen5GS** in the first-run setup, creates
the local administrator (so someone can sign in and look) and copies the node's owner code. A node already
set up shows its code under **Integrations → Appliances → EasyOpen5GS owner**. The core does the rest over
the EasyDNS API: it claims each node, pushes the network settings, forms the EasyDNS HA pair, registers
itself as an EasyDNS source, approves deployments and runs the handover.

While a core owns a node, the node's UI says **Managed by EasyOpen5GS <name>** and the owned areas are
read-only there. The operator's own extra zones stay editable on EasyDNS. Releasing ownership (from the
core, or `easydnsctl owner release` on the node in an emergency) leaves EasyDNS standalone with its whole
configuration intact.

> **EasyManager owns EasyDNS directly.** A core's ownership can be transferred to EasyManager, which turns the
> core into a scoped delegate; see [EasyManager ownership](easymanager-ownership.md).

## The owner code

One pasteable string per node:

```
edns-owner1:AQTAAAIKAbur...
```

`edns-owner1:` is followed by the unpadded base64url (RFC 4648 §5) of these bytes:

| Bytes | Field |
|---|---|
| 1 | version, `1` |
| 1 | address length: `4` (IPv4) or `16` (IPv6) |
| 4 or 16 | the node's management address |
| 2 | the web/API port, big endian |
| 32 | the SHA-256 fingerprint of the node's HTTPS certificate (raw) |
| 16 | the one-time secret (128 bits) |
| 4 | checksum: the first 4 bytes of SHA-256 of all the bytes before it |

- Read it with surrounding and embedded white space ignored (a wrapped paste). A wrong prefix, length,
  version or checksum means "not an owner code": ask the operator to paste all of it again.
- Show the operator the address, port and fingerprint it names before you connect, so they can compare
  them with the node's page.
- **Lifetime:** valid 1 hour, used once, burnt after 5 wrong proofs, revocable on the node
  (`DELETE /owner/code`); a new code replaces the old one.
- The node makes it with `POST /owner/code` (administrators: `users.manage`; shown once). Its address is
  the one the request came in on, or the one given (`{"address": "192.0.2.10"}`).

The reference implementation is the `ownerclaim` package of the shared module
`github.com/Easy5GCore/EasyCore-HA` (standard library only): import it and use its `EasyDNS` spec.
`EasyDNS.ParseCode` reads a code, `EasyDNS.NewClient` runs the whole claim, `EasyDNS.NewClaimer` is the core's
half of the messages if you drive HTTP yourself.

## The claim

The core connects to `https://<address>:<port>` **pinned to the fingerprint in the code**: it accepts
exactly that leaf certificate, any CA and any name (`EasyDNS.PinnedClient`). A certificate with another
fingerprint stops the claim before anything is sent: the code is from another node, or the node's
certificate was renewed since (make a new code).

The secret never crosses the network. Both sides derive keys from it:

```
salt      = SHA-256("easydns-owner-v1|easydns|" + FP)        FP: AA:BB:... upper-case hex pairs
hello_key = HKDF-SHA256(secret, salt, "easydns-owner hello", 32)
claim_key = HKDF-SHA256(secret, salt, "easydns-owner claim|" + hello_nonce + "|" + server_nonce, 32)
seal_key  = HKDF-SHA256(secret, salt, "easydns-owner seal|"  + hello_nonce + "|" + server_nonce, 32)
mac(key, label, msg) = base64(HMAC-SHA256(key, label + "\n" + JSON(msg with mac empty)))
```

`JSON(...)` is Go's `encoding/json` of the message types in the shared `ownerclaim` package (field order as declared,
`mac` omitted when empty); base64 is standard, unpadded. Nonces are 16 random bytes, base64. Times are UTC
RFC 3339 and must be within 2 minutes of the node's clock.

### Step 1: hello

`POST /api/v1/owner/claim/hello` (public: the proof is the authentication)

```json
{"v": 1, "product": "easydns", "nonce": "<hello_nonce>", "time": "2026-12-22T10:00:00Z",
 "core": {"instance_id": "<core instance ID>", "name": "core-west", "product": "easyopen5gs", "version": "1.4.0"},
 "mac": "mac(hello_key, \"hello\", hello)"}
```

The node checks the code is open, the MAC, the time and that the nonce is new, and answers:

```json
{"v": 1, "product": "easydns", "nonce": "<hello_nonce>", "server_nonce": "<one-time>", "time": "...",
 "node": {"instance_id": "<EasyDNS instance ID>", "hostname": "ns1", "version": "...",
          "address": "192.0.2.10:443", "fingerprint": "AA:BB:..."},
 "mac": "mac(hello_key, \"hello-reply\", reply)"}
```

Check the reply's MAC (`Claimer.CheckHelloReply`): it proves the node knows the code too. The server nonce
takes one claim within 5 minutes.

### Step 2: claim

`POST /api/v1/owner/claim` (public)

```json
{"v": 1, "product": "easydns", "hello_nonce": "<hello_nonce>", "server_nonce": "<from the reply>",
 "nonce": "<claim_nonce>", "time": "...",
 "owner": {"instance_id": "<the hello's>", "name": "core-west", "product": "easyopen5gs", "version": "1.4.0",
           "nodes": [{"name": "a", "url": "https://198.51.100.5", "fingerprint": "AA:BB:..."},
                     {"name": "b", "url": "https://198.51.100.6", "fingerprint": "CC:DD:..."}],
           "caller_addresses": ["198.51.100.5", "198.51.100.6"]},
 "mac": "mac(claim_key, \"claim\", claim)"}
```

- `owner.instance_id` must be the hello's. `nodes` lists the core's 1-4 nodes: API base URL (https) and the
  SHA-256 fingerprint of each node's certificate.
- `caller_addresses` (up to 16 addresses or CIDRs) are the addresses the core calls EasyDNS from. The owner
  token works only from them; absent, it works from anywhere. They must cover the address the claim comes
  from (422 `owner.invalid` otherwise, without spending the code). For a core pair, list both nodes.

The node creates the owner record, the service account `easyopen5gs-owner` (role `owner`) and its token,
spends the code and answers:

```json
{"v": 1, "product": "easydns", "accepted": true, "nonce": "<claim_nonce>", "server_nonce": "...",
 "account": "easyopen5gs-owner", "token_prefix": "0123abcd", "node": {...},
 "seal_nonce": "<12 bytes, base64>", "sealed_token": "<AES-256-GCM>",
 "mac": "mac(claim_key, \"claim-reply\", reply)"}
```

Check the MAC, then open the token (`Claimer.OpenClaimReply`): AES-256-GCM under `seal_key`, nonce
`seal_nonce`, additional data `"easydns-owner-v1 token|easydns|" + server_nonce + "|" + claim_nonce + "|" + FP`.
The token (`edns_<prefix>_<secret>`) goes back only sealed, never in clear, not even inside TLS.

Keep, per EasyDNS node: the token (secret), its prefix, the node's `instance_id`, address, port and
fingerprint (pin every later call to it).

### Limits

- 5 wrong proofs (a wrong code, a hello for another fingerprint, an unknown or reused server nonce) burn
  the code: 410 `owner.code_burnt`; the operator makes a new one.
- The claim endpoints are rate-limited per address (a burst of 6, then one every 10 seconds): 429
  `owner.rate_limited` with `Retry-After`.
- A refused proof is audited on the node (`owner.claim`, result denied); so is the successful claim.

## After the claim: the owner token and the owned areas

Send the token as `Authorization: Bearer edns_...` on every call, over HTTPS pinned to the node's
fingerprint. API tokens need no CSRF header.

**The owner role** grants: `system.read`, `services.read`, `logs.read`, `jobs.read`, `config.read`,
`network.read`, `network.write`, `dns.read`, `dns.write`, `dns.deploy`, `sources.read`, `sources.write`, and
every `ha.*` and `handover.*` permission. Not user administration, full backups, reboots or Advanced mode.

**`GET /owner`** (any signed-in user or token) says who owns the node: `owned`, `owner` (instance ID,
name, nodes, caller addresses, claimed at and from, the service account and `token_prefix`), `areas` (the
owned areas), `code` (the code's state: `waiting`, `contacted`, `expired`, `burnt`, `used`; never the
secret) and `instance_id` (this EasyDNS's own).

**The owned areas** change only with the owner token while the node is owned. Anyone else, the local
administrator included, gets 409 `owner.managed` ("managed by EasyOpen5GS <name>: change ... there"),
enforced in the API:

| Area | Operations |
|---|---|
| `network` | `POST /network/apply`, `POST /network/transactions/{id}/confirm` and `/revert`, `DELETE /network/restored`, `POST /history/network/versions/{id}/preview` and `/rollback` (the network history's `can_rollback` is false for anyone else) |
| `ha` | every `ha.write` operation: `POST` and `DELETE /ha/pairing/offer`, `GET /ha/pairing/peer-certificate`, `POST` and `DELETE /ha/pairing/session`, `POST /ha/pairing/session/confirm` and `/retry`, `POST /ha/switchover`, `/ha/maintenance`, `/ha/reseed`, `/ha/force`, `/ha/dissolve`, `/ha/leave/finish`, `/ha/standby/sync`, `PUT /ha/settings/upstream` and `/transit-bfd`; on a standby, `POST /api/v1/ha/leave` |
| `sources` | `POST /sources/pair`, `DELETE /sources/{id}`, `POST /sources/{id}/rotate`, `PUT /sources/{id}/policy`, `POST /telecom/held/{id}/approve`, `POST /telecom/conflicts/resolve` |
| `handover` | reserved for EasyDNS-side handover operations (none yet) |

The owner's service account and its token can't be changed, disabled, rotated or revoked locally either.
Reading stays open to the node's users, and the DNS plan (zones, records, server settings) stays theirs to
edit and deploy: the operator's own extra zones live there.

## The orchestration, step by step

The core makes these calls. "The pair's API" means the active EasyDNS node (see
[An EasyDNS HA pair](#an-easydns-ha-pair-and-the-owner-token)); before the pair forms, call each node.

### a. Claim each node

Run [the claim](#the-claim) on node a (and node b). For a core pair, claim from the active core node with
both core nodes in `nodes` and `caller_addresses`.

### b. Push the network settings

On each node, with its own token:

1. `GET /network`: the model and live state (interfaces, addresses, routes, routing).
2. Change the model: the transit interface and OSPF (area 0, priority 0, the EasyDNS /24), the node
   loopback /32 on `dummy-loopback` announced into OSPF (ns1 on node a, ns2 on node b), and the floating
   service /32s on their dummies announced into OSPF (the authoritative and recursive addresses, adopted
   legacy DNS addresses). The pair link `ha0` is not in the model: the pairing makes it. A fresh node b
   needs no model of its own (step c replicates node a's); give it only what it needs to be reached.
3. `POST /network/preview` with the model (`?pair=true` on node a of a pair to be: what a pair needs is
   a problem, not a warning): problems and warnings, no side effects.
4. `POST /network/apply` with `{"model": ..., "acknowledge": true, "timeout_sec": 180}` (and
   `"for_pair": true` on node a): the change is applied and **reverted unless confirmed** before the
   deadline. 422 on problems, 409 on unacknowledged warnings or another pending change.
5. Reach the node again (on its new address if the management address changed) and
   `POST /network/transactions/{id}/confirm`. `GET /network/transactions` shows its state.

### c. Form the EasyDNS HA pair (core pair only)

Node a is the node the pair is made from; node b joins it and takes node a's database. Both nodes must
have the same owner: claim both first (step a). A pairing of an owned node with an unowned one, or with a
node another core owns, fails its check "Both nodes have the same owner".

1. Check both nodes: `GET /ha/prerequisites?upstream_rid=<the upstream router ID>` on node a
   (`ready_to_pair` true), then `GET /ha/prerequisites?transit_interface=<node a's network.transit_interface>&version=<node a's version>`
   on node b (`ready_to_join` true). Each check's `needed_for` says which side needs it.
2. Node b, token B: `POST /ha/pairing/offer` (no body). 200 with `code` (shown once: 15 minutes, used once,
   burnt after five wrong proofs), `fingerprint` (node b's HTTPS certificate, the one the core already pins
   for node b), `wireguard_public_key`, `hostname`, `management` and `expires`. A new offer replaces an open
   one; `DELETE /ha/pairing/offer` cancels it.
3. Node a, token A: `POST /ha/pairing/session`:

   ```json
   {
     "mode": "pair",
     "peer_address": "192.0.2.12",
     "fingerprint": "<node b's fingerprint>",
     "code": "<node b's code>",
     "upstream_rid": "198.51.100.1",
     "own":  {"management": "192.0.2.11", "transit": "198.51.100.11", "loopback": "203.0.113.11", "link": "203.0.113.251"},
     "peer": {"management": "192.0.2.12", "transit": "198.51.100.12", "loopback": "203.0.113.12", "link": "203.0.113.252"}
   }
   ```

   `own` and `peer` need only the addresses: EasyDNS fills the ids (`a`, `b`), the hostnames and the
   WireGuard keys (node a's own, node b's from its authenticated hello); given, they must match. The
   answer is the session: `phase` `checked`, `checks` (each `name`, `ok`, `warning`, `detail`), `plan`
   (the dry run's steps) and `peer` (node b as it describes itself, its `owner` included). Nothing has
   changed yet. A check that failed and is not a warning blocks the next step.
4. Node a, token A: `POST /ha/pairing/session/confirm` (no body): the pairing runs in the background
   (`phase` `running`; stages `adopt`, `bundle`, `send`, `join`). Node a keeps serving DNS throughout.
5. Follow it: `GET /ha/pairing` on node a (`session.phase` `done` or `failed`, `session.local` and
   `session.remote` with each side's steps) and `GET /ha/pairing/progress` on node b (public, no token:
   the join's steps; it keeps answering through node b's restart into the standby). On `failed`,
   `POST /ha/pairing/session/retry` on node a goes on from the stage that failed.
6. When done: `GET /ha/status` on node a shows `paired` true and `status.role` `active`, and the peer as
   `standby`; `GET /ha/role` (public) on either node says which node it is and its role.
7. Switch to the pair's token: [node b's token is gone](#an-easydns-ha-pair-and-the-owner-token).

### d. Register the core as an EasyDNS source

1. On the core, mint the dns-link pairing link for EasyDNS (`eo5glink://host:port?v=1&code=...&pin=sha256:...&exp=...&kind=easydns`).
2. On the pair's API: `POST /sources/pair` with `{"link": "<the link>", "policy": "hold"}` (or `"auto"`).
   EasyDNS checks the core's CA against the link's pin, exchanges the code for its link token, fetches the
   core's DNS manifest and merges it. 201 with the source (its `id`; its `instance_id` is the core's).
   409 `sources.already_paired` when it is already registered: `GET /sources` and use that one.
3. EasyDNS must reach the core's API URL in the link (both core nodes for a core pair).

### e. Set up DNS and wait until the deploy is verified on both nodes

1. The DNS server basics, when the core sets them: `GET /dns/plan`, change listeners (node roles), recursion
   and forwarders, `PUT /dns/plan`, `POST /dns/plan/preview`, `POST /dns/plan/deploy` with the preview's
   `expect`. Deployments answer a job: `GET /jobs/{id}?wait=30` until `succeeded`.
2. Deploy approval: under the `hold` policy the core's changes wait; `GET /telecom` lists them and
   `POST /telecom/held/{source id}/approve` deploys the newest revision. Under `auto` they deploy at once.
3. Verified when: `GET /sources/{id}` shows `state` `linked`, `held` false and `accepted_revision` equal to
   `revision`; `GET /dns/status` shows `deployed` true and `pending` false; and on a pair, the standby
   answers the same version: `GET /ha/status` on the active node has `pair` with `degraded` false, `version`
   (the version in force), `zones` (the zones the active node verified, with their serials) and `standby`
   (the standby's last render: `state` `done`, the same `version`, its `zones` with the same serials).
   While degraded, `reason_code` says why (`peer_lost`, `unreachable`, `render_failed`,
   `replication_behind`, `serial_mismatch`, `timeout`); `POST /ha/standby/sync` asks the standby to render
   the version in force again once the cause is fixed. `POST /dns/lookup` asks named for a name.

### f. Hand over

The handover runs on the core (`POST /link/dns/handover/preview` and `/apply` there): one confirmation by
the operator, automatic rollback. Before it, the core checks step e on the pair. EasyDNS has no handover
operation of its own yet; the `handover` area is reserved for it.

### g. Release

`POST /owner/release` with the owner token: 200 with the released record. The owner record, the service
account and its tokens go; every setting stays (network, HA pair, the source, zones) and EasyDNS runs
standalone: its administrators manage it locally again. Drop the token. Releasing does not unpair the core
as a source: unpair it first (`DELETE /sources/{id}`) if EasyDNS should stop serving its names.

In an emergency root on the node runs `easydnsctl owner release`; the core is not told. Its next call with
the token answers 401 `auth.token_invalid`, and `GET /owner` (with any other credential) shows `owned`
false: treat the node as released.

## An EasyDNS HA pair and the owner token

When node b joins node a, node b's database is replaced by node a's: **node a's database wins**.

- Node b's owner record and token B are gone. Token B answers 401 `auth.token_invalid` on both nodes
  (EasyDNS knows a token only by its hash in the database, and node b's database is now node a's).
- The pair's owner record is node a's (the same core, since the core claimed both), and the pair's token is
  token A. It works on whichever node is active; the standby answers 503 `ha.standby` to everything but its
  public endpoints.
- Both nodes report node a's EasyDNS `instance_id`.

How the core learns it and what it holds:

1. When the join is done, call the pair's API with token A: `GET /owner` answers `owner.token_prefix` equal
   to token A's prefix and `instance_id` equal to node a's (both nodes report it from now on).
2. Drop token B and keep token A as the pair's token, with both nodes' addresses and fingerprints.
3. Call the active node; on 503 `ha.standby` or a transport error, try the other one. `GET /ha/role`
   (public, both nodes) says which node answers and its role; `GET /ha/endpoint` (public, also served by
   the standby) is the node's signed API record (URL, CA certificate, a MAC under the pair key).

If the core ever receives 401 `auth.token_invalid` with token A after a pair change, read `GET /owner` with
the other token it still holds (if any) before asking the operator for a new code.

## Operating the pair

All with the pair's token, on the active node unless said otherwise. Each answers as in the API reference;
the High availability page shows the same.

| What | Call |
|---|---|
| State | `GET /ha/status`: `status` (role, term, health, alerts, heartbeats, replication, maintenance), the peer as this node last heard it, and `pair` (the pair deploy, above) |
| Switchover | `POST /ha/switchover` (no body): `{"accepted": true, "reason": ...}`; the standby takes over within seconds. Follow `GET /ha/role` on both nodes |
| Maintenance | `POST /ha/maintenance` with `{"on": true, "reason": "upgrade"}`, then `{"on": false}`: no automatic failover while on |
| Re-seed the standby | `POST /ha/reseed` (no body): the standby archives its data and is seeded again from the active node |
| Bring the standby up to date | `POST /ha/standby/sync` (no body): the pair deploy's state with the standby's new report |
| Dissolve | power the standby off, then `POST /ha/dissolve` with `{"dry_run": true}` (the steps), then `{"dry_run": false, "confirm": "dissolve the pair"}`; follow `GET /ha/operation`. The active node stays as a single node, its DNS plan converted for it (node roles and the pair's name servers out) |
| Leave (on the standby) | `POST /api/v1/ha/leave` on the standby with the token as the bearer and `{}` (or `{"dry_run": true}`; `{"force": true, "confirm": "leave the pair"}` when the peer is silent): the standby leaves and serves nothing afterwards |
| Replace a failed node | `POST /ha/pairing/offer` on the replacement (its own token: claim it first), then `POST /ha/pairing/session` on the active node with `{"mode": "replace", "peer_address": ..., "fingerprint": ..., "code": ...}` and confirm as in step c |

## Later changes

- **The core becomes an HA pair.** `PUT /owner` with both core nodes and both caller addresses (the
  token's allowed sources follow). Then the operator pastes EasyDNS node B's code: claim it (step a), push
  its network (step b) and form the EasyDNS pair (step c).
- **Renamed core, new certificates.** `PUT /owner` with `name`, `nodes` and `caller_addresses` (all of
  them, they replace the old values).
- **Token rotation.** `POST /owner/token/rotate` with `{"grace_minutes": 10}`: 201 with the new token
  (shown once); the old one stops at once or after the grace.

`PUT /owner`, `POST /owner/token/rotate` and `POST /owner/release` accept only the owner token (marked
`x-owner-token` in the spec); anyone else gets 409 `owner.managed`.

## Signing a person in (EasyManager's console)

EasyManager shows this EasyDNS's own pages inside its console, through its reverse proxy. The core (acting
for EasyManager) signs the person in with the owner token; no password is shared.

- `POST /api/v1/owner/sso` with `{"user": "ann", "display_name": "Ann Example", "role": "operator",
  "return_to": "/zones"}` (owner token only, `x-owner-token`): 200 with `{"url": "/sso?ticket=...",
  "expires_at": ...}`. The URL is relative. The ticket works once, for 60 seconds.
- `return_to` is a path on this node: one leading `/`, no scheme or host, no `//`, backslash, space or dot
  segment (422 `owner.invalid_return_to` otherwise). Leave out the proxy's base path: the redirect adds the
  request's `X-Forwarded-Prefix`.
- `role` is `admin`, `operator` or `viewer`; any other value becomes `viewer`. The session gets that built-in
  role in full: an `admin` session has user administration, full backups, reboot and Advanced mode too. The
  owner account's narrower `owner` role applies to the owner token only.
- `GET /sso?ticket=...` (no sign-in) redeems the ticket: 303 to `<X-Forwarded-Prefix><return_to>` with the
  session cookie. A used, expired or made-up ticket is 401 `owner.sso_ticket`. A proxy redeems it itself
  (server side), keeps the cookie and strips `Set-Cookie` from what it sends the browser.
- The session is marked via-owner (`via_owner: true` in `GET /auth/me`). It may do anything a local
  user of that role may, the owned writes included (network, HA, appliances, handover). Local users and other
  service accounts stay fully manageable. It can't change the owner record, rotate or release (409
  `owner.managed`), and can never act on the owner's own account: its API tokens, edits, password, MFA,
  roles, disabling or deletion (403 `owner.sso_session`, or 409 `owner.managed`). Releasing the node ends these sessions.
- The audit log names the chain: `ann via EasyOpen5GS owner (EasyManager)` for the sign-in (`auth.login`,
  method `owner_sso`) and for every change the session makes; the ticket itself is `owner.sso_ticket`.

### Embedding

The proxy sets `X-Forwarded-Prefix: /p/<name>` (only `^/[A-Za-z0-9/_-]{1,64}$` without `//` counts; anything
else is ignored) and `X-Easy-Embed: 1` on every request. The server then writes the prefix into the page's
asset URLs and into `window.__EASY__ = {base, embed}`, and the UI draws no sidebar, top bar or sign-in page.
With `X-Easy-Embed: 1` the pages send `frame-ancestors 'self'` and `X-Frame-Options: SAMEORIGIN` (otherwise
`'none'` and `DENY`).

The UI talks to its parent window (same origin only): it posts `{source: "easy-app", type: "ready"}` when it
starts, `{type: "route", path, title}` on every navigation and `{type: "auth"}` when a request answers 401; it
accepts `{source: "easymanager", type: "navigate", path}`.

`GET /api/v1/ui/nav` (any signed-in user) is the sidebar as data: `{product: "easydns", sections: [{id, title,
items: [{path, label, icon, permission?, scope, children?}]}]}`. `scope` is `pair` (the same on both nodes of
an HA pair; open it on the active node) or `node` (shows the node you open it on). The Components section is
built from the components this node manages.

## Problem codes

Errors are `application/problem+json` with a stable `code` (see the API reference). The claim's:

| Status | Code | Meaning |
|---|---|---|
| 404 | `owner.no_code` | no open code on the node (none made, or revoked) |
| 410 | `owner.code_expired` | the code is older than an hour |
| 410 | `owner.code_burnt` | 5 wrong proofs burnt it |
| 409 | `owner.code_used` | the code was used |
| 409 | `owner.already_owned` | a core owns the node: release it there first |
| 403 | `owner.bad_proof` | wrong code, wrong fingerprint, or an unknown or reused server nonce |
| 409 | `owner.replay` | a nonce seen before |
| 422 | `owner.stale` | the message's time is more than 2 minutes off (check NTP) |
| 422 | `owner.version` | another protocol version or product |
| 422 | `owner.malformed` | a malformed message, or a claim for another core than the hello's |
| 422 | `owner.invalid` | a bad owner record, or caller addresses that miss the claim's address |
| 422 | `owner.invalid_return_to` | `POST /owner/sso`: `return_to` is not a path on this node |
| 401 | `owner.sso_ticket` | `GET /sso`: the ticket is unknown, expired or already used |
| 403 | `owner.sso_session` | a session the owner opened tried to act on the owner's own account (tokens, password, MFA, roles, disable, delete) |
| 409 | `owner.account_exists` | a service account named `easyopen5gs-owner` exists that no claim made |
| 429 | `owner.rate_limited` | too many claim requests from this address (`Retry-After`) |

Afterwards:

| Status | Code | Meaning |
|---|---|---|
| 409 | `owner.managed` | an owned area, or an owner-only operation, called without the owner token |
| 404 | `owner.not_owned` | an owner-only operation on a standalone node |
| 401 | `auth.token_invalid` | the token is unknown (released, or replaced by the pair's) |
| 401 | `auth.token_revoked` | the token was rotated |
| 401 | `auth.source_not_allowed` | the call came from outside `caller_addresses` |
| 503 | `ha.standby` | an EasyDNS standby: call the active node (`GET /ha/role` names it) |

## Security notes

- The code's secret never crosses the network; the token crosses only sealed under a key derived from
  the secret and both nonces, inside TLS pinned to the code's fingerprint.
- EasyDNS stores the code's secret encrypted with its key-encryption key and never shows it again; the
  token is stored as a hash. Neither appears in the API, the UI, the logs or the audit log (the prefix
  does).
- Bind the token with `caller_addresses`; rotate it with `POST /owner/token/rotate`.
