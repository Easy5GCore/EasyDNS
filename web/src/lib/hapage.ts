// Pure helpers for the High availability page (Overview, Settings, Actions,
// Pairing, History) and the standby page: what the pair's state means, the
// pairing wizards' checks, the pair deploy, and the explanation of every
// field, status value, alert, rule and error code. No React, so `npm test`
// runs them with node --test. Ported from EasyOpen5GS (same HA module):
// EasyDNS runs named on both nodes, each answering on its own address (ns1 =
// node a, ns2 = node b), and only the floating service /32s move.
import { ageSeconds, ageText, healthText, heartbeatTone, replicationText, type HAStatusLike, type Tone } from "./ha.ts";

/* ------------------------------------------------------------ tabs */

export type HATab = "overview" | "settings" | "actions" | "pairing" | "history";

export const HA_TAB_LABELS: Record<HATab, string> = {
  overview: "Overview",
  settings: "Settings",
  actions: "Actions",
  pairing: "Pairing",
  history: "History",
};

/**
 * haTabs lists the sections a node shows: a single node has nothing to set or act
 * on yet (Overview says so and Pairing makes the pair); a paired node shows
 * all five.
 */
export function haTabs(paired: boolean): HATab[] {
  return paired ? ["overview", "settings", "actions", "pairing", "history"] : ["overview", "pairing", "history"];
}

const TABS: HATab[] = ["overview", "settings", "actions", "pairing", "history"];

/** validateHASearch keeps a known tab from the address (?tab=). */
export function validateHASearch(s: Record<string, unknown>): { tab?: HATab } {
  return typeof s.tab === "string" && (TABS as string[]).includes(s.tab) ? { tab: s.tab as HATab } : {};
}

/* ------------------------------------------------------------ takeover */

/**
 * takeoverView answers "could the standby take over now, and if not, why",
 * from either node's status: on the active node from the peer's heartbeat, on
 * a standby from its own eligibility. Maintenance mode is a reason too: it
 * stops automatic takeovers (a planned switchover still works).
 */
export function takeoverView(s: HAStatusLike, nowMs: number): { ok: boolean; text: string; reasons: string[] } {
  const reasons: string[] = [];
  if (s.role === "active") {
    const p = s.peer;
    const linkAge = ageSeconds(p.seen_link, nowMs);
    const mgmtAge = ageSeconds(p.seen_mgmt, nowMs);
    const heard = (linkAge !== null && linkAge <= 10) || (mgmtAge !== null && mgmtAge <= 10);
    if (!heard || p.lost) reasons.push("the standby is not heard on either heartbeat path");
    else {
      if (p.role !== "standby") reasons.push(`the other node is ${p.role || "in no role"}, not standby`);
      if (!p.health.ok) reasons.push("the standby is not healthy");
      if (!p.attached) reasons.push("the standby is not attached to the upstream router");
      if (!p.identity_ok) reasons.push("the pair settings differ between the nodes (identity)");
      if (!p.caught_up) reasons.push("the standby's data is behind");
      if (!p.eligible && reasons.length === 0) reasons.push("the standby reports it is not eligible");
    }
  } else if (s.role === "standby" || s.role === "fault") {
    if (!s.eligible) reasons.push(s.not_eligible || "this node is not eligible");
    if (s.role === "fault" && !reasons.some((r) => /fault/i.test(r))) reasons.push("this node is in FAULT");
  } else {
    reasons.push(`this node is ${s.role || "in no known role"}`);
  }
  if (s.maintenance) reasons.push("maintenance mode is on: no automatic takeover (a planned switchover still works)");
  const ok = reasons.length === 0;
  const who = s.role === "active" ? "The standby" : "This node";
  return { ok, text: ok ? `${who} can take over now.` : `${who} cannot take over now.`, reasons };
}

/**
 * peerSilentNow: no valid heartbeat from the peer on either path within 10 s
 * (never heard counts as silent), as dissolving and replacing require.
 */
export function peerSilentNow(s: HAStatusLike, nowMs: number): boolean {
  const heard = (ts: string) => {
    const a = ageSeconds(ts, nowMs);
    return a !== null && a <= 10;
  };
  return !heard(s.peer.seen_link) && !heard(s.peer.seen_mgmt);
}

/* ------------------------------------------------------------ picture */

export type Holder = "self" | "peer" | "both" | "none" | "foreign";

export interface PairPicture {
  upstream: string;
  dr?: string;
  self: { id: string; role: string; attached: boolean; cost?: number };
  peer: { id: string; role: string; attached: boolean; routed: boolean; cost?: number };
  holder: Holder;
  addresses: string[];
  foreign: string[];
  known: boolean;
}

/**
 * pairPicture is the Overview's drawing: the upstream router, the two nodes
 * and the service addresses with the node that announces them, as this
 * node's OSPF reading has it.
 */
export function pairPicture(s: HAStatusLike): PairPicture {
  const r = s.routing ?? { known: false, attached: false, upstream: "", exclusive: false, peer_routed: false, peer_holds: false };
  const own = !!r.own_cost;
  let holder: Holder = "none";
  if (r.foreign && r.foreign.length > 0) holder = "foreign";
  else if (own && r.peer_holds) holder = "both";
  else if (own) holder = "self";
  else if (r.peer_holds) holder = "peer";
  return {
    upstream: r.upstream || "?",
    dr: r.dr,
    self: { id: s.node || "?", role: s.role, attached: r.attached, cost: r.own_cost },
    peer: { id: s.peer.node || (s.node === "a" ? "b" : "a"), role: s.peer.role, attached: s.peer.attached, routed: r.peer_routed, cost: r.peer_cost },
    holder,
    addresses: r.floating?.length ? r.floating : (r.local ?? []),
    foreign: r.foreign ?? [],
    known: r.known,
  };
}

/** holderTone colours the arrows: one holder is right, none or two is not. */
export function holderTone(h: Holder, maintenance: boolean): Tone {
  if (h === "self" || h === "peer") return "ok";
  if (h === "none") return maintenance ? "warn" : "err";
  return "err";
}

/* ------------------------------------------------------------ alerts */

