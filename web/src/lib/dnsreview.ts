// The Deployments page's and the setup wizard's view of a deployment. Pure
// (tested in dnsreview.test.ts): what a preview (POST /dns/plan/preview)
// shows file by file and zone by zone, with keys.conf never carrying its
// content; why the Deploy button is off; the saved draft against the plan
// in force (Pending changes); a refused deployment's 409 in words; each
// zone's served serial against the deployed one; and the explain database
// of every status, edit outcome, reload kind, check, job and deployment
// status and named state these pages show (the coverage test fails on a
// token without an explanation).
import type {
  DeployRecord,
  DnsPreview,
  DnsStatus,
  ListenerChange,
  Plan,
  PlanProblem,
  PreviewFile,
  RRSet,
  SetChange,
  ZoneDiff,
  ZoneStatus,
} from "./dnsplan.ts";
import { canon } from "./dnsplan.ts";
import { deployBlocked, type DnsAccess } from "./permissions.ts";
import type { Term } from "./dnsterms.ts";

export type Tone = "neutral" | "ok" | "warn" | "err" | "info" | "accent" | "violet";
/** A term with the badge tone it is shown in. */
export interface ToneTerm extends Term {
  tone: Tone;
}

/* ---------- The explain database ---------- */

export const FILE_STATUS_TERMS: Record<PreviewFile["status"], ToneTerm> = {
  new: { label: "new", tone: "info", help: "The deployment creates this file." },
  changed: {
    label: "changed",
    tone: "warn",
    help: "The deployment rewrites this file. Click the row to compare the file on the host with what is written.",
  },
  unchanged: { label: "unchanged", tone: "neutral", help: "The file on the host already matches the draft: it is not written." },
  delete: {
    label: "removed",
    tone: "err",
    help: "The deployment removes this file: the zone file of a zone the draft no longer has.",
  },
};

export const EDITS_TERMS: Record<NonNullable<PreviewFile["edits"]>, ToneTerm> = {
  kept: {
    label: "your edits kept",
    tone: "ok",
    help: "The file was edited on the host since the last deployment; the new configuration doesn't change it, so the edits stay.",
  },
  merged: {
    label: "your edits merged",
    tone: "ok",
    help: "The file was edited on the host since the last deployment; the edits are merged into the new configuration.",
  },
  conflict: {
    label: "conflicts with your edits",
    tone: "err",
    help: "The file was edited on the host and the new configuration changes the same lines. Fix the file, or choose Replace my edits: the deployment refuses until then.",
  },
  overwrite: {
    label: "replaces your edits",
    tone: "warn",
    help: "As you chose, the new configuration replaces the edits made to the file on the host. Keep my edits undoes the choice.",
  },
  replaced: {
    label: "changed outside EasyDNS",
    tone: "warn",
    help: "The zone file changed on the host since the last deployment (an edit by hand, or named writing a zone that takes dynamic updates). The draft is the zone's source: the rendering replaces it. Edit the records in EasyDNS.",
  },
};

export const RELOAD_TERMS: Record<DnsPreview["reload"], ToneTerm> = {
  start: {
    label: "start named",
    tone: "info",
    help: "named isn't running (the first deployment): it is enabled and started with the new configuration.",
  },
  full: {
    label: "full reload",
    tone: "warn",
    help: "Server options change: rndc reload reads the whole configuration and every zone again. Answers continue while it reloads.",
  },
  reconfig: {
    label: "reconfigure",
    tone: "info",
    help: "Zones are added or removed: rndc reconfig reads the zone list again, then rndc reload reloads each changed zone. Other zones are not reloaded.",
  },
  zones: {
    label: "reload changed zones",
    tone: "ok",
    help: "Only zone contents change: rndc reload of each changed zone; the other zones keep serving untouched.",
  },
  none: { label: "nothing to reload", tone: "neutral", help: "No file changes: named is left as it is." },
};

export const LISTENER_CHANGE_TERMS: Record<ListenerChange["status"], ToneTerm> = {
  added: { label: "added", tone: "info", help: "named starts answering on this address and port." },
  removed: { label: "removed", tone: "err", help: "named stops answering on this address and port." },
  changed: { label: "role changes", tone: "warn", help: "named keeps this address; what it answers there changes (the role before, then after)." },
};

