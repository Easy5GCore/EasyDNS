// Ownership by EasyOpen5GS (GET /owner): the words and logic the shell's
// "Managed by" note, the owner card on Integrations, the first-run choice
// and the owned (read-only) controls share. Pure: the explain database of
// every code state, owned area and setup path (owner.test.ts checks them
// against the API schema, the Go constants and the in-app guide).
import type { Schemas } from "./api";
import type { Term } from "./dnsterms.ts";
import type { ToneTerm } from "./dnsreview.ts";

export type OwnerStatus = Schemas["OwnerStatus"];
export type OwnerRecord = Schemas["OwnerRecord"];
export type OwnerCodeInfo = Schemas["OwnerCodeInfo"];
export type OwnerNewCode = Schemas["OwnerNewCode"];
export type CodeState = OwnerCodeInfo["state"];

/** The areas only the owner changes while a core owns the node. */
export const OWNED_AREAS = ["network", "ha", "sources", "handover"] as const;
export type OwnedArea = (typeof OWNED_AREAS)[number];

export const OWNED_AREA_TERMS: Record<OwnedArea, Term> = {
  network: {
    label: "Network",
    help: "Host networking: interfaces and addresses, routes, the transit link and OSPF, the node loopback and, in a pair, ha0 and the floating service addresses. The core pushes them.",
  },
  ha: {
    label: "High availability",
    help: "Forming, switching over and dissolving the EasyDNS HA pair. The core pairs node b with node a.",
  },
  sources: {
    label: "Appliances and telecom DNS",
    help: "Pairing and unpairing appliances, their link tokens and deploy policies, approving held telecom changes and resolving conflicts. The core registers itself as a source and approves its own changes.",
  },
  handover: {
    label: "Handover",
    help: "Moving the core's local DNS to EasyDNS. The core runs it, with one confirmation and an automatic rollback.",
  },
};

export const CODE_STATE_TERMS: Record<CodeState, ToneTerm> = {
  waiting: { label: "waiting", tone: "info", help: "The code is open: paste it into the EasyOpen5GS core. It works once, for an hour." },
  contacted: {
    label: "contacted",
    tone: "info",
    help: "A core proved the code and may claim the node now (the claim follows within a few seconds unless it failed on the core).",
  },
  expired: { label: "expired", tone: "warn", help: "The code is older than an hour and no longer works. Make a new one." },
  burnt: {
    label: "burnt",
    tone: "err",
    help: "Five wrong attempts burnt the code (someone tried other codes, or a core reached this node with another node's code). Make a new one.",
  },
  used: { label: "used", tone: "ok", help: "A core claimed the node with this code; it works no more." },
};

/** The two paths of a fresh node's first run. */
export const SETUP_PATHS = ["managed", "standalone"] as const;
export type SetupPath = (typeof SETUP_PATHS)[number];

export const SETUP_PATH_TERMS: Record<SetupPath, Term> = {
  managed: {
    label: "Managed by EasyOpen5GS",
    help: "The EasyOpen5GS core sets this server up and runs it: you create the administrator account here, then paste this node's owner code into the core. The core claims the node, pushes its network, forms the HA pair and registers itself.",
  },
  standalone: {
    label: "Standalone DNS server",
    help: "You set this server up yourself with the DNS setup wizard: listeners, resolver, zones. You can pair EasyOpen5GS cores as sources later, or give the node to a core then.",
  },
};

/** The browser-session flag of a first run that chose the managed path:
 * set when the administrator is made, cleared once the owner code is. */
export const MANAGED_SETUP_FLAG = "easydns.setup-managed";

/** managedBy is the shell's note ("" when no core owns the node). */
export function managedBy(st: OwnerStatus | undefined): string {
  return st?.owned && st.owner ? `Managed by ${ownerProductLabel(st.owner.product)} ${st.owner.name}` : "";
}

/** ownerProductLabel words the owner's product (the core, or EasyManager
 * once it took the node over by a transfer). */
export function ownerProductLabel(product: string | undefined): string {
  return product === "easymanager" ? "EasyManager" : "EasyOpen5GS";
}

/** ownedNote is why a control of an owned area is off ("" when the node
 * has no owner). A person is never the owner: only the core's token is. */
export function ownedNote(st: OwnerStatus | undefined, area: OwnedArea): string {
  if (!st?.owned || !st.owner || !(st.areas ?? []).includes(area)) return "";
  return `Managed by ${ownerProductLabel(st.owner.product)} ${st.owner.name}: change ${OWNED_AREA_TERMS[area].label.toLowerCase()} there.`;
}

/** onManagedPath: the node is owned, or waits for a core with an open code
 * (the first run's managed path). */
export function onManagedPath(st: OwnerStatus | undefined): boolean {
  if (!st) return false;
  return st.owned || st.code?.state === "waiting" || st.code?.state === "contacted";
}

/** codeTimeLeft words the time left on a code ("" once it no longer works). */
export function codeTimeLeft(c: Pick<OwnerCodeInfo, "state" | "expires_at">, now: number): string {
  if (c.state !== "waiting" && c.state !== "contacted") return "";
  const s = Math.floor((Date.parse(c.expires_at) - now) / 1000);
  if (s <= 0) return "expired";
  const m = Math.floor(s / 60);
  return m > 0 ? `${m} min left` : `${s} s left`;
}

/* ---------- History (audit log) ---------- */

/** The Integrations History's group of the owner's records. */
export const OWNER_HISTORY_GROUP = { key: "owner", label: "EasyOpen5GS owner", actions: ["owner."] };

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {});
const str = (v: unknown): string => (typeof v === "string" ? v : typeof v === "number" ? String(v) : "");

/** describeOwnerChange words an audit record of the ownership (owner.*). */
export function describeOwnerChange(r: { action: string; target_id?: string; result?: string; error?: string; details?: unknown }): { what: string; detail: string } {
  const d = obj(r.details);
  const name = str(d.name) || str(d.core);
  switch (r.action) {
    case "owner.code_create":
      return { what: "Made an owner code", detail: [str(d.address) && `address ${str(d.address)}`, str(d.expires_at) && `valid until ${str(d.expires_at)}`].filter(Boolean).join(" · ") };
    case "owner.code_revoke":
      return { what: "Revoked the owner code", detail: "" };
    case "owner.claim":
      if (r.result && r.result !== "success" && r.result !== "ok") {
        return {
          what: `Refused a claim${name ? ` by EasyOpen5GS ${name}` : ""}`,
          detail: [d.burnt === true ? "the code is burnt" : str(d.failures) && `${str(d.failures)} of 5 wrong attempts`, r.error].filter(Boolean).join(" · "),
        };
      }
      return { what: `EasyOpen5GS ${name} claimed this server`, detail: str(d.token_prefix) && `owner token edns_${str(d.token_prefix)}_…` };
    case "owner.update":
      return { what: `EasyOpen5GS ${name} updated its owner record`, detail: Array.isArray(d.caller_addresses) ? `calls from ${(d.caller_addresses as unknown[]).map(str).join(", ") || "anywhere"}` : "" };
    case "owner.token_rotate":
      return { what: "The owner token was rotated", detail: [str(d.old_prefix) && `old edns_${str(d.old_prefix)}_…`, str(d.grace_minutes) && `${str(d.grace_minutes)} min grace`].filter(Boolean).join(" · ") };
    case "owner.release":
      return { what: `Released from EasyOpen5GS ${name}`, detail: str(d.by) === "cli" ? "by easydnsctl owner release on the server" : "by the core" };
  }
  return { what: r.action, detail: "" };
}
