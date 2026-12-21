// The Zones pages' own logic: a zone's state against what is deployed and
// what named serves, the words those states and the zone's settings are
// shown with, new-zone checks, type changes that clear what the new type
// doesn't take, SOA mailboxes and durations, DNSSEC policy keys, and what a
// history version changed in one zone. Pure (dnszones.test.ts, with the
// explanation coverage test).
import {
  ZONE_TYPES,
  canon,
  defaultSOA,
  fqdnProblem,
  qualify,
  relName,
  zoneFields,
  zoneNameProblem,
  type NewZone,
  type Plan,
  type PolicyKey,
  type Remote,
  type RRSet,
  type Zone,
  type ZoneStatus,
  type ZoneType,
} from "./dnsplan.ts";
import { isHostname, isIPv4, isIPv6 } from "./dnsrecords.ts";
import type { Term } from "./dnsterms.ts";

/* ---------- Draft and deployed state ---------- */

/** How the saved draft's zone compares with the zone in force. */
export type DraftState = "new" | "changed" | "same" | "removed";

export const DRAFT_STATE_TERMS: Record<DraftState | "unsaved", Term> = {
  new: { label: "New in draft", help: "Not deployed yet: the next deployment adds the zone." },
  changed: { label: "Changed in draft", help: "The saved draft differs from the zone in force; the next deployment applies the difference." },
  same: { label: "As deployed", help: "The saved draft matches the zone in force." },
  removed: { label: "Removed in draft", help: "In force now, but no longer in the draft: the next deployment removes it." },
  unsaved: { label: "Unsaved", help: "Edited on this page and not saved yet: save the draft to keep it." },
};

const zoneOf = (p: Plan | null | undefined, name: string) => (p?.zones ?? []).find((z) => z.name === name);

/** draftState compares a zone of the saved draft with the deployed plan. */
export function draftState(name: string, saved: Plan | null | undefined, applied: Plan | null | undefined): DraftState {
  const s = zoneOf(saved, name);
  const a = zoneOf(applied, name);
  if (!a) return "new";
  if (!s) return "removed";
  return canon(s) === canon(a) ? "same" : "changed";
}

/** unsavedZone: the working copy's zone differs from the saved draft's. */
export function unsavedZone(work: Zone | undefined, saved: Plan | null | undefined): boolean {
  const s = work ? zoneOf(saved, work.name) : undefined;
  return !!work && (!s || canon(work) !== canon(s));
}

/** What named does with a deployed zone. */
export type LiveState = "loaded" | "serial" | "error" | "down" | "nofile" | "undeployed";

export const LIVE_STATE_TERMS: Record<LiveState, Term> = {
  loaded: { label: "Loaded", help: "named serves the zone with the serial deployed last." },
  serial: { label: "Other serial", help: "named serves a serial other than the one deployed: it may still be loading, or a zone transfer or dynamic update changed it." },
  error: { label: "Error", help: "named or the agent reports a problem with the zone; the message says what." },
  down: { label: "Not loaded", help: "named doesn't serve the deployed zone file (named is stopped, or the zone failed to load)." },
  nofile: { label: "In force", help: "Deployed. EasyDNS writes no zone file for this zone type (or view), so there is no serial to show." },
  undeployed: { label: "Not deployed yet", help: "The zone is not in the configuration in force; deploy the draft to add it." },
};

/** zoneStatuses are the status entries of a zone (one per view). */
export function zoneStatuses(all: readonly ZoneStatus[] | null | undefined, name: string): ZoneStatus[] {
  const n = name === "." ? "." : name.replace(/\.$/, "");
  return (all ?? []).filter((z) => (z.zone === "." ? "." : z.zone.replace(/\.$/, "")) === n);
}

/** liveState sums up a zone's status entries. */
export function liveState(entries: readonly ZoneStatus[], deployed: boolean): LiveState {
  if (!deployed) return "undeployed";
  if (!entries.length) return "nofile";
  if (entries.some((e) => e.error)) return "error";
  if (entries.some((e) => !e.loaded)) return "down";
  if (entries.some((e) => e.live_serial && e.live_serial !== e.serial)) return "serial";
  return "loaded";
}

