// The Easy5GCore integration's own words and logic, shared by Integrations
// (/integrations: the paired appliances), Telecom DNS (/telecom: the
// records they bring, conflicts, held changes), the held-changes card of
// Deployments and the setup wizard's Appliances step. Pure: the explain
// database of every state, policy, reason, status, rule and zone purpose
// the API sends (coverage test in telecom.test.ts reads the API schema, the
// Go constants and the telecom golden data), the pairing link's checks
// (as internal/sources ParsePairingLink), what each way of resolving a
// conflict does, counts, and the audit log's words for the History.
import type { Schemas } from "./api";
import type { ZoneDiff } from "./dnsplan.ts";
import type { Term } from "./dnsterms.ts";
import { zoneRow, type ToneTerm } from "./dnsreview.ts";

export type SourceView = Schemas["SourceView"];
export type SourceLinkStatus = Schemas["SourceLinkStatus"];
export type SourceNode = Schemas["SourceNode"];
export type TelecomView = Schemas["TelecomView"];
export type SourceRecords = Schemas["SourceRecords"];
export type RecordZone = Schemas["RecordZone"];
export type GeneratedSet = Schemas["RecordSet"];
export type ConflictView = Schemas["ConflictView"];
export type SideView = Schemas["SideView"];
export type HeldChange = Schemas["HeldChange"];
export type TelecomWaiting = Schemas["TelecomWaiting"];
export type TelecomDeploy = Schemas["TelecomDeploy"];
export type OverrideView = Schemas["OverrideView"];
export type NoteView = Schemas["NoteView"];
export type SourcePolicy = SourceView["policy"];

/* ---------- The explain database ---------- */

export const SOURCE_STATE_TERMS: Record<SourceView["state"], ToneTerm> = {
  linked: {
    label: "linked",
    tone: "ok",
    help: "Paired and answering: EasyDNS follows the appliance's DNS manifest (a long poll, a heartbeat every minute and a full check every 5 minutes).",
  },
  unreachable: {
    label: "unreachable",
    tone: "warn",
    help: "The appliance doesn't answer (it is down, or the network between is). The records accepted last stay served; EasyDNS keeps trying by itself.",
  },
  unlinked: {
    label: "unlinked",
    tone: "err",
    help: "The appliance revoked the link (unpaired or its token revoked there). Sync has stopped: Sync now tries again; else unpair and pair with a new link.",
  },
  trust_failed: {
    label: "certificate fails",
    tone: "err",
    help: "The appliance's certificate no longer verifies against the CA pinned when it was paired. Sync has stopped until it does: Sync now tries again; a new CA needs a new pairing.",
  },
  error: {
    label: "error",
    tone: "err",
    help: "The appliance answered with an error, or sent a manifest EasyDNS can't use (the error says which). The records accepted last stay served.",
  },
};

export const SOURCE_POLICY_TERMS: Record<SourcePolicy, ToneTerm> = {
  auto: {
    label: "Auto-deploy",
    tone: "ok",
    help: "Auto: the appliance's validated changes are deployed at once, as a deployment job with the reason (Deployments, History). A conflicting change is still held.",
  },
  hold: {
    label: "Hold for approval",
    tone: "warn",
    help: "Hold: each new revision of the appliance waits for an administrator's approval (Telecom DNS, Deployments); until then the revision accepted last stays served.",
  },
};

export const SOURCE_KIND_TERMS: Record<SourceView["kind"], Term> = {
  core: { label: "EasyOpen5GS", help: "A 5G and 4G core appliance: its network functions, APNs, ePDG and local records become DNS records here." },
  ims: { label: "EasyIMS", help: "An IMS (voice) appliance. The core's manifest delegates its ims subdomain to it." },
};

export const HELD_REASON_TERMS: Record<HeldChange["reason"], ToneTerm> = {
  policy: {
    label: "held: policy",
    tone: "warn",
    help: "The appliance's policy is hold: its newer revision waits for approval here or in Deployments.",
  },
  conflict: {
    label: "held: conflict",
    tone: "err",
    help: "The change conflicts with a set of another origin: a conflicting change is always held, whatever the policy. Resolve the conflicts, then approve it.",
  },
};