/** ALERT_HELP explains each controller alert: what it means and what to do. */
export const ALERT_HELP: Record<string, string> = {
  "peer-silent-routed":
    "Neither heartbeat path hears the peer, yet the routers still reach it: a split. No node promotes over a routed peer; check the pair link (ha0, WireGuard over the transit network) and the management network.",
  "foreign-holder":
    "A router outside the pair announces one of the service addresses. Neither node promotes while it does; find that router (its ID is listed) and remove the route.",
  "dr-not-upstream":
    "On the transit network the OSPF DR is not the upstream router set for the pair. The pair reads the routers' view through the upstream router; give it the highest priority there.",
  "waiting-routers": "This node is not attached to the upstream router: it waits for OSPF. Check the transit interface, OSPF on the router and the upstream router ID.",
  isolated:
    "The active node lost the upstream router while the standby still has it. Its API refuses writes; after the isolation timer it gives up the floating service addresses so the standby can take over (rule D3). named keeps answering on the node's own address.",
  "pair-degraded": "No standby could take over for a while: the pair has no failover right now. The reason is in the text.",
  "maintenance-long": "Maintenance mode has been on for long. Automatic failover is off while it is: turn it off when the work is done.",
  "term-high": "The term (one up per promotion) nears the floor of the floating cost. Dissolve and make the pair again before it reaches 59999.",
  clock: "The host's clock is not synchronised. Heartbeats more than two minutes off are refused; fix the time sync (NTP) on the node.",
  identity:
    "The two nodes do not agree on the pair's settings (service addresses, upstream router or router IDs): neither takes over from the other. Set the same upstream router on both nodes.",
  "bad-peer": "Heartbeats arrive but are refused (authentication, protocol or identity). The pair keys or versions differ; the text says which.",
  "own-cost": "The active node's router-LSA does not carry every service address at its floating cost. The reconcile corrects it; it is critical when it lasts.",
  watchdog: "The controller is not feeding the watchdogs: the host reboots when the softdog margin runs out. The text names what stalls.",
  "reboot-loop": "Three unclean boots within 30 minutes: the softdog is left disarmed so the host stops rebooting. Find the cause in the journal.",
  "archive-failed": "The standby could not archive its data before a re-seed; the re-seed waits. Free space under /var/lib/easydns/ha/archive.",
  "data-behind": "This node took over before its data caught up (the data grace ran out): the last changes on the old active node may be missing.",
  "floating-outside-active": "A service address is on this node's interfaces while it is not active. The controller removes it.",
  "implausible-cost": "A floating cost outside the pair's range was read. The controller ignores it; check the routers' configuration.",
  "override-routing": "A forced promotion overrode the routing check. Make sure the other node really is down.",
  "peer-cost": "The peer announces the service addresses at a cost that does not match its term.",
  "reseed-archived": "The standby archived its data before a re-seed; the archive is listed on Actions.",
  sysrq: "The controller rebooted the host (sysrq) because a role change did not finish in time.",
  "heartbeat-path":
    "One heartbeat path is down while the other still works: the pair still fails over correctly, but a second fault would leave it blind. Check the path named (the pair link over the transit network, or the management network).",
  replication:
    "MariaDB replication from the active node is broken on the standby: its data falls behind (and so do the DNS versions it can render) and it cannot take over. Re-seed the standby from Actions if it does not recover.",
};

/** alertHelp is the explanation of an alert key ("" when unknown). */
export function alertHelp(key: string): string {
  return ALERT_HELP[key] ?? "";
}

/* ------------------------------------------------------------ pairing */

/** formatCode groups a join code by four for reading aloud. */
export function formatCode(code: string): string {
  const c = code.replace(/[^0-9A-Za-z]/g, "").toUpperCase();
  return c.replace(/(.{4})(?=.)/g, "$1-");
}

/** normCode reads a typed code: Crockford base32, dashes and spaces ignored, I/L as 1, O as 0 ("" when not a code). */
export function normCode(code: string): string {
  const c = code
    .toUpperCase()
    .replace(/[\s-]/g, "")
    .replace(/[IL]/g, "1")
    .replace(/O/g, "0");
  return /^[0-9A-HJKMNP-TV-Z]{20}$/.test(c) ? c : "";
}

/** normFingerprint reads a SHA-256 fingerprint in any case, with or without colons ("" when not one). */
export function normFingerprint(fp: string): string {
  const h = fp.replace(/[\s:]/g, "").toUpperCase();
  if (!/^[0-9A-F]{64}$/.test(h)) return "";
  return h.match(/.{2}/g)!.join(":");
}

/** fingerprintsMatch compares two fingerprints as typed. */
export function fingerprintsMatch(a: string, b: string): boolean {
  const x = normFingerprint(a);
  return x !== "" && x === normFingerprint(b);
}

/** countdown is the time left on a join code: "14:05", or "expired". */
export function countdown(expires: string, nowMs: number): string {
  const left = Math.floor((Date.parse(expires) - nowMs) / 1000);
  if (!(left > 0)) return "expired";
  return `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")}`;
}

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;

/** isIPv4 accepts a dotted quad. */
export function isIPv4(v: string): boolean {
  return IPV4.test(v.trim());
}

export interface AddrSet {
  management: string;
  transit: string;
  loopback: string;
  link: string;
}

export interface PairForm {
  peer_address: string;
  fingerprint: string;
  code: string;
  upstream_rid: string;
  own: AddrSet;
  peer: AddrSet;
}

export const ADDR_KEYS: (keyof AddrSet)[] = ["management", "transit", "loopback", "link"];

/**
 * peerAddressError mirrors the node's refusals for the joining node's
 * address (the certificate probe and the pairing session): an IPv4 address
 * without a port (the node uses this product's web UI port), not loopback,
 * link-local, multicast, unspecified or broadcast. The node also refuses its
 * own addresses and the pair's service addresses.
 */
export function peerAddressError(v: string): string | undefined {
  const a = v.trim();
  if (!a) return "The joining node's management address is required.";
  if (/^\d+(\.\d+){3}:\d+$/.test(a)) return "The address only: the port is this product's web UI port.";
  if (!isIPv4(a)) return "The joining node's management IPv4 address (not a name or a URL).";
  const [o1, o2] = a.split(".").map(Number);
  if (a === "0.0.0.0") return "The unspecified address is not a node.";
  if (o1 === 127) return "A loopback address is this node.";
  if (o1 === 169 && o2 === 254) return "A link-local address is refused.";
  if (o1 >= 224 && o1 <= 239) return "A multicast address is refused.";
  if (a === "255.255.255.255") return "The broadcast address is refused.";
  return undefined;
}

/**
 * pairFormErrors checks the Make a pair form before anything is sent; the
 * node checks everything again. Keys are the form's field paths. In replace
 * mode the addresses are the pair's and are not asked.
 */
export function pairFormErrors(f: PairForm, mode: "pair" | "replace"): Record<string, string> {
  const e: Record<string, string> = {};
  const pa = peerAddressError(f.peer_address);
  if (pa) e.peer_address = pa;
  if (!normFingerprint(f.fingerprint)) e.fingerprint = "Paste the 64-hex-digit SHA-256 fingerprint the joining node's page shows.";
  if (!normCode(f.code)) e.code = "The join code has 20 letters and digits (dashes optional).";
  if (mode === "replace") return e;
  if (!isIPv4(f.upstream_rid)) e.upstream_rid = "The upstream router's OSPF router ID (IPv4).";
  const seen = new Map<string, string>();
  for (const side of ["own", "peer"] as const) {
    for (const k of ADDR_KEYS) {
      const path = `${side}.${k}`;
      const v = f[side][k].trim();
      if (!isIPv4(v)) {
        e[path] = "An IPv4 address.";
        continue;
      }
      if (seen.has(v)) e[path] = `Also used for ${seen.get(v)}.`;
      else seen.set(v, path);
    }
  }
  if (isIPv4(f.upstream_rid) && seen.has(f.upstream_rid.trim())) e.upstream_rid = "The upstream router is not one of the pair's addresses.";
  return e;
}

export interface CheckLike {
  name: string;
  ok: boolean;
  warning?: boolean;
  detail?: string;
}

/** blockingCheck is the first failed check that stops the pairing (warnings do not). */
export function blockingCheck(checks: CheckLike[] | undefined): CheckLike | null {
  return (checks ?? []).find((c) => !c.ok && !c.warning) ?? null;
}

