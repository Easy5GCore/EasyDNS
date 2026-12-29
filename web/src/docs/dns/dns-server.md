---
title: DNS server
summary: BIND's server-wide settings: listeners and their roles, recursion and forwarders, ACLs and transfers, TSIG keys and where their secrets live, views, logging and the statistics channel, and every other BIND option.
order: 2
routes: [/server]
tags: [server, named.conf.options, listen-on, listener, HA pair, node loopback, floating address, name servers, NS, MNAME, authoritative, recursive, resolver, recursion, allow-recursion, allow-query, forwarders, forward only, forward first, dnssec-validation, trust-anchors, ACL, address match list, allow-transfer, notify, also-notify, TSIG, key, hmac-sha256, secret, keys.conf, rotate, view, match-clients, match-destinations, logging, channel, category, query logging, querylog, syslog, statistics-channels, bind exporter, options, top-level statements, catalog]
---

**DNS server** (under DNS in the sidebar) holds BIND's server-wide settings: where it listens and what it answers there, whether it resolves for clients, who may query and transfer, the TSIG keys, the views, logging, and every other option of `named.conf.options`. Like every DNS page it edits the DNS draft: nothing changes in BIND until you [deploy](/docs/dns/deployments-and-rollback).

The sections are in the address (`/server?tab=listeners|recursion|access|tsig|views|logging|options`). **History** at the top right lists the DNS plan's versions, and the bottom bar has **Discard**, **Save draft** and **Review & deploy** (see [The draft](/docs/dns/deployments-and-rollback#the-draft)). Problems of the saved draft about server settings or views show in a callout above the sections, each with a **Fix in DNS server: …** link, and under the field they concern; they appear once the draft is saved. Without `dns.write` everything is read-only.

## How EasyDNS writes it

These settings render into `/etc/bind/named.conf.options` (the `options` block, ACLs, logging, the statistics channel and the top-level statements), `/etc/bind/easydns/keys.conf` (the TSIG keys) and `/etc/bind/named.conf.local` (views and zones). `named.conf` stays Ubuntu's own and includes them. Unset options are not written, so BIND's defaults apply.

**Address match lists** are used throughout (who may recurse, query, transfer, update; which clients a view serves). One element per line (or comma-separated); the first element that matches decides:

| Element | Matches |
|---|---|
| `192.0.2.10`, `192.0.2.0/24`, `2001:db8::/32` | That address or prefix. Host bits must be clear (`192.0.2.1/24` is refused). |
| `any`, `none` | Every address; no address. |
| `localhost` | The addresses of this host's own interfaces. |
| `localnets` | The networks this host has an address in. |
| an ACL name | The ACL of that name, from **Access (ACLs)**. |
| `key xfr-secondary` | Requests signed with that TSIG key (declared in the plan). |
| `!` before any of these | Refuse what it matches. |

Each element is explained under the box as you type.

## Listeners

The addresses BIND answers on. `listen-on` and `listen-on-v6` list exactly these; an address family without any listener gets `none` and BIND doesn't listen on it at all.

| Column | Meaning |
|---|---|
| **Address** | An IPv4 or IPv6 address of this host. `0.0.0.0` and `::` are refused: list the addresses instead. IPv6 link-local addresses can't be used (BIND can't list a scoped address). |
| **Port** | UDP and TCP port; empty = 53. |
| **Node** | Where the listener lives in an HA pair; empty (**Both nodes**) on a standalone server. See [HA pair: node roles and name servers](#ha-pair-node-roles-and-name-servers). |
| **Role** | **Authoritative**: answers for the zones this server holds; recursion and cached answers are refused on this address. **Recursive**: the resolver address; clients ask any question and BIND looks the answer up or forwards it. **Both**: its own zones, plus resolving for the clients allowed to recurse. |
| **Service** | The service /32 the address lives on (a dummy interface announced into OSPF), such as `dns-auth`; empty for a host address. It labels the listener in Review; it doesn't create the dummy: add that address on [Network](/network) first. Lower-case letters, digits and hyphens, 32 at most. |

**Add listener** offers the host's addresses not yet used (with `network.read`), or **Type an address**. A new row gets the role **Both** when recursion is on, **Authoritative** when it is off.

How the roles are written: with recursion on and any **Authoritative** listener, EasyDNS writes `allow-recursion-on` and `allow-query-cache-on` with the other listeners only, so recursion and the cache answer only on recursive and both addresses. These two options are always generated, never typed.

Rules: at least one listener (without any, BIND would answer on every address); an address and port only once; a **Recursive** listener needs recursion on; with recursion on but every listener authoritative, nothing answers recursive queries (a warning).

**The firewall.** When EasyDNS manages the firewall, the last step of every deployment opens each non-loopback listener's port (UDP and TCP) from anywhere, labelled by role. Limit who may query with the lists below, not with the firewall.

The fresh plan listens on `127.0.0.1` and `::1`, port 53, role Both: the host's own resolver. The [setup wizard](/docs/dns/setup-wizard) adds the host's addresses.

### HA pair: node roles and name servers

In an HA pair one plan serves both nodes and each node renders it for itself. Two settings on this section say what belongs to which node. A standalone server needs neither: it refuses **Node a**, **Node b** and **Node loopback** listeners and name servers. When a pair is dissolved, the node that stays converts the plan in force for itself before it redeploys: the **Node loopback** listener moves to its own loopback address, the other node's listeners go, the name servers list goes (this node's name servers stay in the zones' NS sets with an address record at its loopback; the other node's leave them), and the history records it as an **HA single node** version.

