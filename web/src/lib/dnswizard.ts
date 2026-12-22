// The first-run DNS setup wizard (/dns-setup), pure (tested in
// dnswizard.test.ts): its steps (Integrated adds Appliances, the pairing
// step), the step where a problem of the saved draft is fixed, the host's addresses a listener can use (GET /network),
// and each step's answers applied to the plan: the listeners, the
// resolver, and an optional first zone (with its reverse zone).
import {
  absName,
  isNodeLoopback,
  newZone,
  ownerProblem,
  qualify,
  relName,
  reverseZone,
  zoneNameProblem,
  type Listener,
  type Plan,
  type Remote,
  type RRSet,
  type Zone,
} from "./dnsplan.ts";
import type { Term } from "./dnsterms.ts";

/* ---------- Steps ---------- */

/** Every step, in order; the Appliances step is Integrated mode's only
 * (wizardSteps). */
export const WIZARD_STEPS = ["mode", "listeners", "resolver", "appliances", "zone", "review", "deploy"] as const;
export type WizardStep = (typeof WIZARD_STEPS)[number];

export const WIZARD_STEP_TITLES: Record<WizardStep, string> = {
  mode: "Mode",
  listeners: "Listeners",
  resolver: "Resolver",
  appliances: "Appliances",
  zone: "First zone",
  review: "Review",
  deploy: "Deploy",
};

/** The setup's modes. The plan has no mode: Integrated adds the
 * Appliances step, where paired EasyOpen5GS cores bring their zones. */
export const MODES = ["standalone", "integrated"] as const;
export type Mode = (typeof MODES)[number];

export const MODE_TERMS: Record<Mode, Term> = {
  standalone: {
    label: "Standalone DNS server",
    help: "EasyDNS is this network's DNS server on its own: authoritative for the zones you add, a resolver for your clients, or both.",
  },
  integrated: {
    label: "Easy5GCore DNS (integrated)",
    help: "The central telecom DNS of your EasyOpen5GS cores: pair each one with a link made on it, and EasyDNS serves the zones and records it brings, kept up to date by sync. The cores keep their own BIND for now (served in parallel); handing their DNS over comes in a later release.",
  },
};

/** wizardSteps are the steps of a mode: Integrated pairs appliances
 * after the resolver. */
export function wizardSteps(mode: Mode): WizardStep[] {
  return WIZARD_STEPS.filter((s) => s !== "appliances" || mode === "integrated");
}

/** stepOfField says which step fixes a problem of the plan at field: ""
 * when the wizard doesn't edit it (it is fixed on its page). Zone
 * problems belong to the First zone step only for the zones the wizard
 * added (own), when plan and own are given. */
export function stepOfField(field: string, plan?: Plan, own?: readonly string[]): WizardStep | "" {
  if (/^server\.listeners(\[|\.|$)/.test(field)) return "listeners";
  if (/^server\.(recursion|allow_query)(\[|\.|$)/.test(field)) return "resolver";
  const z = /^zones\[(\d+)\]/.exec(field);
  if (z) {
    if (!plan || !own) return "zone";
    const name = plan.zones?.[Number(z[1])]?.name;
    return name && own.includes(name) ? "zone" : "";
  }
  return "";
}

/* ---------- Addresses ---------- */

const reV4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;

export function isIPv4(a: string): boolean {
  const m = reV4.exec(a);
  return !!m && m.slice(1).every((o) => Number(o) <= 255 && String(Number(o)) === o);
}

/** nibbles6 is an IPv6 address as its 32 hex digits ("" = not one). */
export function nibbles6(a: string): string {
  if (!a.includes(":")) return "";
  const parts = a.split("::");
  if (parts.length > 2) return "";
  const head = parts[0] ? parts[0].split(":") : [];
  const tail = parts.length === 2 && parts[1] ? parts[1].split(":") : [];
  const fill = 8 - head.length - tail.length;
  if (fill < 0 || (parts.length === 1 && fill !== 0) || (parts.length === 2 && fill < 1)) return "";
  const groups = [...head, ...Array(fill).fill("0"), ...tail];
  if (!groups.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g))) return "";
  return groups.map((g) => g.toLowerCase().padStart(4, "0")).join("");
}