export interface StepLike {
  name: string;
  state: string;
  disrupts?: string;
  notes?: string[];
}
export interface ProgressLike {
  kind: string;
  state: string;
  dry_run?: boolean;
  steps: StepLike[];
  error?: string;
}

/**
 * settingsReview is the Settings review dialog's state, from the changes it
 * was opened with: a snapshot, because once a change is applied the
 * refreshed settings have nothing left to change, and the dialog must still
 * show what was applied and not offer Apply again.
 */
export function settingsReview(
  reviewed: { key: string }[],
  plans: Record<string, ProgressLike | Error>,
  results: Record<string, ProgressLike | Error>,
  busy: boolean,
): { planFailed: boolean; applied: boolean; canApply: boolean } {
  const bad = (p: ProgressLike | Error | undefined) => p instanceof Error || p?.state === "failed";
  const planFailed = reviewed.some((c) => bad(plans[c.key]));
  const applied = reviewed.length > 0 && reviewed.every((c) => !bad(results[c.key]) && (results[c.key] as ProgressLike | undefined)?.state === "done");
  const planned = reviewed.length > 0 && reviewed.every((c) => plans[c.key] !== undefined);
  const canApply = planned && !busy && !planFailed && Object.keys(results).length === 0;
  return { planFailed, applied, canApply };
}

/** progressView sums a step list up: done / total, the step running or failed. */
export function progressView(p: ProgressLike | undefined | null): { done: number; total: number; pct: number; current?: StepLike; failed?: StepLike } {
  const steps = p?.steps ?? [];
  const done = steps.filter((s) => s.state === "done").length;
  const total = steps.length;
  return {
    done,
    total,
    pct: total ? Math.round((done / total) * 100) : 0,
    current: steps.find((s) => s.state === "running"),
    failed: steps.find((s) => s.state === "failed"),
  };
}

/** stepTone colours a step's state. */
export function stepTone(state: string): Tone {
  switch (state) {
    case "done":
      return "ok";
    case "running":
      return "info";
    case "failed":
      return "err";
    default:
      return "neutral";
  }
}

/** STAGE_TEXT words a pairing session's stage. */
export const STAGE_TEXT: Record<string, string> = {
  adopt: "making this node the pair's active node (adopt)",
  replace: "pointing the pair link at the replacement (replace)",
  bundle: "making the bundle",
  send: "sending the bundle",
  join: "the joining node joins as the standby",
};

/** offerStateText words a join code's state on the joining node. */
export function offerStateText(state: string): { text: string; tone: Tone } {
  switch (state) {
    case "waiting":
      return { text: "Waiting for the other node", tone: "info" };
    case "contacted":
      return { text: "The other node proved the code", tone: "info" };
    case "accepted":
      return { text: "Bundle received: joining", tone: "ok" };
    case "expired":
      return { text: "Expired: make a new code", tone: "warn" };
    case "burnt":
      return { text: "Burnt after five wrong attempts: make a new code", tone: "err" };
    default:
      return { text: state, tone: "neutral" };
  }
}

/* ------------------------------------------------------------ confirmations */

/** forceReleasePhrase is what the operator types to force a release. */
export function forceReleasePhrase(node: string): string {
  return `release node ${node}`;
}

export const DISSOLVE_PHRASE = "dissolve the pair";

/** typedOK compares a typed confirmation, case and outer spaces ignored. */
export function typedOK(typed: string, phrase: string): boolean {
  return typed.trim().toLowerCase() === phrase.toLowerCase();
}

/* ------------------------------------------------------------ history */

export interface EventLike {
  at: string;
  kind: string;
  level: string;
  title: string;
  detail?: string;
  key?: string;
  actor?: string;
  result?: string;
}

export type EventFilter = "all" | "role" | "alert" | "action";

/** filterEvents keeps the events of a kind whose words contain the text. */
export function filterEvents<T extends EventLike>(events: T[], kind: EventFilter, text: string): T[] {
  const q = text.trim().toLowerCase();
  return events.filter((e) => {
    if (kind === "alert" && e.kind !== "alert" && e.kind !== "alert_cleared") return false;
    if (kind !== "all" && kind !== "alert" && e.kind !== kind) return false;
    if (!q) return true;
    return [e.title, e.detail, e.key, e.actor].some((s) => s && s.toLowerCase().includes(q));
  });
}

/** EVENT_KIND_WORD names each kind of History event (the API's enum). */
export const EVENT_KIND_WORD: Record<string, string> = { role: "Role", alert: "Alert", alert_cleared: "Cleared", action: "Action" };

/** FILE_OWNER_HELP explains whose a file HA writes is (Settings > Files; the API's enum). */
export const FILE_OWNER_HELP: Record<string, string> = {
  controller: "Only the HA controller writes it: hand edits are put back.",
  pairing: "Written by adopt or join: change it with this page or the CLI.",
  shared: "Hand edits win, as for every file, except the lines the note names.",
};

/** eventTone colours an event. */
export function eventTone(e: EventLike): Tone {
  if (e.kind === "alert_cleared") return "ok";
  if (e.level === "critical") return "err";
  if (e.level === "warning") return "warn";
  return e.kind === "role" ? "info" : "neutral";
}

/** ACTION_TEXT words the audit log's HA actions. */
export const ACTION_TEXT: Record<string, string> = {
  "ha.switchover": "Switchover",
  "ha.maintenance": "Maintenance mode",
  "ha.reseed": "Re-seed of the standby",
  "ha.force_release": "Forced release",
  "ha.dissolve": "Dissolve the pair",
  "ha.leave": "Left the pair",
  "ha.leave.auth_failed": "Leave the pair: sign-in refused",
  "ha.settings.upstream": "Upstream router set",
  "ha.settings.transit_bfd": "Transit BFD set",
  "ha.pairing.offer": "Join code made",
  "ha.pairing.offer_cancel": "Join code cancelled",
  "ha.pairing.check": "Pairing checked",
  "ha.pairing.start": "Pairing started",
  "ha.pairing.retry": "Pairing resumed",
  "ha.pairing.cancel": "Pairing session removed",
  "ha.pairing.peer_hello": "The other node proved the join code",
  "ha.pairing.peer_bundle": "Pair bundle received",
  "ha.pairing.peer_retry": "The other node asked to retry the join",
  "ha.pairing.peer_certificate": "The joining node's certificate read",
  "ha.standby.sync": "Standby brought up to date",
  "ha.cluster_switchover": "Cluster switchover (a pair of the stack made active on the other node)",
};

/** maintenanceReason is the reason of the newest maintenance-on entry ("" when none). */
export function maintenanceReason(events: (EventLike & { data?: unknown })[]): string {
  for (const e of events) {
    if (e.kind !== "action" || e.title !== "ha.maintenance") continue;
    const d = (e.data ?? {}) as { on?: boolean; reason?: string };
    return d.on ? (d.reason ?? "") : "";
  }
  return "";
}

/* ------------------------------------------------------------ field help */

/**
 * HA_FIELD_HELP explains every field the page shows or asks for. The keys are
 * the API's field paths (settings body, pairing form, status rows, the pair
 * deploy, the prerequisites); the coverage test checks each one has an
 * explanation.
 */
