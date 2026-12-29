---
title: Zones and records
summary: The zones this server answers for, adding each zone type, record sets and their type-aware editors, origins and overrides, host-local sets, every zone setting, and a zone's history.
order: 1
routes: [/zones, /zones/$zone]
tags: [zone, zones, record, record set, RRset, primary, secondary, forward, stub, static-stub, mirror, redirect, root zone, reverse zone, in-addr.arpa, ip6.arpa, PTR, A, AAAA, CNAME, MX, TXT, SRV, NAPTR, NS, CAA, TLSA, DS, DNSKEY, SOA, serial, TTL, glue, apex, wildcard, origin, generated, imported, admin, override, pin, unpin, host-local, views, primaries, forwarders, notify, also-notify, allow-transfer, allow-update, allow-query, TSIG]
---

**Zones** (under DNS in the sidebar) lists the zones this server answers for. A zone's own page holds its records, its settings, its DNSSEC signing and its history. Everything here edits the DNS draft: nothing changes in BIND until you [deploy](/docs/dns/deployments-and-rollback).

## Concepts

### Zone types

| Type | What BIND does with it | What you give it here |
|---|---|---|
| **Primary** | Holds the zone's records and is their source of truth; secondaries copy it by zone transfer. | The records, the SOA and the zone's settings. |
| **Secondary** | Transfers a copy from the primaries and answers authoritatively from it. | The primaries (with an optional TSIG key). |
| **Forward** | Sends queries for names in the zone to the listed forwarders instead of resolving from the root. Holds no records. | The forwarders and the forward mode. |
| **Stub** | Keeps only the zone's NS records, copied from the primaries, so recursion knows where the zone's servers are. | The primaries. |
| **Static stub** | Like a stub, but the zone's servers are listed here instead of being copied. | Server addresses and/or server names. |
| **Mirror** | A DNSSEC-validated copy of a zone (usually the root) kept for faster recursion; not served as authoritative. | The primaries; a root mirror may leave them empty and use BIND's built-in list. |
| **Redirect** | The root zone used to answer queries that would otherwise get NXDOMAIN. | Records held here, or primaries to copy them from. Always the zone `.`. |

### Record sets

A **record set** is every record of one type at one name, with one TTL: the unit BIND serves and the unit you edit. The SOA is not a record set here; it comes from the zone's settings.