/* ---------- The zone's settings ---------- */

/** Every setting of a zone the pages show, with what it does. */
export const ZONE_FIELD_TERMS: Record<string, Term> = {
  type: { label: "Type", help: "What the server does with the zone: holds it (primary), copies it (secondary, stub, mirror), forwards it, or points at its servers (static stub)." },
  views: { label: "Views", help: "The views that serve the zone; with views, every zone sits in at least one." },
  default_ttl: { label: "Default TTL", help: "The zone's $TTL: how long resolvers cache records that set no TTL of their own. Empty = 3600 seconds." },
  soa: { label: "SOA", help: "Start of authority: the primary server's name, the administrator's mailbox and the timers secondaries use." },
  primaries: { label: "Primaries", help: "The servers the zone is copied from by zone transfer (with a TSIG key that signs the transfer, if they ask for one)." },
  forwarders: { label: "Forwarders", help: "The servers queries for names in the zone are sent to. An empty list turns forwarding off below the zone." },
  forward: { label: "Forward", help: "Whether BIND falls back to resolving from the root when the forwarders don't answer (first) or fails the query (only)." },
  server_addresses: { label: "Server addresses", help: "The addresses of the zone's authoritative servers, queried directly." },
  server_names: { label: "Server names", help: "The names of the zone's authoritative servers (fully qualified, trailing dot); BIND resolves their addresses." },
  allow_query: { label: "Allow query", help: "Who may query the zone. Empty = the server's allow-query." },
  allow_transfer: { label: "Allow transfer", help: "Who may copy the whole zone by zone transfer (AXFR/IXFR), such as its secondaries. Empty = the server's allow-transfer." },
  allow_update: { label: "Allow update", help: "Who may change the zone by dynamic update (RFC 2136), usually a TSIG key. Empty = nobody." },
  notify: { label: "Notify", help: "Whether BIND tells secondaries when the zone changes, so they transfer it at once." },
  also_notify: { label: "Also notify", help: "Servers told of changes besides the zone's NS records (with the TSIG key that signs the NOTIFY)." },
  dnssec: { label: "DNSSEC", help: "The DNSSEC policy that signs the zone, and whether BIND signs inline." },
  extra: { label: "Other options", help: "Every other BIND option of the zone statement, from the settings catalog." },
  records: { label: "Records", help: "The zone's record sets." },
};

/** The SOA's fields. */
export const SOA_TERMS: Record<"mname" | "rname" | "serial" | "refresh" | "retry" | "expire" | "minimum", Term> = {
  mname: { label: "Primary server", help: "The name of the zone's primary name server (MNAME); NOTIFY is not sent to it. Typed relative to the zone or fully qualified." },
  rname: {
    label: "Administrator mailbox",
    help: 'The mailbox of the zone\'s administrator (RNAME). Type it as an address, hostmaster@example.net; the zone writes it as a name, "@" becoming a dot: hostmaster.example.net.',
  },
  serial: { label: "Serial", help: "Set by EasyDNS at each deployment (YYYYMMDDnn), bumped only when the zone's content changes; secondaries transfer the zone when it grows." },
  refresh: { label: "Refresh", help: "How often secondaries check the serial for changes (when no NOTIFY reaches them)." },
  retry: { label: "Retry", help: "How long a secondary waits before checking again after a failed refresh." },
  expire: { label: "Expire", help: "How long secondaries keep answering for the zone when they can't reach the primary; then they stop. At least refresh plus retry." },
  minimum: { label: "Negative TTL", help: "How long resolvers cache a \"no such name\" or \"no such record\" answer (RFC 2308). BIND caps it at 3 hours." },
};

export const SOA_TIMERS = ["refresh", "retry", "expire", "minimum"] as const;

/** humanDuration reads seconds as a person would ("1 hour", "2 weeks",
 * "1 day 6 hours"). */