export function isIPv6(a: string): boolean {
  return nibbles6(a) !== "";
}

/** addressProblem says what is wrong with an IP address ("" = fine). */
export function addressProblem(a: string): string {
  if (!a) return "An address is needed.";
  return isIPv4(a) || isIPv6(a) ? "" : "Not an IPv4 or IPv6 address (192.0.2.53, 2001:db8::53).";
}

export function isLoopback(a: string): boolean {
  return a.startsWith("127.") || nibbles6(a) === "0".repeat(31) + "1";
}

/** isLinkLocal: fe80::/10, which named can't usefully listen on. */
export function isLinkLocal(a: string): boolean {
  return /^fe[89ab][0-9a-f]:/i.test(nibbles6(a).replace(/(.{4})/g, "$1:"));
}

/** A host address a listener can use. */
export interface HostAddress {
  address: string;
  prefix: number;
  cidr: string;
  /** The interface it is on. */
  link: string;
  family: 4 | 6;
  /** Given by DHCP or SLAAC: it can change. */
  dynamic: boolean;
}

interface NetLinkLike {
  name: string;
  addresses?: { cidr: string; dynamic?: boolean }[] | null;
}

/** hostAddresses lists the host's addresses from GET /network: no
 * loopback (kept apart, for the host itself), no IPv6 link-local, each
 * address once. */
export function hostAddresses(links: readonly NetLinkLike[] | null | undefined): HostAddress[] {
  const out: HostAddress[] = [];
  const seen = new Set<string>();
  for (const l of links ?? []) {
    for (const a of l.addresses ?? []) {
      const [address, len] = a.cidr.split("/");
      if (!address || seen.has(address) || isLoopback(address) || isLinkLocal(address)) continue;
      const family = isIPv4(address) ? 4 : isIPv6(address) ? 6 : 0;
      if (!family) continue;
      seen.add(address);
      out.push({ address, prefix: Number(len) || (family === 4 ? 32 : 128), cidr: a.cidr, link: l.name, family, dynamic: !!a.dynamic });
    }
  }
  return out.sort((a, b) => a.family - b.family);
}

/* ---------- Listeners ---------- */

export type Role = "auth" | "recursive" | "both";
export const ROLES: Role[] = ["both", "auth", "recursive"];

/** The loopback listeners a fresh plan has: the host's own resolver. */
export const LOOPBACK_LISTENERS: Listener[] = [
  { address: "127.0.0.1", port: 53, role: "both" },
  { address: "::1", port: 53, role: "both" },
];

export interface ListenerPick {
  address: string;
  role: Role;
  port?: number;
}

/** kept: a loopback listener, the host's own or (in an HA pair) the
 * node's own; the wizard keeps them as they are. */
export function isKeptListener(l: Listener): boolean {
  return isLoopback(l.address) || isNodeLoopback(l);
}

/** listenerPicks are the plan's listeners other than loopback (the
 * host's or the HA node's own). */
export function listenerPicks(plan: Plan): ListenerPick[] {
  return (plan.server.listeners ?? [])
    .filter((l) => !isKeptListener(l))
    .map((l) => ({ address: l.address, role: (l.role || "both") as Role, ...(l.port && l.port !== 53 ? { port: l.port } : {}) }));
}

/** applyListeners makes the plan's listeners its loopback ones (the
 * defaults when it has none), its node-loopback ones (HA pair) and the
 * picks, each address and port once (port 53 unless given). A pick keeps
 * what the plan's listener on the same address had beyond its role (its
 * service address, its node). */
export function applyListeners(plan: Plan, picks: readonly ListenerPick[]): Plan {
  const p = structuredClone(plan);
  const old = p.server.listeners ?? [];
  const loop = old.filter((l) => isLoopback(l.address));
  const nodeLoop = old.filter((l) => isNodeLoopback(l) && !isLoopback(l.address));
  const out: Listener[] = [...(loop.length ? loop : structuredClone(LOOPBACK_LISTENERS)), ...nodeLoop];
  const seen = new Set(out.map((l) => `${l.address}#${l.port || 53}`));
  for (const pk of picks) {
    const port = pk.port || 53;
    const k = `${pk.address}#${port}`;
    if (!pk.address || seen.has(k)) continue;
    seen.add(k);
    const was = old.find((l) => l.address === pk.address && (l.port || 53) === port);
    out.push({ ...(was ?? {}), address: pk.address, port, role: pk.role });
  }
  p.server.listeners = out;
  return p;
}