export const WAITING_TERMS: Record<TelecomWaiting["reason"], ToneTerm> = {
  not_deployed: {
    label: "not deployed yet",
    tone: "info",
    help: "Nothing is deployed yet: the appliances' records are in the draft and go live with the first deployment (Deployments → Review & deploy).",
  },
  conflicts: {
    label: "held by conflicts",
    tone: "err",
    help: "Conflicts in the draft hold every deployment until they are resolved (Conflicts section).",
  },
  deploy_failed: {
    label: "deployment failed",
    tone: "err",
    help: "The last telecom deployment failed or was refused; the error says why. The configuration in force before it stays served.",
  },
  busy: { label: "waits for a deployment", tone: "warn", help: "A DNS deployment is running; the telecom sync deploys after it." },
  pending: { label: "deploying", tone: "info", help: "Accepted records not live yet: the telecom sync deploys them now." },
};

export const SET_STATUS_TERMS: Record<GeneratedSet["status"], ToneTerm> = {
  served: { label: "served", tone: "ok", help: "The plan in force has it: named answers with it." },
  pending: { label: "pending", tone: "info", help: "Accepted, not deployed yet: the next telecom deployment serves it (the waiting block says why it waits)." },
  overridden: {
    label: "overridden",
    tone: "violet",
    help: "A pinned set (an administrator's override) stands instead; the appliance's version isn't served. Unpin it in the zone's Records to serve the appliance's again.",
  },
  conflict: {
    label: "conflict",
    tone: "err",
    help: "Another origin wants other data at the same name and type: it isn't served until the conflict is resolved (Conflicts section).",
  },
  covered: { label: "covered", tone: "neutral", help: "An identical set an administrator typed in already serves it." },
};

export const TELECOM_DEPLOY_TERMS: Record<TelecomDeploy["status"], ToneTerm> = {
  running: { label: "running", tone: "info", help: "The telecom deployment is in progress." },
  verified: {
    label: "verified",
    tone: "ok",
    help: "Installed, and named was checked serving it: the appliances' accepted records are live.",
  },
  failed: {
    label: "failed",
    tone: "err",
    help: "The deployment failed (the error says why); the configuration in force before it stays served.",
  },
  refused: {
    label: "refused",
    tone: "err",
    help: "The deployment was refused before it started: BIND's checks or the draft's problems (the error says which). Nothing changed.",
  },
};

/** The state of a conflict and of each of its versions. */
export const CONFLICT_TERMS = {
  holding: {
    label: "holds deployment",
    tone: "err",
    help: "The conflict is in the draft or the plan in force: every deployment waits until it is resolved.",
  },
  held: {
    label: "in a held change",
    tone: "warn",
    help: "The conflict comes with an appliance's held change: only that change waits. Resolve it, then approve the change.",
  },
  inPlan: { label: "served now", tone: "ok", help: "This version is the one the plan serves now (it was there before the conflict)." },
  differs: {
    label: "differs",
    tone: "warn",
    help: "The pinned set's data differs from what the appliance generates now.",
  },
  same: { label: "same data", tone: "neutral", help: "The pinned set holds the data the appliance generates." },
} satisfies Record<string, ToneTerm>;

/** The roles of an appliance's node as EasyDNS last saw them (an HA pair
 * has an active and a standby node; "" is a single core). */
export const NODE_ROLE_TERMS: Record<string, ToneTerm> = {
  active: { label: "active", tone: "ok", help: "The node that serves the core now: it answers the link." },
  standby: {
    label: "standby",
    tone: "neutral",
    help: "The pair's standby node: it refuses the link (503 ha.standby) and takes over when the active node fails.",
  },
  promoting: { label: "promoting", tone: "warn", help: "Becoming the active node: a failover or switchover is under way." },
  demoting: { label: "demoting", tone: "warn", help: "Stepping down from active to standby." },
  fault: { label: "fault", tone: "err", help: "The node reports a fault: it can't serve the core until it is repaired." },
  unknown: { label: "unknown", tone: "neutral", help: "EasyDNS couldn't learn the node's role: it didn't answer (GET /ha/role)." },
  "": { label: "single", tone: "neutral", help: "A single core, not an HA pair: it serves alone." },
};

/** nodeRoleTerm explains a role, also one this version doesn't know. */
export function nodeRoleTerm(role: string): ToneTerm {
  return NODE_ROLE_TERMS[role] ?? { label: role, tone: "neutral", help: "The node's role as it reports it." };
}

/** Whether a node's certificate was checked against the CA pinned for it. */
export const PIN_STATE_TERMS: Record<string, ToneTerm> = {
  verified: { label: "verified", tone: "ok", help: "Its TLS certificate chains to the CA pinned for it." },
  mismatch: {
    label: "mismatch",
    tone: "err",
    help: "Refused: its certificate doesn't chain to the CA the pair vouched for. EasyDNS doesn't talk to it until it does.",
  },
  unknown: { label: "not checked", tone: "neutral", help: "Not contacted yet: its certificate hasn't been checked." },
};

