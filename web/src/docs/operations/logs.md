---
title: Logs and log shipping
summary: The central live log of BIND, the host services and EasyDNS itself, its filters and downloads, how secrets are masked, and shipping logs to your own servers over SSH.
order: 6
routes: [/logs]
tags: [logs, journal, journald, syslog, live log, filter, priority, source, function, BIND, named, query log, download, JSON lines, RFC 5424, log shipping, SFTP, SSH, authorized_keys, host key, redaction, SIEM]
---

Every service on EasyDNS logs to the systemd journal. The **Logs** page shows them in one live view, filtered by source, priority, text and address, and can ship them to your own log servers over SSH.

## Concepts

Without a central log you would open a terminal per service and follow each log separately. Many problems cross services: a zone that doesn't load shows in BIND's log right after the apply job in EasyDNS's log; a TSIG-signed transfer that is refused can come from a clock that chrony couldn't keep in step. A central log merged by time, and filterable by source, text and address, follows one event across all of them.

Logs leave the appliance for two reasons: to keep them longer than the host's disk allows, and to feed them to a central log system or SIEM. EasyDNS does this with plain SSH (SFTP), which every log host already supports, rather than a logging agent.

## How EasyDNS does it

- **Source.** The privileged agent reads the journal, only for an allow-list of units: the units of the managed components and the host and management units below.
- **Masking.** Before any line leaves the agent (to the page, a download or a shipment), secrets are masked: the value after a key that names a credential (`password`, `passphrase`, `secret`, `token`, `apikey`, `privatekey`, `accesskey`, `authkey` and the like, also with a prefix such as `db_password`); passwords in URLs (`scheme://user:password@host`); `Authorization: Bearer` and `Basic` headers; PEM private keys; and, as a safety net, any run of 32 or more hex digits.
- **Levels and fields.** BIND and chrony log through syslog, with their own priority. The journal records everything a service prints to its output as Info, so for those lines the agent reads the line's own level instead: a bracketed marker (`[ERROR]`), or the `level` field of a structured line. The API, the agent, Grafana and Prometheus write structured lines, either JSON (`{"time":…,"level":"WARN","msg":"http","status":200}`) or logfmt (plain `key=value` pairs: `level=warn msg="…"`). The priority filter and the colours follow that level. The page shows such a line as its message (`msg`) followed by its other fields as grey `key=value` pairs, without the time field (the row shows the time); downloads and shipments keep the line as written.
- **Sources.** Lines are grouped by function rather than unit name: **DNS (BIND)** (`named.service`), **Time** (chrony), **Prometheus** (Prometheus and its node and BIND exporters), **Grafana**, **Network** (systemd-networkd and systemd-resolved), **Dynamic routing** (FRR), **Firewall** (dropped packets from the kernel log; shown only when picked) and **EasyDNS** (the API, the agent, the network guard and the firewall service).
- **No separate retention.** EasyDNS reads the journal as it is; how long lines are kept depends on the host's journald settings and disk.

> [!NOTE]
> BIND logs what its `logging` statement sends to syslog. Ubuntu's default logs start-up, zone loading, transfers and errors, not every query. Query logging (`querylog`, or a `queries` category) on a busy server floods the journal: turn it on only for as long as you need it, on the [DNS (BIND)](/config/dns) page.

## The Live log section

| Control | What it does |
|---|---|
| **Source** | Which functions (and their systemd units) to show |
| **Priority** | All priorities, a level and worse (Emergency, Alert, Critical, Error, Warning, Notice, Info, Debug), or Emergency only |
| **Search** | Literal text, or a regular expression (RE2 syntax) with the regular-expression switch |
| **Time range** | Live, Last 15 minutes, Last hour, Last 6 hours, Last 24 hours, Last 7 days, or a custom range (**From**, **Until**) |
| **IP address** | Lines that mention an address, such as a client or a peer server (`198.51.100.7`, `2001:db8::53`). Active filters show as chips below, each removable, with **Reset filters** |
| **Pause / Resume** | Freezes the live view without losing lines |
| **Download** | As JSON lines (`.jsonl`) or syslog-style text; 100,000 entries by default, up to 1,000,000. Every download is recorded in the audit log (`logs.export`) |