export const ZONE_DIFF_TERMS: Record<ZoneDiff["status"], ToneTerm> = {
  new: { label: "new zone", tone: "info", help: "The zone is new: named starts serving it." },
  changed: { label: "changed", tone: "warn", help: "Record sets or settings of the zone change; its serial goes up." },
  unchanged: { label: "unchanged", tone: "neutral", help: "Nothing in the zone changes." },
  removed: { label: "removed", tone: "err", help: "The zone leaves the draft: named stops serving it and its file is removed." },
};

export type SetChangeKind = "added" | "changed" | "removed";
export const SET_CHANGE_TERMS: Record<SetChangeKind, ToneTerm> = {
  added: { label: "added", tone: "info", help: "A new record set: named starts answering with it." },
  changed: { label: "changed", tone: "warn", help: "The set's records or TTL change (before, then after)." },
  removed: { label: "removed", tone: "err", help: "The set is removed: named stops answering with it." },
};

/** The programs of BIND's checks (the first word of a check's command). */
export const CHECK_TOOL_TERMS: Record<string, Term> = {
  "named-checkconf": {
    label: "named-checkconf",
    help: "BIND's configuration checker: reads named.conf and every file it includes, exactly as named would.",
  },
  "named-checkzone": {
    label: "named-checkzone",
    help: "BIND's zone checker: loads one zone file as named would (syntax, SOA, NS and glue, CNAME rules).",
  },
};

/** The options BIND's checks run with. */
export const CHECK_FLAG_TERMS: Record<string, Term> = {
  "-z": { label: "-z", help: "Also load every zone the configuration lists, so a zone that wouldn't load fails the check too." },
};

export const CHECK_RESULT_TERMS: Record<"ok" | "failed", ToneTerm> = {
  ok: { label: "passed", tone: "ok", help: "BIND accepts it." },
  failed: { label: "failed", tone: "err", help: "BIND refuses it: the problems above say why. Nothing is deployed while a check fails." },
};

export const JOB_STATUS_TERMS: Record<string, ToneTerm> = {
  pending: { label: "pending", tone: "neutral", help: "The job is queued and starts shortly." },
  running: { label: "running", tone: "info", help: "The job is running; its steps show where it is." },
  succeeded: { label: "succeeded", tone: "ok", help: "Every step finished." },
  failed: { label: "failed", tone: "err", help: "A step failed; the steps say which and why." },
  rolled_back: {
    label: "rolled back",
    tone: "warn",
    help: "A step failed and what the job had done was undone: the previous configuration is back.",
  },
  partial: { label: "partially rolled back", tone: "warn", help: "A step failed and only part of what the job had done could be undone." },
};

export const DEPLOY_STATUS_TERMS: Record<DeployRecord["status"], ToneTerm> = {
  running: { label: "running", tone: "info", help: "The deployment is in progress." },
  verified: {
    label: "verified",
    tone: "ok",
    help: "Installed, and named was checked serving it: running, and answering every changed zone's new serial on each listener. It is the last known-good configuration.",
  },
  failed: {
    label: "failed",
    tone: "err",
    help: "The deployment failed before the files were replaced, or the previous files could not be put back; the error says which.",
  },
  restored: {
    label: "failed and restored",
    tone: "warn",
    help: "The deployment failed after installing: the previous files were put back and named reloaded with them.",
  },
};

export const DEPLOY_SOURCE_TERMS: Record<string, Term> = {
  dns_deploy: { label: "deployment", help: "A deployment of the saved draft (Review & deploy, the API, or a redeploy after a restore)." },
  rollback: { label: "rollback", help: "A rollback to an earlier version from the history." },
  telecom: {
    label: "telecom",
    help: "A deployment the telecom sync made: a paired appliance's accepted change (auto policy, an approval or a resolved conflict); its reason comes first in the version's summary.",
  },
  "ha-promotion": {
    label: "HA promotion",
    help: "This node of a high-availability pair took the active role over: the version in force, re-rendered for the active node (it serves the signed and dynamic zones as their primary since; their serials continue from here).",
  },
  "ha-single": {
    label: "HA single node",
    help: "The pair was dissolved on this node: the plan in force, converted for a single node and deployed (the node loopback listener on this node's own address, the other node's listeners and the pair's name servers removed); the version's summary says what changed.",
  },
};

