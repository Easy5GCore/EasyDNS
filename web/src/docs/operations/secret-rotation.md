---
title: Secret rotation and history masking
summary: The Secrets page - every stored secret and where it is used, changing and rotating one, and how secrets are kept out of the configuration history and job logs.
order: 10
routes: [/secrets]
tags: [secrets, rotation, rotate, password, TSIG, rndc.key, secret store, masking, placeholder, history, scrub, re-mask, redaction]
---

Passwords and keys in the files EasyDNS manages (a TSIG or rndc key in `/etc/bind`, a password in `grafana.ini`) live encrypted in the secret store, and the files you see show only placeholders (see [Security best practices](/docs/operations/security-best-practices)). The **Secrets** page (Administration → **Secrets**) lists them, changes them, and keeps their values out of everything EasyDNS stores.

## Concepts

**A placeholder instead of a value.** Every secret has a name such as `dns.rndc.secret` (component, file, key). Files are shown, diffed and stored as `«secret:dns.rndc.secret»`; only the file written to disk holds the value. So a revision, a diff or a job log can be read, exported or backed up without exposing the key.

**Rotation.** Giving a secret a new value limits the damage of a leak: an old copy (in a ticket, a terminal scroll-back, a stolen laptop) stops working. A key shared with another system, such as a TSIG key a secondary server uses, has to change on both sides together.

## The Secrets page

### All stored secrets

Everything in the secret store, by placeholder name, with the files each is **Found in** and when it was **Updated**. Values are never shown. **Change** (needs `config.advanced`) opens **Change secret**: type the **New value** and save. The new value goes into the store at once, but the files keep the old one until you apply the component that uses them ("Secret updated. Apply the component that uses it to put the new value into effect."): open the component page, then **Review & apply**. Each change is audited as `secret.set`, without the value.

To change a secret that another system shares (a TSIG key), change it there in the same maintenance window, or add the new key alongside the old one in BIND's configuration first and remove the old one once both sides use the new one.

The log-shipping SSH keys are rotated from **Logs → Shipping** (**Rotate key**), and a backup target's SSH key and credentials from the target's settings under **Schedules and encryption** on the System page's **Backup & restore** section (see [Backup and restore](/docs/operations/backup-and-restore)).

### Generated secrets

This card lists secrets EasyDNS generates itself for the DNS configuration it deploys, with the files and services each one is used by and what rotating it restarts. **Rotate** (needs `config.advanced` and `config.write`) stores a new random value in place of the old one, deploys it everywhere it is used as a job, and records `secret.rotate`. This release generates none yet, so the card shows "No generated secrets to rotate".

## How secrets stay out of the history

Every file is shown, diffed and stored with each secret replaced by its placeholder; only the file on disk holds the value. A value counts as a secret when:

- its key is one the component declares secret (for DNS (BIND), every `secret`, as in `key "transfer-key" { algorithm hmac-sha256; secret "…"; };`), or that the settings catalog marks secret; or
- its key's words name a secret: password, passwd, secret, token, credential, passphrase, psk, a word ending in *pass* (`requirepass`, `DB_PASS`), or *key* after a qualifier (`api_key`, `secret_key`), in any common syntax: YAML (nested, quoted, list items), INI-style `key = value`, environment files, systemd `Environment=`; or
- it is the password in a URL (`https://user:password@host`).

Keys whose last word says the value is *about* a secret are not masked: `password_format`, `secret_file`, `token_expiry`, `max-password-errors`. Neither are switches (`yes`, `no`, `on`, `off`) or a path under a *key* name (`private_key = /etc/tls/key.pem`). Job logs also replace every known secret value wherever it appears, and log and audit details redact keys with these names.

### Re-masking what is already stored

When the rules improve, values stored under the older rules are re-masked. **History masking** on the Secrets page shows the last run. It runs by itself at startup once per rules version, and **Re-mask now** (needs `config.advanced`) runs it on demand (**Check now** only counts). It covers configuration revisions, the file diffs of jobs, drafts, deployed versions, settings versions and job logs, in two passes:

- **by key**: stored configuration content is masked again with the current rules;
- **by value**: every value the secret store holds that is distinctive enough to search for (at least 10 characters) is replaced by its placeholder wherever it appears, also inside JSON.

A value found under a newly recognised key takes the name of the stored secret it belongs to, so restoring that revision writes today's value. If the store has no such secret, the value is kept there under the placeholder's name, so the restore still works.

| Figure | Meaning |
|---|---|
| **Values masked** | Secret values replaced by placeholders |
| **Rows changed** | History rows rewritten |
| **Kept in the store** | Values found under a newly recognised key that the store lacked, kept so restoring those versions still works |
| **Left in history** | Known secret values still in the history after the run (should be 0) |
| **Audit records** | Audit records holding a known secret value |

The run is audited as `secret.history_scrub` with counts only. The audit log is append-only and hash-chained, so it is searched but never changed. If **Audit records** is not 0, a secret value reached an audit record: rotate that secret.

## Permissions

| Action | Permission |
|---|---|
| See the page, the secrets' names and where they are used, the last masking run | `config.read` |
| Change a secret, run **Re-mask now** | `config.advanced` |
| Rotate a generated secret | `config.advanced` and `config.write` |
| Apply the component that uses a changed secret | `config.write` |

## After a secret was exposed

1. Change it on the Secrets page and apply the component that uses it; for a shared TSIG key, change it on the other side too.
2. Run **Re-mask now** and check that **Left in history** is 0.
3. Check the component's service on the [Services](/services) page and in its log, and, for a TSIG key, that transfers to the secondaries still succeed.
4. Old database dumps, copies of `/etc` and full backups made before the change still hold the previous value: treat them accordingly.

## See also

- [Security best practices](/docs/operations/security-best-practices)
- [Configuration and deploy](/docs/operations/configuration-and-deploy): placeholders in the files and the apply that writes the value
- [Audit log](/docs/operations/audit)
- [Backup and restore](/docs/operations/backup-and-restore): backups carry the secret store
