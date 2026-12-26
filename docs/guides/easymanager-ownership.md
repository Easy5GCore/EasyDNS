# EasyManager ownership: EasyManager owns EasyDNS itself

EasyManager owns every subsystem of an EasyCore cluster directly, by API, EasyDNS included. This guide covers
the two ways EasyManager becomes EasyDNS's owner and what the EasyOpen5GS core is afterwards. The protocol is the
same owner claim as for a core ([EasyOpen5GS ownership](easyopen5gs-ownership.md)); only the claimer's product
differs (`easymanager`). Addresses below are documentation addresses (RFC 5737).

## Two paths

| Situation | Path |
|---|---|
| EasyDNS has no owner (fresh install) | Make a local owner code on the node (`POST /api/v1/owner/code`, first-run setup, or `easydnsctl owner code --json` as root). EasyManager claims with it. A node EasyManager creates needs no code: **claim at birth** with the answer file's `owner_preseed` ([Unattended install](unattended-install.md)); a caller outside its `caller_addresses` gets `403 owner.caller_not_allowed`. |
| An EasyOpen5GS core owns EasyDNS | **Transfer.** The core's owner token asks for a transfer code; EasyManager claims with it. |

Both end the same way: EasyManager owns EasyDNS with its own service account `easymanager-owner` and token.

## The transfer

1. **`POST /api/v1/owner/transfer`** with the core's owner token (owner token only):
   `{"to_product": "easymanager", "address": "192.0.2.10"}` (`address` is the management address EasyManager
   reaches EasyDNS on; absent, the address the request came in on). `201` with a one-use code (valid one hour,
   burnt after 5 wrong attempts; a new one replaces the open one) and its description, which carries the
   certificate fingerprint to show and pin. The core stays the owner until the claim.
   `DELETE /api/v1/owner/transfer` withdraws the code (owner token only).
2. **EasyManager claims** with the standard hello and claim (`POST /api/v1/owner/claim/hello` and
   `/api/v1/owner/claim`, spec EasyDNS) naming itself as the owner (`product: "easymanager"`, its URL and
   certificate pin as the node, the addresses it calls from). A transfer code works only for a claimer whose
   product is `easymanager`, and only while the owner that made it still owns the node.
3. **On the claim,** EasyDNS in one step:
   - makes EasyManager the owner (service account `easymanager-owner`, role `owner`, token sealed in the reply);
   - turns the previous owner, the core, into the **delegate**: its service account keeps its token (no
     rotation, no gap) and moves to the built-in role `core-delegate`.

If the claim fails, nothing changes: the core stays the owner.

## EasyManager's own account

EasyManager is the single console: everything a node's UI can do, it can do through the API. Its service account
(`easymanager-owner`) holds the built-in role `easymanager-owner`, which has every permission an administrator has
(full backups and their restore, reboots, Advanced mode, jobs, users), like the same role on the core and on EasyIMS.
An EasyDNS that EasyManager already owned before this role existed gets it at its next start: no re-claim.
The core as owner (role `owner`) and as delegate (`core-delegate`) stay narrower.

## The delegate (the core) may

The core keeps generating the DNS plan. The role `core-delegate` holds the permissions of the owner role, and
the owned-area check narrows them:

| Allowed | Denied |
|---|---|
| Read everything the owner role reads: status, services, logs, jobs, config, network, DNS, sources | Network settings: `409 managed_by_easymanager` |
| Write and deploy the DNS plan: zones, records, server settings (`dns.write`, `dns.deploy`) | High availability, every `ha.write` operation except the switchover: `409 managed_by_easymanager` |
| Write appliances and telecom DNS (area `sources`: the pairing, policies, held and conflicting records the 3GPP zones are built from) | The handover: `409 managed_by_easymanager` |
| Switch the pair over (`POST /ha/switchover`, Make Active): an operation, not configuration, so Make Active works from the core's and EasyIMS's diagrams too | |
| `GET /owner`, `GET /owner/role` | The owner endpoints (`PUT /owner`, `/owner/token/rotate`, `/owner/sso`, `/owner/release`, `/owner/transfer`): `409 managed_by_easymanager` |
| | Users, service accounts, tokens, backups, upgrades, reboots: `403 forbidden` (never in the owner role) |

The problem body of a `managed_by_easymanager` answer carries `manager_url`, where the setting is changed. An
administrator signed in on EasyDNS gets the same answer for the owned areas. The delegate's service account and
its token can't be changed or revoked locally either.

**`GET /api/v1/owner/role`** is how the core learns its role: `role` is `owner`, `delegate`, `none` or
`unowned`; `owner_product`, `owner_name` and `manager_url` name the owner; `manages` and `managed_by_owner`
list the owned areas the caller may and may not change (a delegate: `sources`; `network`, `ha` and `handover`);
`operations` lists what the caller may do besides (owner and delegate: `switchover`).
`GET /api/v1/owner` also carries `delegate` (the previous owner) and `manager_url`.

## Release hands the node back

`POST /api/v1/owner/release` with the manager's token, while a delegate exists, **returns ownership to the
delegate**: the core becomes the owner again with the token it kept (role `owner`), and the manager's account
and tokens go. A cluster is never left unowned by surprise. Every setting stays.

Without a delegate (a fresh claim), a release leaves EasyDNS standalone. In an emergency root on the node runs
`easydnsctl owner release`: that ends every ownership, the manager's and the delegate's, and EasyDNS runs
standalone.

## Console access

EasyManager is the owner, so it uses EasyDNS's own owner SSO (`POST /api/v1/owner/sso`, then open the returned
`/sso?ticket=...` once within 60 seconds) for its `/p/dns` console proxy, straight to EasyDNS. The core's relay
(`/owner/dns/sso` on the core) is for the not-yet-transferred state only.

## Problem codes

| Code | Status | Meaning |
|---|---|---|
| `managed_by_easymanager` | 409 | An owned write by anyone but the owner (and, for `sources`, the delegate); `manager_url` says where. |
| `owner.managed` | 409 | The same while an EasyOpen5GS core owns the node. |
| `owner.transfer_unavailable` | 409 | A transfer needs an owner that is not EasyManager, and no delegate. |
| `owner.caller_not_allowed` | 403 | A claim from an address the owner preseed does not allow. It does not burn the offer. |
| `owner.invalid` | 422 | A transfer code claimed by another product, or after its owner changed. |

## TLS key changes

The API certificate renews itself 30 days before it ends and keeps its key, so a pin on the key (the `spki` in `GET /api/v1/owner/nodes`) survives every renewal. A deliberate key change is made in two steps: `POST /api/v1/system/tls/stage` (source `issue`, or `upload` with `certificate` and `key`) makes the next key and shows `next_spki`; the owner records it and acknowledges it with `POST /api/v1/owner/pins/ack {"spki"}`; `POST /api/v1/system/tls/activate {"spki"}` serves it, and answers `409 tls.not_acknowledged` before the acknowledgement unless `"force": true`. EasyManager does all three in one call (`POST /api/v1/cluster/pins/roll`).
