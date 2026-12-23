// Pure helpers for the High availability page and the standby page: how the
// two nodes' status reads, so it is tested without a browser. Ported from
// EasyOpen5GS (same HA module); EasyDNS replicates MariaDB only and runs
// named on both nodes.

/** The status fields the helpers read (the API's HAStatus). */
export interface HAHealth {
  ok: boolean;
  failing?: string[];
  detail?: string;
}
/** What this node reads from its own OSPF database (the walk to the upstream router). */
export interface HARouting {
  known: boolean;
  attached: boolean;
  upstream: string;
  dr?: string;
  exclusive: boolean;
  peer_routed: boolean;
  peer_holds: boolean;
  peer_cost?: number;
  own_cost?: number;
  foreign?: string[];
  local?: string[];
  /** The pair's service addresses (the floating /32 set). */
  floating?: string[];
}
export interface HAAlert {
  key: string;
  level: string;
  text: string;
  since: string;
}
export interface HAWatchdog {
  feeding: boolean;
  starved?: string;
  softdog: string;
}
/** A replication position: MariaDB's GTID (EasyDNS has no MongoDB; the module's field stays empty). */
export interface HAPosition {
  mariadb: string;
  mongo?: string;
}
export interface HAStatusLike {
  node: string;
  role: string;
  term: number;
  cost: number;
  data_term: number;
  served_term: number;
  maintenance: boolean;
  isolated: boolean;
  updated: string;
  routing: HARouting;
  health: HAHealth;
  position: HAPosition;
  eligible: boolean;
  not_eligible?: string;
  detail?: string;
  trigger?: string;
  confirmed_s?: number;
  action?: { kind: string; started: string; deadline: string; reason: string };
  watchdog: HAWatchdog;
  max_stall_s?: number;
  alerts?: HAAlert[];
  peer: {
    node: string;
    role: string;
    term: number;
    data_term: number;
    management: string;
    seen_link: string;
    seen_mgmt: string;
    bad_mac: boolean;
    lost: boolean;
    attached: boolean;
    eligible: boolean;
    caught_up: boolean;
    identity_ok: boolean;
    position: HAPosition;
    health: HAHealth;
  };
  last_transition: { from: string; to: string; at: string; reason: string };
}

/** About how long the floating service addresses are unanswered during a switchover. */
export const SWITCHOVER_SECONDS = 20;

export type Tone = "ok" | "warn" | "err" | "neutral" | "info";

/** The Go zero time: a field the controller never set. */
const isZeroTime = (ts?: string | null): boolean => !ts || new Date(ts).getFullYear() < 1971 || isNaN(new Date(ts).getTime());

/** ageSeconds is how long ago ts was (null when never). */
export function ageSeconds(ts: string | undefined | null, nowMs: number): number | null {
  if (isZeroTime(ts)) return null;
  return Math.max(0, Math.round((nowMs - new Date(ts as string).getTime()) / 1000));
}

/** ageText reads an age: "never", "2 s ago", "3 min ago", "2 h ago". */
export function ageText(ts: string | undefined | null, nowMs: number): string {
  const s = ageSeconds(ts, nowMs);
  if (s === null) return "never";
  if (s < 60) return `${s} s ago`;
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return `${Math.floor(s / 86400)} d ago`;
}

/** ageTitle is ageText for a status value: "Never", "2 s Ago". */
export function ageTitle(ts: string | undefined | null, nowMs: number): string {
  const t = ageText(ts, nowMs);
  return t === "never" ? "Never" : t.replace(/ ago$/, " Ago");
}

/** cap starts a word or phrase with a capital (a status value in title case). */
export const cap = (t: string): string => (t ? t.charAt(0).toUpperCase() + t.slice(1) : t);

/** heartbeatTone: a path is fine within 3 s, late within 10 s, otherwise down. */
export function heartbeatTone(ts: string | undefined | null, nowMs: number): Tone {
  const s = ageSeconds(ts, nowMs);
  if (s === null || s > 10) return "err";
  return s > 3 ? "warn" : "ok";
}

/** roleView words a role and picks its colour. */
export function roleView(role: string): { word: string; tone: Tone } {
  switch (role) {
    case "active":
      return { word: "Active", tone: "ok" };
    case "standby":
      return { word: "Standby", tone: "info" };
    case "promoting":
      return { word: "Promoting", tone: "warn" };
    case "demoting":
      return { word: "Demoting", tone: "warn" };
    case "fault":
      return { word: "Fault", tone: "err" };
    default:
      return { word: "Unknown", tone: "neutral" };
  }
}

/** healthText: "Healthy", or what is failing. */
export function healthText(h: HAHealth): string {
  if (h.ok) return "Healthy";
  const failing = (h.failing ?? []).join(", ");
  return [failing && `Failing: ${failing}`, h.detail].filter(Boolean).join("; ") || "Not Healthy";
}

