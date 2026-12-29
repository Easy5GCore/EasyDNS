---
title: First setup
summary: From the setup token to a running DNS server: the first account, two-factor sign-in, the DNS setup, and the first things to check.
order: 3
routes: [/, /profile]
tags: [setup, first run, setup token, administrator, two-factor, 2FA, passkey, authenticator app, TOTP, sign-in policy, appliance CA, DNS setup, wizard, first deployment]
---

After the installer finishes, the appliance has no users and BIND is stopped. The first run creates the administrator with the one-time setup token, asks for a second sign-in step when the sign-in policy requires one, and then sets up DNS: the [DNS setup](/dns-setup) builds a first configuration and its deployment starts BIND.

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

## Step 3: the DNS setup

Until a DNS configuration is deployed, the [Overview](/) shows **Set up your DNS server**: **Set up DNS** opens the DNS setup. When the sign-in policy requires two-factor sign-in, a user who sets up their second factor at sign-in goes straight to the DNS setup instead (if they may read DNS and nothing is deployed yet).

The setup asks for the mode (a standalone server; pairing with EasyOpen5GS and EasyIMS comes in a later release), the addresses to listen on, the resolver (recursion, forwarders, who may query) and, optionally, a first zone, then reviews and deploys. The defaults give a resolver for this host alone, so you can go straight through. BIND starts at this first DNS deployment, once its checks accept the configuration. See the [DNS setup wizard](/docs/dns/setup-wizard).

You can skip it and build the configuration on the DNS pages instead: [Zones](/zones), [DNS server](/server), then [Deployments](/deployments).

## Step 4: look around

- **[Overview](/)**: the host's load, memory, disk, uptime and time sync, the services and their states, and the latest jobs and configuration changes.
- **[Health](/health)**: what needs a look: failed or stopped services, the database or the agent not answering, the clock not synchronised.
- **[System](/system)**: the host name, OS updates and reboots, the software versions, the web interface's certificate and backups. Download the appliance CA from its **Certificate** section and trust it on your computer, so the browser stops warning.
- **[Chrony](/config/chrony)**: the clock, the time zone and the time servers the host follows.
- **[Network](/network)**: the host's interfaces, addresses, firewall and dynamic routing.

Before the first DNS deployment, BIND is installed but stopped and disabled: Health shows it as **idle (not in use)**, not as a problem, and the Overview's DNS server card shows named inactive with nothing deployed.

## Next steps

- Add your zones and records: [Zones and records](/docs/dns/zones-and-records), then check them with [Lookup](/lookup).
- Make a first backup and set a schedule: [Backup and restore](/docs/operations/backup-and-restore).
- Give every person their own account and the narrowest role that fits: [Users, roles and tokens](/docs/operations/users-roles-and-tokens).
- Read the [security best practices](/docs/operations/security-best-practices).

## See also

- [EasyDNS overview](/docs/getting-started/overview)
- [DNS setup wizard](/docs/dns/setup-wizard)
- [Install](/docs/getting-started/install)
- [Health](/docs/operations/health)