A listener's **Node**:

| Node | Meaning |
|---|---|
| **Both nodes** (the default) | Both nodes listen on it. Where the plan holds the peer's loopback or HA link address, each node puts its own. |
| **Node a**, **Node b** | Only that node listens on it: one of its own addresses. |
| **Floating** | A service address only the active node holds. named listens on it on both nodes and picks it up when it arrives at a promotion. A standalone server takes it like any address. |
| **Node loopback** | Each node's own loopback, filled in per node. The listener has no address (the box shows *this node's loopback*) and no service: choosing it clears both. **Add listener → The node's own loopback (HA pair)** adds one. |

Every node needs a listener of its own (both nodes, its node only, or the node loopback); without one it answers only on its HA link while it is standby (a warning).

**Name servers (HA pair)**, the second card, lists the pair's name servers: fully qualified host names with the trailing dot (`ns1.example.net.`), each on node **a** or **b**. In a pair:

- every primary zone's apex NS set lists them besides the zone's own NS records, which are always kept;
- each name inside a zone of the plan gets an address record at its node's loopback, in place of that zone's own A and AAAA sets at that name;
- every zone's SOA names the first node a name server as the primary (MNAME).

While the list is empty, **Use ns1.… and ns2.…** fills in the recommended pair from the plan's first primary zone (reverse zones skipped): `ns1` on node a, `ns2` on node b. **Add name server** adds a row (on node b when only node a has one). Rules: a name is a host name (letters, digits, hyphens), not a zone's apex, and listed once per node. Warnings: no name server on node a or on node b, or a name in no primary zone of the plan (then publish its address where its zone is served).

## Recursion and forwarders

| Setting | Meaning |
|---|---|
| **Recursion** | On: BIND resolves any name for the clients allowed to recurse. Off: authoritative answers only. |
| **Who may recurse** (`allow-recursion`) | The clients allowed to send any question. Empty = BIND's default: `localhost` and `localnets`. `any` makes an open resolver (a warning): name the client networks instead. |
| **Forwarders** | Resolvers to ask instead of the root servers, such as your provider's: address and port (empty = 53) per row, no TSIG key. Empty = BIND resolves from the root itself. |
| **Forward** | **BIND's default (first)** and **First**: ask the forwarders first and resolve from the root when they don't answer. **Only**: ask only the forwarders; when they don't answer, the query fails. Needs forwarders. |
| **DNSSEC validation** | **Auto**: validate with the root trust anchor BIND ships and keeps up to date (RFC 5011). **Yes**: validate with trust anchors you configure (the `trust-anchors` statement under **All options**). **No**: pass answers on unchecked. |
| **Who may query** (`allow-query`) | The clients allowed to ask anything at all, this server's zones included. Empty = BIND's default: anyone, right for an authoritative server on the Internet; limit it for a private resolver. Zones can set their own list. |

With recursion off, `allow-recursion`, `forward` and the forwarders are not written (a warning reminds you they are unused); `dnssec-validation` always is. The fresh plan: recursion on, recursion for `localhost`, validation **Auto**.

## Access and ACLs

