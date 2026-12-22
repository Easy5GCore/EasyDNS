// The DNS server page's own words and logic: logging (destinations,
// severities, syslog facilities, categories, BIND's built-in channels), the
// statistics channel, TSIG key states, listener and view fields, the host
// addresses a listener can take, a listener's node in an HA pair, the
// pair's name servers, and the references an ACL or a view has (renamed
// or removed with it). Pure; the coverage test (dnsserver.test.ts) fails
// on a word the page shows without an explanation, and checks the lists
// against internal/dnsplan's validation.
import { NODE_LOOPBACK, type Listener, type NameServer, type Plan, type PlanOption } from "./dnsplan.ts";
import type { ListenerNode, Term } from "./dnsterms.ts";

/* ---------- Logging ---------- */

export const LOG_DESTINATIONS = ["file", "syslog", "stderr", "null"] as const;
export type LogDestination = (typeof LOG_DESTINATIONS)[number];

export const LOG_DESTINATION_TERMS: Record<LogDestination, Term> = {
  file: { label: "File", help: "Writes to a file named needs write access to (under /var/log/named/), optionally rolled by size into numbered versions." },
  syslog: { label: "Syslog", help: "Hands the messages to the system log with a facility; on this host they land in the journal (journalctl -u named)." },
  stderr: { label: "Standard error", help: "Writes to named's standard error, which systemd keeps in the journal; mostly for running named in the foreground." },
  null: { label: "Null", help: "Discards everything sent to the channel." },
};

export const LOG_SEVERITIES = ["critical", "error", "warning", "notice", "info", "dynamic", "debug"] as const;
export type LogSeverity = (typeof LOG_SEVERITIES)[number];

export const LOG_SEVERITY_TERMS: Record<LogSeverity | "", Term> = {
  "": { label: "BIND's default (info)", help: "The channel takes info and everything more severe." },
  critical: { label: "Critical", help: "Only critical messages: named can't go on as it is." },
  error: { label: "Error", help: "Errors and critical messages." },
  warning: { label: "Warning", help: "Warnings, errors and critical messages." },
  notice: { label: "Notice", help: "Notable normal events, and everything more severe." },
  info: { label: "Info", help: "Informational messages and everything more severe (BIND's default)." },
  dynamic: { label: "Dynamic", help: "Follows the server's debug level (named -d N, rndc trace): debug messages up to that level, else info." },
  debug: { label: "Debug", help: "Debug messages up to the given level (debug 3) and everything more severe, whenever the server is in debugging mode (rndc trace); without a level, level 1." },
};

/** severityParts splits "debug 3" into its word and level. */
export function severityParts(s: string | undefined): { word: LogSeverity | ""; level: string } {
  const m = /^debug(?: (\d{1,2}))?$/.exec(s ?? "");
  if (m) return { word: "debug", level: m[1] ?? "" };
  return { word: (LOG_SEVERITIES as readonly string[]).includes(s ?? "") ? (s as LogSeverity) : "", level: "" };
}

/** severityText joins a severity's word and debug level. */
export function severityText(word: LogSeverity | "", level: string): string {
  if (word !== "debug") return word;
  const n = level.trim();
  return /^\d{1,2}$/.test(n) ? `debug ${Number(n)}` : "debug";
}

export const SYSLOG_FACILITIES = [
  "kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news", "uucp", "cron",
  "authpriv", "ftp", "local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7",
] as const;

const local = (n: number): Term => ({
  label: `local${n}`,
  help: `Reserved for local use: rsyslog or journald rules can route local${n} to a file or a log server of its own.`,
});

export const SYSLOG_FACILITY_TERMS: Record<(typeof SYSLOG_FACILITIES)[number] | "", Term> = {
  "": { label: "BIND's default (daemon)", help: "The daemon facility, which system services use." },
  kern: { label: "kern", help: "Kernel messages; not meant for programs." },
  user: { label: "user", help: "Generic user-level messages." },
  mail: { label: "mail", help: "The mail system." },
  daemon: { label: "daemon", help: "System services (BIND's default)." },
  auth: { label: "auth", help: "Security and authorization messages." },
  syslog: { label: "syslog", help: "Messages of the syslog daemon itself." },
  lpr: { label: "lpr", help: "The printing system." },
  news: { label: "news", help: "The network news system." },
  uucp: { label: "uucp", help: "The UUCP system." },
  cron: { label: "cron", help: "The clock daemon (cron)." },
  authpriv: { label: "authpriv", help: "Private security and authorization messages, kept readable by administrators only." },
  ftp: { label: "ftp", help: "The FTP daemon." },
  local0: local(0),
  local1: local(1),
  local2: local(2),
  local3: local(3),
  local4: local(4),
  local5: local(5),
  local6: local(6),
  local7: local(7),
};

