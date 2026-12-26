# EasyDNS guides

Step-by-step guides for installing and upgrading EasyDNS, and the contracts for its owners: the EasyOpen5GS core that adopts it, and EasyManager, which takes it over from the core. For a whole cluster, start with EasyManager's [deployment workflows](https://github.com/Easy5GCore/EasyManager/blob/main/docs/guides/deployment-workflows.md); for EasyDNS alone, the installation guide for one server, or the HA installation guide for the EasyCore pair. Every
setting these guides mention is also documented inside the GUI.

| Guide | What it covers |
|---|---|
| [Installation](installation.md) | One server from a base OS to a working DNS server: requirements, preparing the host, building the release, `install.sh` and its options, what gets installed, the first sign-in with the setup token, the appliance CA, first setup, being claimed by a standalone EasyOpen5GS core with one owner code, checking it works, upgrades, file locations, backups, removal and troubleshooting. |
| [Unattended install](unattended-install.md) | `install.sh --answers FILE` from cloud-init: the answer file, the preseeded setup token, claim at birth by EasyManager and `easydnsctl owner code --json`. |
| [Upgrade by API](upgrade.md) | Release push: build and sign a release, push it to a node (`/system/releases`, `/system/upgrade`), the pair order (standby first), the error codes and job kinds EasyManager's orchestrator relies on, offline releases (EasyDNS needs no payload). |
| [Upgrade and roll back](upgrading.md) | Updating to a new release: backup first, what the upgrade restarts (and what it leaves running), how to roll back, and how operating system updates are handled. |
| [High availability installation](ha-installation.md) | Two servers from a base OS to a working active/standby pair: address planning, ports, the owner codes, EasyOpen5GS claiming both servers and forming the pair, or forming it by hand without a core, verification and a switchover test. |
| [High availability](high-availability.md) | An active/standby pair with named serving on both nodes: node addresses and the floating set, requirements, pairing from the web UI or the CLI, the pair deploy and the degraded state, signed and dynamic zones, switchover and failover, split-brain prevention, upgrades, re-seed, replacing, dissolving and leaving, ports, permissions and troubleshooting. |
| [EasyOpen5GS ownership](easyopen5gs-ownership.md) | The API contract for a core that owns EasyDNS: the owner code, the claim and its proof, the owner token and the owned areas, the calls the core makes and in what order (network, HA pair, source registration, deploy, handover, release), and the owner token of an EasyDNS HA pair. |
| [EasyManager ownership](easymanager-ownership.md) | EasyManager owns EasyDNS itself: the transfer from the core, the claim, the scoped `core-delegate` the core becomes, release handing the node back, and the manager's console access. |

More reading:

- The in-app guides, also readable here: [web/src/docs/](../../web/src/docs/README.md)
- The sister projects [EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS) and
  [EasyIMS](https://github.com/Easy5GCore/EasyIMS), which share the same API, agent, GUI and installer model