**ACLs** are named address match lists, usable in any list of the plan: `allow-query`, `allow-recursion`, `allow-transfer`, a view's `match-clients` and `match-destinations`, a zone's `allow-update`. **Add ACL** creates one (named `clients`, then `clients-2`); give it a name (letters, digits, `-` and `_`, starting with a letter or digit, 63 at most, not a built-in name) and at least one element (`none` for an empty list). An ACL may name another ACL, but not itself through a loop.

- **Renaming** an ACL updates every list that names it, `!` included. Values typed under **All options** are not rewritten: the message lists the options to check.
- **Removing** an ACL still in use asks first and lists the uses; the draft then has errors until they are changed.

**Zone transfers** (`allow-transfer`): who may transfer (AXFR/IXFR) the zones. Empty = BIND's default: none. Zones can set their own list. Name a TSIG key (`key xfr-secondary`) to require signed transfers.

**NOTIFY**: **BIND's default (yes)**, **Yes** (notify the zone's name servers, except the SOA's primary, and the also-notify list), **Explicit** (only the also-notify list), **Primary only** (only for zones this server is primary for) or **No** (secondaries pick up changes at their refresh time). **Also notify** adds servers to notify: address, port and optional TSIG key per row. A zone can override both on its Settings section.

## TSIG keys

Shared-secret keys that sign zone transfers, NOTIFY and dynamic updates (RFC 8945). Name a key in an address match list (`key xfr-secondary`) or on a zone's primary, notify target or update client.

The table lists the keys of the draft, the keys in force, and secrets stored without a key in either:

| Column | Meaning |
|---|---|
| **Name** | The key's name, as BIND and the peers know it. |
| **Algorithm** | HMAC-SHA256 (recommended), HMAC-SHA384, HMAC-SHA512, HMAC-SHA224; HMAC-SHA1 and HMAC-MD5 for old peers only (a warning). |
| **Secret** | "256-bit secret stored", or **none stored** (deployment fails until the key gets one: **Rotate**). The secret itself is never shown. |
| **State** | **in force**, **in the draft**, **new secret pending** (changed since the last deployment), **stored, unused**, **no secret**, **added, not saved**, **removed, not saved**. |
| **Used by** | Where the saved draft names the key, or "nothing". |
| **Secret set** | When the secret was last set. |

