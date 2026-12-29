---
title: Backup and restore
summary: Full backups of EasyDNS (its database with users, history and the secret store, BIND's whole configuration with hand edits, the other managed files, the TLS CA, Grafana and the encryption key), made by hand or on a schedule and copied to SFTP, S3 or a mounted folder, how a restore works on the same or a new host, and easydnsctl backup for the command line.
order: 11
routes: [/system]
tags: [backup, restore, schedule, scheduled, off-host, sftp, s3, minio, retention, disaster recovery, migrate, move, new host, safety copy, passphrase, age, encryption, kek, easydnsctl, mariadb-dump, BIND, /etc/bind, TSIG, DNSSEC, tls, download, upload, backup.full]
---

A **full backup** (`.easydns-backup`) holds everything needed to rebuild this EasyDNS on the
same host or on a new one: it is made under System, **Backup & restore**, by hand or on a schedule,
and is always encrypted (with a passphrase you choose, or on a schedule to a stored passphrase or an
age public key).

Everything here needs the `backup.full` permission, which only the built-in `admin` role has (see
[Users, roles and API tokens](/docs/operations/users-roles-and-tokens)): a backup holds every secret.

## What a full backup holds

| Part | What it is | On restore |
|---|---|---|
| MariaDB `easydns` | Users, roles, API tokens and service accounts, the DNS plan and every version of it, settings and their history, the configuration history (with the hand edits recorded), jobs, the audit log, and the **secret store**: TSIG key secrets, generated passwords, the log-shipping and backup-target keys, all encrypted with the KEK. Dumped with `mariadb-dump --single-transaction`, a consistent copy taken while the services keep running. Sign-in sessions are never included. | Replaced; every sign-in session ends |
| `/etc/bind` | BIND's whole configuration directory **as it is on disk, hand edits included**: `named.conf` and its includes, the zone files, the keys | Restored; a running `named` whose files changed restarts |
| `/var/lib/bind/easydns` | The zone files EasyDNS writes and BIND's DNSSEC key directory (`keys/`): the signing keys are files there, never in the secret store | Restored; the restored DNS plan is then deployed again |
| Other managed files | Chrony (`chrony.conf`, `conf.d/*.conf`, `sources.d/*.sources`); Prometheus (`prometheus.yml`, `/etc/default/prometheus`, `/etc/default/prometheus-node-exporter`, `/etc/default/prometheus-bind-exporter`); `/etc/grafana/grafana.ini`. Every file the [configuration engine](/docs/operations/configuration-and-deploy) manages is in the backup (a test keeps the list complete). | Restored; a running service whose file changed restarts |
| `/etc/easydns`, `/var/lib/easydns` | EasyDNS's own configuration, the web UI's certificate and the appliance CA (`tls/`), the records of network changes | Restored, except the host's own files below |
| Grafana's database | Grafana's users, dashboards and settings, copied with SQLite's online backup | Restored |
| The key-encryption key (KEK) | Opens the secret store. On the host it is sealed with `systemd-creds` and can only be opened there; the backup carries it in the clear, inside the encrypted archive, so the backup restores onto another host. | Sealed again for this host |

Never in a backup: Prometheus metrics, the sealed copy of the key, sign-in sessions, and what
describes the host's installed software (`/var/lib/easydns/build`, `setup-token`,
`observability-installed`): the software comes from `install.sh`, not from a backup.

> [!IMPORTANT]
> A full backup holds every secret EasyDNS has: the TSIG and rndc keys, the DNSSEC private keys
> in the secret store, the appliance CA's private key, the KEK. Anyone with the file and the
> passphrase has all of them. Keep the passphrase in a password manager, apart from the file, and
> keep downloaded backups as safe as the host itself.

### Options

| Option | Default | What it does |
|---|---|---|
| Include job logs | Off | Each job's step lines and file changes (`job_events`, `job_files`) are often most of the database, and a restore rarely needs them. When off, those tables are backed up empty: the job list keeps its entries without their logs. The audit log, the plan versions and the configuration history are always included. |
| Passphrase | none | At least 12 characters. **Generate** makes a random one (30 characters, about 148 bits) to copy into your password manager. The backup can't be made until you confirm you saved it: EasyDNS does not keep it, and nothing can open the backup without it. |