/** pinStateTerm explains a pin state, also one this version doesn't know. */
export function pinStateTerm(s: string): ToneTerm {
  return PIN_STATE_TERMS[s] ?? { label: s || "unknown", tone: "neutral", help: "The node's certificate check, as EasyDNS last made it." };
}

/** The words of an appliance's nodes. */
export const NODE_TERMS = {
  answering: {
    label: "answering",
    tone: "accent",
    help: "The node the link follows now: EasyDNS fetches the DNS manifest and the heartbeat from it.",
  },
  paired: { label: "paired address", tone: "neutral", help: "The address the pairing link named." },
  ha: {
    label: "HA pair",
    tone: "info",
    help: "An active/standby pair: EasyDNS follows the node that answers and probes the other's role, so a failover keeps the link.",
  },
  resync: {
    label: "full resync",
    tone: "warn",
    help: "EasyDNS read the core's whole manifest again, for example after a failover when the revision went backwards or the content changed under the same revision.",
  },
} satisfies Record<string, ToneTerm>;

/** The appliance's own link states (GET /sources/{id}/status, and
 * peer_link_state: the link as the appliance last reported it). */
export const LINK_STATE_TERMS: Record<string, ToneTerm> = {
  linked: { label: "linked", tone: "ok", help: "The appliance holds the link: EasyDNS's token is valid there." },
  unlinked: { label: "unlinked", tone: "err", help: "The appliance no longer holds the link (unpaired or revoked there)." },
};

/** linkStateTerm explains a link state, also one this version doesn't know. */
export function linkStateTerm(s: string): ToneTerm {
  return LINK_STATE_TERMS[s] ?? { label: s || "unknown", tone: "neutral", help: "The link's state as the appliance reports it." };
}

/** What the appliance's link lets EasyDNS do there (its scopes). */
export const LINK_SCOPE_TERMS: Record<string, Term> = {
  "link.peer": { label: "link.peer", help: "Keep the link: the heartbeat, the link's status and unpairing." },
  "dns.read": { label: "dns.read", help: "Read the appliance's DNS manifest (its DNS facts and records), the source of the telecom records." },
};

/** scopeTerm explains a link scope, also one this version doesn't know. */
export function scopeTerm(s: string): Term {
  return LINK_SCOPE_TERMS[s] ?? { label: s, help: "A permission the appliance granted EasyDNS on its link." };
}

/** The rules of the appliance's DNS manifest: what made each set. */
export const RULE_TERMS: Record<string, Term> = {
  zone: { label: "zone", help: "The zone itself: the appliance serves it, so EasyDNS serves it too." },
  "zone.ns": {
    label: "zone.ns",
    help: "The zone's name server and its glue. The core's loopback glue is pointed at EasyDNS's authoritative address, so the zone resolves through this server.",
  },
  "zone.child": { label: "zone.child", help: "Delegates a core zone (5GC, EPC) inside the PLMN's parent domain: NS records and their glue at the child's name." },
  "nf.address": { label: "nf.address", help: "A network function's address (AMF, SMF, UPF, PCRF and the others) on the core's service interfaces." },
  "nf.ran-binding": {
    label: "nf.ran-binding",
    help: "The address a network function uses toward the radio network or the user plane (N2, N3, S1-MME, S1-U), so peers reach it on the right interface.",
  },
  "nf.metrics": { label: "nf.metrics", help: "Where a network function's metrics are scraped (metrics.<nf>); also used by EasyIMS when it shares the core's metrics." },
  "mme.gummei": { label: "mme.gummei", help: "The MME's node name from its GUMMEI (MME code and group ID, TS 23.003), which eNodeBs and peer MMEs resolve to find it." },
  "amf.guami": { label: "amf.guami", help: "The AMF's name from its GUAMI (AMF region, set and pointer, TS 23.003), which gNBs and peer AMFs resolve to find it." },
  "epc.apn": { label: "epc.apn", help: "An APN's name in the EPC zone (<apn>.apn, TS 23.003): the MME resolves it to find the gateway (PGW-C, the SMF) for that APN." },
  "epc.gw-alias": { label: "epc.gw-alias", help: "A gateway's EPC name (its Diameter identity, for example on Gx), pointing at the network function's address." },
  "ims.delegation": { label: "ims.delegation", help: "Delegates the ims subdomain to EasyIMS's DNS: NS records and their glue." },
  "epdg.name": { label: "epdg.name", help: "The ePDG's name (epdg.epc, TS 23.003), which phones resolve for voice over Wi-Fi." },
  "local.record": { label: "local.record", help: "A record typed in on the appliance (its DNS records); host-local ones are served only to the appliance." },
};