/** positionText shows a replication position on one line (MariaDB's GTID). */
export function positionText(p: HAPosition): string {
  return p.mariadb ? `MariaDB: ${p.mariadb}` : "—";
}

/** replicationText compares this node's and the peer's MariaDB positions. */
export function replicationText(self: HAPosition, peer: HAPosition): string {
  if (self.mariadb && peer.mariadb) return self.mariadb === peer.mariadb ? "MariaDB: In Step" : "MariaDB: Positions Differ";
  return "No Position Yet";
}

/**
 * switchoverBlock is why Switch over is disabled (null: allowed). Allowed in
 * maintenance mode too (a planned switchover is maintenance work). The
 * controller decides in the end.
 */
export function switchoverBlock(s: HAStatusLike): string | null {
  if (s.role !== "active") return "Switch over from the active node.";
  if (s.peer.role !== "standby") return "The other node is not a standby.";
  if (!s.peer.health.ok) return "The standby is not healthy.";
  if (!s.peer.attached) return "The standby is not attached to the upstream router.";
  if (!s.peer.eligible) return "The standby cannot take over yet (not eligible: data, identity or routing).";
  return null;
}

/** routingText words this node's own OSPF reading. */
export function routingText(r: HARouting): { text: string; tone: Tone } {
  if (!r.known) return { text: "Unknown (No Fresh OSPF Reading)", tone: "err" };
  if (!r.attached) return { text: `Not Attached to the Upstream Router ${r.upstream || "?"}`, tone: "err" };
  const dr = r.dr && r.dr !== r.upstream ? `, DR ${r.dr} Is Not the Upstream Router` : "";
  return { text: `Attached to ${r.upstream}${dr}`, tone: dr ? "warn" : "ok" };
}

/** holdersText says who announces the floating addresses, as this node reads it. */
export function holdersText(s: HAStatusLike): { text: string; tone: Tone } {
  const r = s.routing;
  if (!r.known) return { text: "Unknown", tone: "neutral" };
  if (r.foreign && r.foreign.length > 0) return { text: `A Router Outside the Pair: ${r.foreign.join(", ")}`, tone: "err" };
  const own = !!r.own_cost;
  if (own && r.peer_holds) return { text: "Both Nodes (the Lower Cost Wins, the Other Gives Way)", tone: "err" };
  if (own) return { text: `This Node (Cost ${r.own_cost})`, tone: "ok" };
  if (r.peer_holds) return { text: `The Peer (Cost ${r.peer_cost ?? "?"})`, tone: "ok" };
  return { text: "No Node", tone: s.maintenance ? "warn" : "err" };
}

/** floatingCostText: the cost a node announces the service addresses at, or "Not Announcing". */
export function floatingCostText(cost: number | undefined): string {
  return cost !== undefined && cost > 0 && cost <= 60000 ? String(cost) : "Not Announcing";
}

/** watchdogText words the watchdog feed and the softdog. */
export function watchdogText(w: HAWatchdog): { text: string; tone: Tone } {
  const softdog = cap(w.softdog || "—");
  if (!w.feeding) return { text: `Not Fed: ${w.starved || "Unknown"} (Softdog: ${softdog})`, tone: "err" };
  const tone: Tone = w.softdog === "armed" ? "ok" : "warn";
  return { text: `Fed, Softdog: ${softdog}`, tone };
}

/** alertTone picks a colour for an alert level. */
export function alertTone(level: string): Tone {
  return level === "critical" ? "err" : "warn";
}

/** switchoverWarning is the confirmation text. */
export function switchoverWarning(seconds: number = SWITCHOVER_SECONDS): string {
  return `The floating service addresses move to the standby: clients that use only them go unanswered for about ${seconds} s. Both nodes keep answering on their own addresses (ns1, ns2), so clients that hold both see no gap.`;
}

/** transitionText: "Standby → Active, 3 min Ago: Reason". */
export function transitionText(t: HAStatusLike["last_transition"], nowMs: number): string {
  if (isZeroTime(t.at)) return "None Since This Node Started";
  const what = t.from && t.to ? `${cap(t.from)} → ${cap(t.to)}` : cap(t.to || t.from);
  return `${what}, ${ageTitle(t.at, nowMs)}${t.reason ? `: ${cap(t.reason)}` : ""}`;
}

/**
 * standbyAddress is the link to the active node's web UI: the peer's
 * management address on the port this page is served from (empty port: the
 * HTTPS default).
 */
export function standbyAddress(peer: string, port: string): string {
  if (!peer) return "";
  return `https://${peer}${port && port !== "443" ? `:${port}` : ""}/`;
}