/** systemd's active states of named.service. */
export const NAMED_ACTIVE_TERMS: Record<string, ToneTerm> = {
  active: { label: "active", tone: "ok", help: "named is running and answering." },
  reloading: { label: "reloading", tone: "info", help: "named is reading its configuration again (rndc reload); it keeps answering." },
  inactive: {
    label: "inactive",
    tone: "neutral",
    help: "named isn't running: it was stopped, or no configuration has been deployed yet (the first deployment starts it).",
  },
  failed: { label: "failed", tone: "err", help: "named stopped with an error or kept crashing; its log says why." },
  activating: { label: "starting", tone: "info", help: "named is starting." },
  deactivating: { label: "stopping", tone: "warn", help: "named is stopping." },
  maintenance: { label: "maintenance", tone: "warn", help: "systemd is cleaning up after named (its runtime files); it isn't running." },
  refreshing: { label: "refreshing", tone: "info", help: "systemd is refreshing named's mounts; it keeps running." },
};

/** systemd's sub-states of a service. */
export const NAMED_SUB_TERMS: Record<string, Term> = {
  running: { label: "running", help: "The named process runs." },
  dead: { label: "dead", help: "No named process: it isn't running." },
  exited: { label: "exited", help: "The process exited and systemd still counts the service as up." },
  failed: { label: "failed", help: "The process ended with an error." },
  condition: { label: "condition", help: "A start condition of the unit wasn't met, so named wasn't started." },
  "start-pre": { label: "start-pre", help: "The commands before the start are running." },
  start: { label: "start", help: "named is starting." },
  "start-post": { label: "start-post", help: "The commands after the start are running." },
  reload: { label: "reload", help: "named is reloading its configuration." },
  "reload-signal": { label: "reload-signal", help: "named was signalled to reload." },
  "reload-notify": { label: "reload-notify", help: "named is reloading and will report when done." },
  stop: { label: "stop", help: "named is stopping." },
  "stop-watchdog": { label: "stop-watchdog", help: "named is being stopped after its watchdog expired." },
  "stop-sigterm": { label: "stop-sigterm", help: "named was asked to stop (SIGTERM) and is shutting down." },
  "stop-sigkill": { label: "stop-sigkill", help: "named didn't stop in time and is being killed." },
  "stop-post": { label: "stop-post", help: "The commands after the stop are running." },
  "final-watchdog": { label: "final-watchdog", help: "The remaining processes are being stopped after a watchdog timeout." },
  "final-sigterm": { label: "final-sigterm", help: "The remaining processes are being asked to stop." },
  "final-sigkill": { label: "final-sigkill", help: "The remaining processes are being killed." },
  "auto-restart": { label: "auto-restart", help: "named exited and systemd restarts it shortly." },
  cleaning: { label: "cleaning", help: "systemd is removing named's runtime files." },
};

/** systemd's unit file states (whether named starts at boot). */
export const UNIT_FILE_TERMS: Record<string, Term> = {
  enabled: { label: "enabled", help: "named starts at boot." },
  "enabled-runtime": { label: "enabled until reboot", help: "named is enabled until the next reboot only." },
  disabled: { label: "disabled", help: "named doesn't start at boot; the first deployment enables it." },
  static: { label: "static", help: "The unit can't be enabled; it starts only as another unit's dependency." },
  masked: { label: "masked", help: "named is masked: it can't be started at all until unmasked (systemctl unmask named)." },
  "masked-runtime": { label: "masked until reboot", help: "named is masked until the next reboot." },
  linked: { label: "linked", help: "The unit file is linked in from outside systemd's directories." },
  "linked-runtime": { label: "linked until reboot", help: "The unit file is linked in until the next reboot." },
  alias: { label: "alias", help: "The name is an alias of another unit." },
  indirect: { label: "indirect", help: "The unit is enabled through another unit (Also=)." },
  generated: { label: "generated", help: "The unit was generated by a systemd generator." },
  transient: { label: "transient", help: "The unit was created at runtime and disappears at reboot." },
  bad: { label: "bad", help: "systemd can't read the unit file." },
  "not-found": { label: "not installed", help: "named.service isn't installed: install BIND (the bind9 package)." },
};

