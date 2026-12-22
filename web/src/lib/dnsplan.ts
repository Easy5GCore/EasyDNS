// The DNS plan as the pages edit it (GET/PUT /dns/plan): its types, the
// fields each zone type takes, names relative to a zone, record origins,
// and the saved draft's problems by field path. Pure (tested in
// dnsplan.test.ts); mirrors internal/dnsplan where the pages check before
// saving, and the server stays the final word.
import type { Schemas } from "./api";

export type Plan = Schemas["Plan"];
export type DnsState = Schemas["State"];
export type Server = Schemas["Server"];
export type Listener = Schemas["Listener"];
export type NameServer = Schemas["NameServer"];
export type Recursion = Schemas["Recursion"];
export type Remote = Schemas["Remote"];
export type ACL = Schemas["ACL"];
export type TSIGKey = Schemas["TSIGKey"];
export type TSIGKeyInfo = Schemas["TSIGKeyInfo"];
export type View = Schemas["View"];
export type Zone = Schemas["Zone"];
export type SOA = Schemas["SOA"];
export type RRSet = Schemas["RRSet"];
export type Origin = Schemas["Origin"];
export type PlanOption = Schemas["Option"];
export type LogChannel = Schemas["LogChannel"];
export type LogCategory = Schemas["LogCategory"];
export type Statistics = Schemas["Statistics"];
export type DNSSECPolicy = Schemas["DNSSECPolicy"];
export type PolicyKey = Schemas["PolicyKey"];
export type NSEC3 = Schemas["NSEC3"];
export type PlanProblem = Schemas["Problem"];
export type DnsPreview = Schemas["Preview"];
export type PreviewFile = Schemas["PreviewFile"];
export type ZoneDiff = Schemas["ZoneDiff"];
export type SetChange = Schemas["SetChange"];
export type SerialBump = Schemas["SerialBump"];
export type ListenerChange = Schemas["ListenerChange"];
export type BindCheck = Schemas["BindCheck"];
export type DnsStatus = Schemas["DNSStatus"];
export type ZoneStatus = Schemas["ZoneStatus"];
export type DeployRecord = Schemas["DeployRecord"];

/** The largest TTL and SOA timer BIND takes (2^31 - 1 seconds). */
export const MAX_TTL = 2147483647;
/** A zone's TTL when it sets none. */
export const DEFAULT_TTL = 3600;

/* ---------- Zone types ---------- */

export const ZONE_TYPES = ["primary", "secondary", "forward", "stub", "static-stub", "mirror", "redirect"] as const;
export type ZoneType = (typeof ZONE_TYPES)[number];

/** The fields a zone type takes (internal/dnsplan zoneType). */
export interface ZoneFields {
  /** Records and the SOA (primary; redirect without primaries). */
  data: boolean;
  primaries: boolean;
  /** Primaries are required. */
  needsPrimaries: boolean;
  forwarders: boolean;
  /** static-stub server addresses and names. */
  staticServers: boolean;
  allowQuery: boolean;
  allowTransfer: boolean;
  allowUpdate: boolean;
  notify: boolean;
  dnssec: boolean;
}

export function zoneFields(z: Pick<Zone, "type" | "name" | "primaries">): ZoneFields {
  const t = z.type;
  const data = t === "primary" || (t === "redirect" && !(z.primaries ?? []).length);
  return {
    data,
    primaries: t !== "primary" && t !== "forward" && t !== "static-stub",
    needsPrimaries: t === "secondary" || t === "stub" || (t === "mirror" && z.name !== "."),
    forwarders: t === "forward",
    staticServers: t === "static-stub",
    allowQuery: t !== "forward",
    allowTransfer: t !== "forward" && t !== "static-stub",
    allowUpdate: t === "primary",
    notify: t !== "forward" && t !== "static-stub",
    dnssec: t === "primary" || t === "secondary",
  };
}

/* ---------- Names ---------- */

const reZoneLabel = /^[a-z0-9_-]{1,63}$/;
const reLabel = /^[A-Za-z0-9_-]{1,63}$/;

/** zoneNameProblem says what is wrong with a zone name ("" = fine). */
export function zoneNameProblem(n: string): string {
  if (n === ".") return "";
  if (!n) return "A zone needs a name.";
  if (n.endsWith(".")) return "Zone names are written without the trailing dot.";
  if (n.length > 253) return "The name is longer than 253 characters.";
  if (!n.split(".").every((l) => reZoneLabel.test(l))) {
    return "Labels are 1 to 63 characters of a-z, 0-9, hyphen and underscore (lower case).";
  }
  return "";
}