export const HA_FIELD_HELP: Record<string, string> = {
  // Identity (node.yaml), both nodes.
  "identity.id": "Node a or b. Node a is the node the pair was made from; the names stay when the roles change. Node a is ns1, node b is ns2.",
  "identity.hostname": "The host's name, as recorded when the pair was made.",
  "identity.management": "The address the web UI and SSH use; the second heartbeat path runs between the two management addresses.",
  "identity.transit": "The node's address on the transit network to the upstream router; OSPF runs here and WireGuard carries the pair link over it.",
  "identity.loopback":
    "The node's own loopback /32 on dummy-loopback, its name server address (ns1 on node a, ns2 on node b). It never moves and is always announced into OSPF: named answers on it on both nodes, whichever node is active.",
  "identity.link": "The node's address inside the pair link (ha0): heartbeats, replication, file sync, zone transfers to the standby and the pair deploy.",
  "identity.wireguard_public_key": "The node's WireGuard public key for the pair link. The private key stays on the node, root only.",
  // Pair-wide settings.
  upstream_rid:
    "The OSPF router ID of the router both nodes attach to. The controller reads the routers' view through it: a node promotes only when the walk from this router reaches it and no other node announces the floating service addresses. Both nodes must carry the same value.",
  transit_bfd:
    "This node's switch for OSPF BFD on the transit interface. BFD drops a dead neighbour in under a second; turn it on only after measuring that the hosts never stall longer than BFD's detection time, or a stall moves the floating addresses.",
  "routing_bfd.enabled": "The routing settings' BFD for OSPF on the transit interface (Network > Dynamic routing). BFD runs only when this and transit BFD are both on.",
  "routing_bfd.rx_ms": "BFD's receive interval in milliseconds (Network > Dynamic routing > BFD).",
  "routing_bfd.tx_ms": "BFD's transmit interval in milliseconds.",
  "routing_bfd.multiplier": "Missed BFD packets before the neighbour counts as down: detection time = multiplier × the slower interval.",
  "routing_bfd.effective": "Whether BFD runs on this node now: the routing setting and transit BFD both on.",
  "peer_reported.upstream_rid": "The peer's upstream router, from its heartbeats; it must equal this node's.",
  "peer_reported.transit_bfd": "The peer's transit BFD switch, from its heartbeats.",
  // Heartbeats and the pair link.
  "heartbeat.link": "Heartbeat path 1: inside the encrypted pair link (UDP port shown), over the transit network.",
  "heartbeat.management": "Heartbeat path 2: between the management addresses, so a transit fault alone never looks like a dead peer.",
  "heartbeat.port": "The UDP port of the heartbeats on both paths; authenticated with the pair key (HMAC), replay-protected.",
  "pair_link.port": "WireGuard's UDP port on the transit network, between the two transit addresses.",
  "pair_link.carries": "What runs inside the pair link.",
  alert_delivery:
    "Where the controller's alerts go. EasyDNS has no notification channel for them yet: read them here, on the standby page, in the controller's journal or with the CLI.",
  timers: "The controller's timers are fixed in the build: together they make the safety argument of the failover (no two active nodes). They are shown, not set.",
  files: "The files the pairing and the controller write. Hand edits to live files win, except where a file is the controller's: it puts its lines back.",
  // Pairing form.
  peer_address: "The joining node's management IPv4 address, as its page shows it (no port: the port of this page is assumed).",
  fingerprint:
    "The SHA-256 fingerprint of the joining node's HTTPS certificate, from its Pairing section. This node connects only to a server with this certificate: compare it character by character.",
  code: "The one-time join code from the joining node's Pairing tab: 15 minutes, used once, burnt after five wrong attempts. It never crosses the network: it keys the proof and the sealed bundle.",
  "own.management": "This node's management address (the address this page was opened at, normally).",
  "own.transit": "This node's address on the transit network (also its OSPF router ID); it must be on one of this host's interfaces.",
  "own.loopback": "This node's own loopback /32 (on dummy-loopback): its name server address (ns1), always announced into OSPF.",
  "own.link": "This node's address inside the pair link: any unused /32, outside every network EasyDNS routes.",
  "peer.management": "The joining node's management address.",
  "peer.transit": "The joining node's address on the same transit network; the joining node must have the transit interface of the same name.",
  "peer.loopback": "The joining node's own loopback /32: its name server address (ns2), always announced into OSPF.",
  "peer.link": "The joining node's address inside the pair link.",
  // Status rows.
  "status.role":
    "The node's role in the control plane. Active: owns the API, the database writes, deploys, the appliance sync and the floating service addresses. Standby: keeps a replicated copy, its API is read-only and it takes over within seconds. Promoting and demoting are the steps between; fault means it cannot serve the floating addresses until the cause is fixed. named runs on both nodes in every role and answers on each node's own address; signed and dynamic zones are served by the standby as secondaries of the active node.",
  "status.term": "The pair's promotion counter: each promotion takes a higher term. The active node announces the floating service addresses at floating cost 60000 − term, so the newest active wins at the routers.",
  "status.cost":
    "The OSPF cost a node announces the floating service addresses at: 60000 − term on the active node, so the router prefers the newest active node. A node that does not announce them has none.",
  "status.data_term": "The term of the data this node holds; behind its term, the data has not caught up with the latest promotion.",
  "status.health":
    "The node's critical check: named answers a DNS query on the node's own address within a second (any answer counts; a node with no DNS deployment yet is healthy). The detail also names an HA invariant that does not hold (the egress guard, OSPF graceful restart).",
  "status.failing": "The checks failing now. named: on the active node, named has not answered on the node's own address for longer than the failure window (rule D4 hands the floating addresses over when the standby can take them).",
  "status.watchdog": "Whether the controller feeds systemd's watchdog and the softdog; a starved softdog reboots the host.",
  "status.maintenance": "Maintenance mode: no automatic failover and no promotion while the pair is worked on. A planned switchover still works.",
  "status.action": "The role change in progress, with its reason (a rule D1-D5 when the active node gives up) and its deadline.",
  "status.routing.attached": "The walk from the upstream router reaches this node (OSPF adjacency and its router-LSA).",
  "status.routing.dr": "The OSPF designated router on the transit network: it should be the upstream router.",
  "status.routing.holders": "Who announces the floating service /32s and at what cost, as this node reads the routers' database.",
  "status.routing.exclusive": "No router but this node announces the floating service addresses: the condition for a promotion.",
  "status.heartbeats": "How long ago a valid heartbeat came on each path. Fine within 3 s, late within 10 s; the peer counts as lost after 10 s on both.",
  "status.replication": "MariaDB's GTID position on each node: the standby follows the active node's binary log, and renders DNS from that copy.",
  "status.takeover": "Whether the standby could take over now, and every reason it could not.",
  "status.alerts": "The controller's active alerts, each with what it means.",
  // How the pair serves DNS.
  "node.name_server":
    "Each node's own name server: node a is ns1, node b is ns2. named runs on both nodes and answers on the node's own /32 whatever the roles: clients that hold both addresses (NS records, resolvers, two DNS slots) see no failover gap.",
  "node.floating":
    "The floating service /32s: the authoritative and recursive service addresses (.30 and .31 of EasyDNS's network by default) and adopted legacy DNS addresses. Only the active node announces them; they move on a switchover or a failover, for clients that hold a single address.",
  "node.secondaries":
    "Signed and dynamic zones are served by the standby as secondaries of the active node, over the pair link. The DNSSEC key directory is copied to the standby, so a promoted node signs with the same keys and the DS records stay valid.",
  // The pair deploy (GET /ha/status, pair).
  "pair.version": "The DNS version deployed on the active node: the version in force. The standby must serve the same.",
  "pair.degraded":
    "The standby does not serve the DNS version in force: its render failed or is behind. The active node serves on and is not rolled back; a failover now would serve the standby's older version.",
  "pair.reason": "Why the pair is degraded, as the active node recorded it.",
  "pair.reason_code": "Why the pair is degraded, as a code a script can act on (each code is explained where it shows); empty when the pair is not degraded.",
  "pair.zones":
    "The zones the active node serves as their primary in the version in force, with the serials it verified. The pair deploy card compares them with the standby's serials zone by zone.",
  "pair.since": "Since when the pair is degraded.",
  "pair.standby": "The last render report the active node got from its standby.",
  "pair.standby.id": "The render request's id, chosen by the active node (empty for a render the standby's timer started).",
  "pair.standby.state": "The standby render's state: started, done or failed.",
  "pair.standby.version": "The DNS version the standby was asked to render.",
  "pair.standby.gtid": "The MariaDB GTID position the active node wrote the version at: the standby waits (60 s) for replication to reach it before it renders.",
  "pair.standby.started": "When the standby started the render.",
  "pair.standby.finished": "When the standby finished the render.",
  "pair.standby.zones": "The zones the standby serves after the render, with their SOA serials (and their view). They match the active node's.",
  "pair.standby.lines": "What the render did, one line per step (never a key or a secret).",
  "pair.standby.error": "Why the standby render failed.",
  // Prerequisites (GET /ha/prerequisites).
  "prereq.ready_to_pair":
    "Every check node a needs holds: this node can make a pair (it becomes node a). Node a needs its network model: the transit link with OSPF, its loopback and the floating addresses.",
  "prereq.ready_to_join":
    "Every check node b needs holds: this node can join a pair as the standby (node b). Node b needs no network of its own: the join brings its transit address up and its network model is replicated from node a.",
  "prereq.needed_for": "Which side needs the check: node a (to make the pair), node b (to join it) or both.",
  "prereq.checks": "Each prerequisite with what holds, or what is missing and how to fix it.",
  "prereq.version": "This node's EasyDNS version: both nodes of a pair run the same.",
  "prereq.management": "The address this page reached: the pairing's management address for this node.",
  "prereq.ospf": "OSPF on the transit link: a Full adjacency (with the upstream router when one was asked for) and the neighbours seen.",
};