/** The state words of the pages' badges. */
export const STATE_TERMS = {
  deployed: { label: "deployed", tone: "ok", help: "A DNS configuration is in force: named runs the last verified deployment." },
  notDeployed: { label: "not deployed", tone: "neutral", help: "No DNS configuration has been deployed yet." },
  pending: { label: "saved, not deployed", tone: "info", help: "The saved draft differs from the configuration in force: review and deploy it to make it live." },
  inForce: { label: "draft in force", tone: "ok", help: "The saved draft is exactly the configuration in force." },
  unsaved: { label: "unsaved changes", tone: "warn", help: "Changes on this page aren't saved yet: Save draft keeps them, Review & deploy saves them first." },
  readOnly: { label: "read-only", tone: "neutral", help: "Your account can read the DNS configuration but not change it (dns.write) or deploy it (dns.deploy)." },
  secret: {
    label: "secret",
    tone: "violet",
    help: "keys.conf holds the TSIG secrets. The deployment writes it from the secret store, but its content is never shown, here, in the API or in the logs: only whether it changes.",
  },
  settings: { label: "settings change", tone: "warn", help: "The zone statement changes too (type, SOA timers, transfers, notify, DNSSEC or other options), not only records." },
  namedUp: { label: "named running", tone: "ok", help: "named runs now: the deployment reloads it as shown." },
  namedDown: { label: "named not running", tone: "neutral", help: "named isn't running now: the deployment enables and starts it." },
  zoneChanged: { label: "changed", tone: "warn", help: "This deployment changed the zone: its serial went up." },
  lines: { label: "+ / −", tone: "neutral", help: "Lines added (+) and removed (−), against the file on the host." },
  ttlDefault: { label: "zone default", tone: "neutral", help: "The set has no TTL of its own: it uses the zone's default TTL." },
} satisfies Record<string, ToneTerm>;

/* ---------- Named and the zones it serves ---------- */

export function namedActiveTerm(state: string | undefined): ToneTerm {
  if (!state) return { label: "unknown", tone: "neutral", help: "named's state couldn't be read from systemd (the root agent didn't answer)." };
  return NAMED_ACTIVE_TERMS[state] ?? { label: state, tone: "neutral", help: `systemd reports named as "${state}".` };
}

export function namedSubTerm(state: string | undefined): Term | undefined {
  if (!state) return undefined;
  return NAMED_SUB_TERMS[state] ?? { label: state, help: `systemd reports named's process as "${state}".` };
}

export function unitFileTerm(state: string | undefined): Term | undefined {
  if (!state) return undefined;
  return UNIT_FILE_TERMS[state] ?? { label: state, help: `systemd reports named's unit file as "${state}".` };
}

export function jobStatusTerm(status: string): ToneTerm {
  return JOB_STATUS_TERMS[status] ?? { label: status, tone: "neutral", help: `The job reports "${status}".` };
}

export function deploySourceTerm(source: string): Term {
  return DEPLOY_SOURCE_TERMS[source] ?? { label: source, help: `Recorded as "${source}".` };
}

export type ZoneServe = "stopped" | "error" | "unloaded" | "insync" | "ahead" | "behind";
export const ZONE_SERVE_TERMS: Record<ZoneServe, ToneTerm> = {
  stopped: { label: "not served", tone: "neutral", help: "named isn't running, so the zone isn't served." },
  error: { label: "error", tone: "err", help: "named reports a problem with the zone (shown beside it)." },
  unloaded: { label: "not loaded", tone: "err", help: "named doesn't serve the zone: it failed to load, or named hasn't read it yet." },
  insync: { label: "in sync", tone: "ok", help: "named serves the serial that was deployed." },
  ahead: {
    label: "ahead",
    tone: "info",
    help: "named serves a higher serial than was deployed: DNSSEC signing or dynamic updates changed the zone since.",
  },
  behind: {
    label: "behind",
    tone: "warn",
    help: "named still serves an older serial than was deployed: it hasn't reloaded the zone, or the reload failed.",
  },
};

/** zoneServe compares what named serves with the deployed serial. */
export function zoneServe(z: ZoneStatus, namedActive: boolean): ZoneServe {
  if (!namedActive) return "stopped";
  if (z.error) return "error";
  if (!z.loaded) return "unloaded";
  if (z.live_serial === z.serial) return "insync";
  return serialAhead(z.live_serial, z.serial) ? "ahead" : "behind";
}

/** serialAhead compares serials with RFC 1982 arithmetic (a wraps past b). */
export function serialAhead(a: number, b: number): boolean {
  if (a === b) return false;
  const d = (a - b + 2 ** 32) % 2 ** 32;
  return d > 0 && d < 2 ** 31;
}