/** ownerProblem says what is wrong with a relative owner ("" = fine). */
export function ownerProblem(o: string): string {
  if (o === "@") return "";
  if (!o) return 'An owner is needed ("@" for the zone\'s apex).';
  if (o.endsWith(".")) return 'Owners are relative to the zone ("www", "@" for the apex), without a trailing dot.';
  const ok = o.split(".").every((l, i) => (l === "*" && i === 0) || reLabel.test(l));
  return ok ? "" : 'Labels are 1 to 63 characters of letters, digits, hyphen and underscore (a leading "*" for a wildcard).';
}

/** fqdnProblem says what is wrong with a fully qualified name ("" = fine). */
export function fqdnProblem(n: string): string {
  if (n === ".") return "";
  if (!n.endsWith(".")) return "Names in record data are fully qualified, ending with a dot.";
  const t = n.slice(0, -1);
  if (t.length > 253) return "The name is longer than 253 characters.";
  return t.split(".").every((l) => reLabel.test(l)) ? "" : "Labels are 1 to 63 characters of letters, digits, hyphen and underscore.";
}

/** absName is the fully qualified form of a relative owner in zone. */
export function absName(owner: string, zone: string): string {
  const z = zone === "." ? "." : zone + ".";
  if (owner === "@" || owner === "") return z;
  return zone === "." ? owner + "." : owner + "." + z;
}

/** relName is the owner of a fully qualified name in zone ("@" at the
 * apex); the name itself when it lies outside the zone. */
export function relName(name: string, zone: string): string {
  const n = name.toLowerCase();
  const apex = absName("@", zone).toLowerCase();
  if (n === apex) return "@";
  if (zone === ".") return name.replace(/\.$/, "");
  return n.endsWith("." + apex) ? name.slice(0, name.length - apex.length - 1) : name;
}

/** qualify turns what someone typed for a name in record data into the
 * fully qualified form: "@" is the apex, a name ending with a dot is kept,
 * anything else is relative to the zone ("mail" → "mail.example.net.").
 * The dots of the canonical form are what the API takes. */
export function qualify(typed: string, zone: string): string {
  const t = typed.trim();
  if (!t) return "";
  if (t === "@") return absName("@", zone);
  if (t.endsWith(".")) return t;
  return absName(t, zone);
}

/** shortName shows a fully qualified name relative to zone where it lies
 * inside it ("mail.example.net." in example.net → "mail"). */
export function shortName(name: string, zone: string): string {
  const r = relName(name, zone);
  return r === name ? name : r;
}

/* ---------- Listeners in an HA pair ---------- */

/** The node role of a listener on each node's own loopback: it holds no
 * address (each node of the pair fills in its own). */
export const NODE_LOOPBACK = "loopback";

/** What the pages show where a node-loopback listener's address would be. */
export const NODE_LOOPBACK_TEXT = "this node's loopback";

/** isNodeLoopback: a listener on the HA node's own loopback (no address). */
export function isNodeLoopback(l: Pick<Listener, "node">): boolean {
  return l.node === NODE_LOOPBACK;
}

/** listenerAddressText is a listener's address as shown: a listener
 * without one is the node-loopback kind (the only one the plan accepts
 * without an address). */
export function listenerAddressText(address: string): string {
  return address || NODE_LOOPBACK_TEXT;
}

/* ---------- Origins ---------- */

export const ORIGIN_KINDS = ["admin", "generated", "imported"] as const;
export type OriginKind = (typeof ORIGIN_KINDS)[number];

/** originKind is a set's origin ("" = admin). */
export function originKind(rr: Pick<RRSet, "origin">): OriginKind {
  const k = rr.origin?.kind ?? "";
  return k === "generated" || k === "imported" ? k : "admin";
}

/** isLocked: a generated or imported set that isn't pinned is read-only
 * (sync owns it); Override pins it to edit it. */
export function isLocked(rr: Pick<RRSet, "origin" | "pinned">): boolean {
  return originKind(rr) !== "admin" && !rr.pinned;
}

/** pinSet is the administrator's override: sync no longer changes the
 * set; its origin stays to say where it came from. */
export function pinSet(rr: RRSet): RRSet {
  return { ...rr, pinned: true };
}