/** fieldHelp is the explanation of a field key ("" when unknown). */
export function fieldHelp(key: string): string {
  return HA_FIELD_HELP[key] ?? "";
}

/**
 * settingsFieldKeys flattens a settings body to the field keys the Settings
 * tab shows (identity fields once for both nodes): the coverage test checks
 * every one has an explanation.
 */
export function settingsFieldKeys(body: Record<string, unknown>): string[] {
  const keys = new Set<string>();
  const node = (body.node ?? {}) as { self?: Record<string, unknown> };
  for (const k of Object.keys(node.self ?? {})) keys.add(`identity.${k}`);
  for (const k of ["upstream_rid", "transit_bfd"]) keys.add(k);
  for (const k of Object.keys((body.routing_bfd ?? {}) as object)) if (k !== "interface" && k !== "ospf") keys.add(`routing_bfd.${k}`);
  for (const k of Object.keys((body.peer_reported ?? {}) as object)) if (k !== "known") keys.add(`peer_reported.${k}`);
  for (const p of (body.heartbeat_paths ?? []) as { id: string }[]) keys.add(`heartbeat.${p.id}`);
  keys.add("heartbeat.port");
  for (const k of Object.keys((body.pair_link ?? {}) as object)) if (k === "port" || k === "carries") keys.add(`pair_link.${k}`);
  keys.add("alert_delivery");
  keys.add("timers");
  keys.add("files");
  return [...keys];
}

/** LEAVE_PHRASE is the typed confirmation of a forced leave (the API's LeaveForcePhrase). */
export const LEAVE_PHRASE = "leave the pair";

/** The standby's answer to POST /api/v1/ha/leave. */
export interface LeaveResult {
  progress: ProgressLike;
  needs_force: boolean;
}

/**
 * leaveOutcome is what the standby's Leave the pair dialog shows after a
 * check (dry run) or a leave: done (the node left; its web UI restarts as a
 * single node), ready (the check passed), force (only a forced leave may
 * run: the peer is silent or reports this node lost) or refused.
 */
export function leaveOutcome(r: LeaveResult): { kind: "done" | "ready" | "force" | "refused"; text: string } {
  const p = r.progress;
  const err = (p.error ?? "").replace(/^step \d+ \([^)]*\): /, "");
  if (p.state === "done") {
    return p.dry_run
      ? { kind: "ready", text: "The check passed: this node may leave the pair." }
      : { kind: "done", text: "This node left the pair. Its web UI restarts as a single node; this page moves to the sign-in by itself." };
  }
  if (r.needs_force) return { kind: "force", text: err.replace(/^leaving needs --force: /, "") };
  return { kind: "refused", text: err || "The leave did not finish." };
}

/**
 * unfinishedTakeOut is the kind of a dissolve or a leave that stopped
 * half-way ("" otherwise), from the archives: its directory still holds
 * the marker (the agent's own record, whatever the last run's progress
 * says). The node then reads as a single node, and the operation must be
 * run again to finish (it goes on from the marker).
 */
export function unfinishedTakeOut(archives?: { kind: string; unfinished?: boolean }[] | null): "" | "dissolve" | "leave" {
  const a = (archives ?? []).find((x) => x.unfinished && (x.kind === "dissolve" || x.kind === "leave"));
  return a ? (a.kind as "dissolve" | "leave") : "";
}

/**
 * liveJoin is the state of a join this (unpaired) node should still show:
 * "running" or "failed" (resumed from the other node). A finished join is
 * a past pairing that a leave or a dissolve ended: it neither shows nor
 * keeps the node from making a new join code.
 */
export function liveJoin(join?: { state: string } | null): "" | "running" | "failed" {
  return join?.state === "running" || join?.state === "failed" ? join.state : "";
}

/* ------------------------------------------------------------ diagram model */

export interface DiagramNode {
  id: string;
  self: boolean;
  role: string;
  attached: boolean;
  term: number;
  dataTerm: number;
  cost?: number;
  healthWords: string;
  management?: string;
  /** The node's own name server: ns1 for node a, ns2 for node b. */
  nameServer: string;
  mariadb: string;
  /** This node announces the service addresses. */
  holds: boolean;
  /** Announcing is right (one holder) as opposed to a double announcement. */
  holdsOk: boolean;
  /** The other node announces them (so this one showing none is right). */
  otherHolds: boolean;
  addresses: string[];
  known: boolean;
  /** The node's own addresses (from the node identity); empty strings when unknown. */
  loopback: string;
  link: string;
  /** Not eligible to take over (standby or fault), with the reason when known. */
  notEligible?: string;
}

/** The addresses of one node (node.yaml): its /32, the ha0 pair-link address and management. */
export interface DiagramIdentity {
  id: string;
  loopback?: string;
  link?: string;
  management?: string;
}