| Action | What it does |
|---|---|
| **New key** | Name (lower-case letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit, 63 at most), algorithm (default HMAC-SHA256) and the secret: **Generate** (a random secret of the algorithm's size, from the host's random source) or **Import** (paste the peer's base64 secret, at least 128 bits). The key goes into the saved draft and the secret into the secret store at once. |
| **Rotate** | A new secret, generated or imported, for the same key. BIND uses it from the next deployment; give the peers the same secret. |
| **Remove from draft** | Takes the key out of the draft; its secret stays stored. Deploying then stops BIND using it. |
| **Add to draft** | Declares a stored key in the draft again, with its stored secret. |
| **Delete** (trash) | Removes the key from the draft and deletes its secret: it can't be shown or recovered. Not possible while the key is in force: remove it from the draft and deploy first. |

**New key**, **Rotate** and **Delete** change the saved draft on the server right away; with unsaved edits on the page, you are asked to save them first.

> [!IMPORTANT]
> A TSIG secret is write-only. It is kept encrypted in the secret store (`dns.tsig.<name>`) and written only into `/etc/bind/easydns/keys.conf` (root:bind, mode 0640) at a deployment. No page, API response, log, job, diff or history shows it, not even right after it is created; Review only says whether `keys.conf` changes. So a **generated** secret is only useful with peers that read it from this host's `keys.conf`. For any other peer, make the secret where the peer can read it (for example with `tsig-keygen` on the peer) and **Import** it here.

The [Secrets](/secrets) page lists the keys in force too; rotating there generates a secret and redeploys the plan in force at once, as a job. Test a deployed key with [Lookup](/lookup)'s **TSIG key** field.

## Views

A view serves a different set of zones, or different records, to different clients. BIND tries the views in order: the first whose `match-clients` and `match-destinations` both match answers the query. Without views, BIND serves every zone to every client. Once the plan has any view, every zone names the views that serve it (zone Settings); a warning lists the zones in no view, with a button to serve them in a view.

| Field | Meaning |
|---|---|
| **Name** | Lower-case letters, digits and hyphens, 63 at most; it is also part of zone file names (`db.<zone>.<view>`). Renaming updates the zones and record sets that name the view. |
| **Order** | **Move up** and **Move down**. A view matching every client stops the views after it from ever answering (a warning). |
| **match-clients** | The clients (source addresses or TSIG keys) the view answers; empty = any. |
| **match-destinations** | The server addresses queries must arrive on; empty = any. |
| **Recursion** | **The server's setting** (default), **Yes** or **No**. A view can't recurse while the server's recursion is off (a warning). |
| **Other options of …** | Every other option a view takes (its own cache, rate limits, response policy, per-view `allow-query` or forwarders), in the same editor as [All options](#all-options). |

**Add view** names the first view `internal`, makes it match every client, and offers **Serve every zone in this view too** (on for the first view, because every zone then needs a view; off for the next ones, to choose per zone). Removing a view removes its references in zones and record sets; removing the last one serves every zone to every client again.

How zones are written: a zone served in several views is defined in the first and shared with `in-view` in the others, unless it has host-local record sets, which give each view its own copy and zone file. With views, Ubuntu's root hints zone is left out and recursive views use BIND's built-in hints.

## Logging and statistics

### Channels and categories

Without channels and categories, BIND logs to the journal (`journalctl -u named`, also on [Logs](/logs)) from severity info up: category `default` goes to `default_syslog` and `default_debug`.

**Channels** say where messages go and from which severity. **Add channel** creates `main_log`: a file `/var/log/named/named.log`, 3 versions of 20 MB, with the time printed.

| Field | Meaning |
|---|---|
| **Name** | Letters, digits, `-` and `_`; not a built-in channel's name. |
| **Destination** | **File**, **Syslog** (the journal), **Standard error** or **Null** (discard). Changing it drops the fields the new one doesn't take. |
| **Path** (file) | An absolute path. named may only write under `/var/log/named/` (AppArmor): a path elsewhere is a warning here and fails at run time. |
| **Versions** (file) | How many rolled files to keep; empty = none kept, and BIND stops writing when the size is reached. |
| **Size** (file) | `20m` (`k`, `m`, `g`), `unlimited` or `default`; empty = no limit. |
| **Facility** (syslog) | BIND's default (`daemon`) or one of the 20 syslog facilities. |
| **Severity** | BIND's default (info), Critical, Error, Warning, Notice, Info, Dynamic (follows `rndc trace`), or Debug with a **Level**. |
| **print-time**, **print-category**, **print-severity** | Prefix each line with the time, the category, the severity. |

BIND's built-in channels are always there: `default_syslog`, `default_debug` (`named.run`, dynamic severity), `default_stderr` and `null`.

**Categories** route messages to channels: **Add category** picks one of BIND's 32 categories (each explained), and the chips choose its channels (yours and the built-ins). A category goes to at least one channel (`null` discards it); categories you don't route go where `default` goes.

**Query logging**: route the category `queries` to a channel. It is voluminous on a busy server; BIND's `querylog` switch is under **All options**.

### The statistics channel

named serves its counters (queries, cache, zone transfers, memory) over HTTP as XML and JSON. The Prometheus BIND exporter reads it for the BIND boards on [Dashboards](/dashboards).

| Field | Meaning |
|---|---|
| **On/Off** | Turning it on fills in `127.0.0.1`, port 8053, allow `127.0.0.1`. |
| **Address** | `127.0.0.1` keeps it on this host. |
| **Port** | 8053 by convention. |
| **Allowed clients** | Who may read it; empty = everyone who reaches the address (a warning). |

> [!WARNING]
> The BIND exporter reads `http://127.0.0.1:8053/`. Turning the channel off, moving it, or taking `127.0.0.1` out of its allowed clients blanks the BIND dashboards; the page doesn't warn about it. The fresh plan has it on at `127.0.0.1:8053`.

## All options

Every option BIND has, from the settings catalog generated from BIND's reference manual, set or not. Two cards:

- **Options block**: every option of `named.conf.options` (rate limits, cache sizes, timeouts, response policy and the rest).
- **Top-level statements**: statements outside the options block, written after it: `server`, `trust-anchors`, `tls`, `http`, `controls`, `remote-servers`, `parental-agents` and the others. Each value is the statement's text after its name.

| Part | What it does |
|---|---|
| **Search** | Searches option names, values, descriptions and groups. |
| **Show** | **All options**, **Set in the draft**, **Not set**, **Not BIND's default**. |
| Groups | The catalog's groups, each with "N set · M not set"; groups with nothing set start folded. **Deprecated** and **Not in BIND's catalog** come last. |
| Switch | Sets or unsets the option. Turning it on uses the typed value, else BIND's default, else the first allowed value. |
| Value | A list of choices, a number with its range, or text in BIND's syntax (what follows the option's name; EasyDNS adds the closing `;`). Enter sets it, Esc clears it. A repeatable option gets an **add another** row. |
| Info | The description, an example or the syntax, type, default, allowed values, range, what a deployment does (**reload** or **restart**), the source, and a link to BIND's reference manual. |

Markers on a row: **default** (the value equals BIND's default), **not set**, **set elsewhere** or **set by EasyDNS**, **secret**, **not in BIND's catalog**.

**Options set elsewhere** can't be typed here; their row links to where they are set:

| Option | Set on |
|---|---|
| `listen-on`, `listen-on-v6`, `allow-recursion-on`, `allow-query-cache-on` | Listeners (the last two from the roles) |
| `recursion`, `allow-recursion`, `forwarders`, `forward`, `dnssec-validation`, `allow-query` | Recursion and forwarders |
| `allow-transfer`, `notify`, `also-notify`, `acl` | Access (ACLs) |
| `key` | TSIG keys |
| `view` | Views |
| `logging`, `statistics-channels` | Logging |
| `zone`, `primaries`, `masters` | [Zones](/zones) (a zone's primaries) |
| `dnssec-policy` | [DNSSEC](/dnssec) |
| `directory`, `key-directory`, `include` | EasyDNS itself |

Options that hold secret material (`cookie-secret`, `secret` and the like) are never kept in the plan and are refused here.

Checks: a value is needed (except for flags); no comments (`#`, `//`, `/*`), no control characters, quotes closed, braces balanced, `;` only inside braces, so a value can't break out of its statement; numbers in range; a choice from the list; a non-repeatable option once; an option BIND doesn't have is an error ("BIND has no server option …"). If the catalog can't be read, only the options already set are listed, as raw BIND syntax.

## Permissions

| Permission | Allows |
|---|---|
| `dns.read` | Seeing this page, the TSIG key names and states (never secrets). |
| `dns.write` | Editing, and creating, rotating and deleting TSIG keys. |
| `network.read` | Offering the host's addresses on Listeners. |
| `dns.deploy` | Deploying, on [Deployments](/deployments). |

## Best practices

- Separate roles: an **Authoritative** address for the world and a **Recursive** one for your clients, each on its own service /32.
- Never make an open resolver: keep **Who may recurse** to your client networks.
- Keep **DNSSEC validation** on **Auto**.
- Require TSIG for transfers and updates, and import secrets made on the peer.
- Send query logs to a file channel with versions and a size, not to the journal, on a busy server.

## Common mistakes

| Mistake | Effect |
|---|---|
| Only IPv4 listeners | BIND answers nothing over IPv6 (`listen-on-v6 { none; }`). |
| Using a generated TSIG key with an outside secondary | The secret can't be read back to give the peer. Import a secret made on the peer instead, or rotate with **Import**. |
| A first view left matching every client, then a second view | The second never answers (a warning says so). |
| Moving the statistics channel off `127.0.0.1:8053` | The BIND dashboards go blank. |
| A log file outside `/var/log/named/` | AppArmor stops named writing it. |
| Renaming an ACL used in an **All options** value | That value still names the old ACL; fix it by hand. |

## API

The server settings are `server` (`listeners`, each with its `node` in an HA pair, `name_servers` as `{name, node}`, `recursion`, `allow_query`, `allow_transfer`, `notify`, `also_notify`, `acls`, `keys`, `logging`, `statistics`, `extra` for the options block and `statements` for the top-level statements) and `views` in the DNS plan (`GET` and `PUT /api/v1/dns/plan`). A key in the plan holds its name, algorithm and a reference to its secret, never the secret. TSIG keys have their own calls under `/api/v1/dns/tsig-keys` (list with `dns.read`; create, rotate and delete with `dns.write`), which take a secret but never return one; the audit log records the algorithm and whether a secret was imported, never the secret. See the [API reference](/docs/api).

## See also

- [Zones and records](/docs/dns/zones-and-records)
- [Deployments and rollback](/docs/dns/deployments-and-rollback)
- [Lookup](/docs/dns/lookup): test a listener, a resolver or a TSIG key
- [Firewall](/docs/network/firewall)
- [Secret rotation and history masking](/docs/operations/secret-rotation)
