---
title: DNSSEC
summary: Signing policies (keys, algorithms, rolls, NSEC or NSEC3, signature timing), BIND's built-in policies, signing a zone, the DS record for the parent, and unsigning safely.
order: 3
routes: [/dnssec]
tags: [DNSSEC, dnssec-policy, KASP, KSK, ZSK, CSK, algorithm, ECDSA, Ed25519, RSA, key roll, rollover, NSEC, NSEC3, opt-out, salt, signatures-validity, signatures-refresh, dnskey-ttl, max-zone-ttl, DS, CDS, CDNSKEY, parent, registrar, inline-signing, insecure, key-directory, checkds, parental-agents]
---

**DNSSEC** (under DNS in the sidebar) holds the signing policies of the DNS plan. A zone is signed by choosing a policy on its own **DNSSEC** section; BIND then creates the keys, signs the zone and rolls the keys on the policy's schedule. Like every DNS page, it edits the DNS draft: nothing is signed until you [deploy](/docs/dns/deployments-and-rollback).

## Concepts

BIND 9.20 signs zones with a **dnssec-policy** (key and signing policy, KASP): you describe the keys and timings you want, and `named` generates the keys, signs, re-signs before signatures expire and rolls keys by itself. There is no `dnssec-keygen` or `dnssec-signzone` step, and EasyDNS has none either.

| Term | Meaning |
|---|---|
| **CSK** | Combined signing key: one key signs the whole zone and is the key the parent's DS points at. The simplest setup. |
| **KSK** | Key signing key: signs only the DNSKEY set; the parent's DS points at it. Rolling it means updating the DS at the parent. |
| **ZSK** | Zone signing key: signs the zone's records and rolls without involving the parent. Always paired with a KSK. |
| **DS** | Delegation signer: a digest of the zone's KSK or CSK, held by the parent zone. Without it at the parent, resolvers treat the zone as unsigned. |
| **CDS / CDNSKEY** | Copies of the DS (and of the key) that BIND publishes in the zone itself, so a parent that scans for them (RFC 7344, RFC 8078) can update the DS on its own, and so you can read what to give the parent. |
| **NSEC / NSEC3** | How a signed zone proves that a name or type doesn't exist. NSEC names the next name in the zone; NSEC3 uses hashed names. |
| **Inline signing** | BIND keeps the zone file unsigned and serves a signed copy it maintains beside it (`.signed`). |

## How EasyDNS does it

- Policies render into `/etc/bind/easydns/policies.conf` as `dnssec-policy` blocks. A signed zone gets `dnssec-policy "<name>";` in its zone statement, and `inline-signing` when you set it.
- The keys live in BIND's key directory, `/var/lib/bind/easydns/keys` (owner `bind`, mode 0750), which EasyDNS sets as `key-directory`. BIND creates them there at the first deployment that signs the zone. `key-directory`, `dnssec-policy` and `inline-signing` can't be typed into the options editors: EasyDNS sets them.
- Only primary and secondary zones can be signed. A signed secondary is signed inline: BIND signs its copy of each transfer and leaves the primary's data untouched.
- After a deployment, BIND raises the signed zone's serial as it signs. The zone then shows as **Other serial** on [Zones](/zones) and as **ahead** on [Deployments › Status](/deployments?tab=status): named serves a higher serial than was deployed, which is expected for a signed zone.

> [!IMPORTANT]
> Private keys never leave the key directory. EasyDNS never reads them back: the agent refuses to return the content of any file there, the API has no call that returns keys, and neither the pages nor the logs show them. EasyDNS shows no key state either (no key tags, no roll progress): read the published keys and the DS with [Lookup](/lookup). Full backups (the `backup.full` permission) include the key directory, so a restored appliance keeps signing with the same keys; see [Backup and restore](/docs/operations/backup-and-restore).

## The page

