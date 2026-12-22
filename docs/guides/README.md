# EasyDNS guides

Step-by-step guides for installing and upgrading EasyDNS, and the contract for the EasyOpen5GS core that owns it. Start with the installation guide. Every
setting these guides mention is also documented inside the GUI.

| Guide | What it covers |
|---|---|
| [Installation](installation.md) | Requirements, building the release, `install.sh` and its options, what gets installed, the first sign-in with the setup token, the appliance CA, first setup, upgrades, file locations, backups, removal and troubleshooting. |
| [Upgrade and roll back](upgrading.md) | Updating to a new release: backup first, what the upgrade restarts (and what it leaves running), how to roll back, and how operating system updates are handled. |
| [High availability](high-availability.md) | An active/standby pair with named serving on both nodes: node addresses and the floating set, requirements, pairing from the web UI or the CLI, the pair deploy and the degraded state, signed and dynamic zones, switchover and failover, split-brain prevention, upgrades, re-seed, replacing, dissolving and leaving, ports, permissions and troubleshooting. |
| [EasyOpen5GS ownership](easyopen5gs-ownership.md) | The API contract for a core that owns EasyDNS: the owner code, the claim and its proof, the owner token and the owned areas, the calls the core makes and in what order (network, HA pair, source registration, deploy, handover, release), and the owner token of an EasyDNS HA pair. |

More reading:

- The in-app guides, also readable here: [web/src/docs/](../../web/src/docs/README.md)
- The sister projects [EasyOpen5GS](https://github.com/Easy5GCore/EasyOpen5GS) and
  [EasyIMS](https://github.com/Easy5GCore/EasyIMS), which share the same API, agent, GUI and installer model
