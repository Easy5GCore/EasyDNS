---
title: Deployments and rollback
summary: How a DNS change goes from the shared draft through review and BIND's checks to a verified deployment, what happens when it fails, what named serves now, and rolling back to an earlier version.
order: 4
routes: [/deployments]
tags: [deploy, deployment, review, preview, draft, pending changes, named-checkconf, named-checkzone, staged copy, rndc reload, rndc reconfig, serial, diff, keys.conf, hand edits, merge, conflict, overwrite, expect, stale, verify, restore, last known-good, status, zonestatus, history, rollback, version, dns.read, dns.write, dns.deploy]
---

**Deployments** (under DNS in the sidebar) is where every DNS change goes live. The Zones, DNS server and DNSSEC pages and the setup wizard only edit the DNS draft; their **Review & deploy** saves it and opens this page's Review section. Here you see exactly what deploying writes and reloads, BIND checks it, and a job installs it, verifies that named serves it, and puts the previous files back if it doesn't.

## How a change reaches BIND

1. **Draft.** The pages edit one structured DNS plan. **Save draft** stores it in EasyDNS's database and checks it, but changes nothing on the host.
2. **Review.** EasyDNS renders every file from the saved draft, compares them with the files on the host, and lists the changed zones, records, serials, listeners and files, and how named will take the change.
3. **Check.** The agent copies the whole configuration into a staging directory with the new files laid over it and runs BIND's own `named-checkconf -z` and `named-checkzone` there. A configuration BIND refuses is never written.
4. **Deploy.** A job checks again, writes the files (keeping the previous ones), reloads named, and verifies that every changed zone answers its new serial.
5. **Restore on failure.** If verification fails, the previous files come back and named reloads them.
6. **History.** Each verified deployment is a version: the **last known-good** configuration, and a point you can roll back to.

## The draft

There is **one DNS draft, shared by every page and every user**. Each page works on its own copy of it in the browser and shows the bottom bar:

| Item | Meaning |
|---|---|
| **deployed** / **not deployed** | Whether any DNS configuration has been deployed on this host. |
| **saved, not deployed** | The saved draft differs from what is in force. |
| **unsaved changes** | This page has edits not yet saved. |
| **read-only** | Your account lacks `dns.write`. |
| **Discard** | Drops this page's unsaved edits and reloads the saved draft. |
| **Save draft** | Saves this page's copy as the draft. |
| **Review & deploy** | Saves, then opens [Review](/deployments?tab=review). |

