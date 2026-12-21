---
title: Components
summary: The component pages (DNS (BIND), Chrony, Prometheus and Grafana) - the file list, the Settings and Advanced views, drafts, review and apply, history, and Chrony's Time view.
order: 2
routes: [/config/$component]
settings: [bind, chrony, ini, yaml, env]
tags: [components, configuration, settings, settings catalog, Advanced, Monaco, editor, autocomplete, Insert option, BIND, named, named.conf, named.conf.options, zone file, rndc.key, DNS, chrony, time, NTP, NTS, timezone, Prometheus, prometheus.yml, exporter, Grafana, grafana.ini, secret, draft, rebase, review, apply, history, rollback, side-nav]
---

Each item under **Components** in the sidebar opens the page of one piece of software EasyDNS manages: BIND (the DNS server itself), Chrony, Prometheus or Grafana. The page shows every configuration file of that component, lets you change it setting by setting or as text, and applies the change safely. The life cycle every change goes through (draft, review, apply job, history, rollback) is explained in [Configuration and deploy](/docs/operations/configuration-and-deploy); this guide explains the page itself.

## Concepts

**A component** is one program, or a few that belong together, plus its configuration files and its systemd units (the services systemd runs). For BIND the component is the directory `/etc/bind` and `named.service`; for Prometheus it is four files and three units.

**The live files are the truth.** EasyDNS doesn't keep a private copy of the configuration that it renders into files: it reads and edits the files on disk, so a change made over SSH shows up here, and a change made here is a normal edit you can read in the file. Everything you see is parsed from the file as it is (or from your draft of it).

**Two views of one file.** The **Settings** view lists the file's settings as a form. The **Advanced** view is the file itself in a code editor. Both edit the same draft, so you can switch freely.

**The settings catalog.** To show settings that are *not* in the file yet, with their default and an explanation, EasyDNS ships a catalog generated from each project's own reference documentation: BIND 9.20 (its Administrator Reference Manual), chrony 4.8, Prometheus 2.53, the node exporter 1.10, the BIND exporter 0.8 and Grafana 13.4. A file the catalog covers lists every setting the software supports; others list only the settings already in the file.

## How EasyDNS does it

### The components

| Sidebar name | What it is | Files | Applying restarts or reloads | Checked before apply with |
|---|---|---|---|---|
| **DNS (BIND)** (DNS) | BIND 9's name server, `named`: it answers queries for the zones it holds and, where allowed, resolves other names for its clients | Everything under `/etc/bind`: `named.conf` and the files it includes (`named.conf.options`, `named.conf.local`, `named.conf.default-zones`), the zone files (`db.*`), `rndc.key` and the rest | `named.service`, reloaded | `named-checkconf -z` |
| **Chrony** (Platform) | The time service | `/etc/chrony/chrony.conf`, `conf.d/*.conf`, `sources.d/*.sources` | `chrony.service`, restarted | `chronyd -p` |
| **Prometheus** (Platform) | The metrics database and two of its exporters (programs that turn the host's and BIND's statistics into metrics) | `/etc/prometheus/prometheus.yml`, `/etc/default/prometheus`, `/etc/default/prometheus-node-exporter`, `/etc/default/prometheus-bind-exporter` | `prometheus-node-exporter`, `prometheus-bind-exporter` and `prometheus`, restarted | `promtool check config` |
| **Grafana** (Platform) | The dashboards | `/etc/grafana/grafana.ini` | `grafana-server.service`, restarted | Nothing |

Ubuntu's `named.service` reloads through `rndc reload`, which needs `named` to be running and `rndc` to reach it through the `controls` statement and `rndc.key`. BIND is installed stopped and not started at boot. If `named` isn't running when you apply the DNS (BIND) component, the reload becomes a start, and the apply job's health check then expects it to stay up; it is still not enabled at boot (see [Services](/docs/operations/services)).

### What a change affects

Review and apply say what applying will do. The texts per component:

| Component | Applying the change |
|---|---|
| DNS (BIND) | BIND reloads its configuration and zones; queries continue to be answered |
| Chrony | chrony restarts and re-synchronises the clock; DNS service is not affected |
| Prometheus | Prometheus restarts: the dashboards show a gap of a few seconds; DNS service is not affected |
| Grafana | Grafana restarts: open dashboards reload; DNS service is not affected |

## Using the page

### Title row