export function humanDuration(s: number): string {
  if (!Number.isFinite(s) || s < 0) return "";
  if (s === 0) return "0 seconds";
  const units: [number, string][] = [
    [604800, "week"],
    [86400, "day"],
    [3600, "hour"],
    [60, "minute"],
    [1, "second"],
  ];
  const parts: string[] = [];
  let rest = Math.floor(s);
  for (const [n, u] of units) {
    if (rest >= n) {
      const k = Math.floor(rest / n);
      rest -= k * n;
      parts.push(`${k} ${u}${k === 1 ? "" : "s"}`);
    }
    if (parts.length === 2) break;
  }
  return (rest > 0 ? "about " : "") + parts.join(" ");
}

/** rnameMailbox shows an SOA mailbox name as an address
 * ("hostmaster.example.net." → "hostmaster@example.net"). */
export function rnameMailbox(rname: string): string {
  const n = rname.replace(/\.$/, "");
  const i = n.indexOf(".");
  if (!n || i <= 0) return "";
  return `${n.slice(0, i)}@${n.slice(i + 1)}`;
}

/** mailboxRname writes what someone typed for the mailbox as the SOA's
 * name: an address's "@" becomes a dot; a name is qualified with the
 * zone. */
export function mailboxRname(typed: string, zone: string): string {
  const t = typed.trim();
  if (!t) return "";
  const at = t.indexOf("@");
  if (at > 0) return `${t.slice(0, at)}.${t.slice(at + 1).replace(/\.$/, "")}.`;
  return qualify(t, zone);
}

/** mailboxProblem checks the mailbox as typed ("" = fine). */
export function mailboxProblem(typed: string, zone: string): string {
  const t = typed.trim();
  if (!t) return "Needed: the administrator's mailbox.";
  const at = t.indexOf("@");
  if (at > 0 && t.slice(0, at).includes(".")) return "A dot in the mailbox's local part can't be written in the SOA here; use a mailbox without one.";
  if (t.indexOf("@") !== t.lastIndexOf("@") || at === 0) return "One address such as hostmaster@example.net.";
  return fqdnProblem(mailboxRname(t, zone));
}

/* ---------- Type changes ---------- */

/** The fields a zone may hold, as the server's zoneType check allows them. */
function allowedFields(type: ZoneType, z: Pick<Zone, "name" | "primaries">): Set<string> {
  const keep = new Set(["name", "type", "views", "extra", "allow_query", "allow_transfer", "notify", "also_notify"]);
  const f = zoneFields({ type, name: z.name, primaries: type === "redirect" ? z.primaries : undefined });
  if (f.data) ["records", "soa", "default_ttl"].forEach((k) => keep.add(k));
  if (f.primaries) keep.add("primaries");
  if (type === "forward") {
    ["forwarders", "forward"].forEach((k) => keep.add(k));
    ["allow_query", "allow_transfer", "notify", "also_notify"].forEach((k) => keep.delete(k));
  }
  if (type === "static-stub") {
    ["server_addresses", "server_names"].forEach((k) => keep.add(k));
    ["allow_transfer", "notify", "also_notify"].forEach((k) => keep.delete(k));
  }
  if (f.allowUpdate) keep.add("allow_update");
  if (f.dnssec) keep.add("dnssec");
  return keep;
}

const hasValue = (v: unknown) => v !== undefined && v !== null && v !== "" && v !== 0 && !(Array.isArray(v) && v.length === 0);

/** typesFor are the types a zone may change to: redirect is the root zone
 * only. */
export function typesFor(z: Pick<Zone, "name">): ZoneType[] {
  return ZONE_TYPES.filter((t) => t !== "redirect" || z.name === ".");
}

/** typeChange turns a zone into another type: the settings the new type
 * doesn't take are cleared (cleared lists them), and a type that holds
 * records gets an SOA when it has none. */
