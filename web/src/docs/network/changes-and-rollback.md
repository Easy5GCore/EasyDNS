---
title: Changes and rollback
summary: How network and firewall changes are reviewed, applied, and kept only when you confirm in time, with automatic rollback and a boot guard so a mistake can't lock you out.
order: 3
routes: [/network]
tags: [transaction, confirm, rollback, revert, lock-out, timeout, boot guard, history, review, apply, Cockpit, commit confirmed]
---

A network change on a remote appliance can cut off the very connection you are using to make it. EasyDNS therefore applies every network and firewall change as a **transaction**: it is applied, and then kept only if you confirm, from the web UI, that the UI still works. If you can't, because the change broke your path to the host, it is undone automatically.

## Concepts

The pattern is the one Cockpit and network equipment ("commit confirmed") use:

1. arm a timer that will restore the old configuration;
2. apply the new configuration;
3. the operator proves that management still works by confirming in time;
4. a confirmation cancels the timer; anything else lets it fire.

The important property is that the rollback is armed **before** anything changes, and that it doesn't depend on the operator's connection.

## How EasyDNS does it

![A network change: review, apply, confirm or roll back](img/network-change-timeline.svg "The confirm window and its three possible endings")

One transaction covers everything that shapes the host's network: the systemd-networkd files, the firewall ruleset and, with [dynamic routing](/docs/network/dynamic-routing), FRR's configuration. The privileged EasyDNS agent runs it:

1. **Validate.** The whole model is checked: names, parents, VLAN IDs, bond members, addresses, gateways, MTUs, the firewall rules and the routing settings. Problems block the change.
2. **Assess the risks** to your own session (below). Warnings must be acknowledged.
3. **Snapshot** the current files and state.
4. **Arm the rollback**: a timer, and a marker that says a change is pending.
5. **Apply**: swap the files, delete virtual interfaces that were removed, reconfigure the affected links, load the firewall ruleset in one atomic step, then wait for the links to settle and collect anything systemd-networkd reported.
6. **Wait for your answer** until the deadline.
7. **Commit** on **Keep the new settings**: the timer is cancelled and the change becomes the committed configuration. Or **roll back** on **Revert now** or at the deadline: the snapshot is restored, interfaces the change created are deleted, and networking and the firewall are reloaded.

Only one change can wait for confirmation at a time. Another session that opens the Network page meanwhile sees **A network change from another session is waiting for confirmation**, and can keep or revert it.

A **boot guard** (`easydns-net-guard`) runs at boot before systemd-networkd. If the host restarts while a change is pending, it restores the previous configuration, so a power cut or a reboot inside the window brings the host back as it was.

Every apply, confirm and revert is written to the [audit log](/docs/operations/audit) (`network.apply`, `network.confirm`, `network.revert`), with the change summary and any warnings you acknowledged.

## Using it

### Review network changes

Edits on the Interfaces, Routes, Dynamic routing, DNS and Firewall sections collect in one draft. **Review and apply** opens **Review network changes**:

- **Fix these first** lists problems. Apply stays disabled until they are fixed.
- **Check before applying** lists risks to your session. Tick to acknowledge them.
- The files that will change, with their differences.
- **Revert unless confirmed within**: 1, 2, 3, 5 or 10 minutes. The default is 3 minutes.

The risks it checks:

| Warning | What it means |
|---|---|
| You are connected to an address this change removes | Your browser will lose the page. Open the UI on the new address and confirm there, in time |
| No route back to your browser after the change | Replies to your browser won't find their way |
| Your browser's address is not in the management sources | The firewall will block the page |
| Another firewall tool is active | ufw or firewalld also filters packets; disable it |
| A service listens on an address this change removes | That service stops working until its address is changed |
| An interface will no longer be configured | It goes down at the next restart |

With dynamic routing, the review also shows the routing impact of the change; see [Dynamic routing](/docs/network/dynamic-routing#one-change-one-review-one-rollback).

### Keep these network settings?

After **Apply**, a dialog shows the change summary, a countdown, the state of each interface, any interfaces that failed to configure, and anything systemd-networkd reported. Check that what you need still works: the page itself and, if you can, the routing neighbours and a client on each service network. Then:

- **Keep the new settings** commits it.
- **Revert now** rolls it back immediately.
- Doing nothing rolls it back at the deadline.

If the page stops responding, wait for the deadline. The host restores the old settings by itself, and the page comes back.

### History

**History**, top right of the Network page, lists every kept version of the network settings: when, who, a summary and what changed, with **Roll back to this version** (a rollback is checked and confirmed like any change). Every attempt, reverted and failed ones included, is also a **network.apply** job on the [Jobs](/jobs) page, with each step's output, and an entry in the audit log.

### After restoring a backup

A full backup restored onto a host never changes the network by itself, because the backup's settings could cut the host off. When they differ from the host's, the Network page shows **A restored backup's network settings are waiting**: **Load into the editor** puts them in the draft for the normal review and confirmation, and **Dismiss** drops them. See [Backup and restore](/docs/operations/backup-and-restore).

### The API

Clients of the API apply a change and confirm it with separate calls ([applyNetwork](/docs/api/applyNetwork), then [confirmNetwork](/docs/api/confirmNetwork) or [revertNetwork](/docs/api/revertNetwork)); the timeout can be 30 to 900 seconds (180 by default). [previewNetwork](/docs/api/previewNetwork) returns the review (problems, warnings and file changes) without applying anything.

## Best practices

- **Change one thing at a time.** A small change is easy to judge in the confirm window and easy to roll back.
- **Pick a longer window for risky changes**, such as moving the management address, so you have time to reconnect on the new address.
- **Test more than the page.** The page proves management works; the routing neighbours coming up and a client reaching the service addresses prove the rest.
- **Have console access** (IPMI, a hypervisor console) for the first network changes on a new host. The rollback protects you from your own changes, not from a switch port that was moved at the same time.
- **Don't edit the networkd files by hand.** EasyDNS owns `/etc/systemd/network/05-easydns-*` and overwrites them on the next change.

## Common mistakes

| Mistake | Effect |
|---|---|
| Closing the browser after Apply, without keeping the change | The change is reverted at the deadline |
| Confirming after checking only the page | Management works, but a service network or a routing neighbour may not; you must make another change to fix it |
| Using the window to reconfigure the switch as well | If the switch change breaks the path, the host rolls back but the switch doesn't |

## See also

- [Interfaces and addresses](/docs/network/interfaces-and-addresses)
- [Firewall](/docs/network/firewall)
- [Routing](/docs/network/routing): routing changes use the same transaction
- [Configuration and deploy](/docs/operations/configuration-and-deploy): how component configuration is applied and rolled back