- **Title**, for example "DNS (BIND)".
- **Book icon**: the guides for this page (this one and [Configuration and deploy](/docs/operations/configuration-and-deploy)).
- **Group badge**: `dns` (the DNS server) or `host` (host services). **applying…** shows while a change is being applied.
- Under the title, the configuration directory (`/etc/bind`) or the files.
- **Units**: each systemd unit of the component, with a status dot and its state, such as `active (running)`, `idle (not in use)` (stopped and not enabled at boot) or `not installed`.
- **History** opens the component's versions and each file's revisions (see [History and rollback](#history-and-rollback)).

If the component has no files on this host, the page says "No configuration files found": it isn't installed yet.

### The file list

**Files** on the left lists the component's files, with their count. Files are grouped by directory: files in the component's directory first, then a folder header per sub-directory (`conf.d`, `sources.d`) or other directory (`/etc/default`). Hover a file for its full path.

- A file with a settings form has a code icon; a file that opens only in Advanced (a zone file, `rndc.key`) has a plain-text icon.
- An **amber dot** marks a file with unapplied changes in the draft ("Has unapplied changes", or "Draft made against an older file: rebase or discard it").
- An **amber triangle** marks a file changed outside EasyDNS that isn't recorded yet (files are checked every 20 seconds).

The list fits its longest name. Drag its edge to resize it, double-click the edge to fit the names again, or use the arrow keys on the edge; **Collapse the file list** folds it into a narrow rail ("Files · N"). On narrow screens it starts folded and opens over the content. Width and folding are remembered per component in this browser.

### The file toolbar

Above the file: its full path, a **draft** badge when the file has unapplied changes, and **read-only** in Advanced when you may not edit there. In the centre, **Settings** | **Advanced** switches the view (**Settings** is greyed out for files without a form: "No settings view for this file type"). On the right, the bin icon (**Discard this file's draft**) throws away this file's draft at once, without asking; the other files' drafts stay.

If the file was changed outside EasyDNS, a banner says so: the change is recorded as a revision, and EasyDNS never reverts it automatically.

**Clashing draft.** If the live file changed after your draft of it was started and one of its lines clashes with your edit, the draft was not merged automatically and a banner says so. **Review & apply** lets you choose per line (the live, hand-edited line is the default); **Rebase** tries the merge again; **Discard** drops your edits to the file. A file whose outside change didn't clash is merged for you, and the page says "This file was changed outside EasyDNS after you started editing; your edits were merged onto it."

## The Settings view

### Toolbar

- **Search** (placeholder "Search *N* settings and their docs…") matches a setting's name, key, value, section, the file's comment on it and its catalog description. When a group's title matches, the whole group is shown.
- **Filter**:

| Option | Shows |
|---|---|
| **All settings** | Everything |
| **Set in this file** | Settings written in the file (on or switched off) |
| **Not set** | Catalog settings the file doesn't have: their default applies |
| **Changed from default** | Settings whose value differs from the default |
| **Changed in draft** | Settings your draft changes |

- At the right, the catalog the page uses (for example "BIND 9.20.18" or "chrony 4.8"); hover it for the upstream sources it was generated from. "Changes go to the draft; nothing is live until you apply."

### Groups

Settings are grouped as the catalog groups them: for BIND, **Options: Server**, **Options: Queries and recursion**, **Options: Zone transfers**, **Options: DNSSEC**, **Options: Access control**, **Options: Logging**, **Zone**, **Top-level statements** and others; for chrony, **Time sources**, **NTP server**, **System clock** and others. Settings the catalog doesn't group follow their parent key (YAML), their `[section]` (`grafana.ini`) or "Variables" (`/etc/default` files). Each header counts the settings **on**, **off** and **not set**, and shows **changed** when the draft touches it. Groups with nothing switched on start folded; select the header to open it.

In BIND's files the settings are the statements inside the `options` and `logging` blocks (`options.recursion`), those inside each `zone` block (shown with the zone's name), and the top-level `include` statements. Other blocks (`acl`, `key`, `controls`, `view`) are edited in Advanced.

### A setting's row

| Part | What it is |
|---|---|
| **Switch** | On: the setting is written in the file. Off: it is commented out (kept in the file, so the default applies) or not in the file at all. Turning a not-set setting on adds it with the value you typed, else its default, else the first allowed value. A switch that can't be used says why when you hover it (in YAML, for example, list items, values inside `{ }` or `[ ]`, and empty or multi-line values can only be switched off in Advanced) |
| **Name** | The key (for example `recursion` in `options`), and under it a one-line summary from the catalog. Select the name for the help panel. **off** follows a commented-out setting |
| **new** | The setting exists only in your draft |
| **restart** | Your draft changes this setting, so applying the draft restarts the service |
| **Value** | A two-button toggle for yes/no settings (`yes`/`no`, `true`/`false`, `on`/`off`), a list for settings with fixed values, a number box (with its unit, such as "seconds" or "count"; red when the number is invalid) or a text box. Enter or leaving the box saves to the draft; Escape cancels. A value the form can't interpret is shown in blue, as it is written |
| **Marker** | **default** (green) when the value is the default; **default *value*** when it differs; **not set** when the file doesn't have it, the default applies |
| **L12** | The line in the file; selecting it opens Advanced at that line (**Show in Advanced mode**) |
| **ⓘ** | **Show help** / **Hide help**: the help panel |
| **↗** | **Open the upstream documentation** for this setting (for BIND, its entry in the BIND 9 reference manual) |

Changed rows have an amber background. A not-set setting that is set in another file of the component says "set in *file*", with a link to that file: BIND's `options` usually live in `named.conf.options`, not `named.conf`.

### The help panel

The description from the catalog, an **Example**, the file's own comment above the setting (**From the file's comments**), and:

| Fact | Meaning |
|---|---|
| **Type** | Text, number, yes/no, list…; "(repeatable)" when it may appear several times, "(secret)" for a password or key |
| **Default** | The value when the setting isn't set ("none" if there is none) |
| **Values** | The allowed values |
| **Unit** | Seconds, bytes, count… |
| **On apply** | **Service restarts**, **Service reloads** or **No restart** |
| **Also named** | Older or alternative names the software also accepts |
| **Source** | Where in the upstream documentation the entry comes from |

**Learn more** links to the built-in guide that explains the setting, when there is one. Settings without catalog documentation say "No documentation for this setting".

### Secrets

Passwords and keys show a **secret** chip: the file holds only a placeholder (`«secret:…»`) and the real value is stored encrypted and written only when the file is applied; the [Secrets](/secrets) page lists them. In BIND's files every `secret` (of a TSIG key or `rndc.key`) is one. **Change** opens a password box with **Save** and **Cancel**. Setting a secret needs `config.advanced`. A secret value can't be empty, longer than 4,096 characters, or contain quotes, backslashes, `«` `»` or control characters (`grafana.ini` also refuses spaces, `#` and `;`; `/etc/default` files refuse `$`).

### Adding a setting the catalog doesn't list

In YAML (`prometheus.yml`), INI (`grafana.ini`) and `/etc/default` files you can add keys the catalog doesn't know (not while searching or filtering):

- **Add a key under *parent*** at the end of a group adds a key below that parent (YAML); **Add a setting to [*section*]** in an INI group; **Add a setting** in a `/etc/default` file.
- At the bottom: **Add a top-level key** (YAML) and **Add a section** (INI).
- The form asks for a **name** (in YAML a key or a dotted path such as `parent.key`) and a **value**, then **Add**. A name that looks like a password gets a password box. YAML values are typed by their look: digits become a number, `true`/`false` a yes/no value, anything else text.

New items of a YAML list (a `- item` entry, such as another job under `scrape_configs`) can't be added here; add them in Advanced. An edit that would change the file's structure (replace a block with a single value, for example) is refused with the reason.

If a file can't be parsed, the view says "This file can't be shown as settings right now" with the parser's error: fix it in Advanced. A file with no settings says "No settings found in this file".

## The Advanced view

The file in Monaco, the code editor of Visual Studio Code, with colours, folding, a minimap, sticky headings and find/replace.

| Files | Language | Help while typing |
|---|---|---|
| `named.conf*` | BIND's configuration syntax | Statement completion from the catalog (with type, default and group), allowed values, BIND's built-in address-match lists (`any`, `none`, `localhost`, `localnets`) and the file's own ACLs (access control lists), hover documentation, problems for unknown statements, a missing `;` and values not allowed |
| chrony's `.conf` and `.sources` files | chrony's syntax | Directive completion, the options of `server`, `pool` and similar directives, hover documentation, problems for unknown directives and values not allowed |
| `prometheus.yml` | YAML with a schema generated from the Prometheus catalog | Key and value completion, hover documentation, problems for unknown keys and wrong values, **Format** |
| Zone files (`db.*`), `grafana.ini`, `/etc/default` files | Their syntax | Colours only |

Hovering a secret placeholder explains it.

**Toolbar:**

| Item | What it does |
|---|---|
| Breadcrumb | Where the cursor is in the file (YAML keys, BIND blocks, the chrony directive); select a part to jump to its line |
| **No problems** / ***N* problems** | The editor's checks; the menu lists each with its line and column. They are hints: they don't stop saving or applying. The component's real checker runs at review |
| **Insert option** (Ctrl+Alt+I) | Search the catalog by name or description and insert a documented option at the cursor (BIND, chrony and YAML files); says so if the key is already in the file |
| **Format** (Shift+Alt+F) | Re-indents YAML |
| Search icon | Find and replace (Ctrl+F, Ctrl+H) |
| **Diff vs deployed** | Compares your text with the live file; **Back to editing** returns |

**Saving.** **Save to draft** (or Ctrl/Cmd+S) saves the editor's text to the draft; **Revert edits** drops what you typed since the last save; **unsaved edits** marks pending text. Switching to Settings saves first. Selecting another file drops unsaved text, so save before you switch files. A file can be up to 4 MiB. Editing needs `config.advanced`; without it the editor is **read-only**.

## Draft, review and apply

Every change, from either view, goes into the component's draft, which all users share. The bottom bar shows:

- **Discard draft**: throws the whole draft away after a confirmation ("Discard the whole draft?"); the live files are not touched.
- **Review & apply · *N* files**: opens **Review changes**: the checker's result, what restarts or reloads and what that does, a diff per file, the conflicts to answer, a reason for the audit log, and **Apply & restart**, **Apply & reload** or **Apply**.

Applying runs a job that snapshots the files, writes them, restarts or reloads the units, checks they stay healthy, and restores the previous files if not. All of it is described step by step in [Configuration and deploy](/docs/operations/configuration-and-deploy).

## History and rollback

**History** has two tabs: **Component versions** (every version of all the component's files together: GUI edit, Rollback, Changed outside EasyDNS, First seen, Package upgrade) and one named after the selected file (its revisions, each with a diff against the live file). From a version or revision: **Roll back the component to this version**, **Roll back to this version** (one file), or **Open in draft** to edit an old revision before applying it. A rollback is validated, applied by the same kind of job and recorded as a new version. See [Configuration and deploy](/docs/operations/configuration-and-deploy).

## Chrony: the Time view

The Chrony page opens on **Time**, a simple form for the host clock; **Configuration files** shows the usual file list and views. Accurate time matters on a DNS server: DNSSEC signatures carry inception and expiry times that resolvers check against their own clocks, TSIG-signed messages (zone transfers, dynamic updates) are refused when the clocks differ by more than the allowed fudge, and logs from several servers can only be correlated with a common time.

**Clock card:**

| Item | Meaning |
|---|---|
| **Host time** | The host's clock now, in its time zone, with the date and UTC beside it |
| **Timezone**, **Change** | The host's local time zone (search by city, region or country, or pick **UTC** or the browser's zone). The command line and the clock show local time in it. Logs, configuration and DNSSEC signatures work in UTC either way, so DNS is not affected by a change |
| **Synchronized** / **Not synchronized** / **chrony is stopped** | Whether chrony keeps the clock on a time server |
| **Sync now** | Measures every server now and steps the clock to them at once, instead of chrony's slow, gradual correction (about 10 seconds) |
| **Set manually…** | Sets the date and time by hand, for a host with no reachable time server (an isolated lab). Unavailable while a server is followed: chrony would undo it |
| **Offset** | How far the clock is from the servers (positive: fast) |
| **Stratum** | Steps from an atomic or GPS clock: 1 is a server attached to one, 2 a server following a stratum 1, and so on; 16 means not synchronized |
| **Following** | The server chrony follows now |
| **Last update** | When chrony last corrected the clock |

The API: [`PUT /system/host`](/docs/api/putHostSettings) sets the time zone, [`PUT /system/time`](/docs/api/putHostTime) the time servers.

**Time servers.** One good server is enough; three or more let chrony spot a wrong one.

- **Ubuntu's time servers** (`ntp.ubuntu.com`): Ubuntu's default, servers authenticated with NTS (Network Time Security: the server proves its answers are genuine). They need internet access on TCP port 4460 (NTS key exchange) and UDP port 123 (NTP). The badge says whether they are **answering**.
- Your servers: **Server** (a name or address), **Pool** (a DNS name that stands for several servers, such as `pool.ntp.org`: chrony uses up to four of them), **NTS** (only for servers that offer it), **Prefer** (use this one over the others when it is good), and **Now**: **in use** (followed now), **combined** (good, averaged with the one in use), **standby** (good, left out), **unreachable** (no usable answer yet), **wrong time** (disagrees with the others: ignored), **unstable** (varies too much), or **not applied** (not saved yet).
- **Add server**, or add a preset: **pool.ntp.org**, **Cloudflare (NTS)**, **Google**, or **Gateway** (this host's default gateway, shown when there is one, for a router that serves time).
- **Serve time to other devices**: **Networks that may ask this host for the time** (one per line, for example `192.0.2.0/24`; empty: it serves no one), and **Keep serving without a source** (the local stratum chrony claims when it has lost all its servers, so devices keep a common time; 10 is usual, 0 is off).

**Sources now** lists every server chrony is using, as `chronyc sources` reports it, every 5 seconds: **Server**, **State**, **Stratum**, **Reach** (of the last 8 polls, how many got an answer), **Last sample**, **Offset**, and an **NTS** badge.

**Save** applies the time servers at once, without the draft: chrony checks the new settings, restarts with them, and if it doesn't start the previous settings come back. It is recorded in History as a Chrony version (reason "Time settings"). **Discard** drops unsaved changes. Save needs at least one time source ("Add a time server, or turn on Ubuntu's, first: chrony needs at least one source"). The Time view writes `sources.d/easydns.sources` and `conf.d/easydns.conf` (and switches Ubuntu's pool file on or off); put other chrony directives in a file of your own in `conf.d` or `sources.d`, because those two files accept only what the Time view writes. Changing time settings needs `system.write`; seeing them `system.read`.

## Permissions

| Permission | Allows |
|---|---|
| `config.read` | The Components section and these pages, every file, the catalog, history and diffs |
| `config.write` | Editing in the Settings view, discarding drafts, review and apply, rebase, **Open in draft**, rollback |
| `config.advanced` | Editing in Advanced, and setting secrets |
| `system.read`, `system.write` | Seeing and changing Chrony's Time view |

The built-in **operator** role has `config.read` and `config.write`, so it can change settings but sees Advanced as read-only; **admin** has everything. See [Users, roles and API tokens](/docs/operations/users-roles-and-tokens).

## Best practices

- **Prefer the Settings view.** It writes the statement in the right block with a valid value; use Advanced for ACLs, keys, views, zone files and anything else the form can't do.
- **Read a setting's help before changing it**: the default, the unit and what applying does.
- **Write a reason** at review; it is what the audit log and History will show.
- **Apply one component at a time**, and check it on [Health](/health) afterwards; for BIND, also query it (`dig @192.0.2.53 example.net SOA`).
- **Answer conflicts promptly.** A clashing draft can't be applied until someone chooses per line, rebases or discards it.
- **Keep your own chrony directives in your own file** under `conf.d` or `sources.d`, not in the Time view's two files.

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| "Validation failed — this change can't be applied" | The checker (`named-checkconf -z`, `chronyd -p`, `promtool`) refused the files | Select the `file:line` link in the review to open the line in Advanced |
| The apply job ends **rolled back** | The service didn't stay up with the new files: for BIND, typically an address it can't listen on, or `rndc` unable to reach `named` | The job's log and the component's [Logs](/logs) say why; the previous files are already back |
| A switch is greyed out | The setting can't be switched off from the form | Hover it for the reason; change it in Advanced |
| Settings view says the file can't be shown | The file doesn't parse | Fix the syntax in Advanced; the problems list points at the line |
| A clashing-draft banner | The live file changed under your draft on a line you edited too | Answer the conflict in **Review & apply**, or **Rebase** or **Discard** |
| Chrony **Save** refused | No time source, or an invalid server or network | Add a server (or turn on Ubuntu's) and check the addresses |

## See also

- [Configuration and deploy](/docs/operations/configuration-and-deploy): drafts, review, the apply job, conflicts and rollback in detail
- [Services](/docs/operations/services): the units behind each component
- [Health](/docs/operations/health): whether each service runs after a change
- [Dashboards and metrics](/docs/operations/dashboards-and-metrics): what the Prometheus and Grafana settings drive
- [Secret rotation and history masking](/docs/operations/secret-rotation)
