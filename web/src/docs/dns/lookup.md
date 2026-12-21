---
title: Lookup
summary: Ask a DNS server one question from the appliance with dig, and read the answer's sections, flags, response code and timing.
order: 6
routes: [/lookup]
tags: [lookup, dig, query, answer, NXDOMAIN, SERVFAIL, REFUSED, flags, aa, rd, ra, ad, EDNS, DNSSEC, TSIG, +dnssec, +norec, +tcp]
---

**Lookup** (under Monitoring) asks a DNS server one question from the appliance itself, the way `dig` would, and shows the answer. Use it to check a record after a deployment, to see what a resolver answers, or to test a TSIG key.

## The question

| Field | Meaning |
|---|---|
| **Name** | The name to look up, such as `www.example.net`. A trailing dot is optional. |
| **Type** | The record type asked for: A, AAAA, CNAME, MX, TXT, SRV, NAPTR, NS, SOA, PTR, CAA, TLSA, DS, DNSKEY, RRSIG and the other DNSSEC types, HTTPS/SVCB, or ANY. |
| **Server** | One of this server's listeners in the DNS plan in force (loopback first), or **Another server…** with any IPv4 or IPv6 address and port (empty = 53). |
| `+dnssec` | Sets the DO bit: the server returns DNSSEC signatures (RRSIG) with the answer. |
| `+norec` | Clears the RD bit: the server answers from its own zones and cache only, without recursing. An authoritative answer should still come back with `aa`. |
| `+tcp` | Asks over TCP instead of UDP. |
| **TSIG key** | Signs the query with a deployed TSIG key, by name. Use it to test a key a secondary or an update client uses. |

> [!NOTE]
> A signed lookup never shows the key's secret. The agent copies that one key from the deployed `keys.conf` into a root-only file for the run and removes it afterwards; the secret is not in the command line, the answer, the page or any log. Only keys of the plan in force are offered: deploy a new key before testing it.

## The answer

The **Answer** card heads with the response code and a one-line summary, then:

| Item | Meaning |
|---|---|
| **Status** | The response code: `NOERROR` (an empty answer means the name exists without records of that type), `NXDOMAIN` (no such name), `SERVFAIL` (the server could not answer: a zone that didn't load, a DNSSEC failure), `REFUSED` (not allowed for this client), and the rarer codes, each explained on hover. |
| **Flags** | The header flags: `qr` (a response), `aa` (authoritative), `tc` (truncated: ask over TCP), `rd` (recursion asked), `ra` (recursion available), `ad` (validated with DNSSEC), `cd` (validation disabled), and the opcode (`QUERY`). |
| **Round trip** | From the query leaving to the answer arriving, as dig measured it. |
| **Total** | The whole dig run on the host. |
| **Size** | The answer's size on the wire, and whether it came over UDP or TCP. |
| **EDNS** | The server's EDNS version, its UDP buffer size and the `do` flag when DNSSEC records were accepted. |
| **Signed** | The answer carried a TSIG signature that dig checked. |

Under it, the dig command line the agent ran; hover over each part for what it does. Then the four sections, each as a table of name, TTL, class, type and data:

- **Question**: what was asked.
- **Answer**: the records that answer it.
- **Authority**: where the authority lies: the zone's SOA with a negative answer, the NS records of a referral.
- **Additional**: helpful extras, such as the addresses of the name servers above.

When no server answers, the card says so with dig's message (for example `no servers could be reached`): check the address, the port, the listener in [DNS server](/server?tab=listeners) and the firewall in [Network](/network).

**Recent lookups** keeps this page's earlier answers until you leave it.

## Typical checks

- After [deploying](/deployments) a record: ask a listener for it with `+norec`; the answer should have `aa` and the new data.
- A zone's serial: ask for `SOA`; the serial is the third number of the data and matches the zone's deployed serial on [Deployments](/deployments?tab=status).
- A resolver: ask a recursive listener for an outside name; `ra` and, with DNSSEC validation, `ad` should be set.
- A transfer or update key: choose the key and ask for the zone's `SOA`; **Signed** shows the server accepted and signed the answer. A `NOTAUTH` or a `BADSIG`/`BADKEY` note means the key differs or the server doesn't know it.

## API

`POST /api/v1/dns/lookup` (permission `dns.read`) takes `name`, `type`, `server`, `port`, `dnssec`, `norec`, `tcp` and `key`, and returns the parsed message. See the [API reference](/docs/api).