/** setListener adds, changes (role) or removes (role null) one address. */
export function setListener(plan: Plan, address: string, role: Role | null): Plan {
  const picks = listenerPicks(plan).filter((l) => l.address !== address);
  if (role) {
    const at = listenerPicks(plan).findIndex((l) => l.address === address);
    const pick = { address, role };
    if (at >= 0) picks.splice(at, 0, pick);
    else picks.push(pick);
  }
  return applyListeners(plan, picks);
}

/** firstAddress is the first listener address other than loopback. */
export function firstAddress(plan: Plan): string {
  return listenerPicks(plan)[0]?.address ?? "";
}

/* ---------- Resolver ---------- */

export type Validation = "auto" | "yes" | "no";
export interface ResolverAnswers {
  recursion: boolean;
  forwarders: Remote[];
  forward: "" | "first" | "only";
  /** Who may query (server.allow_query; empty = BIND's default: anyone). */
  allowQuery: string[];
  /** Who may recurse (empty = BIND's default: localnets and localhost). */
  allowRecursion: string[];
  dnssecValidation: Validation;
}

/** The address match list the wizard suggests for the resolver's clients. */
export const SUGGESTED_CLIENTS = ["localhost", "localnets"];

export function resolverAnswers(plan: Plan): ResolverAnswers {
  const r = plan.server.recursion;
  const f = r?.forward;
  const v = r?.dnssec_validation;
  return {
    recursion: !!r?.enabled,
    forwarders: structuredClone(r?.forwarders ?? []),
    forward: f === "first" || f === "only" ? f : "",
    allowQuery: [...(plan.server.allow_query ?? [])],
    allowRecursion: [...(r?.allow_recursion ?? [])],
    dnssecValidation: v === "yes" || v === "no" ? v : "auto",
  };
}

/** applyResolver writes the resolver's answers into the plan; empty lists
 * are left out (BIND's defaults). */
export function applyResolver(plan: Plan, a: ResolverAnswers): Plan {
  const p = structuredClone(plan);
  const r = { ...(p.server.recursion ?? { enabled: false, dnssec_validation: "auto" }) };
  r.enabled = a.recursion;
  r.dnssec_validation = a.dnssecValidation;
  // Rows are kept as typed (a new row starts empty): the draft's
  // validation reports an empty address.
  if (a.forwarders.length) r.forwarders = structuredClone(a.forwarders);
  else delete r.forwarders;
  if (a.forward) r.forward = a.forward;
  else delete r.forward;
  if (a.allowRecursion.length) r.allow_recursion = [...a.allowRecursion];
  else delete r.allow_recursion;
  p.server.recursion = r;
  if (a.allowQuery.length) p.server.allow_query = [...a.allowQuery];
  else delete p.server.allow_query;
  return p;
}

/* ---------- First zone ---------- */

export interface ZoneRecordAnswer {
  owner: string;
  address: string;
}

export interface ZoneAnswers {
  /** The primary zone's name (example.net); "" = no first zone. */
  name: string;
  /** Its name server (relative to the zone, or ending with a dot). */
  ns: string;
  /** The name server's address. */
  nsAddress: string;
  /** Add the reverse zone of the name server's network, with its PTR. */
  reverse: boolean;
  /** Up to two first address records. */
  records: ZoneRecordAnswer[];
}

/** zoneDefaults: the name server ns1 on the first listener's address. */
export function zoneDefaults(plan: Plan): ZoneAnswers {
  return { name: "", ns: "ns1", nsAddress: firstAddress(plan), reverse: false, records: [] };
}

export interface ZoneProblems {
  name: string;
  ns: string;
  nsAddress: string;
  records: string[];
}

/** nsInZone: the name server's name lies inside the zone (needs glue). */
export function nsInZone(a: Pick<ZoneAnswers, "name" | "ns">): boolean {
  const ns = qualify(a.ns || "ns1", a.name);
  return relName(ns, a.name) !== ns;
}

