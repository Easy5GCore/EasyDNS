---
title: Users, roles and API tokens
summary: Accounts, the built-in and custom roles and their permissions, two-factor sign-in, sessions, service accounts and API tokens for automation, with least-privilege advice.
order: 7
routes: [/users, /service-accounts, /profile]
tags: [users, service account, automation-readonly, rotate, allowed sources, roles, permissions, RBAC, admin, operator, viewer, API token, edns_, bearer, two-factor, MFA, TOTP, passkey, WebAuthn, password, session, lockout, least privilege, easydnsctl, backup.full]
---

Everyone who uses EasyDNS signs in with their own account, and what they may do is set by roles made of permissions. Scripts and monitoring systems use API tokens, ideally issued to a service account. All of it is managed under Administration: the **Users** page (its **Users**, **Roles** and **API tokens** sections) and the **Service accounts** page.

## Concepts

**Role-based access control.** A *permission* allows one kind of action ("change host networking", "read logs"). A *role* is a named set of permissions. A user has one or more roles and gets the union of their permissions. You manage roles, not individual grants.

**Least privilege.** Give each person and each script only what their job needs. A monitoring system needs to read, not to restart services; an engineer who edits BIND's settings needs `config.write`, not the users page. If an account or token leaks, least privilege limits the damage.

## Permissions

| Permission | Allows |
|---|---|
| `system.read` | View system status and settings |
| `system.write` | Change system settings (including time, TLS and log shipping) |
| `system.power` | Reboot the host (DNS service stops until it is back) |
| `users.manage` | Manage users, roles and API tokens |
| `audit.read` | Read the audit log |
| `services.read` | View service status |
| `services.control` | Start, stop, restart and reload services |
| `logs.read` | Read service logs |
| `config.read` | View component configuration |
| `config.write` | Change component settings through the GUI, review and apply |
| `config.advanced` | Edit configuration files directly (Advanced mode) and change secrets |
| `network.read` | View host networking |
| `network.write` | Change host networking and the firewall |
| `dns.read` | View the DNS plan (zones, records, server settings), its history and named's state |
| `dns.write` | Change the DNS plan draft and manage TSIG keys (their secrets are write-only) |
| `dns.deploy` | Deploy the DNS plan to named and roll it back |
| `sources.read` | View the paired appliances and the telecom records, conflicts and held changes they bring |
| `sources.write` | Pair and unpair appliances, sync them now, rotate their link tokens and set their deploy policy |
| `jobs.read` | View jobs and their progress |
| `backup.full` | Create, download, schedule and restore full backups (they hold every secret: the encryption key, TSIG and DNSSEC keys) |

## Roles

These roles are built in; they are marked **built-in** and can't be changed or deleted.

| Role | For | Permissions |
|---|---|---|
| **admin** | Full control, including users, Advanced mode and backups | All |
| **operator** | Day-to-day operation: services, settings, DNS, network | Everything except `system.write`, `system.power`, `users.manage`, `config.advanced` and `backup.full` |
| **viewer** | Read-only access | `system.read`, `services.read`, `logs.read`, `config.read`, `network.read`, `jobs.read`, `dns.read`, `sources.read` |
| **automation-readonly** | Machines: read everything, change nothing | Every `.read` permission, `audit.read` included |

Note that the **viewer** role can read logs, which contain client addresses and the names they looked up, but not the audit log.

**Custom roles**: on the **Roles** section, **New role** takes a name, a description and the permission check boxes. Typical examples:

| Custom role | Permissions |
|---|---|
| DNS engineer | `config.read`, `config.write`, `services.read`, `logs.read`, `jobs.read` |
| Network engineer | `network.read`, `network.write`, `services.read`, `logs.read`, `jobs.read` |
| Auditor | `audit.read`, `config.read`, `system.read` |
| Monitoring (for a token) | `services.read`, `system.read` |

## Users

The **Users** section (needs `users.manage`) lists each user with their roles, two-factor method (passkey, app or off), status (active, locked or disabled) and last sign-in. Each row's menu can edit roles and name, set a password, reset two-factor, unlock, enable or disable, and delete. You can't delete or disable yourself, and the last active admin is protected. Deleted users' audit records keep their username.

**The first admin** is created on the **Welcome to EasyDNS** page with a one-time setup token, written at installation to `/var/lib/easydns/setup-token` (readable by root only) and deleted once an admin exists.

### Sign-in security