/** The deployment record of a job, when /dns/status knows it. */
export function deployOfJob(st: DnsStatus | undefined, job: number | undefined): DeployRecord | undefined {
  if (!st || !job) return undefined;
  if (st.last_deploy?.job_id === job) return st.last_deploy;
  if (st.last_known_good?.job_id === job) return st.last_known_good;
  return undefined;
}

/** shortHash shows the start of a SHA-256 (enough to compare by eye). */
export function shortHash(h: string | undefined, n = 12): string {
  return h ? h.slice(0, n) : "";
}

/* ---------- BIND's checks ---------- */

export interface CheckToken {
  text: string;
  help: string;
}

/** checkTokens explains every word of a check's command: the program, its
 * options, the zone and the file checked. */
export function checkTokens(command: string): CheckToken[] {
  const words = command.trim().split(/\s+/).filter(Boolean);
  const tool = words[0] ?? "";
  return words.map((w, i) => {
    if (i === 0) return { text: w, help: CHECK_TOOL_TERMS[w]?.help ?? `The program BIND's check ran (${w}).` };
    if (w.startsWith("-")) return { text: w, help: CHECK_FLAG_TERMS[w]?.help ?? `An option of ${tool}.` };
    if (w.startsWith("/")) {
      return { text: w, help: "The file checked, in a staged copy of the configuration: the live file is untouched until the deployment." };
    }
    return { text: w, help: "The zone checked (the zone file's origin)." };
  });
}

/* ---------- The preview ---------- */

export const KEYS_PATH = "/etc/bind/easydns/keys.conf";

/** isSecretFile: keys.conf (TSIG secrets), whose content is never shown. */
export function isSecretFile(f: Pick<PreviewFile, "path" | "secret">): boolean {
  return !!f.secret || f.path === KEYS_PATH || /(^|\/)keys\.conf$/.test(f.path);
}

/** A file of the preview as the review shows it. */
export interface FileRow {
  path: string;
  status: PreviewFile["status"];
  secret: boolean;
  edits?: NonNullable<PreviewFile["edits"]>;
  conflicts: string[];
  notes: string[];
  added: number;
  removed: number;
  /** What the diff viewer compares; never set for a secret file. */
  diff?: { original: string; modified: string; language: string };
  /** Whether the file's hand edits can be replaced (or kept again). */
  overwritable: boolean;
}

/** fileRow is a preview file for display: a secret file keeps only its
 * path and status, whatever the API sent. */
export function fileRow(f: PreviewFile): FileRow {
  if (isSecretFile(f)) {
    // keys.conf: changed or unchanged, never new/removed wording that
    // hints at its content, never its text or a line count.
    const status = f.status === "unchanged" ? "unchanged" : f.status === "delete" ? "delete" : "changed";
    return { path: f.path, status, secret: true, conflicts: [], notes: [], added: 0, removed: 0, overwritable: false };
  }
  return {
    path: f.path,
    status: f.status,
    secret: false,
    edits: f.edits,
    conflicts: f.conflicts ?? [],
    notes: f.notes ?? [],
    added: f.added,
    removed: f.removed,
    // The editor's zone-file language is "dns" (the API says dns-zone).
    diff: { original: f.original ?? "", modified: f.modified ?? "", language: f.language === "dns-zone" ? "dns" : f.language || "bind" },
    overwritable: f.edits === "conflict" || f.edits === "overwrite",
  };
}

/** One record set change of a zone. */
export interface SetRow {
  key: string;
  change: SetChangeKind;
  owner: string;
  type: string;
  before: string[];
  after: string[];
  ttlBefore?: number;
  ttlAfter?: number;
  ttlChanged: boolean;
  dataChanged: boolean;
  origin: SetChange["origin"];
  pinned: boolean;
  scope: string;
  views: string[];
}

export interface ZoneRow {
  zone: string;
  type: string;
  views: string[];
  status: ZoneDiff["status"];
  settingsChanged: boolean;
  sets: SetRow[];
  /** "2 added · 1 changed · settings change" */
  summary: string;
}

function sameList(a: readonly string[], b: readonly string[]): boolean {
  const n = (x: readonly string[]) => x.map((d) => d.trim().split(/\s+/).join(" ")).sort();
  return JSON.stringify(n(a)) === JSON.stringify(n(b));
}