export function typeChange(z: Zone, to: ZoneType): { zone: Zone; cleared: string[] } {
  const keep = allowedFields(to, z);
  const out: Zone = { ...structuredClone(z), type: to };
  const cleared: string[] = [];
  for (const k of Object.keys(out) as (keyof Zone)[]) {
    if (keep.has(k)) continue;
    if (hasValue(out[k])) cleared.push(ZONE_FIELD_TERMS[k]?.label ?? k);
    delete out[k];
  }
  if (keep.has("soa") && !out.soa) out.soa = defaultSOA(z.name);
  return { zone: out, cleared };
}

/* ---------- New zones ---------- */

/** What the Add zone dialog asks beyond newZone's fields. */
export interface NewZoneInput extends NewZone {
  /** Static-stub zones: server names (fully qualified). */
  serverNames?: string[];
}

export function remoteProblem(r: Remote): string {
  const a = (r.address ?? "").trim();
  if (!a) return "An address is needed.";
  if (!isIPv4(a) && !isIPv6(a)) return `${a} is not an IPv4 or IPv6 address.`;
  if (r.port !== undefined && (!Number.isInteger(r.port) || r.port < 0 || r.port > 65535)) return "The port is 1 to 65535 (empty = 53).";
  return "";
}

/** zoneTaken says whether a zone of that name already sits in one of the
 * views (or anywhere, without views). */
export function zoneTaken(plan: Plan | undefined, name: string, views: readonly string[] | undefined): boolean {
  return (plan?.zones ?? []).some((z) => {
    if (z.name !== name) return false;
    if (!(plan?.views ?? []).length) return true;
    const a = z.views ?? [];
    const b = views ?? [];
    return !a.length || !b.length || a.some((v) => b.includes(v));
  });
}

/** newZoneProblems checks the Add zone dialog, per field ({} = fine). */
export function newZoneProblems(n: NewZoneInput, plan: Plan | undefined): Record<string, string> {
  const out: Record<string, string> = {};
  const name = n.name;
  const np = zoneNameProblem(name);
  if (np) out.name = np;
  else if (n.type === "redirect" && name !== ".") out.name = 'A redirect zone is the root zone (".").';
  else if (zoneTaken(plan, name, n.views)) out.name = `Zone ${name} already exists${(plan?.views ?? []).length ? " in one of these views" : ""}.`;
  if ((plan?.views ?? []).length && !(n.views ?? []).length) out.views = "Pick the views that serve the zone.";
  const f = zoneFields({ type: n.type, name, primaries: n.primaries });
  if (f.data && !np) {
    const ns = (n.ns ?? "").trim();
    const q = qualify(ns || "ns1", name);
    const p = /\s/.test(ns) ? "A name has no spaces." : fqdnProblem(q);
    if (p) out.ns = p;
    else if (!isHostname(q, false)) out.ns = "Not a host name (letters, digits and hyphens).";
    else if (relName(q, name) !== q) {
      const a = (n.nsAddress ?? "").trim();
      if (!a) out.nsAddress = "The name server lies inside the zone: its address is needed (glue).";
      else if (!isIPv4(a) && !isIPv6(a)) out.nsAddress = `${a} is not an IPv4 or IPv6 address.`;
    }
  }
  const prims = n.type === "primary" || n.type === "forward" || n.type === "static-stub" ? [] : (n.primaries ?? []);
  if (f.needsPrimaries && !prims.length) out.primaries = `A ${n.type} zone needs at least one primary.`;
  const rp = prims.map(remoteProblem).find(Boolean);
  if (rp) out.primaries = rp;
  if (n.type === "forward") {
    const fp = (n.forwarders ?? []).map(remoteProblem).find(Boolean);
    if (fp) out.forwarders = fp;
  }
  if (n.type === "static-stub") {
    const addrs = n.serverAddresses ?? [];
    const names = n.serverNames ?? [];
    if (!addrs.length && !names.length) out.serverAddresses = "A static-stub zone needs server addresses or server names.";
    const bad = addrs.find((a) => !isIPv4(a) && !isIPv6(a));
    if (bad) out.serverAddresses = `${bad} is not an IPv4 or IPv6 address.`;
    const badName = names.find((x) => x === "." || fqdnProblem(x));
    if (badName) out.serverNames = `${badName} is not a fully qualified name ending with a dot.`;
  }
  return out;
}

