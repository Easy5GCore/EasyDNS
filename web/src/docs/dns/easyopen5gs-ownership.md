---
title: Managed by EasyOpen5GS
summary: Giving this server to an EasyOpen5GS core with an owner code, what the core then does, what stays yours, the owner code's states, and releasing the ownership (from the core, or easydnsctl in an emergency).
order: 9
routes: [/integrations, /setup]
tags: [owner, ownership, owned, managed, managed by EasyOpen5GS, owner code, edns-owner1, claim, release, easydnsctl owner release, owner token, easyopen5gs-owner, owner role, owner.managed, standalone, EasyOpen5GS, core, HA pair, network, ha, sources, handover, waiting, contacted, expired, burnt, used, fingerprint]
---

An EasyDNS server can belong to an **EasyOpen5GS core**. The core then sets it up and runs it: its
network, the EasyDNS high-availability pair, its link to the core, the deployments of the core's DNS and
the handover of the core's own DNS to EasyDNS. You paste one code per EasyDNS node into the core; the core
does everything else over the EasyDNS API.

- A standalone core owns one EasyDNS server.
- A core HA pair owns an EasyDNS HA pair: you paste node A's code and node B's code.

## Two ways to start

A fresh server's first page asks what it is for:

- `managed`, **Managed by EasyOpen5GS**: you still create the administrator account (so someone can sign in
  and look), then the page shows this node's owner code. Paste it into the core.
- `standalone`, **Standalone DNS server**: you set the server up yourself with the DNS setup wizard. You
  can pair cores as sources later, or give the server to a core later from **Integrations → Appliances**.

## The owner code

The code is one string that starts with `edns-owner1:`. It holds this node's management address and port,
the fingerprint of its HTTPS certificate and a one-time secret. The core connects to the address and
accepts only the certificate with that fingerprint; the secret never crosses the network (the core proves
it knows it).

- It works **once** and for **one hour**. Five wrong attempts burn it. A new code replaces the old one, and
  **Revoke** ends it at once.
- It is shown **once**, when it is made. If you lose it, make a new one.
- Its address is the one your browser reached this server on. If the core reaches the server on another
  address, give that address when you make the code.
- Making a code needs the `users.manage` permission: whoever holds it can give the server away.

The code's states:

| State | Meaning |
|---|---|
| `waiting` | Open: paste it into the core. |
| `contacted` | A core proved the code and may claim the node now. |
| `expired` | Older than an hour: make a new one. |
| `burnt` | Five wrong attempts burnt it: make a new one. |
| `used` | A core claimed the node with it. |

## While a core owns the server

The top bar says **Managed by EasyOpen5GS <name>**, and **Integrations → Appliances** shows the owner: its
nodes, the addresses it calls from, when it claimed the server, and its service account
`easyopen5gs-owner` with the token's prefix (never the token).

The core alone changes these areas. Their pages are read-only here, and the API answers anyone else,
administrators included, with 409 `owner.managed`:

| Area | What |
|---|---|
| `network` | Interfaces and addresses, routes, the transit link and OSPF, the node loopback, ha0 and the floating addresses. |
| `ha` | Forming, switching over and dissolving the EasyDNS HA pair. |
| `sources` | Pairing and unpairing appliances, their link tokens and policies, approving held telecom changes, resolving conflicts. |
| `handover` | Moving the core's local DNS to EasyDNS. |

What stays yours: your own zones and records, the DNS server settings, deployments of your changes, users
and roles, backups, logs and every page's read view. Sync now on an appliance works too.

The core's service account has the built-in `owner` role. Its token works only from the core's addresses,
and you can't change, disable or revoke it here while the core owns the server.

## An EasyDNS HA pair

When the core forms the pair, node B takes node A's database: both nodes then show the same owner, and the
core keeps node A's token for the pair. Node B's own token stops working; the core knows to expect it.

## Opening it from EasyManager

EasyManager's console shows this server's pages inside its own. The core signs you in with its owner token, so
no password is shared: the session is yours (your name and role from EasyManager), with that role's full rights
here, including the changes the core owns. Every change it makes is audited as
`<you> via EasyOpen5GS owner (EasyManager)`. It can't change the ownership itself or touch the core's own service account. In the
console the sidebar and top bar are EasyManager's; the pages are the ones you see here.

## Releasing the server

Releasing ends the ownership and keeps **every** setting: the network, the HA pair, the paired appliances
and the zones stay as they are, and you manage the server yourself again.

- **From the core** (the normal way): the core releases the server with its token.
- **In an emergency** (the core is gone): as root on the server, `easydnsctl owner status` shows the owner
  and `easydnsctl owner release` ends the ownership after you type the owner's name. It is in the audit
  log. The core is not told: release the server there too, or it keeps trying with a token that no longer
  works.

To give the server to a core again, make a new owner code.

## Audit

Every code made and revoked, every claim (and every refused attempt), every owner update, token rotation
and release is in the audit log (`owner.code_create`, `owner.code_revoke`, `owner.claim`, `owner.update`,
`owner.token_rotate`, `owner.release`).
