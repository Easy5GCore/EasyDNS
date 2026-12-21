# Upgrade and roll back

How to move an EasyDNS host to a new release, what the upgrade restarts, and how to go back. The
installer's behaviour is also summarised in the [installation guide](installation.md#upgrading).

## Upgrade

1. Back up first if the appliance is in use: `sudo easydnsctl backup create` (see
   [Backups](installation.md#backups)). Keep the file and its passphrase off the host.
2. Build the new `easydns-<version>-linux-amd64.tar.gz` with `make dist`, or take one built the same
   way, and copy it to the host (see
   [Get the release tarball](installation.md#get-the-release-tarball)). If it comes with a
   `SHA256SUMS` file, check it:

   ```sh
   sha256sum --check --ignore-missing SHA256SUMS
   ```

3. Extract and run the installer again:

   ```sh
   tar -xzf easydns-<version>-linux-amd64.tar.gz
   cd easydns-<version>-linux-amd64
   sudo ./install.sh --yes
   ```

The configuration, the database, the encryption key and the deployed DNS configuration are kept.
Database migrations run when the API starts. The web GUI keeps listening on the address already
configured unless you pass `--listen`.

## What an upgrade restarts

| Restarted | Effect |
|---|---|
| `easydns-api` and `easydns-agent` | The GUI and API are unavailable for a few seconds. |
| The monitoring stack: `prometheus`, `prometheus-node-exporter`, `prometheus-bind-exporter`, `grafana-server` | A gap of a few seconds in metrics, and Grafana is briefly unavailable. The dashboards are replaced with this release's. |

Left running:

- **BIND** (`named`): a running name server is not touched, so clients keep getting answers.
- **FRR**: OSPF and BGP sessions stay up.
- **The host network and firewall**: no network change is made.
- **MariaDB and chrony**: started if they weren't, not restarted by the installer. The installer
  does ask apt for its host packages, so if an Ubuntu update of one of them is waiting, apt installs
  it, and that package's own scripts may restart the service.

Configuration files of the monitoring stack belong to you once installed: a rerun replaces such a
file only if it is still exactly what an earlier run installed, and otherwise leaves the new version
next to it as `FILE.easydns-new`.

## Roll back

Database migrations only go forward, so going back to an older release means going back to the data
from before the upgrade too:

1. Install the old release's tarball with `sudo ./install.sh --yes`.
2. Restore the backup from step 1 of the upgrade: `sudo easydnsctl backup restore FILE`.
3. Sign in and check the configuration pages for anything that differs from the restored
   configuration (see [Configuration and deploy](../../web/src/docs/operations/configuration-and-deploy.md)).
   A restore never
   changes the host network by itself: if the backup's network settings differ from the host's, the
   Network page offers to load them for review (see
   [Changes and rollback](../../web/src/docs/network/changes-and-rollback.md)).

If the new release only misbehaves and the data is fine, installing the old tarball without the
restore can work when the new release added no database migration. When in doubt, restore.

## OS updates

Ubuntu's own automatic updates (`unattended-upgrades`, run daily by `apt-daily-upgrade.timer`) stay on:
security fixes install by themselves. What EasyDNS changes is what happens after an update, because a
restart of BIND stops name resolution for every client until it is back.

- **No automatic restarts.** `install.sh` drops `/etc/needrestart/conf.d/50-easydns.conf`. It sets
  needrestart to list-only (`$nrconf{restart} = 'l'`), and also lists the units EasyDNS owns
  (`mariadb`, `chrony`, `named` and `bind9`, FRR, the monitoring stack, `nftables`,
  `systemd-networkd`, `systemd-resolved`, `easydns-*`) in `override_rc`, so they are never restarted
  even if someone later switches needrestart to automatic mode.
- **No automatic reboots.** `/etc/apt/apt.conf.d/52easydns-os-updates` sets
  `Unattended-Upgrade::Automatic-Reboot "false"`. Ubuntu's own files are never edited.
- **Idempotent.** Re-running `install.sh` rewrites both files with the same content. The files are
  written before any package is installed, because apt runs needrestart after every install.

When an update leaves something waiting, **System → Host → Operating system updates** shows it, and the
**Overview** shows a notice. The card runs `needrestart -b -r l` (list only) and reads `/var/run/reboot-required`,
and shows the services running on outdated libraries and why, the kernel that is installed versus
running, and the packages that asked for a reboot. It also warns if the two policy files are missing
or were changed.

**Restart affected services now** restarts the listed services you manage, one by one, in dependency
order: MariaDB first, then BIND, chrony and systemd-resolved, then the monitoring stack, then the
rest. It stops at the first failure. It needs the `services.control` permission, asks for
confirmation, runs as a job and is audited as `os.restart`. FRR, `systemd-networkd`, `nftables` and
EasyDNS's own services are listed but left out: restart FRR yourself on the Services page when
dropping OSPF and BGP sessions is acceptable; the network and firewall units pick their update up at
the next reboot; `install.sh` restarts the API and agent. Services EasyDNS does not manage (dbus,
logind) pick up their updates at the next reboot.

**Reboot host** sits in the same card (and beside the pending-reboot notice when a reboot is pending).
It needs the `system.power` permission, which only the admin role holds; without it the button is
hidden. The dialog says why a reboot is pending (or that none is), warns that the host answers no DNS
queries until it is back (usually one to two minutes; clients fall back to their other name
servers), and enables **Reboot now** only after you type `reboot`; a reason is optional. The API
writes the audit entry `os.reboot` (reason and whether a reboot was pending) and answers first: the
root agent then schedules the reboot five seconds out with a transient systemd unit
(`systemd-run --unit=easydns-reboot --on-active=5s /usr/bin/systemctl reboot`). A second request
while that unit is pending schedules nothing more. The page shows an overlay that polls `/healthz`
every 3 seconds until the host has gone down and come back, then reloads. The host never reboots by
itself.

Re-running `install.sh` for an upgrade restarts the EasyDNS API and agent and the monitoring stack,
never BIND.