function setRow(s: SetChange, change: SetChangeKind, i: number): SetRow {
  const before = s.before ?? [];
  const after = s.after ?? [];
  return {
    key: `${change}:${s.owner}/${s.type}/${s.scope ?? ""}/${(s.views ?? []).join(",")}/${i}`,
    change,
    owner: s.owner,
    type: s.type,
    before,
    after,
    ttlBefore: s.ttl_before,
    ttlAfter: s.ttl_after,
    ttlChanged: change === "changed" && (s.ttl_before ?? -1) !== (s.ttl_after ?? -1),
    dataChanged: change !== "changed" || !sameList(before, after),
    origin: s.origin ?? {},
    pinned: !!s.pinned,
    scope: s.scope || "global",
    views: s.views ?? [],
  };
}

function plural(n: number, one: string, many = one + "s"): string {
  return `${n} ${n === 1 ? one : many}`;
}

export function zoneRow(z: ZoneDiff): ZoneRow {
  const sets = [
    ...(z.added ?? []).map((s, i) => setRow(s, "added", i)),
    ...(z.changed ?? []).map((s, i) => setRow(s, "changed", i)),
    ...(z.removed ?? []).map((s, i) => setRow(s, "removed", i)),
  ];
  const parts: string[] = [];
  if (z.added?.length) parts.push(`${z.added.length} added`);
  if (z.changed?.length) parts.push(`${z.changed.length} changed`);
  if (z.removed?.length) parts.push(`${z.removed.length} removed`);
  if (z.settings_changed) parts.push("settings change");
  const summary =
    z.status === "unchanged"
      ? "no change"
      : parts.length
        ? `${parts.join(" · ")}${sets.length ? ` (${plural(sets.length, "record set")})` : ""}`
        : z.status === "removed"
          ? "the zone is removed"
          : "no record change";
  return { zone: z.zone, type: z.type, views: z.views ?? [], status: z.status, settingsChanged: !!z.settings_changed, sets, summary };
}

export interface PreviewView {
  files: FileRow[];
  changedFiles: FileRow[];
  counts: Record<PreviewFile["status"], number>;
  zones: ZoneRow[];
  changedZones: ZoneRow[];
  unchangedZones: ZoneRow[];
  errors: PlanProblem[];
  warnings: PlanProblem[];
  checksFailed: number;
  /** Deploying would change nothing (needs the draft to equal the plan in
   * force: pending false). */
  nothing: boolean;
}

/** previewView is the review's model of a preview. pending: the saved
 * draft differs from the plan in force. */
export function previewView(pv: DnsPreview, pending: boolean): PreviewView {
  const files = (pv.files ?? []).map(fileRow);
  const counts: Record<PreviewFile["status"], number> = { new: 0, changed: 0, unchanged: 0, delete: 0 };
  for (const f of files) counts[f.status]++;
  const zones = (pv.zones ?? []).map(zoneRow);
  const order: Record<ZoneDiff["status"], number> = { new: 0, changed: 1, removed: 2, unchanged: 3 };
  zones.sort((a, b) => order[a.status] - order[b.status] || a.zone.localeCompare(b.zone));
  const problems = pv.problems ?? [];
  const changedFiles = files.filter((f) => f.status !== "unchanged");
  const changedZones = zones.filter((z) => z.status !== "unchanged");
  const nothing =
    !pending && pv.reload === "none" && changedFiles.length === 0 && changedZones.length === 0 && (pv.listeners ?? []).length === 0;
  return {
    files,
    changedFiles,
    counts,
    zones,
    changedZones,
    unchangedZones: zones.filter((z) => z.status === "unchanged"),
    errors: problems.filter((p) => p.severity === "error"),
    warnings: problems.filter((p) => p.severity !== "error"),
    checksFailed: (pv.checks ?? []).filter((c) => !c.ok).length,
    nothing,
  };
}

/** toggleOverwrite adds or removes a file of the overwrite list. */
export function toggleOverwrite(list: readonly string[], path: string): string[] {
  return list.includes(path) ? list.filter((x) => x !== path) : [...list, path];
}

/** What deploying is blocked by. */
export interface BlockInput {
  access: DnsAccess;
  problems: readonly PlanProblem[];
  nothing: boolean;
  /** The draft was saved at least once. */
  saved: boolean;
  /** A plan is in force. */
  deployed: boolean;
  /** The deployment job running now (0: none). */
  running?: number;
}

