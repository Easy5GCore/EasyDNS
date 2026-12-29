---
title: Security best practices
summary: What needs protecting on a DNS appliance, how EasyDNS protects keys, secrets, logs and the GUI, and a checklist for management access, the firewall, TLS, BIND and updates.
order: 9
routes: [/secrets, /system]
tags: [security, hardening, secrets, KEK, encryption, TPM, TSIG, DNSSEC, rndc, open resolver, amplification, redaction, TLS, certificate, CA, management network, firewall, updates, upgrades, needrestart, reboot, two-factor]
---

A DNS server tells every client where to send its traffic. Whoever controls its zones, its keys or its management can redirect that traffic, and a server that answers anyone can be turned against others. This page explains how EasyDNS protects each part, and what you should do on top.

## What needs protecting

| Asset | If it leaks or is misused |
|---|---|
| **Management access** (GUI, API tokens, SSH) | Full control of the zones, the server's configuration and the host |
| **TSIG and rndc keys** (the `secret` of a `key` statement) | Anyone with a TSIG key can pull the zones it protects or send dynamic updates; anyone with the rndc key and a path to the control channel can stop or reconfigure `named` |
| **DNSSEC private keys** | Anyone with them can sign false answers that validating resolvers accept |
| **Zone data and configuration** | A changed record or forwarder sends clients to the wrong place |
| **The DNS service itself** | A server that resolves for anyone (an *open resolver*) is used for reflection and amplification attacks; unrestricted zone transfers hand out every name in a zone |
| **Logs** | Client addresses and the names they look up |

## How EasyDNS protects them

### Secrets