/** unpinSet hands a generated or imported set back to sync. */
export function unpinSet(rr: RRSet): RRSet {
  const { pinned: _pinned, ...rest } = rr;
  void _pinned;
  return rest;
}

/** setKey identifies a set within a zone (owner and type). */
export function setKey(rr: Pick<RRSet, "owner" | "type">): string {
  return `${rr.owner.toLowerCase()}/${rr.type}`;
}

/* ---------- Problems ---------- */

/** problemsAt are the saved draft's problems on a field and below it
 * ("zones[0]" holds "zones[0].soa.mname"); exact = only that field. */
export function problemsAt(problems: readonly PlanProblem[] | null | undefined, path: string, exact = false): PlanProblem[] {
  return (problems ?? []).filter(
    (p) => p.field === path || (!exact && (p.field.startsWith(path + ".") || p.field.startsWith(path + "["))),
  );
}

/** problemText joins the messages of a field's problems ("" = none). */
export function problemText(problems: readonly PlanProblem[] | null | undefined, path: string, exact = true): string {
  return [...new Set(problemsAt(problems, path, exact).map((p) => p.message))].join(" ");
}

export const hasErrors = (ps: readonly PlanProblem[] | null | undefined) => (ps ?? []).some((p) => p.severity === "error");

/** draftProblemsTitle heads the callout of the saved draft's problems. */
export function draftProblemsTitle(problems: readonly PlanProblem[]): string {
  const errors = problems.filter((p) => p.severity === "error").length;
  const n = new Set(problems.map((p) => p.message)).size;
  if (errors > 0) return `The saved draft has ${errors === 1 ? "an error" : `${errors} errors`}`;
  return `The saved draft has ${n === 1 ? "a warning" : `${n} warnings`}`;
}

/** Where a problem's field is edited: the page and its tab. */
export interface ProblemPlace {
  to: "/zones/$zone" | "/server" | "/dnssec" | "/zones";
  zone?: string;
  tab?: string;
  label: string;
}

const serverTabOf: [RegExp, string, string][] = [
  [/^server\.listeners/, "listeners", "Listeners"],
  [/^server\.name_servers/, "listeners", "Name servers"],
  [/^server\.(recursion|allow_query)/, "recursion", "Recursion & forwarders"],
  [/^server\.(acls|allow_transfer|notify|also_notify)/, "access", "Access (ACLs)"],
  [/^server\.keys/, "tsig", "TSIG keys"],
  [/^server\.(logging|statistics)/, "logging", "Logging"],
  [/^server\.(extra|statements)/, "options", "All options"],
];

/** problemPlace says where to fix a problem of the plan at field. */
export function problemPlace(plan: Plan | undefined, field: string): ProblemPlace {
  const z = /^zones\[(\d+)\](?:\.([a-z_]+))?/.exec(field);
  if (z) {
    const zone = plan?.zones?.[Number(z[1])]?.name;
    if (!zone) return { to: "/zones", label: "Zones" };
    const part = z[2] ?? "";
    if (part === "records") return { to: "/zones/$zone", zone, tab: "records", label: `${zone}: Records` };
    if (part === "dnssec") return { to: "/zones/$zone", zone, tab: "dnssec", label: `${zone}: DNSSEC` };
    return { to: "/zones/$zone", zone, tab: "settings", label: `${zone}: Settings` };
  }
  if (field.startsWith("views")) return { to: "/server", tab: "views", label: "DNS server: Views" };
  if (field.startsWith("dnssec_policies")) return { to: "/dnssec", label: "DNSSEC" };
  for (const [re, tab, label] of serverTabOf) {
    if (re.test(field)) return { to: "/server", tab, label: `DNS server: ${label}` };
  }
  return { to: "/server", tab: "listeners", label: "DNS server" };
}

/* ---------- The document ---------- */

/** strip drops what the API adds to a plan ($schema), for editing. */
export function strip(p: Plan): Plan {
  const { $schema: _s, ...rest } = p as Plan & { $schema?: string };
  void _s;
  return structuredClone(rest) as Plan;
}

/** canon is a plan's comparable text: keys sorted, empty lists, empty
 * strings, false and null left out (the API omits them too). */
export function canon(v: unknown): string {
  return JSON.stringify(norm(v));
}