/** deployBlockReason says why Deploy is off ("" = it may run). */
export function deployBlockReason(o: BlockInput): string {
  const perm = deployBlocked(o.access);
  if (perm) return perm;
  if (o.running) return `A deployment is running (job ${o.running}): wait for it to finish, then review again.`;
  if (!o.saved && !o.deployed) return "Save the draft first: the setup wizard or any DNS page saves it.";
  const errors = o.problems.filter((p) => p.severity === "error").length;
  if (errors) {
    return errors === 1
      ? "Fix the error above first: deployment refuses a draft with errors."
      : `Fix the ${errors} errors above first: deployment refuses a draft with errors.`;
  }
  if (o.nothing) return "Nothing to deploy: named already runs exactly this draft.";
  return "";
}

/* ---------- A refused deployment ---------- */

export interface DeployErrorView {
  code: string;
  title: string;
  text: string;
  /** The plan's problems (409 dns.plan_errors), by field. */
  problems: PlanProblem[];
  /** The review previews again by itself. */
  repreview: boolean;
  /** The deployment running (409 dns.busy). */
  job?: number;
}

interface ProblemBody {
  code?: string;
  detail?: string;
  title?: string;
  errors?: { location?: string; message?: string }[] | null;
}

/** fieldOfLocation turns an error location (body.plan.zones[0].soa) into
 * the plan's field path (zones[0].soa). */
export function fieldOfLocation(loc: string | undefined): string {
  if (!loc) return "";
  return loc.replace(/^body\.plan\.?/, "").replace(/^version\.?/, "").replace(/^body\.?/, "");
}

/** deployErrorView explains POST /dns/plan/deploy's refusal. */
export function deployErrorView(status: number, body: unknown): DeployErrorView {
  const b = (body && typeof body === "object" ? body : {}) as ProblemBody;
  const detail = b.detail || b.title || `HTTP ${status}`;
  const code = b.code ?? "";
  switch (code) {
    case "dns.stale":
      return {
        code,
        title: "The configuration changed since this preview",
        text: "Something changed after the preview was made: the draft, the configuration in force, a TSIG secret or a file on the host. Nothing was deployed. The review below is fresh: read it again, then deploy.",
        problems: [],
        repreview: true,
      };
    case "dns.plan_errors":
      return {
        code,
        title: "Deployment refused: the draft has errors",
        text: "Nothing was written. Fix these problems, then deploy again.",
        problems: (b.errors ?? []).map((e) => ({ field: fieldOfLocation(e.location), message: e.message ?? "", severity: "error" })),
        repreview: true,
      };
    case "dns.busy": {
      const m = /job (\d+)/.exec(detail);
      return {
        code,
        title: "A deployment is running",
        text: "Only one DNS deployment runs at a time. Follow the running one; when it finishes, review again.",
        problems: [],
        repreview: false,
        job: m ? Number(m[1]) : undefined,
      };
    }
    case "dns.unavailable":
      return { code, title: "The DNS service isn't running", text: `EasyDNS's DNS provisioner didn't start: ${detail}.`, problems: [], repreview: false };
  }
  if (status === 403) {
    return { code, title: "Not allowed", text: "Deploying needs the dns.deploy permission.", problems: [], repreview: false };
  }
  return { code, title: "The deployment didn't start", text: detail, problems: [], repreview: false };
}

/* ---------- Pending changes: the saved draft against the plan in force ---------- */

export type PendingStatus = "added" | "removed" | "changed";
export const PENDING_TERMS: Record<PendingStatus, ToneTerm> = {
  added: { label: "added", tone: "info", help: "In the saved draft, not in the configuration in force: deploying adds it." },
  removed: { label: "removed", tone: "err", help: "In the configuration in force, no longer in the saved draft: deploying removes it." },
  changed: { label: "changed", tone: "warn", help: "In both, with different settings: deploying changes it." },
};

export interface PendingItem {
  name: string;
  status: PendingStatus;
  detail: string;
}

export interface PendingSection {
  /** The plan's field (server.recursion). */
  field: string;
  label: string;
  /** The DNS server page's tab that edits it. */
  tab: string;
}

export interface PendingDiff {
  /** A plan is in force. */
  deployed: boolean;
  zones: (PendingItem & { type: string })[];
  server: PendingSection[];
  keys: PendingItem[];
  views: PendingItem[];
  policies: PendingItem[];
  /** How many things differ. */
  total: number;
}