/** The node addresses GET /ha/role reports (public: the standby page has no settings). */
export interface RoleAddresses {
  paired: boolean;
  node: string;
  peer_management?: string;
  loopback?: string;
  link?: string;
  peer_loopback?: string;
  peer_link?: string;
}

/** roleIdentities makes the two nodes' identities from GET /ha/role (undefined on a single node). */
export function roleIdentities(r: RoleAddresses | null | undefined): DiagramIdentity[] | undefined {
  if (!r?.paired || !r.node) return undefined;
  const peer = r.node === "a" ? "b" : "a";
  const self: DiagramIdentity = { id: r.node };
  if (r.loopback) self.loopback = r.loopback;
  if (r.link) self.link = r.link;
  const other: DiagramIdentity = { id: peer };
  if (r.peer_loopback) other.loopback = r.peer_loopback;
  if (r.peer_link) other.link = r.peer_link;
  if (r.peer_management) other.management = r.peer_management;
  return [self, other];
}

export interface DiagramNotice {
  tone: Tone;
  text: string;
}

export interface PairDiagramModel {
  upstream: string;
  dr?: string;
  /** Node a first, node b second, whichever is this node. */
  nodes: [DiagramNode, DiagramNode];
  holder: Holder;
  holderTone: Tone;
  holderWords: string;
  /** Pair-wide conditions worth a banner: failover, lost peer, maintenance, not eligible. */
  notices: DiagramNotice[];
}

/** pairNotices lists the conditions the drawing calls out, worst first. */
export function pairNotices(s: HAStatusLike): DiagramNotice[] {
  const out: DiagramNotice[] = [];
  if (s.action && s.action.kind) out.push({ tone: "warn", text: `Failover in progress: ${s.action.kind}${s.action.reason ? ` (${s.action.reason})` : ""}` });
  if (s.peer?.lost) out.push({ tone: "err", text: `Peer lost: Node ${(s.peer.node || (s.node === "a" ? "b" : "a")).toUpperCase()} is silent on both heartbeat paths` });
  if (s.maintenance) out.push({ tone: "warn", text: "Maintenance mode: no automatic failover" });
  if (s.role === "standby" && s.eligible === false) out.push({ tone: "warn", text: `This standby cannot take over${s.not_eligible ? `: ${s.not_eligible}` : ""}` });
  else if (s.peer?.role === "standby" && s.peer.eligible === false && !s.peer.lost) out.push({ tone: "warn", text: "The standby cannot take over right now" });
  if (s.isolated) out.push({ tone: "err", text: "Isolated: this node lost the upstream router" });
  return out;
}

/** nameServerOf is a node's own name server: node a is ns1, node b is ns2. */
export function nameServerOf(id: string): string {
  return id === "a" ? "ns1" : id === "b" ? "ns2" : "";
}

/**
 * pairDiagramModel turns the live status into what the Overview drawing
 * shows: node a on the left, node b on the right (whichever is this node),
 * each with its figures, the node(s) announcing the service addresses, and
 * the one-line verdict. Pure, so it is tested without a browser.
 */
export function pairDiagramModel(s: HAStatusLike, ids: DiagramIdentity[] = []): PairDiagramModel {
  const p = pairPicture(s);
  const selfIsB = s.node === "b";
  const idOf = (id: string) => ids.find((i) => i.id === id);
  const holdsSelf = p.holder === "self" || p.holder === "both";
  const holdsPeer = p.holder === "peer" || p.holder === "both";
  const single = p.holder === "self" || p.holder === "peer";
  const self: DiagramNode = {
    id: p.self.id,
    self: true,
    role: s.role,
    attached: p.self.attached,
    term: s.term,
    dataTerm: s.data_term,
    cost: p.self.cost,
    healthWords: healthText(s.health),
    nameServer: nameServerOf(p.self.id),
    mariadb: s.position.mariadb,
    holds: holdsSelf,
    holdsOk: single,
    otherHolds: holdsPeer,
    addresses: holdsSelf ? p.addresses : [],
    known: p.known,
    loopback: idOf(p.self.id)?.loopback ?? "",
    link: idOf(p.self.id)?.link ?? "",
    notEligible: s.role === "standby" || s.role === "fault" ? (s.eligible === false ? s.not_eligible || "not eligible" : undefined) : undefined,
  };
  if (!self.management) self.management = idOf(p.self.id)?.management || undefined;
  const peer: DiagramNode = {
    id: p.peer.id,
    self: false,
    role: s.peer.role,
    attached: p.peer.attached,
    term: s.peer.term,
    dataTerm: s.peer.data_term,
    cost: p.peer.cost,
    healthWords: healthText(s.peer.health),
    management: s.peer.management || undefined,
    nameServer: nameServerOf(p.peer.id),
    mariadb: s.peer.position.mariadb,
    holds: holdsPeer,
    holdsOk: single,
    otherHolds: holdsSelf,
    addresses: holdsPeer ? p.addresses : [],
    known: p.known,
    loopback: idOf(p.peer.id)?.loopback ?? "",
    link: idOf(p.peer.id)?.link ?? "",
    notEligible: s.peer.role === "standby" || s.peer.role === "fault" ? (s.peer.eligible === false ? "not eligible" : undefined) : undefined,
  };
  if (!peer.management) peer.management = idOf(p.peer.id)?.management || undefined;
  let holderWords: string;
  switch (p.holder) {
    case "none":
      holderWords = p.known ? "announced by no node" : "unknown, no fresh OSPF reading";
      break;
    case "both":
      holderWords = "announced by both nodes (the lower cost wins)";
      break;
    case "foreign":
      holderWords = `also announced outside the pair: ${p.foreign.join(", ")}`;
      break;
    default:
      holderWords = `announced by Node ${(holdsSelf ? self.id : peer.id).toUpperCase()}`;
  }
  return {
    upstream: p.upstream,
    dr: p.dr,
    nodes: selfIsB ? [peer, self] : [self, peer],
    holder: p.holder,
    holderTone: p.known ? holderTone(p.holder, s.maintenance) : "neutral",
    holderWords,
    notices: pairNotices(s),
  };
}

/**
 * replicationView words the replication wire. With the peer lost, or neither
 * heartbeat heard within 10 s, the peer's positions are old: the state is
 * unknown and the text says what was last known and how old it is.
 */
export function replicationView(s: HAStatusLike, now: number): { stale: boolean; lines: string[] } {
  const text = replicationText(s.position, s.peer.position);
  const lastHeard = [s.peer.seen_link, s.peer.seen_mgmt].reduce<string | undefined>((best, t) => {
    const a = ageSeconds(t, now);
    if (a === null) return best;
    return best === undefined || a < (ageSeconds(best, now) as number) ? t : best;
  }, undefined);
  const silent = heartbeatTone(s.peer.seen_link, now) === "err" && heartbeatTone(s.peer.seen_mgmt, now) === "err";
  if (!s.peer.lost && !silent) return { stale: false, lines: text.split(", ").slice(0, 3) };
  return { stale: true, lines: ["State unknown: peer not heard", ...text.split(", ").map((t, i) => (i === 0 ? `last known: ${t}` : t)), lastHeard ? `heard ${ageText(lastHeard, now)}` : "peer never heard"] };
}

