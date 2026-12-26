---
title: Install
summary: Installing EasyDNS on a fresh Ubuntu host, the setup token, and the first administrator account.
order: 2
routes: [/]
tags: [install, installer, install.sh, setup token, Ubuntu, BIND, named, MariaDB, FRR, first administrator, certificate]
---

EasyDNS turns one Ubuntu host into a DNS appliance managed from a web interface. The installer puts every piece in place; everything after that (networking, the services, their configuration) is done in the web interface.

## What you need

- A fresh **Ubuntu 26.04 amd64** host (a VM is fine) with at least 4 GB of memory and 8 GB free on `/`. The installer checks both and stops if they are short.
- Internet access during the install: the packages come from the Ubuntu archive, and Grafana from Grafana Labs' repository.
- One network interface for management. More interfaces, service addresses and dynamic routing are set up later on the [Network](/network) page.

## Running the installer

Copy the release tarball to the host, extract it and run the installer as root from the extracted directory:

```sh
tar xzf easydns-*.tar.gz
cd easydns-*/
sudo ./install.sh
```

| Option | Default | Meaning |
|---|---|---|
| `--listen ADDRESS` | the address of the default-route interface | The address the web interface listens on. It never listens on every address by default. |
| `--port PORT` | `8443` | The web interface's HTTPS port. |
| `--yes` | off | Don't ask for confirmation (unattended installs). |
| `--force-os` | off | Install on a release other than Ubuntu 26.04. Unsupported. |

The installer:

1. installs **BIND 9** (`named`, its checkers `named-checkconf` and `named-checkzone`, `rndc` and `dig`) from the Ubuntu archive, and leaves `named` stopped and disabled: it starts only once a checked DNS configuration is deployed;
2. installs the host services EasyDNS relies on: MariaDB (its users, settings and history), chrony (time), nftables (the firewall) and FRR (OSPF and BGP);
3. installs the monitoring stack: Prometheus with the node, BIND and FRR exporters, and Grafana;
4. installs EasyDNS: the API and web interface, the privileged agent that writes configuration files and restarts services, the network guard and the firewall unit;
5. prints the web interface's address and a one-time **setup token**.

Later releases are installed by API (see [Upgrades](/docs/operations/upgrades)); running the installer again from a release is the break-glass way. Either way EasyDNS is upgraded in place. The configuration, the database, the encryption key and the deployed DNS configuration are kept; only the EasyDNS API and agent restart, and a running `named` is not touched. The install log is `/var/log/easydns-install.log`.

## The first administrator

Open the printed address (`https://<host>:8443`) in a browser. The browser warns about the certificate: the appliance makes its own certificate authority, which you can download from [System](/system) after signing in and trust on your computer.

The first page asks for the setup token and the administrator's user name and password. The token is also in `/var/lib/easydns/setup-token` and is removed once the administrator exists. [First setup](/docs/getting-started/first-setup) walks through it.

> [!TIP]
> Turn on two-step sign-in (an authenticator app or a passkey) for the administrator under your profile once you are in.

## See also

- [EasyDNS overview](/docs/getting-started/overview)
- [First setup](/docs/getting-started/first-setup)
- [Users, roles and tokens](/docs/operations/users-roles-and-tokens)