/** firstListenerAddress is the plan's first listener address that isn't
 * loopback or unspecified (a new primary zone's name server address). */
export function firstListenerAddress(plan: Plan | undefined): string {
  const l = (plan?.server?.listeners ?? []).find((x) => {
    const a = x.address;
    return !!a && !/^127\./.test(a) && a !== "::1" && a !== "0.0.0.0" && a !== "::";
  });
  return l?.address ?? "";
}

/** normZoneName reads a typed zone name: lower case, no trailing dot
 * (except the root). */
export function normZoneName(typed: string): string {
  const t = typed.trim().toLowerCase();
  if (t === "." || t === "") return t;
  return t.replace(/\.$/, "");
}

/* ---------- Views, ACLs and keys ---------- */

/** viewHelp says whom a view serves. */
export function viewHelp(plan: Plan | undefined, name: string): string {
  const v = (plan?.views ?? []).find((x) => x.name === name);
  if (!v) return `There is no view named ${name}.`;
  const who = [
    v.match_clients?.length ? `clients matching ${v.match_clients.join(", ")}` : "",
    v.match_destinations?.length ? `queries to ${v.match_destinations.join(", ")}` : "",
  ].filter(Boolean);
  return `View ${name}: serves ${who.length ? who.join(" and ") : "every client"}.`;
}

/** The names an address match list can use besides addresses: the plan's
 * ACLs and TSIG keys. */
export function aclNames(plan: Plan | undefined): { acls: string[]; keys: string[] } {
  return {
    acls: (plan?.server?.acls ?? []).map((a) => a.name),
    keys: (plan?.server?.keys ?? []).map((k) => k.name),
  };
}

/* ---------- DNSSEC ---------- */

export const BUILTIN_POLICIES = ["default", "insecure", "none"] as const;

/** The keys BIND's built-in default policy uses. */
const DEFAULT_POLICY_KEYS: PolicyKey[] = [{ role: "csk", algorithm: "ecdsap256sha256", lifetime: "unlimited" }];

/** policyKeys are the keys a policy signs with; undefined for a policy the
 * plan doesn't define. */
export function policyKeys(plan: Plan | undefined, policy: string): PolicyKey[] | undefined {
  if (policy === "default") return DEFAULT_POLICY_KEYS;
  if (policy === "insecure" || policy === "none") return [];
  return (plan?.dnssec_policies ?? []).find((p) => p.name === policy)?.keys;
}

export const KEY_ROLE_TERMS: Record<string, Term> = {
  ksk: { label: "KSK", help: "Key-signing key: signs the zone's DNSKEY set; the parent's DS record points at it." },
  zsk: { label: "ZSK", help: "Zone-signing key: signs the zone's other records; rolls without the parent." },
  csk: { label: "CSK", help: "Combined signing key: one key in both roles; the parent's DS points at it." },
};

export const ALGORITHM_TERMS: Record<string, Term> = {
  rsasha256: { label: "RSASHA256 (8)", help: "RSA with SHA-256: widely supported, large keys and signatures." },
  rsasha512: { label: "RSASHA512 (10)", help: "RSA with SHA-512." },
  ecdsap256sha256: { label: "ECDSAP256SHA256 (13)", help: "ECDSA on curve P-256: small and fast, the recommended algorithm and BIND's default." },
  ecdsap384sha384: { label: "ECDSAP384SHA384 (14)", help: "ECDSA on curve P-384." },
  ed25519: { label: "ED25519 (15)", help: "Edwards-curve Ed25519 (RFC 8080): small and fast; not every validator supports it yet." },
  ed448: { label: "ED448 (16)", help: "Edwards-curve Ed448 (RFC 8080)." },
};

/** keyLifetime reads a policy key's lifetime ("" = unlimited). */
export function keyLifetime(l: string | undefined): string {
  if (!l || l === "unlimited") return "never rolls";
  return `rolls every ${l}`;
}