/** ruleTerm explains a rule, also one this version doesn't know. */
export function ruleTerm(rule: string): Term {
  return RULE_TERMS[rule] ?? { label: rule || "rule", help: "A rule of the appliance's DNS manifest; EasyDNS serves its records as the appliance sends them." };
}

/** What each zone an appliance brings is for. */
export const PURPOSE_TERMS: Record<string, Term> = {
  "core-5gc": { label: "5GC zone", help: "The core's 5GC zone (5gc.mnc….mcc….3gppnetwork.org): the 5G network functions." },
  "core-epc": { label: "EPC zone", help: "The core's EPC zone (epc.mnc….mcc….3gppnetwork.org): the 4G network functions, APNs and gateways." },
  "plmn-parent": { label: "PLMN domain", help: "The PLMN's domain (mnc….mcc….3gppnetwork.org): it delegates the core and IMS zones." },
  "plmn-pub-parent": { label: "PLMN public domain", help: "The PLMN's public domain (pub.3gppnetwork.org): the ePDG's name and the IMS delegation phones look up." },
  local: { label: "local zone", help: "A zone of the core's own local records (typed in on the appliance)." },
};

/** purposeTerm explains a zone purpose, also one this version doesn't know. */
export function purposeTerm(p: string): Term {
  return PURPOSE_TERMS[p] ?? { label: p || "zone", help: "A zone the appliance serves." };
}

/** The marker of a zone a paired appliance brings (Zones list). */
export function generatedZoneTerm(reason?: string): Term {
  return {
    label: "generated",
    help: `${reason ? reason + ": a" : "A"} zone a paired appliance brings. Sync keeps its generated records up to date (Telecom DNS lists them); Override in its Records pins one to edit it.`,
  };
}

/** Facts of the integration the pages explain. */
export const TELECOM_TERMS = {
  authAddress: {
    label: "authoritative address",
    help: "EasyDNS's authoritative listener. The core's loopback NS glue is pointed here, so its zones resolve through EasyDNS.",
  },
  view: {
    label: "appliance view",
    help: "The appliance's own view: host-local records (its loopback names) are served only to it, matched by its client addresses.",
  },
  parallel: {
    label: "served in parallel",
    help: "EasyDNS serves the core's names beside the core's own BIND, which keeps running; handing its DNS over to EasyDNS comes in a later release.",
  },
  generatedReadOnly: {
    label: "read-only",
    help: "Generated records are read-only: sync keeps them as the appliance sends them. Override in the zone's Records pins one to edit it.",
  },
} satisfies Record<string, Term>;

/* ---------- Pairing links ---------- */

export interface PairingLink {
  /** host:port the link names. */
  host: string;
  /** When the link stops working ("" when it doesn't say). */
  exp: string;
  kind: string;
  /** What is wrong with it ("" = nothing EasyDNS can see before pairing). */
  problem: string;
  /** It expired (the appliance has the last word on its own clock). */
  expired: boolean;
}

const WHERE = "on EasyOpen5GS make one for EasyDNS (IMS & voice → Pair → EasyDNS)";

/** parsePairingLink reads a pasted pairing link as internal/sources
 * ParsePairingLink does, so the form says what the API would. */