/** BIND's logging categories (validate.go logCategories). */
export const LOG_CATEGORIES = [
  "default", "client", "cname", "config", "database", "delegation-only", "dispatch", "dnssec", "dnstap",
  "edns-disabled", "general", "lame-servers", "network", "notify", "nsid", "queries", "query-errors",
  "rate-limit", "resolver", "rpz", "rpz-passthru", "security", "serve-stale", "spill", "sslkeylog",
  "trust-anchor-telemetry", "unmatched", "update", "update-security", "xfer-in", "xfer-out", "zoneload",
] as const;

export const LOG_CATEGORY_TERMS: Record<(typeof LOG_CATEGORIES)[number], Term> = {
  default: { label: "default", help: "Every category without channels of its own goes where default goes." },
  client: { label: "client", help: "Processing of client requests." },
  cname: { label: "cname", help: "Name servers skipped because their name is a CNAME rather than an address record." },
  config: { label: "config", help: "Reading and checking the configuration." },
  database: { label: "database", help: "The databases named keeps zone and cache data in." },
  "delegation-only": { label: "delegation-only", help: "Answers turned into NXDOMAIN by a delegation-only zone (an obsolete feature)." },
  dispatch: { label: "dispatch", help: "Dispatching incoming packets to the parts of named that process them." },
  dnssec: { label: "dnssec", help: "DNSSEC and TSIG processing: validation, signing and key events." },
  dnstap: { label: "dnstap", help: "The dnstap traffic capture." },
  "edns-disabled": { label: "edns-disabled", help: "Queries sent as plain DNS after EDNS timed out against a server." },
  general: { label: "general", help: "Everything not classified into a category of its own." },
  "lame-servers": { label: "lame-servers", help: "Remote servers found misconfigured while resolving (lame delegations)." },
  network: { label: "network", help: "Network operations: the addresses named listens on and its sockets." },
  notify: { label: "notify", help: "NOTIFY messages sent and received." },
  nsid: { label: "nsid", help: "NSID (name server identifier) options received from other servers." },
  queries: { label: "queries", help: "Every query received (query logging): voluminous on a busy server." },
  "query-errors": { label: "query-errors", help: "Queries that ended in a failure, with the reason." },
  "rate-limit": { label: "rate-limit", help: "Response rate limiting starting, going on and ending for a stream of responses." },
  resolver: { label: "resolver", help: "Recursive resolution done for clients." },
  rpz: { label: "rpz", help: "Response policy zones: errors in them and the answers they rewrite." },
  "rpz-passthru": { label: "rpz-passthru", help: "Response policy zone PASSTHRU actions." },
  security: { label: "security", help: "Requests approved and denied by the access lists." },
  "serve-stale": { label: "serve-stale", help: "Stale cached answers served after resolution failed." },
  spill: { label: "spill", help: "Queries dropped or answered SERVFAIL because a fetch quota was exceeded." },
  sslkeylog: { label: "sslkeylog", help: "TLS session keys of encrypted DNS, for decrypting captures while debugging; keep it off otherwise." },
  "trust-anchor-telemetry": { label: "trust-anchor-telemetry", help: "Trust anchor telemetry queries received (RFC 8145)." },
  unmatched: { label: "unmatched", help: "Messages named could not classify, or that no view matched." },
  update: { label: "update", help: "Dynamic updates." },
  "update-security": { label: "update-security", help: "Dynamic updates approved and denied." },
  "xfer-in": { label: "xfer-in", help: "Zone transfers this server receives." },
  "xfer-out": { label: "xfer-out", help: "Zone transfers this server sends." },
  zoneload: { label: "zoneload", help: "Loading zones and creating the automatic empty zones." },
};

/** BIND's built-in channels: usable in a category without defining them. */
export const BUILTIN_CHANNELS = ["default_syslog", "default_debug", "default_stderr", "null"] as const;

