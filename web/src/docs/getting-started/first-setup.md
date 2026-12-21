---
title: First setup
summary: From the setup token to a signed-in administrator: the first account, two-factor sign-in, and the first things to check.
order: 3
routes: [/, /profile]
tags: [setup, first run, setup token, administrator, two-factor, 2FA, passkey, authenticator app, TOTP, sign-in policy, appliance CA]
---

After the installer finishes, the appliance has no users. The first run creates the administrator with the one-time setup token, asks for a second sign-in step when the sign-in policy requires one, and lands on the [Overview](/).

## Step 1: the administrator

Open the address the installer printed. Until an administrator exists, every page leads to the setup page.

| Field | What to enter |
|---|---|
| **Setup token** | The token the installer printed, also in `/var/lib/easydns/setup-token`. It works once: it is removed as soon as the administrator exists. |
| **Username** | At least 2 characters. It is how this person signs in and how the audit log names them. |
| **Display name** | Optional: the name shown in the sidebar and the audit log. |
| **Password** and **Repeat password** | At least 12 characters. |

The account gets the `admin` role, which holds every permission. Create the other users, with narrower roles, under [Users](/users) afterwards.

> [!IMPORTANT]
> Anyone who has the setup token before you use it can create the administrator. Run the first setup right after the install, and keep the web interface's address off untrusted networks until then.

## Step 2: two-factor sign-in

The sign-in policy is under [Users](/users). It has two switches:

- **Require two-factor sign-in** (off on a fresh install): every user must sign in with a passkey or an authenticator app. You can turn it on only once you have a second factor yourself, so the policy can't lock you out. A user who has neither is sent to **Set up two-factor sign-in** at their next sign-in, after their password.
- **Allow signing in with a passkey alone** (on): the sign-in page offers **Sign in with a passkey**, with no password. The passkey checks the user's fingerprint, face or PIN, so it still counts as two factors.

The two kinds of second factor:

- **A passkey** (recommended): a key held by the browser, the operating system or a security key.
- **An authenticator app** (TOTP): scan the QR code, then type the 6-digit code to confirm. The app then asks for a code at every sign-in.

Each user manages their own factors on their [Profile](/profile).

## Step 3: look around

- **[Overview](/)**: the host's load, memory, disk, uptime and time sync, the services and their states, and the latest jobs and configuration changes.
- **[Health](/health)**: what needs a look: failed or stopped services, the database or the agent not answering, the clock not synchronised.
- **[System](/system)**: the host name, OS updates and reboots, the software versions, the web interface's certificate and backups. Download the appliance CA from its **Certificate** tab and trust it on your computer, so the browser stops warning.
- **[Chrony](/config/chrony)**: the clock, the time zone and the time servers the host follows.
- **[Network](/network)**: the host's interfaces, addresses, firewall and dynamic routing.

BIND is installed but stays stopped and disabled until a DNS configuration is deployed, so the Overview and Health don't count it as a problem.

## Next steps

- Make a first backup and set a schedule: [Backup and restore](/docs/operations/backup-and-restore).
- Give every person their own account and the narrowest role that fits: [Users, roles and tokens](/docs/operations/users-roles-and-tokens).
- Read the [security best practices](/docs/operations/security-best-practices).

## See also

- [EasyDNS overview](/docs/getting-started/overview)
- [Install](/docs/getting-started/install)
- [Health](/docs/operations/health)