/* ------------------------------------------------------------ pair deploy */

export interface ZoneSerialLike {
  zone: string;
  view?: string;
  serial: number;
}
/** The standby's report on its last render (hapeer.RenderStatus). */
export interface RenderStatusLike {
  id: string;
  state: string;
  started: string;
  finished?: string;
  gtid?: string;
  version: number;
  zones: ZoneSerialLike[];
  lines: string[];
  error?: string;
}
/** The pair deploy as the active node sees it (GET /ha/status, pair). */
export interface PairStateLike {
  degraded: boolean;
  reason?: string;
  reason_code?: string;
  since?: string;
  version: number;
  zones?: ZoneSerialLike[];
  standby?: RenderStatusLike | null;
}

/** REASON_CODE explains each reason_code of a degraded pair (the API's enum; "" is not degraded). */
export const REASON_CODE: Record<string, { word: string; help: string }> = {
  peer_lost: {
    word: "Peer lost",
    help: "The HA controller hears the standby on neither heartbeat path: the standby is down, or both the pair link and the management network between the nodes are cut.",
  },
  unreachable: {
    word: "Unreachable",
    help: "The standby's API could not be reached over the pair link (WireGuard ha0): check the link and that the standby's easydns-api runs.",
  },
  render_failed: { word: "Render failed", help: "The standby's rendering of the version failed: its error is shown with the standby's last render." },
  replication_behind: {
    word: "Replication behind",
    help: "The standby's database had not reached the version within 60 s: replication is behind or stopped (see Replication on the Overview).",
  },
  serial_mismatch: {
    word: "Serial mismatch",
    help: "The standby rendered the version but serves other SOA serials than the active node: the zone comparison below shows which zones differ.",
  },
  timeout: { word: "Timeout", help: "The standby did not finish rendering in time: it may still be working; bring it up to date again." },
  "": { word: "Not degraded", help: "The pair is not degraded: there is no reason." },
};

/** reasonCode words a reason code (an unknown code reads as itself). */
export function reasonCode(code: string | undefined): { word: string; help: string } {
  return REASON_CODE[code ?? ""] ?? { word: code ?? "", help: "" };
}

export type ZoneCompareState = "same" | "differs" | "active_only" | "standby_only" | "no_report";

/** ZONE_COMPARE explains each reading of a zone's serials on the two nodes. */
export const ZONE_COMPARE: Record<ZoneCompareState, { word: string; tone: Tone; help: string }> = {
  same: { word: "Same", tone: "ok", help: "The standby serves the zone with the active node's serial." },
  differs: {
    word: "Differs",
    tone: "warn",
    help: "The standby serves another serial. A zone the standby holds as a secondary of the active node (signed or dynamic) may differ for a moment while it transfers; otherwise the standby is behind.",
  },
  active_only: { word: "Missing on the standby", tone: "warn", help: "The active node serves the zone; the standby's last render does not." },
  standby_only: { word: "Only on the standby", tone: "warn", help: "The standby serves a zone the active node's version in force does not have: it is behind." },
  no_report: { word: "No report", tone: "neutral", help: "The standby has not reported a render yet: its serials are unknown." },
};

export interface ZoneCompareRow {
  key: string;
  label: string;
  active?: number;
  standby?: number;
  state: ZoneCompareState;
}

/**
 * zoneCompare lines the active node's verified zones up with the standby's
 * (by view and zone), sorted by zone then view.
 */
export function zoneCompare(p: PairStateLike | null | undefined): ZoneCompareRow[] {
  if (!p) return [];
  const key = (z: ZoneSerialLike) => `${z.view ?? ""}/${z.zone}`;
  const rows = new Map<string, ZoneCompareRow>();
  for (const z of p.zones ?? []) rows.set(key(z), { key: key(z), label: zoneLabel(z), active: z.serial, state: "active_only" });
  const sb = p.standby ?? null;
  for (const z of sb?.zones ?? []) {
    const r = rows.get(key(z));
    if (r) {
      r.standby = z.serial;
      r.state = r.active === z.serial ? "same" : "differs";
    } else rows.set(key(z), { key: key(z), label: zoneLabel(z), standby: z.serial, state: "standby_only" });
  }
  const out = [...rows.values()];
  if (!sb) for (const r of out) r.state = "no_report";
  return out.sort((a, b) => a.label.localeCompare(b.label));
}

/** RENDER_STATE explains each state of a standby render (the API's enum). */
export const RENDER_STATE: Record<string, { word: string; tone: Tone; help: string }> = {
  started: {
    word: "Rendering",
    tone: "info",
    help: "The standby took the request: it waits for replication to reach the version (60 s at most), renders the DNS configuration from its copy and reloads named.",
  },
  done: { word: "Done", tone: "ok", help: "The standby rendered the version and named serves it: the zones below carry their serials." },
  failed: { word: "Failed", tone: "err", help: "The standby could not render the version (the error says why); it serves its previous version and the pair is degraded." },
};

/** renderState words a render state (an unknown state reads as itself). */
export function renderState(state: string): { word: string; tone: Tone; help: string } {
  return RENDER_STATE[state] ?? { word: state || "unknown", tone: "neutral", help: "" };
}

export type PairDeployKind = "none" | "nothing" | "waiting" | "in_step" | "rendering" | "behind" | "failed" | "degraded";

/** PAIR_DEPLOY_HELP explains each reading of the pair deploy (pairDeployView's kinds). */
export const PAIR_DEPLOY_HELP: Record<PairDeployKind, string> = {
  none: "This node reports no pair deploy: it is not the active node of a pair, or its API predates the pair deploy.",
  nothing: "No DNS version is deployed yet: there is nothing for the standby to serve.",
  waiting: "The active node has no report from its standby yet: the next deploy, or Bring the standby up to date, asks for one.",
  in_step: "The standby serves the DNS version in force: a failover now serves the same zones with the same serials.",
  rendering: "The standby is rendering a version now.",
  behind: "The standby's last render is of an older version than the one in force.",
  failed: "The standby's last render failed: it serves its previous version.",
  degraded:
    "The pair is degraded: the standby does not serve the DNS version in force. The active node serves on (it is never rolled back for it); bring the standby up to date once the cause is fixed.",
};

/**
 * pairDeployView reads the pair deploy: whether the standby serves the DNS
 * version in force, with a tone and one sentence. The degraded flag wins
 * (the active node decided it); otherwise the standby's last report says.
 */
export function pairDeployView(p: PairStateLike | null | undefined): { kind: PairDeployKind; tone: Tone; word: string; text: string } {
  if (!p) return { kind: "none", tone: "neutral", word: "Not reported", text: PAIR_DEPLOY_HELP.none };
  const sb = p.standby ?? null;
  if (p.degraded) {
    const served = sb && sb.state === "done" ? ` (it serves version ${sb.version})` : "";
    return { kind: "degraded", tone: "err", word: "Degraded", text: `The standby does not serve DNS version ${p.version}${served}${p.reason ? `: ${p.reason}` : "."}` };
  }
  if (!p.version) return { kind: "nothing", tone: "neutral", word: "Nothing deployed", text: PAIR_DEPLOY_HELP.nothing };
  if (!sb) return { kind: "waiting", tone: "warn", word: "No report", text: `Version ${p.version} is in force; the standby has not reported a render yet.` };
  if (sb.state === "started") return { kind: "rendering", tone: "info", word: "Rendering", text: `The standby is rendering version ${sb.version}.` };
  if (sb.state === "failed") return { kind: "failed", tone: "err", word: "Failed", text: `The standby's render of version ${sb.version} failed${sb.error ? `: ${sb.error}` : "."}` };
  if (sb.version === p.version) return { kind: "in_step", tone: "ok", word: "In step", text: `The standby serves version ${p.version}, the version in force.` };
  return { kind: "behind", tone: "warn", word: "Behind", text: `The standby serves version ${sb.version}; version ${p.version} is in force.` };
}