export const BUILTIN_CHANNEL_TERMS: Record<(typeof BUILTIN_CHANNELS)[number], Term> = {
  default_syslog: { label: "default_syslog", help: "Built in: syslog, daemon facility, severity info." },
  default_debug: { label: "default_debug", help: "Built in: the file named.run in BIND's working directory, severity dynamic (only while debugging)." },
  default_stderr: { label: "default_stderr", help: "Built in: standard error, severity info." },
  null: { label: "null", help: "Built in: discards the category's messages." },
};

export const LOG_FIELD_TERMS: Record<"file" | "versions" | "size" | "print_time" | "print_category" | "print_severity" | "categories" | "none", Term> = {
  file: { label: "Path", help: "An absolute path; named may only write under /var/log/named/ (AppArmor)." },
  versions: { label: "Versions", help: "How many rolled files to keep (query.log.0, query.log.1, ...); empty = BIND keeps none and stops writing when the size is reached." },
  size: { label: "Size", help: 'The size that rolls the file: a number with k, m or g ("20m"), unlimited or default; empty = no limit.' },
  print_time: { label: "print-time", help: "Starts each message with the date and time." },
  print_category: { label: "print-category", help: "Adds the message's category." },
  print_severity: { label: "print-severity", help: "Adds the message's severity." },
  categories: { label: "Categories", help: "Which messages go to which channels; a category may go to several channels." },
  none: { label: "BIND's default logging", help: "Without channels and categories BIND logs category default to default_syslog and default_debug: the journal, info and above." },
};

export const reChannelName = /^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$/;
export const reLogPath = /^\/[A-Za-z0-9._/-]+$/;
export const reLogSize = /^([0-9]+[kKmMgG]?|unlimited|default)$/;

/** channelNameProblem says what is wrong with a channel name ("" = fine). */
export function channelNameProblem(name: string, others: readonly string[]): string {
  if (!reChannelName.test(name)) return "Channel names are letters, digits, hyphen and underscore.";
  if ((BUILTIN_CHANNELS as readonly string[]).includes(name)) return `"${name}" is one of BIND's built-in channels: use it without defining it.`;
  if (others.includes(name)) return `There is already a channel named "${name}".`;
  return "";
}

/* ---------- Statistics ---------- */

export const STATISTICS_TERMS: Record<"enabled" | "address" | "port" | "allow" | "exporter", Term> = {
  enabled: { label: "Statistics channel", help: "named serves its counters (queries, cache, zone transfers, memory) over HTTP as XML and JSON." },
  address: { label: "Address", help: "The address the channel listens on; 127.0.0.1 keeps it on this host." },
  port: { label: "Port", help: "The TCP port (8053 by convention)." },
  allow: { label: "Allowed clients", help: "The address match list allowed to read the statistics; empty = everyone who reaches the address." },
  exporter: { label: "bind exporter", help: "The Prometheus bind exporter reads this channel for the BIND dashboards; turned off, they go blank." },
};

/* ---------- Listeners ---------- */

export const LISTENER_FIELD_TERMS: Record<"address" | "port" | "role" | "node" | "service", Term> = {
  address: { label: "Address", help: "An IPv4 or IPv6 address of this host. listen-on and listen-on-v6 list exactly these; a family without any gets none." },
  port: { label: "Port", help: "UDP and TCP port; empty = 53." },
  role: { label: "Role", help: "What the address is for: authoritative answers, recursion, or both." },
  node: { label: "Node", help: "Where the listener lives in an HA pair: both nodes, node a or b only, a floating service address, or each node's own loopback. A standalone server takes both nodes and floating only." },
  service: { label: "Service", help: "The service /32 the address lives on (a network dummy announced into OSPF), e.g. dns-auth; empty for a host address." },
};

/** setListenerNode gives a listener its node in an HA pair ("" = both
 * nodes, which the plan omits). The node loopback takes no address and
 * no service: both are cleared. */
export function setListenerNode(l: Listener, node: ListenerNode | string): Listener {
  const { node: _n, ...rest } = l;
  void _n;
  if (node !== NODE_LOOPBACK) return node ? { ...rest, node } : rest;
  const { service: _s, ...bare } = rest;
  void _s;
  return { ...bare, address: "", node };
}

/* ---------- The HA pair's name servers ---------- */

export const NAME_SERVER_NODES = ["a", "b"] as const;

export const NAME_SERVER_TERMS: Record<"name" | "node", Term> = {
  name: { label: "Name", help: 'The name server\'s host name, fully qualified with the trailing dot ("ns1.example.net."). Inside a zone of the plan it gets an address record at its node\'s loopback.' },
  node: { label: "Node", help: "The node of the HA pair the name server runs on, a or b: its address is that node's loopback." },
};