Making a backup runs as a job while the appliance keeps working: MariaDB is dumped consistently
without stopping any service, and BIND keeps answering.

### Settings

| Setting | Default | What it does |
|---|---|---|
| Full backups to keep | 5 | When a new full backup is made, older ones beyond this many are deleted from the host. 0 keeps all. Safety copies made before a restore don't count: the last two are kept. |
| Largest upload (MB) | 2048 | The largest backup file the web UI accepts for a restore. The host also needs about eight times the file's size free to verify it. |

## Where backups are kept

Backups are stored on the host in `/var/lib/easydns-backups`, readable by root only, named
`easydns-<host>-<time>.easydns-backup`, and listed with their size, what they hold and the
SHA-256 of the file (to check a downloaded copy with `sha256sum`). **Download** a copy to keep it
off the host: a backup on the host doesn't survive losing the host.

Backups that only exist on an off-host target can be downloaded too: open **Backups on the target**
in **Scheduled backups** and **Download** the file; it is streamed from the target, still
encrypted. Use **Upload and restore…** with it. Downloads, uploads, previews and restores each
leave an entry in the audit log (`backup.download`, `backup.upload`, `backup.inspect`,
`backup.restore`).

The file format is open: a gzip-compressed tar, encrypted with [age](https://age-encryption.org)
to your passphrase (scrypt), or for scheduled backups to an age public key.
`age -d backup.easydns-backup | tar -tz` lists it on any machine (`age -d -i identity.txt ...`
for a key). Inside, `manifest.json` comes first and describes the contents; `SHA256SUMS` comes last
and every file is checked against it when a backup is read. A backup from a newer format is
refused.

## Scheduled and off-host backups

Under **Backup & restore → Schedules and encryption**, EasyDNS makes full backups on a
schedule, with nobody present, and copies them to places off the host. The job of each run is on
the [Jobs page](/jobs).

### Schedule

A switch, **Daily** or **Weekly** (and the weekday), and a time on the host's clock (its time zone
is shown on the page). Job logs can be included, as for a manual backup. Choose which targets the
backup is copied to; with none, backups stay on the host (and **Full backups to keep** applies).

A schedule that is switched on never runs for a time that has already passed. If EasyDNS was
down at the scheduled time, the backup is made once when it starts again; a restart never makes the
same backup twice. **Run now** makes one at once with the same settings. A failed run waits for the
next scheduled time; the page shows it.

### Encryption without a person