Passwords and keys found in configuration files (BIND's `secret` statements, any password in `grafana.ini`; and the log-shipping and backup keys and passwords…) are moved into an encrypted secret store:

- A 256-bit key-encryption key (KEK) is sealed with `systemd-creds`, bound to the host's TPM when it has one, in `/etc/easydns/credentials/`. Each secret is encrypted with its own data key (AES-256-GCM).
- Files show `«secret:name»` placeholders, on screen and in every stored revision. The real value is written only into the file on disk.
- The [Secrets](/secrets) page lists each secret, the files it is found in and when it changed. Values are never displayed or logged; **Change secret** (needs `config.advanced`) replaces one, and is audited as `secret.set`. See [Secret rotation and history masking](/docs/operations/secret-rotation).
- Full backups carry the secret store and the KEK, encrypted to your passphrase or key; making, downloading and restoring them needs `backup.full`, which only **admin** has. See [Backup and restore](/docs/operations/backup-and-restore).

### Logs

Before any log line leaves the agent, secrets are masked: values after credential keys (`password`, `secret`, `token`…), passwords in URLs, Authorization headers, PEM private keys, and any long run of hex digits. Logs still contain client addresses and query names. See [Logs and log shipping](/docs/operations/logs).

### The GUI

- **HTTPS only.** The installer creates a self-signed certificate. On the [System](/system?tab=tls) page, **Certificate** section, the card **Certificate the GUI is served with** shows its subject, issuer, validity and SHA-256 fingerprint, and offers **Issue from the appliance CA** (certificates valid 397 days, renewed automatically within 30 days of expiry; the **Appliance CA** is valid 10 years and can be downloaded) or **Upload your own** (PEM certificate, intermediates and key; the key is never shown again). List the names and addresses you reach the GUI by, so the issued certificate matches.
- **One address.** The GUI listens on one explicit address (by default the one holding the default route) on port 8443, never on all addresses.
- **Sign-in protection**: argon2id passwords of at least 12 characters, two-factor sign-in with passkeys or TOTP, 12-hour sessions with a 30-minute idle timeout, lockout after 10 failures. See [Users, roles and API tokens](/docs/operations/users-roles-and-tokens).
- **Monitoring stays inside.** Prometheus and the exporters listen on `127.0.0.1` only, and the BIND exporter reads BIND's statistics channel there too; Grafana is reached only through the EasyDNS sign-in.

### The firewall

EasyDNS's own nftables firewall decides who may reach each service on the host: in **appliance** mode everything not allowed is dropped, and the GUI and SSH are open only to the **Management sources**. The Network page's **Exposure** view lists every listening socket and who can reach it. See [Firewall](/docs/network/firewall).

### Accountability

Every change, sign-in and denied attempt is in the hash-chained [audit log](/docs/operations/audit). Edits made to `/etc/bind` and the other managed files over SSH are recorded as revisions and audited as `config.external_change`.

## The appliance owns its components

EasyDNS installs, configures and tests specific versions of its components together: BIND 9 and its tools from the Ubuntu archive, MariaDB (EasyDNS's own database), chrony, nftables, FRR, Prometheus and its exporters, and Grafana (held at major version 13). Ubuntu's security updates install by themselves, but EasyDNS keeps them from restarting its services or rebooting the host behind your back: `needrestart` only lists what needs a restart, and unattended upgrades never reboot.

On the [System](/system) page, **Host** section, **Operating system updates** shows which services run outdated libraries and whether a reboot is pending, with **Restart affected services now** (needs `services.control`) and **Reboot host** (needs `system.power`) for when you choose to do it.

> [!IMPORTANT]
> Don't upgrade, rebuild or replace BIND or the other components yourself (from another repository or a source build). A different version can change configuration syntax or behaviour that EasyDNS relies on. Running a new release's `install.sh` upgrades EasyDNS in place and keeps the configuration, the database, the encryption key and the deployed DNS configuration; a running `named` is not touched.

## Checklist

### Management access

- **Put management on its own network**, separate from the networks your DNS clients use, and never expose it to the internet.
- **Fill the firewall's Management sources** with your administrators' subnets (for example `198.51.100.0/24`); an empty list means anyone may reach the GUI and SSH.
- **Restrict or close SSH** (the SSH port in the firewall settings, or 0 to block it) if you don't need it, and use keys rather than passwords.
- **Replace the self-signed certificate** with one from the appliance CA (and install the CA on admin workstations) or from your organisation's CA.
- **Require two-factor sign-in**, prefer passkeys, give people personal accounts with the least privilege they need, and use service accounts with scoped, source-bound tokens for integrations.

### Network and firewall

- Keep the firewall in **appliance** mode.
- **Check Exposure** on the Firewall section after every change: only DNS (53, UDP and TCP) should face your clients, and only from the networks that use this server.
- **Watch firewall drops** (Logs, source **Firewall**) for scanning and misconfigured peers.

### BIND

- **Don't run an open resolver.** Allow recursion (`allow-recursion`, `allow-query-cache`) only for your own client networks, and turn `recursion` off on a server that only answers for its zones.
- **Restrict zone transfers** (`allow-transfer`) to your secondaries, signed with a TSIG key rather than by address alone.
- **Keep `rndc`'s control channel on loopback** (BIND's default when there is no `controls` statement), so `rndc` works only from the host.
- **Keep the clock right** (Components → [Chrony](/config/chrony), **Time** view): DNSSEC signatures and TSIG depend on it.

### Data and logs

- Treat log downloads and shipped logs as personal data: limit who has `logs.read`, and store shipped logs securely.
- Keep downloaded backups as safe as the host: they hold every key.
- Ship logs off the host and review the audit log regularly.

### Operations

- Make changes through EasyDNS, not by editing files over SSH, so they are validated, reviewed and recorded.
- Don't install unrelated software on the DNS host.

## See also

- [Firewall](/docs/network/firewall)
- [Users, roles and API tokens](/docs/operations/users-roles-and-tokens)
- [Audit log](/docs/operations/audit)
- [Logs and log shipping](/docs/operations/logs)
- [Secret rotation and history masking](/docs/operations/secret-rotation)
- [Backup and restore](/docs/operations/backup-and-restore)