export const NAME_SERVER_NODE_TERMS: Record<(typeof NAME_SERVER_NODES)[number], Term> = {
  a: { label: "Node a", help: "Runs on node a, at node a's loopback. The first node a name server is the primary (MNAME) in every zone's SOA." },
  b: { label: "Node b", help: "Runs on node b, at node b's loopback: the zones keep a name server that answers while node a is down." },
};

/** suggestNameServers are the recommended name servers of an HA pair:
 * ns1 on node a and ns2 on node b, in the plan's first primary zone that
 * is not a reverse zone (none without such a zone). */
export function suggestNameServers(p: Plan): NameServer[] {
  const z = (p.zones ?? []).find((z) => z.type === "primary" && z.name !== "." && !/(^|\.)arpa\.?$/i.test(z.name));
  if (!z) return [];
  const domain = z.name.replace(/\.$/, "").toLowerCase();
  return [
    { name: `ns1.${domain}.`, node: "a" },
    { name: `ns2.${domain}.`, node: "b" },
  ];
}

/** newNameServer is the row Add name server appends: on node b when node
 * a has one and node b none, else on node a. */
export function newNameServer(list: readonly NameServer[]): NameServer {
  const has = (n: string) => list.some((x) => x.node === n);
  return { name: "", node: has("a") && !has("b") ? "b" : "a" };
}

export interface HostAddress {
  address: string;
  link: string;
}

interface LinkLike {
  name: string;
  addresses?: readonly { cidr: string; scope?: string }[] | null;
}

/** hostAddresses are the addresses a listener can take, from the host's
 * links (GET /network): every address but IPv6 link-local ones (BIND
 * can't list a scoped address), once each, IPv4 first. */
export function hostAddresses(links: readonly LinkLike[] | undefined): HostAddress[] {
  const seen = new Set<string>();
  const out: HostAddress[] = [];
  for (const l of links ?? []) {
    for (const a of l.addresses ?? []) {
      const address = a.cidr.split("/")[0];
      if (!address || a.scope === "link" || /^fe80:/i.test(address) || seen.has(address)) continue;
      seen.add(address);
      out.push({ address, link: l.name });
    }
  }
  const v6 = (x: HostAddress) => (x.address.includes(":") ? 1 : 0);
  return out.sort((a, b) => v6(a) - v6(b));
}

/* ---------- TSIG keys ---------- */

export type TsigStatus = "in_draft" | "in_force" | "pending" | "unused" | "no_secret" | "added" | "removed";

export const TSIG_STATUS_TERMS: Record<TsigStatus, Term> = {
  in_draft: { label: "in the draft", help: "The saved draft declares the key: the next deployment writes it into keys.conf." },
  in_force: { label: "in force", help: "The deployed configuration has the key: BIND uses it now." },
  pending: { label: "new secret pending", help: "The secret changed after the last deployment: deploy to make BIND use it, and give peers the new secret." },
  unused: { label: "stored, unused", help: "The secret store holds this key's secret but no plan uses it: add it to the draft or delete it." },
  no_secret: { label: "no secret", help: "The plan names the key but no secret is stored: deployment fails until the key gets a new secret (Rotate)." },
  added: { label: "added, not saved", help: "This page added the key to the draft: save to keep it." },
  removed: { label: "removed, not saved", help: "This page took the key out of the draft: save to keep that; deploying then stops BIND using it." },
};

interface KeyInfoLike {
  in_draft: boolean;
  in_force: boolean;
  pending: boolean;
  secret_set: boolean;
}

/** tsigStatus lists a key's states: the stored key (GET /dns/tsig-keys)
 * and whether this page's working copy declares it. */
export function tsigStatus(info: KeyInfoLike | undefined, inWork: boolean): TsigStatus[] {
  const out: TsigStatus[] = [];
  const inDraft = !!info?.in_draft;
  if (info?.in_force) out.push("in_force");
  if (inWork && !inDraft) out.push("added");
  else if (!inWork && inDraft) out.push("removed");
  else if (inWork) out.push("in_draft");
  if (info?.pending) out.push("pending");
  if (info && !info.in_draft && !info.in_force && !inWork && info.secret_set) out.push("unused");
  if (!info?.secret_set) out.push("no_secret");
  return out;
}

export const reTsigName = /^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$/;

