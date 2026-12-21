---
title: Audit log
summary: What the tamper-evident audit log records, how to search it and verify its hash chain, and how to use it in reviews and investigations.
order: 8
routes: [/audit]
tags: [audit, audit log, hash chain, tamper-evident, accountability, compliance, actor, action, verify, denied, config.external_change]
---

The audit log records every change and every sign-in: who did what, to what, from where, and whether it worked. It is hash-chained, so a deleted or altered record is detectable.

## Concepts

An audit log is different from the service logs. Service logs say what the software did; the audit log says what **people and systems asked it to do**. It answers questions such as "who changed BIND's options on Tuesday?", "which token restarted `named`?" and "who downloaded logs last month?".

To be trusted, it must be complete and tamper-evident. EasyDNS chains each record to the previous one with a SHA-256 hash, and the database refuses updates and deletions of audit records.

## How EasyDNS does it

Each record holds the time, the **actor** (a user, an API token, the system or the agent, with name and source IP), the **action**, the **target** (type and ID), the **result** (success, failure or denied), an error if any, details, and the hash. Secret values in the details are replaced with `«redacted»`; secrets are never recorded.

Actions recorded include:

| Area | Actions |
|---|---|
| Sign-in and access | `auth.login`, `auth.logout`, `auth.password_change`, `auth.policy_set`, `auth.totp_enable`, `auth.totp_disable`, `auth.passkey_add`, `auth.passkey_remove`, `auth.mfa_reset`, `setup.admin` (the first admin) |
| Users, roles, tokens | `user.create`, `user.update`, `user.delete`, `user.password_reset`, `user.unlock`, `role.create`, `role.update`, `role.delete`, `token.create`, `token.revoke`, `service_account.*` |
| Configuration | `config.apply`, `config.rollback`, `config.external_change` (a managed file changed outside EasyDNS), `secret.set`, `secret.rotate`, `secret.history_scrub`, and `<kind>.rollback` for a settings version (`network`, `logship`, `auth`, `dns`) put back from its history |
| Network | `network.apply`, `network.confirm`, `network.revert`, `network.firewall_refresh`, `network.firewall_restore`, `network.routing.disable` (`easydnsctl routing disable`), `network.routing.refresh` (a BGP soft refresh), `network.routing.neighbor` (a routing neighbour's state changed) |
| System and logs | `system.start`, service actions (`service.restart` and the like), `host.settings`, `host.time`, `host.time.set`, `host.time.sync`, `os.restart`, `os.reboot`, `tls.issue`, `tls.upload`, `logs.export`, `logship.*` (including `logship.host_key_mismatch`) |
| Backups | `backup.create`, `backup.download`, `backup.upload`, `backup.inspect`, `backup.restore`, `backup.delete`, `backup.schedule`, `backup.settings`, `backup.target.*` |

Denied attempts are recorded too: a user trying an action their role doesn't allow appears with the result **denied**.

## The Audit log page

[/audit](/audit) (needs `audit.read`) shows the newest records first, 100 at a time, with **Load older**. Columns: time, actor (name and IP), action, target, result. Click a row for its error, details and hash.

| Filter | How it matches |
|---|---|
| **Action prefix** | Such as `config.` for all configuration actions, or `network.apply` |
| **Actor** | The exact actor name |
| **Result** | Any result, Success, Failure or Denied |

**Verify chain** checks every record's hash against the previous one and reports "Audit chain intact · N records" or "Audit chain broken at record X". The same check runs on the host with:

```sh
easydnsctl audit verify
```

The API: [`GET /audit`](/docs/api/listAudit) and [`GET /audit/verify`](/docs/api/verifyAudit).

## Retention and export

Audit records are kept indefinitely; nothing prunes them. A full backup carries the whole audit log (see [Backup and restore](/docs/operations/backup-and-restore)). There is no export in the GUI; the records are available through [the API](/docs/api).

## Best practices

- **Write a reason** when applying configuration; it is stored with the change.
- **Use personal accounts and service accounts**, so actors identify people and integrations.
- **Review regularly**: filter on `auth.` for failed and denied sign-ins, `config.` and `network.` for changes, `token.` and `service_account.` for new tokens, `backup.download` and `logs.export` for data leaving the host.
- **Investigate `config.external_change`** (someone edited a managed file, such as one under `/etc/bind`, outside EasyDNS) and `logship.host_key_mismatch` (a log server's host key changed).
- **Verify the chain** periodically and after any suspected incident.
- **Restrict `audit.read`** to admins, operators and auditors; the built-in viewer role doesn't have it.

## See also

- [Users, roles and API tokens](/docs/operations/users-roles-and-tokens)
- [Configuration and deploy](/docs/operations/configuration-and-deploy)
- [Changes and rollback](/docs/network/changes-and-rollback)
- [Security best practices](/docs/operations/security-best-practices)