The live view starts with the last 100 lines and streams new ones over a WebSocket. The **Logs** icon on the [Services](/services) page and the **Logs** links on [Health](/health) open this section filtered to one unit.

## The Shipping section

Log shipping copies the central log to remote servers in batches over SFTP. Each destination has its own SSH key. **History** shows every change to the destinations, and any earlier set can be put back.

### Destination settings

| Setting | What it does | Default |
|---|---|---|
| **Name** | A label | |
| **Host**, **Port** | The SSH server (for example `logs.example.net`) | Port 22 |
| **User** | The account on that server | |
| **Remote directory** | Absolute, or relative to the user's home; created if missing | |
| **Lowest priority to ship** | Lines at this priority or more severe are shipped | Info |
| **Interval** | Every minute, 5 minutes, 15 minutes, hour, 6 hours or day | 5 minutes |
| **Format** | **JSON lines**, or **Syslog-style text** (RFC 5424) | JSON lines |
| **Compress files with gzip** | Gzips each file | |
| **Enabled** | | |
| **Functions** | Which functions to ship | None selected = everything, including the firewall log |

### Setting up a destination

1. Create the destination. EasyDNS generates an ed25519 key pair for it and shows an **authorized_keys line**.
2. On the log server, add that line to `~<user>/.ssh/authorized_keys`. Restrict the account to SFTP in a chroot if you can.
3. Fetch and **accept the server's host key**. EasyDNS pins it by fingerprint and refuses to ship until you do. A changed host key stops shipping and is written to the audit log (`logship.host_key_mismatch`).
4. **Test connection**, then **Ship now** for a first batch.

Use **Rotate key** to replace the key pair; add the new authorized_keys line to the server.

### How shipping behaves

- Batches hold at most 20,000 lines or 16 MiB, and a run sends at most 25 batches, so a long backlog catches up over several runs.
- Each file is uploaded under a temporary name (`.<name>.part`) and renamed when complete. The position in the journal is saved only after that, so nothing is lost or sent twice, even if the connection drops.
- Files are named `<host>_<timestamp of the first entry>` with `.jsonl` (or the syslog extension), plus `.gz` when compressed.
- A new destination starts from the time it was created; it doesn't ship old history.
- Status: **Shipping**, **Failing**, **Host key not accepted**, **Waiting for first run** or **Disabled**, with last success, shipped-through time, backlog, next run, total shipped and last file.
- When the server is down, each run fails and the **backlog** grows: it's counted after failed runs too. When the server is back, the next run catches up from where the last file ended.
- Turning a destination off (**Enabled**) stops its runs; nothing more is sent. **Delete** also removes its private key from the secret store; the files already on the server stay there.

The private key is kept in the secret store and never shown.

## Permissions

| Action | Permission |
|---|---|
| View the live log, download, list destinations | `logs.read` |
| Create, edit and delete destinations; rotate keys; accept host keys; test; ship now; put back an earlier set | `system.write` |

## Best practices

- **Filter by source first, then widen.** Start from **DNS (BIND)** for a DNS problem, then add **EasyDNS** to see the apply job that preceded it.
- **Start at Warning and worse** when looking for a fault; drop to Info or Debug only for the sources involved.
- **Filter by a client's address** to follow one client's refused or failed queries when BIND logs them.
- **Ship logs off the host** if you need more than a few days of history, for incident review or compliance.
- **Use a dedicated, SFTP-only account** on the log server, one per appliance, and keep the host key pinned.
- **Ship at Info** by default. Debug floods the server and the network.
- **Treat log files as sensitive.** Secrets are masked, but logs still hold client addresses and the names they looked up.

## See also

- [Configuration and deploy](/docs/operations/configuration-and-deploy): what restarts when a file is applied
- [Services](/docs/operations/services): the units behind each source
- [Audit log](/docs/operations/audit): downloads and shipping changes are audited
- [Security best practices](/docs/operations/security-best-practices)