/** tsigNameProblem says what is wrong with a new key's name ("" = fine). */
export function tsigNameProblem(name: string, others: readonly string[]): string {
  if (!name) return "A key needs a name.";
  if (!reTsigName.test(name)) return "Lower-case letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit (63 at most).";
  if (others.includes(name)) return `There is already a key named "${name}".`;
  return "";
}

/** base64Problem checks an imported secret's form ("" = fine); the
 * server checks it again. */
export function base64Problem(s: string): string {
  const t = s.trim();
  if (!t) return "Paste the secret (base64), or generate one instead.";
  if (!/^[A-Za-z0-9+/]+={0,2}$/.test(t) || t.length % 4 !== 0) return "The secret is base64, as in a BIND key statement (secret \"...\").";
  return "";
}

/* ---------- ACLs ---------- */

export const BUILTIN_ACLS = ["any", "none", "localhost", "localnets"] as const;
export const reAclName = /^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$/;

/** aclNameProblem says what is wrong with an ACL name ("" = fine). */
export function aclNameProblem(name: string, others: readonly string[]): string {
  if (!reAclName.test(name)) return "ACL names are letters, digits, hyphen and underscore (63 at most), starting with a letter or digit.";
  if ((BUILTIN_ACLS as readonly string[]).includes(name)) return `"${name}" is one of BIND's built-in lists (any, none, localhost, localnets).`;
  if (others.includes(name)) return `There is already an ACL named "${name}".`;
  return "";
}

/** The address match lists of a plan, by field path. */
function addressLists(p: Plan): [string, string[] | undefined, (v: string[]) => void][] {
  const s = p.server;
  const out: [string, string[] | undefined, (v: string[]) => void][] = [
    ["server.recursion.allow_recursion", s.recursion.allow_recursion, (v) => (s.recursion.allow_recursion = v)],
    ["server.allow_query", s.allow_query, (v) => (s.allow_query = v)],
    ["server.allow_transfer", s.allow_transfer, (v) => (s.allow_transfer = v)],
    ["server.statistics.allow", s.statistics.allow, (v) => (s.statistics.allow = v)],
  ];
  (s.acls ?? []).forEach((a, i) => out.push([`server.acls[${i}].elements`, a.elements, (v) => (a.elements = v)]));
  (p.views ?? []).forEach((v, i) => {
    out.push([`views[${i}].match_clients`, v.match_clients, (x) => (v.match_clients = x)]);
    out.push([`views[${i}].match_destinations`, v.match_destinations, (x) => (v.match_destinations = x)]);
  });
  (p.zones ?? []).forEach((z, i) => {
    out.push([`zones[${i}].allow_query`, z.allow_query, (v) => (z.allow_query = v)]);
    out.push([`zones[${i}].allow_transfer`, z.allow_transfer, (v) => (z.allow_transfer = v)]);
    out.push([`zones[${i}].allow_update`, z.allow_update, (v) => (z.allow_update = v)]);
  });
  return out;
}

const elementBody = (el: string) => el.trim().replace(/^!\s*/, "");

/** The Extra option lists of a plan, by field path. */
function extraLists(p: Plan): [string, PlanOption[] | undefined][] {
  const out: [string, PlanOption[] | undefined][] = [
    ["server.extra", p.server.extra],
    ["server.statements", p.server.statements],
  ];
  (p.views ?? []).forEach((v, i) => out.push([`views[${i}].extra`, v.extra]));
  (p.zones ?? []).forEach((z, i) => out.push([`zones[${i}].extra`, z.extra]));
  return out;
}

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

export interface References {
  /** Elements of address match lists naming it (field paths). */
  lists: string[];
  /** Extra option values that mention the name (checked by hand). */
  extra: string[];
}

/** aclReferences finds where the plan uses an ACL. */
export function aclReferences(p: Plan, name: string): References {
  const lists: string[] = [];
  for (const [path, list] of addressLists(p)) {
    (list ?? []).forEach((el, i) => elementBody(el) === name && lists.push(`${path}[${i}]`));
  }
  const word = new RegExp(`(^|[\\s{;!])${escapeRe(name)}(?=[\\s;}]|$)`);
  const extra: string[] = [];
  for (const [path, opts] of extraLists(p)) {
    (opts ?? []).forEach((o, i) => word.test(o.value) && extra.push(`${path}[${i}].value`));
  }
  return { lists, extra };
}