- A draft with problems can be saved: they show on the pages and here, and errors stop a deployment.
- If someone saved the draft after your page read it (another page, another user, the API), **Save draft** is refused with "The draft changed since this page read it". **Load the draft again** shows their changes and drops your page's edits. Pages without unsaved edits pick up a newer draft by themselves.
- Creating, rotating and deleting a TSIG key change the saved draft at once (see [TSIG keys](/docs/dns/dns-server#tsig-keys)).
- Leaving a page with unsaved edits asks first.
- Until a draft is saved, the draft is the plan in force (or, before the first deployment, the fresh defaults: a resolver on `127.0.0.1` and `::1` for this host).

> [!WARNING]
> Don't save the draft while a deployment runs. The deployment ends by making the deployed plan the draft, so edits saved in the meantime are replaced.

## The page

Four sections, in the address as `/deployments?tab=pending|review|deploy|status`; **History** at the top right; and a bottom bar with the draft's state and **Review & deploy**. While a deployment runs, a note on every section links to it.

## Pending changes

What the saved draft changes compared with the plan in force, by part of the plan:

- the heading: "The saved draft differs from what is deployed in N places", "The saved draft is in force", or, before the first deployment, "Nothing is deployed yet" (with **Open the DNS setup** when no draft has been saved);
- the saved draft's problems, each with a **Fix in …** link;
- **Zones** added, removed or changed (with the number of record sets added and changed, and "settings change");
- **Server settings** that change (Listeners, Recursion & forwarders, Who may query, Zone transfers, Notify, Also notify, ACLs, Logging, Statistics channel, Other options, Other statements);
- **TSIG keys** added, removed or changed (the algorithm only; a new secret doesn't show here, only in Review as `keys.conf` changing);
- **Views** and **DNSSEC policies**;
- **Deployments**: the last deployment and the last known-good one, with their job.

**Review** goes on to the next section.

## Review

Review renders the saved draft and runs BIND's checks each time you open it ("Rendering the configuration, reading the files on the host and running BIND's checks on a staged copy…"). Nothing is written. The setup wizard's Review step is the same view.

### Problems

**A problem stops the deployment** (errors), **Worth checking** (warnings, which don't stop it), or **BIND accepts the draft**: "The checks pass on a staged copy of the whole configuration." Problems are EasyDNS's own checks of the plan plus BIND's findings (`named-checkconf: …`, `named-checkzone: …`), each with a **Fix in …** link.

### BIND's checks

The commands run on the staged copy, with the result (**passed** or **failed**) and the time they took: `named-checkconf -z /etc/bind/named.conf` (the whole configuration and every zone it loads) and `named-checkzone <zone> <file>` for each zone file that changes. Hover over each word of a command for what it does. **Re-check** runs them again. When the draft has errors of its own, the checks don't run.

### How named takes it

Whether named is running, and the reload this deployment needs. One plan applies to the whole deployment:

| Reload | When | What runs |
|---|---|---|
| **start named** | named isn't running (the first deployment) | named is enabled and started with the new configuration. |
| **full reload** | the options, `keys.conf`, `policies.conf` or the root hints change | `rndc reload` |
| **reconfigure** | zones are added or removed (`named.conf.local` changes), or a file is removed | `rndc reconfig`, then `rndc reload <zone>` for each changed zone |
| **reload changed zones** | only zone files change | `rndc reload <zone>` for each |
| **nothing to reload** | nothing changes | |

Zones that take dynamic updates are frozen while their files are replaced and thawed afterwards. A reload keeps answering queries.

### Listeners

The addresses named starts, stops or changes answering on: address, port, **added**, **removed** or **role changes**, the role before → after, and the service address. "No listener changes" when none do.

### Zones and record changes

Each zone with its type, **new zone**, **changed**, **unchanged** or **removed**, "settings change" when its zone statement changes, its views, and a summary ("2 added · 1 changed"). Open a zone for its record sets: owner, type, **added**, **changed** or **removed**, before and after, TTL (before → after), and the origin: **Admin**, **Generated** or **Imported**, **pinned**, the scope and views, the source and rule, and the reason sync gave. Records are compared with the plan in force, ignoring the order of records in a set.

**Serials** lists each changed zone file's serial, deployed → becomes ("new zone file" for a new one). EasyDNS hashes each zone file without its serial: when nothing changed since the last verified deployment, the serial stays. Otherwise it becomes today's `YYYYMMDD01`, or the previous serial plus one if that is higher. "Previous" is the highest serial any deployment attempt wrote for that file, failed ones included, so a serial never goes backwards.

### Files

Every file the deployment writes, **new**, **changed**, **unchanged** or **removed** (zone files the new configuration no longer has), with the lines added and removed. Click a file to compare the file on the host now (left) with what the deployment writes (right). The rendered files are:

| File | Holds |
|---|---|
| `/etc/bind/named.conf.options` | The options block, ACLs, logging, statistics channel, top-level statements |
| `/etc/bind/easydns/keys.conf` | TSIG keys, with their secrets (root:bind, 0640) |
| `/etc/bind/easydns/policies.conf` | DNSSEC policies |
| `/etc/bind/named.conf.local` | Views and zone statements |
| `/etc/bind/named.conf.root-hints` | Ubuntu's root hints, or a comment when the plan has views |
| `/var/lib/bind/easydns/zones/db.<zone>[.<view>]` | Each primary zone's records (`db.root` for `.`) |

`keys.conf` shows with a lock and a **secret** badge, and only whether it changes: its content is never read back, shown or diffed (a new secret shows as **changed**). `named.conf` stays Ubuntu's own.

### Hand edits

The `/etc/bind` files can also be edited by hand (over SSH, or in Advanced mode on [DNS (BIND)](/config/dns)). EasyDNS compares each file on the host with what the last deployment wrote and with the new rendering:

| Badge | Meaning |
|---|---|
| **your edits kept** | The rendering didn't change this file, so the file on the host is left as it is. |
| **your edits merged** | Your edits and the new rendering touch different lines: both are kept (a three-way merge). Comments that couldn't be placed are noted. |
| **conflicts with your edits** | Both changed the same lines (listed). This is an error and stops the deployment until you fix the file or choose **Replace my edits**. |
| **replaces your edits** | You chose **Replace my edits** for this file; **Keep my edits** takes it back. |

Nothing is overwritten unless you choose it, and only conflicting files offer **Replace my edits**. The first deployment has nothing to merge with: its rendering replaces the files. Zone files are never merged: a zone file that changed since the last deployment (a hand edit, or named writing a zone that takes dynamic updates) is marked **changed outside EasyDNS** and replaced. Edit records in EasyDNS.

### Deploying from Review

**Deploy** (or **Nothing to deploy** when named already runs exactly this draft) is off, with the reason beside it, when you lack `dns.deploy`, a deployment is running, no draft has been saved, or the draft has errors. Its confirmation says how many files it writes and the reload, then: "BIND checks the set again first. Then named is verified serving every changed zone's new serial on each listener; if it doesn't, the previous files are put back and named reloads them."

**A stale review is never deployed.** Review carries a fingerprint (`expect`) of everything it showed: the draft, the plan in force, the TSIG secrets, the files on the host, named's state and the serials. Deploy renders and checks everything again and compares; if anything changed in between (another user saved, a file was edited, named stopped, a key was rotated, or a new day changed a serial), nothing is deployed: "The configuration changed since this preview", and the review refreshes so you can read it again. Other refusals: "Deployment refused: the draft has errors" (nothing written), "A deployment is running" (**Follow the running deployment**; only one runs at a time), and "The DNS service isn't running" (the API's deployment service is not available).

## Deploy

The job of the deployment, live: its status and progress, **Job N: full log**, the steps, and the live log. The section follows `?job=`, else the running deployment, else the last one.

| Step | What it does |
|---|---|
| **Check the configuration with BIND** | Records the attempt, logs what happens to hand edits, and runs `named-checkconf -z` and `named-checkzone` on a staged copy once more. If BIND refuses, nothing is written. |
| **Install the files and reload named** | Writes the files atomically, keeping the replaced ones, then reloads named as planned (or enables and starts it the first time). |
| **Verify named serves the changed zones** | See below. |
| **Save the deployed plan** | The plan becomes the one in force (and the draft). |
| **Record the deployed version** | Adds the version to the history: the new last known-good configuration. |
| **Refresh the firewall** | Opens the DNS listeners' ports when EasyDNS manages the firewall. Never fails the deployment. |

**Verification** retries for up to 30 seconds. named must be active; each changed zone must be loaded at its new serial (`rndc zonestatus`; a signed zone may serve a higher one); and, for zones outside views, a non-recursive SOA query (`dig +norec`) to every listener must come back `NOERROR` with `aa` and the new serial. With no changed zone, named being active is enough.

**Automatic restore.** If verification or a later step fails, the agent puts back the files the deployment replaced or removed, deletes the ones it created, reloads named and verifies the previous zones on the previous listeners. After a failed first deployment, named is stopped and disabled again. The restore puts back exactly what was on disk before, hand edits included.

The job ends **succeeded**; **failed** (BIND refused at the first step; nothing was done); **rolled back** (the deployment was undone and the previous configuration is in force; the deployment shows as **failed and restored**); or **partially rolled back** (the restore itself failed: look at named now). Then the card **What runs now** shows named and every zone as read after the deployment. After a failure, **Back to review**; after success, **Status** and **Zones**.

The job log records paths and steps, never file content. The deployment's actions are in the [audit log](/audit) (`dns.deploy`).

## Status

What named serves now, read every 10 seconds.

**named**: its systemd state (active, reloading, inactive, failed…), the process state, whether it starts at boot, since when, and when the configuration in force was deployed (plus "The saved draft differs from it" when it does).

**Zones served**: each zone file of the last known-good deployment (primary zones, and redirect zones held here; secondary, forward and stub zones have no file here), with its view, the serial deployed, the serial named serves (from `rndc zonestatus`), the state and when it was last loaded:

| State | Meaning |
|---|---|
| **in sync** | named serves the deployed serial. |
| **ahead** | named serves a higher serial: DNSSEC signing or dynamic updates changed the zone since. Expected for signed zones. |
| **behind** | named serves an older serial than was deployed. |
| **not loaded** / **error** | named doesn't serve the zone; the error shows under it. |
| **not served** | The zone isn't in named's view of things at all. |

**Last deployment** (the latest attempt, whatever its outcome) and **Last known-good** (the latest verified deployment, what a failed deployment returns to): job, outcome, source (deployment or rollback), version, who and when, any error, and the files (SHA-256) and zones (serial, hash) it wrote. `keys.conf` is recorded without its hash.

The **DNS server** card on the [Overview](/) and [Health](/health) summarises the same: named, zones served, the last deployment and the draft.

## History and rollback

**History**, at the top right of every DNS page, opens **History: DNS configuration**: one version per verified deployment or rollback, newest first. Each has its number, its source (**DNS deploy** or **Rollback**), **current** on the newest, the time, who, and a summary ("3 zones (…); 2 listeners, recursion off; 1 TSIG keys"). EasyDNS keeps the newest 100 versions. A zone's own History section shows what each version changed in that zone.

Pick a version to see its job and compare it: **What it changed** (with the version before it) or **Compared with now** (with the plan in force). TSIG secret references show as «redacted»; versions hold no secrets.

**Roll back to this version** (needs `dns.deploy`) previews the rollback with the same rendering, merge and BIND checks as Review, and shows what changes, the serials and reload, the checks, and the files. Then:

- If the saved draft has changes that aren't deployed, choose **Keep the draft as it is (deploy it later)** or **Replace the draft with the version's settings**; there is no default.
- Write a **reason**; it goes into the audit log.
- **Roll back** runs a deployment of that version, with the same checks, job, verification and automatic restore (job title "Roll the DNS configuration back to version N"). It is recorded as a new version, so a rollback can itself be rolled back.

A rollback can't run while another deployment runs, when the version fails today's checks, when a hand edit conflicts (a rollback has no **Replace my edits**: fix the file or deploy normally), or when it needs a TSIG secret that has since been deleted. If anything changed between its preview and **Roll back**, it is refused and you review it again.

## Permissions

| Permission | Allows |
|---|---|
| `dns.read` | Every DNS page, Review (with Deploy off), Status, and the history with its comparisons. Every other DNS permission needs it too. |
| `dns.write` | Saving and discarding the draft, every edit on the DNS pages, and the TSIG keys. |
| `dns.deploy` | **Deploy**, and rolling back. |

The built-in `admin` and `operator` roles have all three; `viewer` has `dns.read`. A user with `dns.deploy` but not `dns.write` deploys from this page: the other pages' bars are read-only for them. See [Users, roles and tokens](/docs/operations/users-roles-and-tokens).

## Best practices

- Read Review's Zones and Files before every deployment, not just the problems.
- Deploy small changes, one purpose at a time: the history and rollback stay readable.
- After a deployment, check a changed record with [Lookup](/lookup) (`+norec`, from a listener): the answer should carry `aa` and the new data.
- Make DNS changes in EasyDNS rather than by hand: hand edits skip the plan, and zone file edits are replaced at the next deployment.

## Common mistakes

| Mistake | Effect |
|---|---|
| Expecting **Save draft** to change BIND | It doesn't; only a deployment does. |
| Two people saving the draft at once | The second save is refused; they load the draft again and redo their edits. |
| Editing a zone file by hand | The next deployment replaces it (**changed outside EasyDNS**). |
| Deploying the day after reviewing | The serial changes with the date: the review is stale and refreshes. Read it again and deploy. |
| Treating **ahead** as an error | A signed zone or one taking dynamic updates serves a higher serial than was deployed. |

## API

| Call | Permission | Does |
|---|---|---|
| `GET /api/v1/dns/plan` | `dns.read` | The saved draft with its problems and an `ETag`. |
| `PUT /api/v1/dns/plan` | `dns.write` | Saves the draft; send `If-Match` with the ETag to be refused (412) when it changed. |
| `POST /api/v1/dns/plan/preview` | `dns.read` | The review, with `expect`; `overwrite` lists the files whose hand edits to replace. |
| `POST /api/v1/dns/plan/deploy` | `dns.deploy` | Starts the deployment job; needs the preview's `expect` (409 `dns.stale` when anything changed, `dns.plan_errors`, `dns.busy`). |
| `GET /api/v1/dns/status` | `dns.read` | named, the zones served, the last deployment and the last known-good. |
| `GET /api/v1/history/dns`, `…/versions/{id}` | `dns.read` | The versions and one version. |
| `POST /api/v1/history/dns/versions/{id}/preview`, `…/rollback` | `dns.deploy` | Preview and run a rollback (`expect`, `reason`, `draft`: `keep` or `replace`). |

See the [API reference](/docs/api).

## See also

- [Zones and records](/docs/dns/zones-and-records)
- [DNS server](/docs/dns/dns-server)
- [DNSSEC](/docs/dns/dnssec)
- [Lookup](/docs/dns/lookup): check the result
- [Configuration and deploy](/docs/operations/configuration-and-deploy): the component pages and hand edits in Advanced mode
- [Audit log](/docs/operations/audit)