/** syncNeeded: Bring the standby up to date is worth offering (the standby is not in step and not rendering). */
export function syncNeeded(p: PairStateLike | null | undefined): boolean {
  const k = pairDeployView(p).kind;
  return k === "degraded" || k === "waiting" || k === "behind" || k === "failed";
}

/** zoneLabel names a zone with its view when it has one. */
export function zoneLabel(z: ZoneSerialLike): string {
  return z.view ? `${z.zone} (view ${z.view})` : z.zone;
}

/* ------------------------------------------------------------ the controller's rules */

/**
 * RULE_HELP explains the rules by which an active node gives the floating
 * addresses up (the controller writes "D1 outranked: ..." as the reason).
 */
export const RULE_HELP: Record<string, string> = {
  D1: "Outranked: the peer is a routed holder of the floating addresses at a lower cost (equal cost: node b yields). This node gives them up at once (kill).",
  D2: "Dual active: the peer is heard active with a higher term (equal term: node b yields). This node gives the addresses up at once (kill).",
  D3: "Isolated: this node is not attached to the upstream router while the peer is heard, attached and healthy (kill). Frozen in maintenance mode.",
  D4: "Unhealthy: a critical check (named on this node) keeps failing while the peer can take over (release). Frozen in maintenance mode.",
  D5: "Switchover: the operator asked for it (release).",
};

/** STEP_DOWN_HELP explains the two ways an active node gives up. */
export const STEP_DOWN_HELP: Record<string, string> = {
  release: "Release: the controller stops what the role runs in order, turns the egress guard on and removes the floating addresses. named keeps answering on the node's own address.",
  kill: "Kill: the controller turns the egress guard on first and removes the floating addresses by force, for when the peer may already serve them.",
};

/** ruleHelp explains the rule a reason names ("D3 isolated: ..."), "" when none. */
export function ruleHelp(reason: string | undefined): string {
  const m = /\b(D[1-5])\b/.exec(reason ?? "");
  return m ? `${m[1]}: ${RULE_HELP[m[1]]}` : "";
}

/* ------------------------------------------------------------ prerequisites */

/** PREREQ_TEXT names and explains each pairing prerequisite (GET /ha/prerequisites). */
export const PREREQ_TEXT: Record<string, { label: string; help: string }> = {
  not_paired: { label: "Not in a pair", help: "The node is not in a pair yet (a paired node replaces its peer instead)." },
  network: { label: "Network", help: "The network model in force has what a pair needs: a routed (L3) install with a transit interface, OSPF and the node's loopback." },
  transit_adjacency: { label: "Transit adjacency", help: "OSPF is Full with the upstream router on the transit link." },
  network_confirmed: { label: "Network confirmed", help: "No network change waits for confirmation: keep or revert it first (Network)." },
  certificate: { label: "HTTPS certificate", help: "The node serves an HTTPS certificate: its fingerprint is the pairing's trust anchor." },
  agent: { label: "Agent", help: "The agent (easydns-agent) answers: it runs every pairing step as root." },
  transit_interface: {
    label: "Transit interface",
    help: "The host has the interface the pair's transit link uses: node b joins on the same interface name as node a (the pairing session checks the name).",
  },
  version: { label: "Version", help: "Both nodes of a pair run the same EasyDNS version (given the other node's version, this node compares it)." },
};

/** neededWord names the side a prerequisite counts toward (needed_for). */
export function neededWord(sides: readonly string[] | undefined): string {
  const a = sides?.includes("pair") ?? false;
  const b = sides?.includes("join") ?? false;
  return a && b ? "both nodes" : a ? "node a" : b ? "node b" : "";
}

/* ------------------------------------------------------------ error codes */

/**
 * HA_ERROR_HELP explains every error code the HA operations answer with
 * (ProblemDetails.code); the coverage test reads them from the Go sources.
 */
export const HA_ERROR_HELP: Record<string, string> = {
  "ha.standby": "This node is the standby of a pair: its API serves only the standby page, the HA status and the pair's own calls. Sign in on the active node.",
  "ha.not_paired": "This node is not in a pair: the operation needs one (a leave that stopped half-way is finished from the High availability page).",
  "ha.not_standby": "This node is not the standby: only the standby renders for the pair deploy.",
  "ha.forbidden": "Refused: the standby render is accepted only over the pair link, from the peer's link address.",
  "ha.unauthorized": "The pair's render token was missing or did not match.",
  "ha.no_render": "The standby has not rendered yet: there is no report.",
  "ha.invalid": "The request was malformed: the message says what.",
  "ha.render": "The standby render could not start or failed: the message says why.",
  "ha.agent": "The agent (easydns-agent) is not available, or refused the step: the message says why.",
  "ha.csrf": "The leave's one-time browser token was missing or already used: try again (the page fetches a new one).",
  "ha.leave": "The leave was refused or failed: a node that is not active leaves from its standby page; an active node switches over first.",
  "ha.no_controller": "The HA controller is not running on this node (easydns-ha.service).",
  "ha.not_available": "This node has no pair deploy (a single node, or the pair deploy is not available).",
  "ha.rekey": "The pair link key rotation failed or is refused; its steps and the reason are on the operation's progress, and the old keys were put back.",
  "ha.pairing.peer_rekey": "The other node's key rotation message was refused (no valid proof made with the pair key, or no rotation in progress).",
  "ha.stale": "A standby's audit batch was older than ten minutes: the clocks of the two nodes differ, or the batch was replayed. The standby sends a fresh one.",
  "ha.audit": "The active node could not write the standby's audit entries to its audit log; they stay queued on the standby and go again.",
  "ha.standby_sync": "Bringing the standby up to date failed: the standby did not answer over the pair link, or its render failed.",
  "ha.endpoint": "This node's endpoint record (its signed API address for the peer and the appliances) is not available yet.",
  "ha.node_report": "This node could not sign its own report for the peer (its version and whether it hears the peer on ha0): the node is not paired, or its endpoint key is not ready yet.",
  "ha.pairing": "The other node refused the pairing step: the message says why.",
  "ha.rate_limited": "Too many pairing attempts from this address: wait a minute.",
  "ha.cluster_switchover": "The cluster switchover was refused: the node asked for is not the pair's standby, is not heard, eligible or caught up, an action is in progress, this node is the standby, or the packet core (which switches every pair but an unowned EasyDNS pair) refused or could not be reached. The message says which.",
};

/** haErrorHelp explains an HA error code ("" when unknown). */
export function haErrorHelp(code: string | undefined): string {
  return code ? (HA_ERROR_HELP[code] ?? "") : "";
}