const SERVER_SECTIONS: { key: string; label: string; tab: string }[] = [
  { key: "listeners", label: "Listeners", tab: "listeners" },
  { key: "name_servers", label: "Name servers (HA pair)", tab: "listeners" },
  { key: "recursion", label: "Recursion & forwarders", tab: "recursion" },
  { key: "allow_query", label: "Who may query", tab: "recursion" },
  { key: "allow_transfer", label: "Zone transfers", tab: "access" },
  { key: "notify", label: "Notify", tab: "access" },
  { key: "also_notify", label: "Also notify", tab: "access" },
  { key: "acls", label: "ACLs", tab: "access" },
  { key: "logging", label: "Logging", tab: "logging" },
  { key: "statistics", label: "Statistics channel", tab: "logging" },
  { key: "extra", label: "Other options", tab: "options" },
  { key: "statements", label: "Other statements", tab: "options" },
];

function setId(s: RRSet): string {
  const views = s.scope === "host-local" ? [...(s.views ?? [])].sort().join(",") : "";
  return `${s.owner.toLowerCase()}\0${s.type.toUpperCase()}\0${s.scope || "global"}\0${views}`;
}

function byName<T extends { name: string }>(
  a: readonly T[] | undefined,
  b: readonly T[] | undefined,
  detail: (x: T | undefined, y: T | undefined) => string = () => "",
): PendingItem[] {
  const before = new Map((b ?? []).map((x) => [x.name, x]));
  const after = new Map((a ?? []).map((x) => [x.name, x]));
  const out: PendingItem[] = [];
  for (const [name, x] of after) {
    const y = before.get(name);
    if (!y) out.push({ name, status: "added", detail: detail(x, undefined) });
    else if (canon(x) !== canon(y)) out.push({ name, status: "changed", detail: detail(x, y) });
  }
  for (const [name, y] of before) if (!after.has(name)) out.push({ name, status: "removed", detail: detail(undefined, y) });
  return out;
}

function zoneDetail(z: Plan["zones"][number] | undefined, was: Plan["zones"][number] | undefined): string {
  const sets = (x: typeof z) => new Map((x?.records ?? []).map((s) => [setId(s), canon(s)]));
  if (z && !was) return z.records?.length ? plural(z.records.length, "record set") : "";
  if (!z && was) return was.records?.length ? plural(was.records.length, "record set") : "";
  if (!z || !was) return "";
  const a = sets(z);
  const b = sets(was);
  let added = 0;
  let removed = 0;
  let changed = 0;
  for (const [k, v] of a) {
    if (!b.has(k)) added++;
    else if (b.get(k) !== v) changed++;
  }
  for (const k of b.keys()) if (!a.has(k)) removed++;
  const { records: _r1, ...s1 } = z;
  const { records: _r2, ...s2 } = was;
  void _r1;
  void _r2;
  const parts: string[] = [];
  if (added) parts.push(`${plural(added, "set")} added`);
  if (changed) parts.push(`${plural(changed, "set")} changed`);
  if (removed) parts.push(`${plural(removed, "set")} removed`);
  if (canon(s1) !== canon(s2)) parts.push("settings change");
  return parts.join(" · ");
}

/** pendingDiff compares the saved draft with the plan in force (null: no
 * plan deployed yet, so everything in the draft is new). */
export function pendingDiff(plan: Plan, applied: Plan | null | undefined): PendingDiff {
  const was = applied ?? null;
  const zones = byName(plan.zones, was?.zones, zoneDetail).map((z) => {
    const zone = plan.zones.find((x) => x.name === z.name) ?? was?.zones.find((x) => x.name === z.name);
    return { ...z, type: zone?.type ?? "" };
  });
  const server: PendingSection[] = [];
  const cur = plan.server as unknown as Record<string, unknown>;
  const old = (was?.server ?? {}) as unknown as Record<string, unknown>;
  for (const s of SERVER_SECTIONS) {
    if (canon(cur[s.key]) !== canon(old[s.key])) server.push({ field: `server.${s.key}`, label: s.label, tab: s.tab });
  }
  const keys = byName(plan.server.keys, was?.server.keys, (x, y) =>
    x && y && x.algorithm !== y.algorithm ? `${y.algorithm} → ${x.algorithm}` : (x ?? y)?.algorithm ?? "",
  );
  const views = byName(plan.views, was?.views);
  const policies = byName(plan.dnssec_policies, was?.dnssec_policies);
  return {
    deployed: !!was,
    zones,
    server,
    keys,
    views,
    policies,
    total: zones.length + server.length + keys.length + views.length + policies.length,
  };
}