/* ---------- Settings values offered ---------- */

/** The values the zone's selects offer, each explained in dnsterms'
 * VALUE_TERMS. */
export const NOTIFY_VALUES = ["", "yes", "no", "explicit", "primary-only"] as const;
export const FORWARD_VALUES = ["", "first", "only"] as const;
export const INLINE_SIGNING_VALUES = ["", "yes", "no"] as const;

/* ---------- Records ---------- */

/** setCount is how many record sets a zone holds (with the SOA). */
export function setCount(z: Zone): number {
  return (z.records ?? []).length + (z.soa ? 1 : 0);
}

/** setId tells sets apart in a zone: owner, type and the views of a
 * host-local set. */
export function setId(s: Pick<RRSet, "owner" | "type" | "scope" | "views">): string {
  return `${s.owner.toLowerCase()}/${s.type}/${s.scope === "host-local" ? [...(s.views ?? [])].sort().join(",") : ""}`;
}

/** savedSetIndex is the index of a working-copy set in the saved zone
 * (the saved draft's problems name sets by index); -1 when it is new. */
export function savedSetIndex(saved: Zone | undefined, s: Pick<RRSet, "owner" | "type" | "scope" | "views">): number {
  return (saved?.records ?? []).findIndex((x) => setId(x) === setId(s));
}

/* ---------- History ---------- */

/** planOfVersion reads a history version's value as a plan. */
export function planOfVersion(text: string | undefined): Plan | undefined {
  if (!text) return undefined;
  try {
    const v = JSON.parse(text) as { zones?: unknown; plan?: { zones?: unknown } };
    if (v && Array.isArray(v.zones)) return v as unknown as Plan;
    if (v?.plan && Array.isArray(v.plan.zones)) return v.plan as unknown as Plan;
  } catch {
    // Not JSON: no plan.
  }
  return undefined;
}

export interface SetDelta {
  kind: "added" | "removed" | "changed";
  set: RRSet;
  before?: RRSet;
}

/** What a version changed in one zone. */
export interface ZoneDelta {
  created: boolean;
  deleted: boolean;
  sets: SetDelta[];
  /** The settings (ZONE_FIELD_TERMS keys) that changed. */
  settings: string[];
}

export function zoneDelta(before: Zone | undefined, after: Zone | undefined): ZoneDelta {
  const out: ZoneDelta = { created: !before && !!after, deleted: !!before && !after, sets: [], settings: [] };
  const b = new Map((before?.records ?? []).map((s) => [setId(s), s]));
  const a = new Map((after?.records ?? []).map((s) => [setId(s), s]));
  for (const [k, s] of a) {
    const o = b.get(k);
    if (!o) out.sets.push({ kind: "added", set: s });
    else if (canon(o) !== canon(s)) out.sets.push({ kind: "changed", set: s, before: o });
  }
  for (const [k, s] of b) if (!a.has(k)) out.sets.push({ kind: "removed", set: s });
  if (before && after) {
    const keys = new Set([...Object.keys(before), ...Object.keys(after)]);
    for (const k of keys) {
      if (k === "name" || k === "records") continue;
      const x = (before as Record<string, unknown>)[k];
      const y = (after as Record<string, unknown>)[k];
      if (canon({ v: x }) !== canon({ v: y })) out.settings.push(k);
    }
    out.settings.sort();
  }
  return out;
}

export const deltaEmpty = (d: ZoneDelta) => !d.created && !d.deleted && !d.sets.length && !d.settings.length;

/* ---------- URLs ---------- */

// The root zone's name, ".", can't be a path segment (browsers drop "/.").
// "(root)" can't be a zone name, so it stands for it in /zones/$zone.
const ROOT_PARAM = "(root)";

/** zoneParam is a zone's $zone path parameter. */
export const zoneParam = (name: string) => (name === "." ? ROOT_PARAM : name);

/** zoneFromParam reads the $zone path parameter. */
export const zoneFromParam = (p: string | undefined) => (p === ROOT_PARAM || p === "." ? "." : normZoneName(p ?? ""));