function norm(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(norm);
  if (v && typeof v === "object") {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(v).sort()) {
      if (k === "$schema") continue;
      const x = norm((v as Record<string, unknown>)[k]);
      if (x === undefined || x === null || x === "" || x === false) continue;
      if (Array.isArray(x) && x.length === 0) continue;
      if (x && typeof x === "object" && !Array.isArray(x) && Object.keys(x).length === 0) continue;
      out[k] = x;
    }
    return out;
  }
  return v;
}

/** zoneIndex is the position of a zone in the plan (-1 = none). */
export function zoneIndex(plan: Plan | undefined, name: string): number {
  return (plan?.zones ?? []).findIndex((z) => z.name === name);
}

/** The SOA a new primary zone starts with: the primary server and the
 * hostmaster mailbox in the zone, BIND's usual timers. */
export function defaultSOA(zone: string, ns = absName("ns1", zone)): SOA {
  return {
    mname: ns,
    rname: absName("hostmaster", zone),
    refresh: 3600,
    retry: 900,
    expire: 1209600,
    minimum: 300,
  };
}

/** What a new zone needs beyond its name and type. */
export interface NewZone {
  name: string;
  type: ZoneType;
  /** Primary zones: the name server (relative or fully qualified). */
  ns?: string;
  /** Primary zones: the name server's address when it lies in the zone
   * (its glue). */
  nsAddress?: string;
  /** Secondary, stub, mirror and redirect zones: the primaries. */
  primaries?: Remote[];
  /** Forward zones. */
  forwarders?: Remote[];
  forward?: "first" | "only" | "";
  /** Static-stub zones. */
  serverAddresses?: string[];
  views?: string[];
}

/** newZone builds a zone of any type that validates as it stands: a
 * primary zone gets its SOA, the apex NS and, when the name server lies
 * inside the zone, its address. */
export function newZone(n: NewZone): Zone {
  const z: Zone = { name: n.name, type: n.type };
  if (n.views?.length) z.views = [...n.views];
  if (n.type === "primary" || (n.type === "redirect" && !n.primaries?.length)) {
    const ns = qualify(n.ns || "ns1", n.name);
    z.soa = defaultSOA(n.name, ns);
    const records: RRSet[] = [{ owner: "@", type: "NS", data: [ns] }];
    const rel = relName(ns, n.name);
    if (rel !== ns && n.nsAddress) {
      records.push({ owner: rel, type: n.nsAddress.includes(":") ? "AAAA" : "A", data: [n.nsAddress] });
    }
    z.records = records;
  }
  if (n.primaries?.length && n.type !== "primary") z.primaries = n.primaries;
  if (n.type === "forward") {
    z.forwarders = n.forwarders ?? [];
    if (n.forward) z.forward = n.forward;
  }
  if (n.type === "static-stub") z.server_addresses = n.serverAddresses ?? [];
  return z;
}

/** reverseZone is the in-addr.arpa / ip6.arpa zone of an IPv4 /8, /16 or
 * /24 or an IPv6 prefix on a nibble boundary ("192.0.2.0/24" →
 * "2.0.192.in-addr.arpa"); "" when the prefix isn't on such a boundary. */
export function reverseZone(cidr: string): string {
  const [addr, lenText] = cidr.trim().split("/");
  const len = Number(lenText);
  if (!addr || !Number.isInteger(len)) return "";
  if (!addr.includes(":")) {
    const o = addr.split(".");
    if (o.length !== 4 || o.some((x) => !/^\d{1,3}$/.test(x) || Number(x) > 255)) return "";
    if (len !== 8 && len !== 16 && len !== 24) return "";
    return [...o.slice(0, len / 8)].reverse().join(".") + ".in-addr.arpa";
  }
  if (len % 4 !== 0 || len < 4 || len > 124) return "";
  const nibbles = expand6(addr);
  if (!nibbles) return "";
  return nibbles.slice(0, len / 4).split("").reverse().join(".") + ".ip6.arpa";
}

function expand6(a: string): string {
  const parts = a.split("::");
  if (parts.length > 2) return "";
  const head = parts[0] ? parts[0].split(":") : [];
  const tail = parts.length === 2 && parts[1] ? parts[1].split(":") : [];
  const fill = 8 - head.length - tail.length;
  if (fill < 0 || (parts.length === 1 && fill !== 0)) return "";
  const groups = [...head, ...Array(fill).fill("0"), ...tail];
  if (!groups.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g))) return "";
  return groups.map((g) => g.toLowerCase().padStart(4, "0")).join("");
}