export function parsePairingLink(s: string, now: Date = new Date()): PairingLink {
  const out: PairingLink = { host: "", exp: "", kind: "", problem: "", expired: false };
  const t = s.trim();
  const m = /^eo5glink:\/\/([^/?#\s]+)[^?#\s]*(?:\?([^#\s]*))?$/i.exec(t);
  if (!m) {
    out.problem = `A pairing link starts with eo5glink://; ${WHERE}.`;
    return out;
  }
  out.host = m[1];
  const q = new URLSearchParams(m[2] ?? "");
  const v = q.get("v") ?? "";
  out.kind = q.get("kind") ?? "";
  const exp = q.get("exp") ?? "";
  if (v && v !== "1") out.problem = `Link version ${v} is not supported (1).`;
  else if (!q.get("code")) out.problem = "The code is missing: copy the whole link.";
  else if (!(q.get("pin") ?? "").startsWith("sha256:") || (q.get("pin") ?? "").length < 20) out.problem = "The CA pin is missing: copy the whole link.";
  else if (exp && isNaN(Date.parse(exp))) out.problem = "The expiry is not a time: copy the whole link.";
  else if (out.kind === "" || out.kind === "easyims") out.problem = `This pairing link is for EasyIMS; ${WHERE}.`;
  else if (out.kind !== "easydns") out.problem = `This pairing link is for ${out.kind}, not EasyDNS; ${WHERE}.`;
  if (exp && !isNaN(Date.parse(exp))) {
    out.exp = exp;
    out.expired = Date.parse(exp) < now.getTime();
  }
  return out;
}

/** splitLinks reads one or more pasted links (one per line or separated
 * by spaces), each once. */
export function splitLinks(text: string): string[] {
  return [...new Set(text.split(/\s+/).filter(Boolean))];
}

/* ---------- Appliances ---------- */

/** revisionLine says what the appliance sent and what is served. */
export function revisionLine(s: Pick<SourceView, "revision" | "accepted_revision" | "held">): string {
  if (!s.revision && !s.accepted_revision) return "no manifest yet";
  if (s.revision === s.accepted_revision) return `revision ${s.revision}, served`;
  return `revision ${s.revision} received, ${s.accepted_revision ? `${s.accepted_revision} served` : "none served yet"}`;
}

/** The step a change of policy takes, said before it is made. */
export function policyChangeNote(s: Pick<SourceView, "policy" | "held" | "held_reason">, to: SourcePolicy): string {
  if (to === s.policy) return "";
  if (to === "auto") {
    return s.held && s.held_reason === "policy"
      ? "The held change is deployed now (unless it conflicts), and every later one at once."
      : "Every later validated change is deployed at once.";
  }
  return "Every later change waits for approval in Telecom DNS and Deployments; what is served now stays.";
}

/* ---------- Conflicts ---------- */

export interface KeepOption {
  keep: string;
  /** The button's words. */
  label: string;
  /** What choosing it does, for the confirmation. */
  effect: string;
}

/** sourceNames maps the appliances' instance IDs to their names. */
export function sourceNames(v: Pick<TelecomView, "sources"> | undefined): Record<string, string> {
  return Object.fromEntries((v?.sources ?? []).map((s) => [s.instance_id, s.name]));
}

const DEPLOYS = "The draft changes, and the plan in force through a deployment you can follow.";

/** keepOptions lists one way of resolving a conflict per allowed keep
 * value (in the API's order), each with what it does. */
export function keepOptions(c: Pick<ConflictView, "keep" | "sides">, names: Record<string, string>): KeepOption[] {
  const sourceSides = c.sides.filter((s) => (s.sources ?? []).length > 0).length;
  const imported = c.sides.some((s) => !(s.sources ?? []).length && s.origin?.kind === "imported");
  return c.keep.map((k) => {
    if (k === "admin") {
      const what = imported ? "the imported set" : "the administrator's set";
      return {
        keep: k,
        label: imported ? "Keep the imported set" : "Keep the administrator's set",
        effect: `Serves ${what}, pinned: sync never changes it and the appliances' versions are not served. Unpin it in the zone's Records to hand the name back to sync. ${DEPLOYS}`,
      };
    }
    if (k === "all") {
      return {
        keep: k,
        label: "Serve every version",
        effect: `Serves the data of every version together, in one pinned set (an administrator's override that sync never changes). ${DEPLOYS}`,
      };
    }
    const name = names[k] || c.sides.find((s) => s.keep === k)?.who || k;
    return {
      keep: k,
      label: `Serve ${name}'s version`,
      effect:
        `Serves ${name}'s version; the other versions at this name and type are removed (pinned sets stay).` +
        (sourceSides > 1 ? " It is pinned, since other appliances want different data: unpin it in the zone's Records once they agree." : "") +
        ` ${DEPLOYS}`,
    };
  });
}

/** setName is a set as one line: owner.zone TYPE. */
export function setName(c: Pick<ConflictView, "owner" | "zone" | "type">): string {
  return `${c.owner === "@" ? c.zone : `${c.owner}.${c.zone}`} ${c.type}`;
}

/* ---------- Counts ---------- */

export interface TelecomCounts {
  /** Conflicts that hold every deployment now. */
  blocking: number;
  /** Conflicts that come with a held change. */
  heldConflicts: number;
  held: number;
  sets: number;
  overrides: number;
  notes: number;
}

export function telecomCounts(v: TelecomView | undefined): TelecomCounts {
  const conflicts = v?.conflicts ?? [];
  let sets = 0;
  for (const s of v?.sources ?? []) for (const z of s.zones ?? []) for (const r of z.rules ?? []) sets += (r.sets ?? []).length;
  return {
    blocking: conflicts.filter((c) => !c.held).length,
    heldConflicts: conflicts.filter((c) => c.held).length,
    held: (v?.held ?? []).length,
    sets,
    overrides: (v?.overrides ?? []).length,
    notes: (v?.notes ?? []).length + (v?.sources ?? []).reduce((n, s) => n + (s.notes ?? []).length, 0),
  };
}

/** sourceSetCount counts one appliance's sets (by zone purpose too). */
export function sourceSetCount(s: Pick<SourceRecords, "zones">): number {
  return (s.zones ?? []).reduce((n, z) => n + (z.rules ?? []).reduce((m, r) => m + (r.sets ?? []).length, 0), 0);
}

/** changeSummary words what a held or waiting change does:
 * "2 zones change: 3 added · 1 changed". */
export function changeSummary(changes: readonly ZoneDiff[] | undefined): string {
  const rows = (changes ?? []).map(zoneRow).filter((z) => z.status !== "unchanged");
  if (!rows.length) return "No zone changes.";
  const n = { added: 0, changed: 0, removed: 0 };
  for (const z of rows) for (const st of z.sets) n[st.change]++;
  const parts = (["added", "changed", "removed"] as const).filter((k) => n[k]).map((k) => `${n[k]} ${k}`);
  const zones = `${rows.length} ${rows.length === 1 ? "zone changes" : "zones change"}`;
  return parts.length ? `${zones}: ${parts.join(" · ")} (record sets).` : `${zones}.`;
}

/** approveBlocked says why a held change can't be approved yet ("" = it can). */
export function approveBlocked(h: Pick<HeldChange, "reason" | "conflicts">, canDeploy: boolean): string {
  if (!canDeploy) return "Approving deploys the change: it needs the dns.deploy permission.";
  if (h.conflicts > 0) return `Resolve its ${h.conflicts === 1 ? "conflict" : `${h.conflicts} conflicts`} first (Conflicts section).`;
  return "";
}

/** resolveBlocked says why conflicts can't be resolved ("" = they can). */
export function resolveBlocked(a: { write: boolean; deploy: boolean }): string {
  if (!a.write || !a.deploy) return "Resolving changes the draft and deploys it: it needs the dns.write and dns.deploy permissions.";
  return "";
}

/* ---------- History (audit log) ---------- */

export const INTEGRATIONS_HISTORY_GROUPS = [
  { key: "sources", label: "Appliances", actions: ["sources."] },
  { key: "telecom", label: "Telecom DNS", actions: ["telecom."] },
];

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {});
const str = (v: unknown): string => (typeof v === "string" ? v : typeof v === "number" ? String(v) : "");

/** describeIntegrationChange words an audit record of the integration. */
export function describeIntegrationChange(r: { action: string; target_id?: string; details?: unknown }): { what: string; detail: string } {
  const d = obj(r.details);
  const name = str(d.name) || r.target_id || "";
  switch (r.action) {
    case "sources.pair":
      return { what: `Paired ${name || "an appliance"}`, detail: [str(d.policy) && `policy ${str(d.policy)}`, str(d.instance_id) && `instance ${str(d.instance_id)}`].filter(Boolean).join(" · ") };
    case "sources.unpair":
      return { what: `Unpaired ${name}`, detail: str(d.note) };
    case "sources.rotate":
      return { what: `Rotated the link token of ${name}`, detail: "" };
    case "sources.policy":
      return { what: `Set the deploy policy of ${name}`, detail: str(d.policy) && `to ${str(d.policy)}` };
    case "telecom.approve":
      return { what: `Approved the held change of ${name}`, detail: str(d.revision) && `revision ${str(d.revision)}` };
    case "telecom.resolve":
      return {
        what: `Resolved a conflict in ${str(d.zone) || r.target_id || "a zone"}`,
        detail: [str(d.owner) && str(d.type) && `${str(d.owner)} ${str(d.type)}`, str(d.keep) && `keep ${str(d.keep)}`].filter(Boolean).join(" · "),
      };
    case "telecom.deploy":
      return { what: "A telecom deployment", detail: str(d.reason) };
  }
  return { what: r.action, detail: "" };
}