- **Passwords**: at least 12 characters, stored as argon2id hashes. Changing your password on **Profile & security** signs out your other sessions.
- **Two-factor sign-in**: passkeys (recommended; up to 10 per user) or an authenticator app (TOTP, 6 digits, 30 seconds; a code can't be reused). The second step must follow the password within 5 minutes and 5 attempts.
- **Sign-in policy** on the Users section: **Require two-factor sign-in** (you need a second factor yourself to turn it on; users without one are taken to set one up) and **Allow signing in with a passkey alone**. **Sign-in policy history** lists every saved policy and can put an earlier one back.
- **Sessions** last 12 hours, ending after 30 minutes idle. The session cookie is HTTP-only, secure and same-site strict.
- **Lockout**: 10 failed sign-ins lock the account for 15 minutes; sign-in attempts are also rate-limited per address and per username.

There are no recovery codes. For a lost device, an admin uses **Reset two-factor**, or on the host:

```sh
easydnsctl user list                 # users, roles and state
easydnsctl user disable-mfa USER     # remove two-factor sign-in
easydnsctl user reset-password USER  # set a new password (ends the user's sessions)
easydnsctl user unlock USER          # clear a lockout and re-enable the account
easydnsctl user create USER admin    # create a user (password prompted)
```

## API tokens

Scripts and other systems use API tokens instead of passwords.

- A token looks like `edns_<8 hex>_<secret>`. Only a hash is stored; the token is shown **once**, when created ("Copy this token now — it won't be shown again").
- Send it as `Authorization: Bearer edns_…` to `/api/v1`. See [the API reference](/docs/api).
- On the **API tokens** section, **Create token** asks for a name (for example "monitoring"). The table shows name, owner, prefix, last used, expiry and **Revoke**.
- A token created in the GUI carries **its owner's full permissions and never expires**. Through the API ([`POST /tokens`](/docs/api/createToken)) you can create a token with a subset of your permissions (`permissions`) and an expiry (`expires_at`).
- Tokens can only be created from an interactive session, not by another token. Users manage their own tokens; `users.manage` sees everyone's.

> [!TIP]
> For least privilege, issue the token to a service account with a narrow role (below), or create it through the API with only the permissions it needs and an expiry.

## Service accounts

A **service account** (Administration → **Service accounts**) is an account for a machine: a provisioning system, a monitoring scraper, a script. It has roles like a user, but no password and no sign-in page; it works only through its API tokens. Prefer one over a person's token: the person can leave, and the audit log then names the integration.

- **Create service account** asks for a name (2-64 letters, digits, `.`, `_` or `-`, unique among users and accounts, and not changeable later), a description and roles. `automation-readonly` reads everything and changes nothing; `operator` and your own roles work too.
- **Issue token** gives a token a name, optionally fewer permissions than the account's roles, an expiry, and **allowed sources**: addresses or CIDRs, one per line (for example `192.0.2.10` or `198.51.100.0/24`). From anywhere else the token gets `401 auth.source_not_allowed`. Empty means anywhere. The token is shown **once**, with a `curl` line to try it.
- **Rotate** issues a new token with the same name, permissions, sources and expiry, and revokes the old one at once or after a grace period of up to 60 minutes, so the integration can switch without an outage. **Revoke** stops a token at once (`401 auth.token_revoked`). **Disable** stops all of an account's tokens until you enable it again.
- Every change is in the audit log under `service_account.*`; **History** on the page shows them.

## Best practices

- **One account per person.** Never share the admin account; the audit log is only useful if actors are people.
- **Give most people operator or a custom role.** Keep `admin` for the few who manage users, need Advanced mode or make backups.
- **Require two-factor sign-in**, and prefer passkeys.
- **Use service accounts for integrations**, with `automation-readonly` or a narrow custom role, tokens bound to the integration's source addresses, and rotation rather than long-lived tokens.
- **Scope and expire tokens.** One token per integration, named after it, with only the permissions it needs, revoked when the integration is retired. Check **Last used** for tokens nobody uses.
- **Disable, don't delete,** people who leave, if you want their account to stay visible in user lists; their audit records are kept either way.
- **Review roles regularly**, especially who has `config.advanced`, `network.write` and `backup.full`.

## See also

- [Audit log](/docs/operations/audit): every sign-in, role change and token creation is recorded
- [Security best practices](/docs/operations/security-best-practices)
- [Dashboards and metrics](/docs/operations/dashboards-and-metrics): how roles map to Grafana roles