/** zoneProblems checks the answers ("" = fine) against the plan: a zone
 * already in the plan is fine (it is kept, not added twice). */
export function zoneProblems(a: ZoneAnswers): ZoneProblems {
  const name = a.name ? zoneNameProblem(a.name) : "";
  let ns = "";
  const typed = a.ns.trim();
  if (typed && !typed.endsWith(".") && ownerProblem(typed)) ns = ownerProblem(typed);
  else if (typed.endsWith(".") && !/^([A-Za-z0-9_-]{1,63}\.)+$/.test(typed)) ns = "Not a host name.";
  let nsAddress = a.nsAddress ? addressProblem(a.nsAddress) : "";
  if (!a.nsAddress && a.name && nsInZone(a)) nsAddress = "The name server lies inside the zone: give its address (its glue).";
  const records = a.records.map((r) => {
    if (!r.owner && !r.address) return "";
    return ownerProblem(r.owner) || addressProblem(r.address);
  });
  return { name, ns, nsAddress, records };
}

export function zoneAnswersOK(a: ZoneAnswers): boolean {
  const p = zoneProblems(a);
  return !!a.name && !p.name && !p.ns && !p.nsAddress && p.records.every((x) => !x);
}

/** reverseOf is the reverse zone of an address's network (/24 for IPv4,
 * /64 for IPv6) and the address's owner in it. */
export function reverseOf(address: string): { zone: string; owner: string } | undefined {
  if (isIPv4(address)) {
    const o = address.split(".");
    return { zone: reverseZone(`${address}/24`), owner: o[3] };
  }
  const n = nibbles6(address);
  if (!n) return undefined;
  return { zone: reverseZone(`${address}/64`), owner: n.slice(16).split("").reverse().join(".") };
}

function addSet(z: Zone, set: RRSet) {
  const recs = (z.records ??= []);
  const same = recs.find((r) => r.owner.toLowerCase() === set.owner.toLowerCase() && r.type === set.type);
  if (!same) recs.push(set);
  else for (const d of set.data) if (!same.data.includes(d)) same.data.push(d);
}

/** firstZones builds the first zone (and its reverse zone when asked):
 * newZone's SOA, apex NS and glue, then the first records and the PTR of
 * the name server. */
export function firstZones(a: ZoneAnswers): Zone[] {
  const zone = newZone({ name: a.name, type: "primary", ns: a.ns || "ns1", nsAddress: a.nsAddress || undefined });
  for (const r of a.records) {
    if (!r.owner || !r.address) continue;
    addSet(zone, { owner: r.owner, type: r.address.includes(":") ? "AAAA" : "A", data: [r.address] });
  }
  const out = [zone];
  if (a.reverse && a.nsAddress) {
    const rev = reverseOf(a.nsAddress);
    if (rev?.zone) {
      const ns = qualify(a.ns || "ns1", a.name);
      const rz = newZone({ name: rev.zone, type: "primary", ns });
      // newZone names the hostmaster in the reverse zone: use the forward
      // zone's mailbox instead.
      if (rz.soa) rz.soa.rname = absName("hostmaster", a.name);
      addSet(rz, { owner: rev.owner, type: "PTR", data: [ns] });
      out.push(rz);
    }
  }
  return out;
}

/** applyFirstZone puts the first zone in the plan. own are the zones this
 * wizard run added before (replaced by the new answers); a zone the plan
 * already has is kept as it is, never added twice. null answers (or
 * answers not filled in correctly) add nothing: the step was skipped. */
export function applyFirstZone(plan: Plan, a: ZoneAnswers | null, own: readonly string[] = []): { plan: Plan; own: string[] } {
  const p = structuredClone(plan);
  p.zones = (p.zones ?? []).filter((z) => !own.includes(z.name));
  if (!a || !zoneAnswersOK(a)) return { plan: p, own: [] };
  const added: string[] = [];
  for (const z of firstZones(a)) {
    if (p.zones.some((x) => x.name === z.name)) continue;
    p.zones.push(z);
    added.push(z.name);
  }
  return { plan: p, own: added };
}