The page has three sections (`/dnssec?tab=policies|builtin|zones`), **History** at the top right (the DNS plan's versions, see [Deployments and rollback](/docs/dns/deployments-and-rollback#history-and-rollback)), and the DNS bottom bar (**Discard**, **Save draft**, **Review & deploy**). Problems of the saved draft about policies or a zone's DNSSEC settings show in a callout above the sections, each with a **Fix in …** link.

## Policies

**Policies (N)** lists the plan's own policies, one card each. With none, zones can still use BIND's built-in `default` policy as it is: add a policy only to choose the algorithm, key rolls, NSEC3 or the signature timing.

### Adding a policy

**Add policy** opens **Add DNSSEC policy**:

| Field | Meaning |
|---|---|
| **Name** | What zones name on their DNSSEC section, such as `ecdsa-csk`. Letters, digits, hyphen and underscore, 63 at most, starting with a letter or digit. Not `default`, `insecure` or `none` (BIND's own), and not a name already in the plan. |
| **Start from** | **One CSK** (default): one ECDSA P-256 combined key that never rolls, like BIND's `default`; the DS at the parent never changes. **KSK + ZSK**: an ECDSA P-256 KSK that never rolls and a ZSK rolled every 90 days; the signing key changes without touching the parent. |

Every other setting starts at BIND's default; change any of it on the card afterwards.

### The policy card

The card's header says which zones the policy signs, with a link to each zone's DNSSEC section, or "No zone uses it yet".

**Name.** Renaming a policy updates every zone that uses it. The new name is taken when you press Enter or leave the field, and only if it is valid.

**Keys**: one row per key BIND creates and rolls for each zone of the policy.

| Column | Values |
|---|---|
| **Role** | CSK, KSK or ZSK. A policy has either one CSK, or a KSK and a ZSK. |
| **Algorithm** | **ECDSA P-256 / SHA-256 (13)** (recommended, BIND's default), **ECDSA P-384 / SHA-384 (14)**, **Ed25519 (15)**, **Ed448 (16)**, **RSA / SHA-256 (8)**, **RSA / SHA-512 (10)**. The SHA-1 algorithms (5 and 7) are deprecated (RFC 8624): they show only on a key that already uses them, with a warning to move to ECDSA P-256. |
| **Bits** | RSA only: 1024 to 4096; empty = BIND's default (2048). The other algorithms have a fixed size and the field is off. |
| **Lifetime** | How long a key is used before BIND rolls it: an ISO 8601 duration (`P90D`) or a number with a unit (`90d`); empty or `unlimited` = never rolls. |

**Add key** adds a row (the first one a CSK, the next ones a ZSK with the first key's algorithm and `P90D`); the trash icon removes one.

**Denial of existence**:

| Setting | Meaning |
|---|---|
| **NSEC** (default) | Proves non-existence by naming the next name in the zone: simple and fast, but anyone can list the zone's names by walking it. |
| **NSEC3** | Proves non-existence with hashed names, so walking the zone gives hashes instead of names. |
| **Iterations** | Extra hash rounds. Fixed at 0: BIND 9.20 accepts no other value (RFC 9276). The field only unlocks to correct a non-zero value set through the API. |
| **Opt-out** | Leaves unsigned delegations out of the NSEC3 chain: for large zones of mostly unsigned delegations (TLD-like). Off by default. |
| **Salt length** | A random salt of 0 to 255 bytes; 0 (no salt) is what RFC 9276 recommends. |

**Timings.** Each field shows its BIND option and BIND's default; empty means that default and the option is not written. Values are ISO 8601 durations (`P14D`, `PT1H`) or a number with an optional unit `s`, `m`, `h`, `d`, `w`, `y` (a plain number is seconds). The value is repeated in words under the field.

| Group | Option | BIND's default | Meaning |
|---|---|---|---|
| Signatures | `signatures-validity` | 14 days | How long a signature (RRSIG) on the zone's records is valid. |
| | `signatures-validity-dnskey` | 14 days | The same for the signatures on the DNSKEY set. |
| | `signatures-refresh` | 5 days | How long before expiry BIND renews a signature. Keep it well below the validity. |
| | `signatures-jitter` | 12 hours | Spreads expiry times so the zone isn't re-signed all at once. |
| Zone timing | `dnskey-ttl` | 1 hour | The TTL of the DNSKEY records. |
| | `max-zone-ttl` | 1 day | The longest TTL the zone may hold; key rolls wait for it. A zone with a longer TTL fails to load. |
| | `publish-safety` | 1 hour | Extra time a new key is published before it is used. |
| | `retire-safety` | 1 hour | Extra time an old key stays published after it is retired. |
| | `zone-propagation-delay` | 5 minutes | How long a change takes to reach every secondary. |
| | `purge-keys` | 90 days | How long a retired key's files are kept; 0 keeps them. |
| Parent zone | `parent-ds-ttl` | 1 day | The TTL the parent gives the DS record. |
| | `parent-propagation-delay` | 1 hour | How long a DS change at the parent takes to reach all its servers. |

**Other settings**:

| Setting | Values | Meaning |
|---|---|---|
| `cdnskey` | BIND's default (yes), Yes, No | Publish CDNSKEY records for parents that scan for them. |
| `cds-digest-types` | **SHA-256** (digest type 2, what parents expect), **SHA-384** (type 4, rarely needed) | The digests of the CDS records BIND publishes. None ticked = SHA-256. |
| `inline-signing` | BIND's default (yes), Yes, No | The policy's inline signing. **No** signs in place and needs dynamic updates allowed. The zone's own **Inline signing** setting is separate (below). |
| `offline-ksk` | BIND's default (no), No, Yes | The KSK is kept offline and signed key bundles are imported with `dnssec-ksr`. EasyDNS has no screen for that import: leave it off unless you run that process yourself. |

**Remove** deletes the policy from the draft. It is off while any zone uses the policy: give those zones another policy first, because a zone can't point at a policy that no longer exists.

## Built-in policies

BIND's own policies, which any zone can use without defining them. They can't be edited: define a policy of your own to change any of it. Each card lists the zones that use it.

| Policy | What it does |
|---|---|
| `default` | One CSK, ECDSA P-256 (13), lifetime unlimited; NSEC; signatures valid 14 days and refreshed 5 days before they expire; DNSKEY TTL 1 hour; max zone TTL 1 day. Publish the DS at the parent once the zone is signed. |
| `insecure` | Turns signing off safely: BIND keeps the keys and signatures while the parent still has the DS, and removes them once it is gone. |
| `none` | The zone is not signed. |

## Zones

**Zones and their policies** lists every zone of the draft with its type, its policy (**not signed** when it has none; the name with "(no such policy)" when it names a policy that doesn't exist), its inline signing (shown when a policy is set) and a link to its **DNSSEC section**. Only primary and secondary zones can be signed. The list shows the plan, not BIND's live key state.

## A zone's DNSSEC section

`/zones/<zone>?tab=dnssec`. Zones of other types show "DNSSEC signs primary and secondary zones": they serve no records of their own to sign. Resolving through them still validates when the server's DNSSEC validation is on ([DNS server › Recursion](/server?tab=recursion)).

**Signing**:

| Field | Values |
|---|---|
| **DNSSEC policy** | **Not signed (no policy)**: no `dnssec-policy`, the zone is served unsigned (this also clears the inline signing setting). **BIND's built-in policies**: `default`, `insecure`, `none`. **This plan's policies**: the ones defined on the DNSSEC page. A name the plan doesn't define shows as "(not defined)" and is an error. |
| **Inline signing** | Shown once a policy is chosen. **BIND's choice**: BIND signs inline when the zone takes no dynamic updates. **Yes**: keep the zone file unsigned and serve a signed copy beside it. **No**: sign the zone in place, which needs **Allow update** on the zone's Settings section so BIND can write the signatures; EasyDNS doesn't check that for you. |

**Keys the policy uses** repeats the policy's keys (role, algorithm, key size, lifetime: "never rolls" or "rolls every …"), read-only: a policy's keys apply to every zone using it and are changed on the DNSSEC page.

## Signing a zone

1. Pick a policy on the zone's DNSSEC section: `default` is a sound start (one ECDSA P-256 CSK that never rolls, so the DS never changes).
2. **Review & deploy**. BIND creates the keys in the key directory, signs the zone and starts serving DNSKEY, RRSIG and NSEC or NSEC3 records.
3. Give the parent the DS. Once the new key has been published long enough for every cache to know it (the DNSKEY TTL plus the safety margins), BIND publishes CDS and CDNSKEY records in the zone. Ask this server for the zone's `CDS` on [Lookup](/lookup?type=CDS) (or its `DNSKEY`, with `+dnssec`): the CDS data is exactly the DS record to give the parent's operator (the registrar, or the parent zone's administrator). If the parent zone is on this server too, add the DS as a record set at the delegation (owner = the child's label, beside its NS records) on the parent zone's Records section.
4. Check the chain: ask a validating resolver for a name in the zone; the answer should carry the `ad` flag.

When a KSK or CSK rolls, the new DS must reach the parent again: BIND publishes the new CDS and moves on with the roll only once it sees the new DS at the parent. By default (`checkds`) BIND asks the parent zone's name servers itself; when it can't reach them, or the parent is private, list the servers to ask in the zone's `parental-agents` (Settings section, **Every other zone option**). EasyDNS has no button for `rndc dnssec -checkds`. A ZSK rolls without the parent.

## Unsigning a zone

Switching a signed zone straight to **none** or **Not signed** breaks validation while the parent still holds its DS: resolvers would reject every answer. Instead:

1. Switch the zone to `insecure` and deploy. BIND keeps the keys and signatures for now.
2. Remove the DS at the parent.
3. Once the DS has expired from caches (the parent's DS TTL), switch the zone to no policy and deploy.

## Best practices

- Use ECDSA P-256 (13). Ed25519 is fine where every validator you care about supports it; RSA only for old peers.
- Prefer one CSK that never rolls unless a policy requires key rolls: there is then nothing to coordinate with the parent after the first DS.
- Keep `max-zone-ttl` above the longest TTL in the zone, or the zone fails to load.
- Keep NSEC unless zone walking matters to you; NSEC3 costs CPU and hides names only from casual walking.
- Make a full backup after signing a zone for the first time: it holds the keys.

## Common mistakes

| Mistake | Effect |
|---|---|
| Never giving the parent the DS | The zone is signed but resolvers treat it as insecure; nothing validates. |
| Giving the parent a DS before the keys are published | Validating resolvers fail the zone until the DNSKEY is out. Wait for the CDS to appear. |
| Moving a zone to a policy with another algorithm | BIND rolls to the new algorithm, which needs a new DS at the parent; plan it like a KSK roll. |
| Removing the policy without going through `insecure` | The parent's DS points at keys that are gone: the zone fails validation everywhere. |
| Restoring an appliance from a backup without the key directory | BIND makes new keys; the parent's DS no longer matches. |

## API

There is no separate DNSSEC call: policies are `dnssec_policies` and a zone's signing is `zones[].dnssec` (`policy`, `inline_signing`) in the DNS plan, read and written with `GET` and `PUT /api/v1/dns/plan` (permissions `dns.read` and `dns.write`) and deployed like every other change. See the [API reference](/docs/api).

## See also

- [Zones and records](/docs/dns/zones-and-records)
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [Lookup](/docs/dns/lookup): read DNSKEY, CDS and DS, and check the `ad` flag
- [DNS server](/docs/dns/dns-server): DNSSEC validation for the resolver
