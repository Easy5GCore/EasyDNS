---
title: Configuration and deploy
summary: How BIND's, Chrony's, Prometheus's and Grafana's files are edited, reviewed, validated and applied, what drafts and conflicts are, Advanced mode, and version history with rollback.
order: 1
routes: [/config, /config/$component, /jobs, /jobs/$id]
tags: [configuration, draft, review, apply, deploy, validation, named-checkconf, chronyd, promtool, BIND, named, chrony, Prometheus, Grafana, diff, conflict, merge, rebase, drift, outside edit, Advanced mode, Monaco, revision, version, history, rollback, secret placeholder, config.apply, config.rollback, job]
---

Every file EasyDNS manages can be seen and changed in the GUI, either as individual settings or as the file itself. Changes never go live directly: they collect in a draft, are reviewed and validated by the software's own checker, and are applied by a job that restores the previous files if the service doesn't come up healthy.

![Configuration lifecycle](img/operations-config-lifecycle.svg "Draft, review and apply, the apply job, outside edits, and revision history")

## Concepts

**Draft, then apply.** Nothing you type changes a running service. You build a draft, review exactly what will change, let the component's checker validate it, then apply it. This is the same discipline as a change ticket, built into the tool. For BIND it means that a configuration `named-checkconf -z` rejects never reaches `named`.

**The live files are the truth.** EasyDNS doesn't keep a private model of these files that it renders over them: it reads and edits the files on disk. A change made over SSH shows up in the GUI, and a change made in the GUI is an ordinary edit you can read in the file.

> [!IMPORTANT]
> BIND is the exception: its DNS configuration is made on the DNS pages ([Zones](/zones), [DNS server](/server), [DNSSEC](/dnssec)) as one DNS plan, and deployed from [Deployments](/deployments), not applied here. The plan renders `named.conf.options`, `named.conf.local`, `named.conf.root-hints`, `easydns/keys.conf`, `easydns/policies.conf` and the zone files under `/var/lib/bind/easydns/zones`. An edit to one of those `/etc/bind` files on the DNS (BIND) page or over SSH is a hand edit: the next DNS deployment keeps it, merges it, or stops on a conflict you resolve in Review. The plan's zone files are replaced at every deployment. See [Deployments and rollback](/docs/dns/deployments-and-rollback#hand-edits).

**Every version is kept.** EasyDNS records every version of every file it manages. Edits made outside EasyDNS (with an editor over SSH, or by a package upgrade) are detected and recorded too, never silently overwritten or reverted. Any recorded version can be put back in one step.

## How EasyDNS does it

### Components

A *component* is one program (or a few that belong together), its configuration files and its systemd units.

| Component | Files | Applied by | Checked with |
|---|---|---|---|
| DNS (BIND), `dns` | Everything under `/etc/bind`: `named.conf`, `named.conf.options`, `named.conf.local`, `named.conf.default-zones`, the zone files, `rndc.key` and the other files there (most rendered from the DNS plan, see above) | Reload of `named.service` | `named-checkconf -z named.conf`: the whole configuration and every zone it loads |
| Chrony, `chrony` | `/etc/chrony/chrony.conf`, `conf.d/*.conf`, `sources.d/*.sources` | Restart of `chrony.service` | `chronyd -p` on the whole configuration; the files of the Chrony page's **Time** view (`easydns.conf`, `easydns.sources`) also keep to the directives that view writes |
| Prometheus, `prometheus` | `/etc/prometheus/prometheus.yml`, `/etc/default/prometheus`, `/etc/default/prometheus-node-exporter`, `/etc/default/prometheus-bind-exporter` | Restart of the node exporter, the BIND exporter and `prometheus.service`, in that order | `promtool check config prometheus.yml` |
| Grafana, `grafana` | `/etc/grafana/grafana.ini` | Restart of `grafana-server.service` | None |

The Configuration page ([/config](/config)) shows a card per component with its directory or files, the file count and badges for **unapplied draft**, **changed outside EasyDNS**, **applying** and **not provisioned** (no files on this host yet). In the sidebar, **Components** lists them in two groups, **DNS** (DNS (BIND)) and **Platform** (Chrony, Prometheus, Grafana); a dot marks a component with unapplied changes or one being applied. [Components](/docs/operations/components) explains the component pages themselves.

### The draft

Each component has **one draft, shared by all users**, stored in the EasyDNS database. Settings edits and Advanced edits change the same draft, so two administrators working on the same component see each other's changes. **Discard draft** throws it away after a confirmation; the live files are not touched.

### Review & apply

**Review & apply · N files** opens **Review changes**. It:

1. **runs the validator** on the live files with the draft laid over them. "Validation passed" shows the command and how long it took. "Validation failed — this change can't be applied" lists the problems as `file:line` links that open the line in Advanced mode. Grafana has no checker: "No native validator for this component";
2. **shows the impact**: which units restart or reload, with what that means ("BIND reloads its configuration and zones; queries continue to be answered."), or "No service restart needed";
3. **shows a diff** of every file, live on the left and draft on the right, with badges for **new file**, **deleted**, **merged onto a changed file** and **needs an answer**;
4. **lists conflicts**, if a line you changed was also changed outside EasyDNS (see [Conflicts and outside edits](#conflicts-and-outside-edits));
5. **asks for a reason** ("Reason for this change (recorded in the audit log)"), optional but recommended;
6. **applies** with a button that says what will happen: **Apply & restart**, **Apply & reload** or **Apply**.

### The apply job

Applying runs a job (kind `config.apply`) you can follow on the [Jobs](/jobs) page:

1. Check that the live files are unchanged
2. Snapshot the current configuration
3. Write the new files
4. Reload systemd unit definitions (only if unit files changed)
5. Restart or reload the units. A reload of a unit that isn't running becomes a start
6. Verify the services are healthy: every unit active, with no unexpected restarts, over about 10 seconds
7. Record the new revision

If any step fails, the previous files are restored and the services restarted with them. The job ends as **succeeded**, **failed**, **rolled back** or **partial** (the restore itself hit a problem), with the full log and the file diffs on its job page. Only one apply per component runs at a time ("an apply is already running for this component").

### Conflicts and outside edits

Your hand edits are respected: EasyDNS never writes back the old content of a file that was changed outside your draft.

**A file changed after you started editing.** When the live file changes under an unapplied draft (a hand edit in a terminal, a package upgrade, a rollback), the draft follows it. EasyDNS compares three versions, line by line: the file your draft started from (taken from the revision history), your draft, and the live file. A line only one side changed takes that side's version. So a draft that changes `recursion` in `named.conf.options` merges cleanly with a hand edit of the `allow-query` line below it. The draft is saved with the new live file as its base, and the file page shows "This file was changed outside EasyDNS after you started editing; your edits were merged onto it." with a link to the history. Nothing needs confirming.

**A real conflict** is a line that both your draft and the live file changed, differently. The draft is then left as it was, the file page says so, and Review lists each such place with two choices:

- **Keep the live line** (the default) keeps the hand edit.
- **Use my edit** replaces the hand edit with your line. It is never chosen for you.

Review shows the result of your choices, and Apply stays disabled until every conflict has an answer (through the API: `resolutions` on [`POST /config/components/{component}/review/resolved`](/docs/api/reviewDraftResolved) and [`/apply`](/docs/api/applyDraft); the old `force` field is ignored). **Rebase** on the file page tries the merge again, and **Discard** drops your edits to that file. If the version the draft started from is no longer in the history, the whole file is one conflict: keep the live file (drop the draft) or use the draft.

**Outside edits are recorded.** EasyDNS checks the managed files every 20 seconds. An outside change is recorded as a revision marked "Changed outside EasyDNS", raises a notice ("A managed file changed outside EasyDNS"), is written to the audit log (`config.external_change`), and the file shows "This file was changed outside EasyDNS. The change is being recorded as a revision; EasyDNS never reverts it automatically."

## The Settings view

The default view of a component file lists its settings and, where the settings catalog covers the software, every setting it supports, not only those in the file. BIND, Chrony, Prometheus, its two exporters and Grafana all have a catalog, generated from each project's own documentation.

- **Search** settings and their documentation. Filter by **All settings**, **Set in this file**, **Not set**, **Changed from default** or **Changed in draft**.
- Each row shows the value, or "not set" with the default. Badges mark **new**, **off** and **restart** (applying this draft restarts the service).
- The info button (**Show help**) opens a panel with the description, an example, type, default, allowed values, unit, what happens on apply (**Service restarts**, **Service reloads** or **No restart**), other names for the setting, and its source. **Open the upstream documentation** links to the project's own docs, and the line number jumps to the setting in Advanced mode.
- In YAML, INI and `/etc/default` files, the **Add…** buttons add keys, sections and variables the catalog doesn't list.
- A save from the Settings view never replaces a block or a list with a single value and never removes keys it didn't show; such an edit is refused with a message.

Files without a settings form (BIND's zone files and key files, for example) open in Advanced mode. [Components](/docs/operations/components) describes every part of the view.

## Advanced mode

**Advanced** opens the file itself in a full code editor (Monaco), with syntax highlighting and, for BIND, Chrony and `prometheus.yml`, completion and checks from the catalog. Every managed file can be edited, up to 4 MiB.

- Editing needs the `config.advanced` permission; without it the editor is read-only.
- **Save to draft** (or Ctrl/Cmd+S) saves to the same draft. **Revert edits** drops unsaved changes. Switching back to Settings saves first.
- The same review, validation and apply follow. `named-checkconf -z` checks the syntax of the configuration and loads every zone it names, so a typo in a zone file is caught before apply. It doesn't start `named`: a listen address the host doesn't have, for example, is only found at the reload, and the apply job's health check then restores the previous files. Grafana has no offline checker, so look at the service right after applying.

### Secrets in configuration

Passwords and keys never appear in the files you see. They show as placeholders such as `«secret:dns.rndc.secret»` (the `secret` of `/etc/bind/rndc.key`), both on screen and in every stored revision; the real value is substituted only when the file is written to disk. BIND's `secret` statements (TSIG and rndc keys) are always treated as secrets, wherever they appear under `/etc/bind`. A secret field has a **secret** badge and a **Change** button (needs `config.advanced`). See [Secret rotation and history masking](/docs/operations/secret-rotation).

## Version history and rollback

Every apply, outside edit and rollback is recorded, and the history is never rewritten. **History** on a component page has two tabs:

- **Component versions**: each version of the whole component (all its files together) with its author, reason, time, which files changed, and its source: **GUI edit**, **Rollback**, **Changed outside EasyDNS**, **First seen** or **Package upgrade**. The live one is marked **current**.
- **The file tab** (named after the selected file): the revisions of that file, each marked with its source, and a diff against the live file.

### One-click rollback

**Roll back the component to this version** (or **Roll back to this version** on a file revision) opens a rollback dialog that:

1. compares the live files with that version, file by file, and says which already match it and which weren't recorded then (those are left as they are);
2. runs the validator on the old version and shows what restarts or reloads;
3. if the draft has unapplied edits to the same files, asks whether to **Discard those edits** or **Keep them in the draft**; draft edits to other files are not affected;
4. if a live file was changed outside EasyDNS since, warns that the change would be overwritten and asks you to confirm;
5. asks for a reason ("Reason for the rollback (recorded in the audit log)") and rolls back.

The rollback runs as a job (kind `config.rollback`) with the same health check and automatic restore on failure as an apply. It is recorded as a **new version** and in the audit log (`config.rollback`). If something blocks it, the dialog says "This rollback can't run" and why.

To roll back only part of a change, or edit an old version first, use **Open in draft** on a file revision instead, then review and apply as usual.

### Settings history

Settings that aren't files keep their own versions, under [`/history/{kind}`](/docs/api/listHistory) in the API: `network` (the Network page's **History**), `logship` (**History** on the Logs page's **Shipping** section), `auth` (**Sign-in policy history** on the Users page) and `dns` (the DNS plan's versions; empty until one is deployed). Putting a version back is recorded in the audit log as `<kind>.rollback`.

> [!TIP]
> A component rollback restores files, not data. Users, the secret store and host networking are not part of component versions; the network has its own [confirm-or-revert](/docs/network/changes-and-rollback).

## Permissions

| Permission | Allows |
|---|---|
| `config.read` | Viewing configuration, drafts, history and diffs |
| `config.write` | Editing settings, review, apply, discard, rebase, **Open in draft**, rollback |
| `config.advanced` | Advanced mode and changing secrets |
| `jobs.read` | The Jobs page and each job's log |

See [Users, roles and API tokens](/docs/operations/users-roles-and-tokens).

## Best practices

- **Always write a reason.** It is the first thing you will want when reading the audit log months later.
- **Read the impact line before applying.** A BIND reload keeps answering; a Chrony restart re-synchronises the clock; a Prometheus or Grafana restart only leaves a gap in the dashboards.
- **Don't edit managed files over SSH.** It works, and EasyDNS records and merges it, but the change skips review and validation. Make it in Advanced mode instead.
- **Keep drafts short-lived.** A shared draft left open collects other people's edits and conflicts with outside changes.
- **After every BIND apply, test**: query the server (`dig @192.0.2.53 example.net SOA`), and check [Health](/health) and the DNS (BIND) source on [Logs](/logs).

## Common mistakes

| Mistake | Effect |
|---|---|
| Two people editing the same component | They share one draft; review shows both sets of changes |
| Answering a conflict without reading the diff | **Use my edit** replaces the outside change (it stays in the history) |
| Editing a zone file without raising its SOA serial | BIND loads the new data, but secondaries keep their copy: they transfer a zone only when its serial goes up |
| Changing the `controls` statement or `rndc.key` so that `rndc` can't reach `named` | `named-checkconf` accepts it, but the reload (which goes through `rndc`) fails; the job restores the previous files |
| A `grafana.ini` value Grafana refuses | Not caught before apply; Grafana fails to start, the health check fails and the previous file is restored. Grafana's log says why |

## See also

- [Components](/docs/operations/components): the component pages, the Settings view and Advanced mode in detail
- [Deployments and rollback](/docs/dns/deployments-and-rollback): how the DNS plan reaches BIND
- [Audit log](/docs/operations/audit): every apply and outside change is recorded
- [Logs and log shipping](/docs/operations/logs): what a service said when it restarted
- [Changes and rollback](/docs/network/changes-and-rollback): the network has its own confirm-or-revert flow
- [Secret rotation and history masking](/docs/operations/secret-rotation)