| Mode | How it works | Choose it when |
|---|---|---|
| **Stored passphrase** | You enter a passphrase once. EasyDNS keeps it in its secret store (sealed with the host's key), shows only that one is stored, and uses it for every scheduled backup. It can't be read back from the web UI or the API. | You want the simplest set-up and the host can be trusted with its own backups. Anyone with root on the host can read the passphrase. |
| **Age public key** | You give EasyDNS a public key (`age1...`). Backups are encrypted to it, so the host can make them but **can't open them**. The identity file (the secret key) stays with you. **Generate a key pair** makes one (or `easydnsctl backup keygen`, or `age-keygen`). | An attacker with the host must not be able to read older backups. |

> [!IMPORTANT]
> Keep a copy of the passphrase (or the identity file) away from this host. The stored passphrase
> is lost with the host, and a backup made to an age public key can't be opened by anyone without
> its identity file.

To restore a backup made to a public key, give the identity file where a passphrase is asked for
(**Age identity file** in the restore dialog, or `easydnsctl backup restore --identity-file FILE`).

### Targets

| Type | Fields | Notes |
|---|---|---|
| **SFTP** | Server, port, account, remote directory, login by an SSH key EasyDNS generates or by a password | Fetch the server's host key, compare its fingerprint with the server's own (`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`) and accept it: EasyDNS only connects to the pinned key and stops if it changes. For key login, add the shown line to the account's `authorized_keys`; the account can be limited to SFTP. |
| **S3-compatible** | Endpoint, bucket, folder (prefix), region, path-style, access key, secret key | AWS S3, MinIO, Ceph, Backblaze B2 and others. MinIO and most self-hosted stores need **Path-style**. The secret key is write-only. **Download each upload again** checks the SHA-256 of the object; turn it off to save traffic (the size and the server's checksum are still checked). |
| **Local or mounted path** | Directory | A folder on this host, for example a mounted NFS share or USB disk. The agent writes there as root. System directories and the host's own backup directory are refused. |

Every target has **Full backups to keep**: after each verified upload, this host's older backups
beyond that many are deleted from the target (other hosts' files and anything not named like an
EasyDNS backup are never touched; 0 keeps all). **Test connection** logs in, writes, lists and
deletes a small file. Passwords, SSH keys and secret keys are kept in the secret store and are
write-only: leave a field empty when editing to keep the stored value.

Each copy is checked before it counts: its size and SHA-256 are compared with the backup's, read
back from the target. A copy that doesn't match is deleted and the upload fails. One target failing
doesn't stop the others; the run is marked failed, and **Recent runs**, the job and the audit log
say which target and why.

## Restoring a full backup

Open **Restore…** beside a stored backup, or **Upload and restore…** for a file, and enter the
passphrase (or choose **Age identity file**). The backup is decrypted and every checksum verified
before anything changes. The preview then shows:

- when, where and by which EasyDNS version it was made, and whether it is this machine;
- **what changes on this host**: for users, API tokens, secrets in the secret store, DNS plan
  versions and audit log entries, the count on this host now and after the restore; how many files
  are added, replaced, already identical, kept as this host has them or removed (with the list);
  the services restarted for their restored configuration;
- what the backup holds, and for each item whether it is restored or this host's own is kept;
- warnings: another host, another EasyDNS version, addresses the backup's host had that are
  missing here, job logs not included.

Type the host's name to confirm, and **Restore this backup**. Then:

1. **Safety copy.** The host is backed up as it is, encrypted with the same passphrase (or to the
   identity's public key), named `...-pre-restore.easydns-backup`. If that fails, nothing
   changes.
2. **Stop.** Grafana and `easydns-api` stop: the web UI is away for a few minutes. BIND, MariaDB,
   the network and the firewall keep running, so DNS keeps answering.
3. **Restore.** EasyDNS's database, then the files and Grafana's database are replaced with the
   backup's, and the KEK is sealed again with `systemd-creds` for this host. Files already
   identical are left alone, and other files the backup lacks stay. Running services whose
   configuration changed (BIND, Chrony, Prometheus and its exporters) restart; a restart of `named`
   leaves a gap of a few seconds in its answers, and none if `/etc/bind` was already identical.
4. **Start**, then **redeploy**: when `easydns-api` starts on the restored database, it redeploys the
   restored DNS plan through the usual render, validate and apply steps. A backup made without a
   deployed DNS plan has nothing to redeploy, and the step is shown as skipped. The configuration
   watcher starts only after that.
5. **Sign in again.** Every session ends; the users are the backup's.

The page you started from follows the restore without a sign-in (`easydns-api` restarts during
it) and shows each step. The last restore stays on the **Backup & restore** section.

### Mock restore

Under the preview, **Mock Restore** lists every item a restore would write, with nothing restored:
each file the backup holds against the live file (BIND's configuration, zone files and keys, EasyDNS's
configuration), the DNS zones and records in zone-file form, the EasyDNS database in groups (users and
roles, API tokens, settings, DNS plan versions, deployments, sources, the secret store, the audit log),
Grafana's database and the encryption key. Columns: **Item**, **Kind**, **Status** and **Summary**.
Status is **Added** (in the backup, not on this host), **Removed** (on this host, not in the backup),
**Changed**, **Kept** (the restore keeps this host's own: listen address, firewall, network records) or
**Unchanged**. Only changed, added and removed items show until you turn on **Show All**.

Click an item for a read-only side-by-side diff: **Now** on the left, **Backup** on the right. The
host's database is only read (a fresh dump made the way a backup is made is parsed and thrown away,
never loaded anywhere). Secrets never show: a TSIG secret, password, hash, token or DNSSEC private key
is replaced by `«secret 1a2b3c4d»`, the start of a keyed hash made for this preview and held only in
memory, so a changed secret differs and an unchanged one is equal. A certificate shows its subject,
names, expiry and public-key pin; a key file only its type and fingerprint. Each side shows at most
1 MiB, and a binary file only its size and sha256. The API is
`GET /backups/full/inspect/{stage}/items` and `.../items/{id}` (the id URL-escaped); it needs
`backup.full`.

### On a new host

1. Install EasyDNS there with the release's `install.sh`.
2. Give it the old host's addresses, or plan new ones (clients and secondaries point at the
   server's addresses).
3. Sign in, open System, **Backup & restore**, **Upload and restore…** (or, as root, `easydnsctl
   backup restore`).
4. Review the [Network page](/network): the backup's own network settings wait there to be loaded
   or dismissed (see below).
5. Check the web UI's certificate: it is the backup's too, so if this host's name or address
   differs, issue a new one under System, **Certificate**.

### What stays as this host has it

A restore never changes the host's network: a wrong address could cut it off. These are kept:

- the network settings (interfaces, addresses, routes, dynamic routing). If the backup's differ,
  the [Network page](/network) shows "A restored backup's network settings are waiting", with
  **Load into the editor**: review and apply them like any change, with the automatic rollback,
  or **Dismiss** them;
- the web UI's listen address (`/etc/easydns/easydns.yaml`) and the firewall rules
  (`/etc/easydns/firewall.nft`, regenerated);
- the records of this host's own network changes (`/var/lib/easydns/net`);
- the installed software and its stamps.

### If something goes wrong

- The restore stops at the failing step and starts the services it stopped. Restore the safety copy
  to go back.
- **restored; redeploy failed**: the data is back but the DNS plan didn't pass its checks on this
  host. Sign in and open the job for the reason.
- A different EasyDNS version: the restored database is brought up to this version when
  `easydns-api` starts. Restore onto the same or a newer version, not an older one.

## From the command line

`easydnsctl backup` does the same as root on the host, also on a fresh install before any
administrator exists:

```sh
# make a full backup (asks for the passphrase twice)
sudo easydnsctl backup create
sudo easydnsctl backup create --include-history --passphrase-file /root/backup.pass

# decrypt a backup and verify every checksum, and show what it holds
sudo easydnsctl backup inspect /var/lib/easydns-backups/easydns-ns1-20261217T120000Z.easydns-backup

# restore: a file, or a stored backup's name; asks for the host's name to confirm
sudo easydnsctl backup restore ./easydns-ns1-20261217T120000Z.easydns-backup

# a backup made on a schedule to an age public key: open it with the identity file
sudo easydnsctl backup restore --identity-file ./easydns-backup.age-identity.txt FILE

# make an age key pair (the public key goes into the schedule)
easydnsctl backup keygen --output ./easydns-backup.age-identity.txt
```

`--passphrase-file` reads the passphrase from the first line of a file (mode 600), for scripts;
without it the passphrase is asked for on the terminal. `--identity-file` reads an age identity
file instead. `--confirm-hostname` confirms a restore without the question.

## Best practices

- **Back up before big changes** (an upgrade, a large change to BIND's configuration or zones)
  and download the backup.
- **Keep copies off the host**, and check one now and then with `easydnsctl backup inspect`.
- **Store the passphrase apart from the backups.** A lost passphrase means a lost backup.
- **Schedule a backup and copy it off the host**, and test a restore from one of those copies now
  and then, ideally on a spare host.

## See also

- [Configuration and deploy](/docs/operations/configuration-and-deploy)
- [Secret rotation and history masking](/docs/operations/secret-rotation)
- [Changes and rollback](/docs/network/changes-and-rollback)
- [Security best practices](/docs/operations/security-best-practices)
- [Audit log](/docs/operations/audit)