**Names.** Inside a zone, names are written **relative to the zone**: `www`, `_sip._udp`, `*.dev` (a wildcard) or `@` for the apex (the zone's own name). In record data (the target of a CNAME, MX, NS, SRV, PTR or NAPTR) you may type a relative name (`mail`), `@`, or a fully qualified name with the trailing dot (`mail.example.org.`). EasyDNS stores data names fully qualified and shows the ones inside the zone relative again; the hint under each field shows the full name (`= mail.example.net.`). Zone names themselves are lower case and written without the trailing dot.

**Origins.** Every set says where it comes from:

| Origin | Meaning |
|---|---|
| **Admin** | Typed in by an administrator, here or through the API. Every set you add is Admin. |
| **Generated** | Made by EasyDNS from a paired appliance's telecom facts; sync keeps it up to date (see [Telecom DNS](/docs/dns/telecom-dns)). |
| **Imported** | Read from a paired appliance's own DNS during the handover; sync keeps it up to date. |

Generated sets arrive with the Easy5GCore integration, from the [paired appliances](/docs/dns/integrations); imported sets come with the handover, in a later release. They are read-only. **Override** pins one so you can edit it: sync then never changes or removes it, and its origin stays to say where it came from (**Pinned**). **Unpin** hands it back to sync, which replaces it at its next run with what it generates or imports: your edits to it are lost.

**Scope.** With views (see [DNS server › Views](/docs/dns/dns-server#views)), a set is **Global** (served in every view of the zone) or **Host-local** (served only in the views listed with the set). A zone with any host-local set gets its own zone file per view (`db.<zone>.<view>`); otherwise it is defined once and shared between its views.

## The zone list

The **Zones in the draft** card has one row per zone, the root first, then alphabetical.

| Column | Meaning |
|---|---|
| **Zone** | Links to the zone's page; the root shows as **. (root)**. A red or amber triangle means the saved draft has errors or warnings for the zone (hover for them). |
| **Type** | The zone type, explained on hover. |
| **Views** | The views that serve the zone (only when the plan has views); hover for who each view serves. |
| **Record sets** | How many sets the zone holds, the SOA included; "—" for types that hold none. |
| **DNSSEC** | The zone's DNSSEC policy, or **unsigned**. See [DNSSEC](/docs/dns/dnssec). |
| **BIND (named)** | What named does with the zone now (read every 10 seconds), with the serial it serves; hover for each view's deployed serial, served serial and last load, and any error. |
| **Draft** | **New in draft**, **Changed in draft**, **As deployed** or **Removed in draft**; plus **Unsaved** when this page has edits not yet saved. |

The **BIND (named)** states:

| State | Meaning |
|---|---|
| **Loaded** | named serves the serial that was deployed. |
| **Other serial** | named serves another serial: usually higher, because DNSSEC signing or dynamic updates changed the zone after the deployment. |
| **Error** | named failed to load the zone; the error shows under the cell. |
| **Not loaded** | The zone is deployed but named doesn't serve it. |
| **In force** | Deployed; the type has no zone file of its own, so there is no serial to compare (forward, stub and the like). |
| **Not deployed yet** | The zone exists only in the draft. |

A zone you delete stays listed, struck through, as **Removed in draft**: BIND keeps serving it until the next deployment. When named is stopped, a **named stopped** note under the table says no zone is served until it starts.

The trash icon deletes a zone (its records and settings) from the working copy, after a confirmation. The list has no search: open a zone, or use the browser's find.

## Adding a zone

**Add zone** opens **Add a zone**. The zone goes into this page's working copy only: **Save draft** keeps it, **Review & deploy** makes BIND serve it.

| Field | Types | Meaning |
|---|---|---|
| **Type** | all | One of the seven types above. Default: Primary. |
| **Zone name** | all | The domain, without the trailing dot: `example.net`, `ims.mnc001.mcc001.3gppnetwork.org`, `.` for the root. Lower-cased as you type. A redirect zone is always `.`. |
| **Or a reverse zone for a prefix** | all | Type an IPv4 /8, /16 or /24, or an IPv6 prefix whose length is a multiple of 4 (`192.0.2.0/24`, `2001:db8::/32`); **Use** fills in the `in-addr.arpa` or `ip6.arpa` name (`2.0.192.in-addr.arpa`). Classless (RFC 2317) delegation names are typed by hand. |
| **Views** | all, with views | The views that serve the zone (at least one). Pre-ticked when the plan has a single view. |
| **Name server** | primary, redirect held here | The zone's name server: the SOA's primary server and the apex NS record. Relative (`ns1`, the default) or fully qualified (`ns1.example.org.`). |
| **Name server address** | same, when the name server is inside the zone | Its IPv4 or IPv6 address, added as glue (an A or AAAA set). Prefilled with the first listener that isn't loopback. |
| **Primaries** | secondary, stub, mirror, redirect copied | Address, port (empty = 53) and an optional TSIG key per row; **Add primary** adds a row. At least one, except for a root mirror. |
| **Records from** | redirect | **Held here** (records on the Records section) or **Copied from primaries**. |
| **Forwarders** and **Forward** | forward | Address and port per row (no TSIG key). **Forward**: **BIND's default (first)**, **First** (ask the forwarders, then resolve from the root), **Only** (ask only the forwarders; the query fails when they don't answer). |
| **Server addresses**, **Server names** | static stub | One per line; names end with a dot. At least one of the two. |

A new primary (or redirect held here) gets an SOA with the name server, `hostmaster.<zone>.` as the mailbox, refresh 3600, retry 900, expire 1209600 and negative TTL 300, an apex NS set, and the glue set when the name server is inside the zone. Its default TTL stays empty (3600). Add the rest on the zone's page.

## The zone page

The address is `/zones/<zone>`, with the section in `?tab=records|settings|dnssec|history`. The root zone is `/zones/(root)`, because browsers drop a path ending in `/.`. The header shows the zone type, its draft state, **Unsaved** when you have edits, its BIND state, and **History** at the top right. **All zones** goes back to the list.

## Records

Zones that hold no records here (secondary, stub, mirror, forward, static stub, and a redirect copied from primaries) show why instead of the table, with a link to **Settings**.

The **Record sets** card lists the sets: the apex first, then by name, then by type.

| Column | Meaning |
|---|---|
| **Owner** | The name, relative to the zone (`@` is the apex). A triangle marks a set the saved draft has a problem with. |
| **Type** | The record type, explained on hover. |
| **TTL** | Seconds (hover for the duration), or **zone default**. |
| **Data** | One line per record; names inside the zone show relative, hover for the full text. |
| **Origin** | **Admin**, **Generated** or **Imported**, **Pinned** if overridden, and for sync's sets the source, the rule and the reason. |
| **Scope** | **Global** or **Host-local** with its views (only when the plan has views). |

The first row is the SOA (owner `@`, TTL "zone default", origin "zone settings"), with its timers in words; it is edited on the Settings section. Filter the table with **Search names and data** (owners and record data; data is searched in its fully qualified form), the type and the origin.

Row actions:

| Action | When |
|---|---|
| **Edit** (pencil) | Admin and pinned sets, with `dns.write`. **View** (eye) otherwise, and always for DNSKEY. |
| **Override** (pin) | Generated or imported sets that aren't pinned. |
| **Unpin** | Pinned generated or imported sets. |
| **Delete** (trash) | Every set that isn't locked to sync. Deleting a generated set lasts only until the draft is saved: sync adds it again, unless the source stops producing it. |

### The record set dialog

**Add record set** or **Edit** opens the dialog. The change goes to the working copy; the bottom bar saves it.

| Field | Meaning |
|---|---|
| **Owner** | The name, relative to the zone: `www`, `_sip._udp`, `*.dev`, `@`. No trailing dot. It can be changed on an existing set. |
| **Type** | A, AAAA, CNAME, PTR, MX, TXT, SRV, NAPTR, NS, CAA, TLSA or DS. Fixed once the set exists. |
| **TTL (seconds)** | 0 to 2147483647 for the whole set; empty = the zone's default TTL. |
| **Scope** and **Views serving the set** | With views only: Global, or Host-local with the zone's views that serve it. |

Then one editor per record (**Add record** adds another; a CNAME set holds one), and **As the zone file writes it**: the set as zone-file lines, to check before saving. Each record has **Edit as text**: type the data as a zone file writes it after the type (names fully qualified with the trailing dot, strings in double quotes). **Edit fields** goes back to the form once the text reads as the type's fields. Data the form can't show (TXT that isn't UTF-8, for example) opens as text.

| Type | Fields |
|---|---|
| **A** | IPv4 address. |
| **AAAA** | IPv6 address. |
| **CNAME** | Canonical name. The name then holds no other records, and the apex can't be a CNAME. |
| **PTR** | Host name, usually fully qualified. |
| **NS** | Name server. One inside the zone needs an address record (glue). |
| **MX** | Preference (0 to 65535, default 10; lower is tried first) and mail exchanger (`.` = a null MX: the name takes no mail). |
| **TXT** | One or more strings, each shown with its byte count. Text longer than 255 bytes is saved as several strings. |
| **SRV** | Priority, weight and port (0 to 65535 each) and target (`.` = the service is not offered). The owner is `_service._proto`. |
| **NAPTR** | Order, preference, flags (**None (non-terminal)**, **S**, **A**, **U**, **P**), service (suggestions: `SIP+D2U`, `SIP+D2T`, `SIPS+D2T`, `E2U+sip`, `E2U+tel` and the 3GPP `x-3gpp-…` services, each explained token by token), regexp and replacement. A rule uses either a regexp (the replacement is then `.`) or a replacement. |
| **CAA** | Flags (**0** not critical, **128** critical), tag (`issue`, `issuewild`, `iodef`, `contactemail`, `contactphone`, `issuemail`, `issuevmc`, or another of 1 to 15 letters and digits) and value. |
| **TLSA** | Certificate usage (0 to 3, default 3), selector (0 or 1, default 1), matching type (0 to 2, default 1) and the association data in hex (32 bytes for SHA-256, 64 for SHA-512). The owner is `_port._proto`. |
| **DS** | Key tag, algorithm (8, 10, 13, 14, 15, 16; default 13), digest type (1, 2, 4; default 2) and digest in hex (20, 32 or 48 bytes). Only at a delegation: the owner needs NS records and can't be the apex. |
| **DNSKEY** | Not typed in: BIND publishes the keys of the zone's DNSSEC policy. Sets from elsewhere can be viewed and deleted. |

A value EasyDNS has no description for shows as "(other)" and is kept. The dialog checks each field as you type and the whole set when you add or apply it:

- one set per owner and type (edit the existing one); a record listed twice in a set; a set without records;
- a CNAME next to other data at the same name, in either direction;
- owners of A, AAAA and MX, and targets of NS, MX and SRV, must be host names (letters, digits, hyphens): BIND's `check-names` refuses underscores there;
- a host-local set needs views, and the plan needs views for it.

After **Save draft** the server checks the whole zone and adds what the dialog can't see: the apex needs NS records, a name server inside the zone needs glue, an NS or MX pointing at a CNAME is an error (an SRV target that is a CNAME is a warning), a name below a delegation is not served (warning), and a full name may not exceed 253 characters. BIND's `named-checkzone` has the last word at [Review](/docs/dns/deployments-and-rollback#review).

## Settings

Only the cards the zone's type takes are shown. Without `dns.write` the section is read-only.

**Zone**

| Field | Meaning |
|---|---|
| **Type** | Change the zone's type. If the new type takes fewer settings (a primary becoming a secondary loses its records and SOA), a confirmation names what is cleared; **Discard** brings it back until you save. Redirect is offered only for `.`. A zone can't be renamed: add the new one and delete the old. |
| **Default TTL** | The zone's `$TTL`: how long resolvers cache records that set no TTL of their own. 0 to 2147483647; empty = 3600. |
| **Views** | The views that serve the zone (only when the plan has views). |

**SOA** (zones that hold records)

| Field | Meaning |
|---|---|
| **Primary server** | The SOA's MNAME, relative or fully qualified. |
| **Administrator mailbox** | Typed as an address (`hostmaster@example.net`), written as `hostmaster.example.net.`. A mailbox with a dot before the `@` can't be written here. |
| **Refresh**, **Retry**, **Expire**, **Negative TTL** | Seconds, 1 to 2147483647 each. Defaults from Add: 3600, 900, 1209600, 300. Warnings: expire shorter than refresh plus retry; a negative TTL over 86400 (BIND caches negative answers for at most 3 hours anyway). |

The serial is not edited: EasyDNS sets it at each deployment as `YYYYMMDDnn`, and raises it only when the zone's content changes, so secondaries transfer the zone exactly when it changed.

**Primaries** (secondary, stub, mirror, redirect): address, port and optional TSIG key per row. For a redirect, no primaries means its records are held here.

**Forwarders** (forward): address and port per row, and **Forward** (first or only).

**Static-stub servers**: **Server addresses** and **Server names** (one per line, names ending with a dot).

**Notify** (not for forward and static stub):

| Field | Values |
|---|---|
| **Notify** | **BIND's default (yes)**; **Yes**: NOTIFY the zone's name servers (its NS records, except the SOA's primary) and the also-notify list when the zone changes; **No**: never, secondaries pick up changes at their refresh time; **Explicit**: only the also-notify list; **Primary only**: only for zones this server is primary for. |
| **Also notify** | Extra servers to NOTIFY: address, port and optional TSIG key per row. |

**Access**: address match lists, where the first element that matches decides. An element is an address or prefix (`192.0.2.0/24`, `2001:db8::/32`), `any`, `none`, `localhost`, `localnets`, the name of an ACL from [DNS server › Access](/server?tab=access), `key <name>` for requests signed with that TSIG key, or any of these after `!` to refuse it. Each element is explained under the box.

| Field | Types | Empty means |
|---|---|---|
| **Allow query** | all but forward | The server's **Who may query**. |
| **Allow transfer** | all but forward and static stub | The server's **Zone transfers** (by default: none). Name a TSIG key (`key xfr-secondary`) to require signed transfers. |
| **Allow update** | primary | Nobody: the zone takes no dynamic updates. |

**Every other zone option** lists every other option of BIND's `zone` statement from the settings catalog, set or not: search them and their documentation, filter by **Set in the draft**, **Not set** or **Not BIND's default**, and turn one on with its switch. Each row shows the value (a list of choices, a number with its range, or BIND syntax), BIND's default, and an info button with the description, an example, the type, the default, the range and what a deployment does. Options the cards above already set, and `file`, `in-view`, `key-directory`, `dnssec-policy` and `inline-signing`, are marked **set elsewhere** or **set by EasyDNS** and point to where they are set. An option meant for other zone types says so. [DNS server › All options](/docs/dns/dns-server#all-options) describes the editor in full.

## DNSSEC

Choose the zone's DNSSEC policy and inline signing, and see the keys the policy makes. Only primary and secondary zones can be signed. See [DNSSEC](/docs/dns/dnssec#a-zones-dnssec-section).

## History

**Versions of the DNS plan** lists every version recorded at a deployment or rollback (number, source, **current** for the newest, time, who, summary). Pick one to see what it changed in this zone compared with the version before it: **zone added** or **zone removed**, the settings that changed, and each record set **added**, **removed** or **changed** (old → new data and TTL). **Full history and rollback** opens the whole plan's history, where you can roll back; see [Deployments and rollback](/docs/dns/deployments-and-rollback#history-and-rollback).

## Problems and the bottom bar

The dialogs check what you type at once. The server checks the **saved** draft: a draft with problems can still be saved, and its problems then show in a callout above the page ("The saved draft has 2 errors"), under the field they concern, and as triangles in the tables. Each has a **Fix in …** link to the zone and section. **Errors** stop a deployment; **warnings** don't. While you have unsaved edits, the callout reminds you it shows the saved settings.

The bottom bar shows **deployed** or **not deployed**, **saved, not deployed**, **unsaved changes** or **read-only**, and:

- **Discard**: drop this page's unsaved edits and reload the saved draft.
- **Save draft**: save the working copy as the DNS draft (one draft, shared by every page and user).
- **Review & deploy**: save, then open [Deployments › Review](/deployments?tab=review).

If someone else saved the draft since this page read it, saving says so: **Load the draft again** shows their changes and drops yours. Leaving the page with unsaved edits asks first. See [Deployments and rollback](/docs/dns/deployments-and-rollback#the-draft).

## Best practices

- Give every zone at least two name servers in different places, and their glue when they are inside the zone.
- Add the reverse zones of the prefixes you run, so addresses look up to names.
- Keep record TTLs at the zone default unless a record changes often (lower) or never (higher).
- Require a TSIG key for transfers (`key xfr-secondary` in **Allow transfer**) rather than trusting addresses alone.
- After deploying, check a record with [Lookup](/lookup?name=www.example.net&type=A) with `+norec`: the answer should carry `aa`.

## Common mistakes

| Mistake | Effect |
|---|---|
| A name without the trailing dot in **Edit as text** | Refused: in text, every name in the data is fully qualified and ends with a dot. The form takes relative names. |
| A name server inside the zone without an address | An error: the zone needs glue for it. |
| A CNAME at a name that also has other records | Refused: a CNAME name holds nothing else. Use an A/AAAA set, or move the other records. |
| An underscore in a host name (`mail_1`) | `check-names` refuses it in A, AAAA and MX owners and in NS, MX and SRV targets. Underscores belong to service labels (`_sip._udp`). |
| Deleting a zone and expecting BIND to stop at once | BIND serves it until the next deployment. |
| Editing a generated set without Override | Not possible; and an override stays until you unpin it, even when the source changes. |

## API

The zones and their records are `zones[]` in the DNS plan: `GET` and `PUT /api/v1/dns/plan` (permissions `dns.read` and `dns.write`). Each zone has `name`, `type`, `views`, `default_ttl`, `soa`, `primaries`, `forwarders`, `forward`, `server_addresses`, `server_names`, `allow_query`, `allow_transfer`, `allow_update`, `notify`, `also_notify`, `dnssec`, `extra` (every other option) and `records` (each set with `owner`, `type`, `ttl`, `data`, `origin`, `scope`, `views` and `pinned`). See the [API reference](/docs/api).

## See also

- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [DNS server](/docs/dns/dns-server): listeners, ACLs, TSIG keys and views
- [DNSSEC](/docs/dns/dnssec)
- [Lookup](/docs/dns/lookup): check a record after a deployment