/** renameAcl renames an ACL and the list elements naming it (a "!"
 * stays); returns how many elements changed. Changes p. */
export function renameAcl(p: Plan, from: string, to: string): number {
  let n = 0;
  for (const a of p.server.acls ?? []) if (a.name === from) a.name = to;
  for (const [, list, put] of addressLists(p)) {
    if (!list?.some((el) => elementBody(el) === from)) continue;
    put(
      list.map((el) => {
        if (elementBody(el) !== from) return el;
        n++;
        return el.trim().startsWith("!") ? `!${to}` : to;
      }),
    );
  }
  return n;
}

/* ---------- Views ---------- */

export const VIEW_TERMS: Record<"match_clients" | "match_destinations" | "order" | "zones" | "extra", Term> = {
  match_clients: { label: "match-clients", help: "The clients (source addresses or TSIG keys) the view answers; empty = any." },
  match_destinations: { label: "match-destinations", help: "The server addresses queries must arrive on for the view; empty = any." },
  order: { label: "Order", help: "BIND tries the views in this order: the first one whose match-clients and match-destinations both match answers the query." },
  zones: { label: "Zones", help: "Once the plan has any view, every zone names the views that serve it (zone Settings); without views a zone names none." },
  extra: { label: "Other options", help: "Every other BIND option a view takes (its own cache, rate limits, response policy and the like)." },
};

export const reViewName = /^[a-z0-9][a-z0-9-]{0,62}$/;

/** viewNameProblem says what is wrong with a view name ("" = fine). */
export function viewNameProblem(name: string, others: readonly string[]): string {
  if (!reViewName.test(name)) return "View names are lower-case letters, digits and hyphens (63 at most), starting with a letter or digit.";
  if (others.includes(name)) return `There is already a view named "${name}".`;
  return "";
}

/** viewReferences finds the zones and record sets naming a view. */
export function viewReferences(p: Plan, name: string): string[] {
  const out: string[] = [];
  (p.zones ?? []).forEach((z, i) => {
    (z.views ?? []).forEach((v, j) => v === name && out.push(`zones[${i}].views[${j}]`));
    (z.records ?? []).forEach((r, k) => (r.views ?? []).forEach((v, j) => v === name && out.push(`zones[${i}].records[${k}].views[${j}]`)));
  });
  return out;
}

/** renameView renames a view and every zone and record set naming it;
 * returns how many references changed. Changes p. */
export function renameView(p: Plan, from: string, to: string): number {
  let n = 0;
  for (const v of p.views ?? []) if (v.name === from) v.name = to;
  const swap = (list: string[] | undefined) =>
    list?.map((v) => {
      if (v !== from) return v;
      n++;
      return to;
    });
  for (const z of p.zones ?? []) {
    if (z.views) z.views = swap(z.views);
    for (const r of z.records ?? []) if (r.views) r.views = swap(r.views);
  }
  return n;
}

/** removeView removes a view and the zones' and record sets' references
 * to it. Returns the zones left without a view while others remain, and
 * the host-local sets left without one. Changes p. */
export function removeView(p: Plan, name: string): { zones: string[]; sets: string[] } {
  p.views = (p.views ?? []).filter((v) => v.name !== name);
  const left = p.views.length > 0;
  const zones: string[] = [];
  const sets: string[] = [];
  for (const z of p.zones ?? []) {
    if (z.views) {
      z.views = z.views.filter((v) => v !== name);
      if (!z.views.length) {
        delete z.views;
        if (left) zones.push(z.name);
      }
    }
    for (const r of z.records ?? []) {
      if (!r.views) continue;
      r.views = r.views.filter((v) => v !== name);
      if (!r.views.length) {
        delete r.views;
        if (r.scope === "host-local") sets.push(`${r.owner} ${r.type} in ${z.name}`);
      }
    }
  }
  return { zones, sets };
}

/** zonesWithoutViews are the zones a plan with views doesn't serve. */
export function zonesWithoutViews(p: Plan): string[] {
  if (!(p.views ?? []).length) return [];
  return (p.zones ?? []).filter((z) => !(z.views ?? []).length).map((z) => z.name);
}

/** serveEverywhere puts every zone of the plan in a view as well. */
export function serveEverywhere(p: Plan, view: string): number {
  let n = 0;
  for (const z of p.zones ?? []) {
    if ((z.views ?? []).includes(view)) continue;
    z.views = [...(z.views ?? []), view];
    n++;
  }
  return n;
}
