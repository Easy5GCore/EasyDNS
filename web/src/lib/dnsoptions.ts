// The catalog-driven BIND options editor's model: every option of a scope
// (the options block, a view, a zone, the top-level statements) from the
// BIND settings catalog (GET /config/catalog/bind), set or unset, as rows;
// the options the plan's structured fields own and the secret ones are
// listed but not editable here. Pure (tested in dnsoptions.test.ts); mirrors
// internal/dnsplan (validate.go: serverOwned, viewOwned, zoneOwned,
// statementsOwned, secretOptions, checkOptionValue) and
// internal/dnscatalog (which catalog keys a scope reads). The server stays
// the final word.
import type { Schemas } from "./api";
import type { PlanOption } from "./dnsplan.ts";
import type { Term } from "./dnsterms.ts";
import type { ServerTab } from "./routesearch.ts";

export type CatalogEntry = Schemas["Entry"];

/** Which BIND block the options belong to (catalog scope). */
export type OptionScope = "options" | "view" | "zone" | "top";

export const SCOPE_WORDS: Record<OptionScope, string> = {
  options: "server",
  view: "view",
  zone: "zone",
  top: "top-level",
};

/* ---------- Owned and secret options ---------- */

/** Where an option the plan's structured fields own is edited. */
export interface OwnedPlace {
  /** The section or field, in words ("Listeners"). */
  label: string;
  /** The page that edits it; none = this block's own fields above. */
  to?: "/server" | "/dnssec" | "/zones";
  tab?: ServerTab;
  /** EasyDNS sets it itself; nobody edits it. */
  fixed?: boolean;
}

const tab = (t: ServerTab, label: string): OwnedPlace => ({ label, to: "/server", tab: t });
const fixed = (label: string): OwnedPlace => ({ label, fixed: true });
const here = (label: string): OwnedPlace => ({ label });

/** The options-block options the structured fields set (serverOwned). */
export const SERVER_OWNED: Record<string, OwnedPlace> = {
  "listen-on": tab("listeners", "Listeners"),
  "listen-on-v6": tab("listeners", "Listeners"),
  "allow-recursion-on": tab("listeners", "the listener roles (Listeners)"),
  "allow-query-cache-on": tab("listeners", "the listener roles (Listeners)"),
  recursion: tab("recursion", "Recursion & forwarders"),
  "allow-recursion": tab("recursion", "Recursion & forwarders"),
  forwarders: tab("recursion", "Recursion & forwarders"),
  forward: tab("recursion", "Recursion & forwarders"),
  "dnssec-validation": tab("recursion", "Recursion & forwarders"),
  "allow-query": tab("recursion", "Recursion & forwarders"),
  "allow-transfer": tab("access", "Access (ACLs)"),
  notify: tab("access", "Access (ACLs)"),
  "also-notify": tab("access", "Access (ACLs)"),
  directory: fixed("EasyDNS (BIND's working directory)"),
  "key-directory": fixed("EasyDNS (the DNSSEC key directory)"),
};

/** A view's options its own fields set (viewOwned). */
export const VIEW_OWNED: Record<string, OwnedPlace> = {
  "match-clients": here("the view's match-clients above"),
  "match-destinations": here("the view's match-destinations above"),
  recursion: here("the view's recursion above"),
  "key-directory": fixed("EasyDNS (the DNSSEC key directory)"),
};

/** A zone's options its own fields set (zoneOwned). */
export const ZONE_OWNED: Record<string, OwnedPlace> = {
  type: here("the zone's type"),
  file: fixed("EasyDNS (the zone file)"),
  primaries: here("the zone's primaries (Settings)"),
  masters: here("the zone's primaries (Settings)"),
  forwarders: here("the zone's forwarders (Settings)"),
  forward: here("the zone's forward setting (Settings)"),
  "server-addresses": here("the zone's server addresses (Settings)"),
  "server-names": here("the zone's server names (Settings)"),
  "allow-query": here("the zone's allow-query (Settings)"),
  "allow-transfer": here("the zone's allow-transfer (Settings)"),
  "allow-update": here("the zone's allow-update (Settings)"),
  notify: here("the zone's notify (Settings)"),
  "also-notify": here("the zone's also-notify (Settings)"),
  "dnssec-policy": here("the zone's DNSSEC section"),
  "inline-signing": here("the zone's DNSSEC section"),
  "in-view": here("the zone's views (Settings)"),
  "key-directory": fixed("EasyDNS (the DNSSEC key directory)"),
};

/** The top-level statements the plan's structure renders (statementsOwned). */
export const STATEMENTS_OWNED: Record<string, OwnedPlace> = {
  acl: tab("access", "Access (ACLs)"),
  key: tab("tsig", "TSIG keys"),
  "dnssec-policy": { label: "the DNSSEC page", to: "/dnssec" },
  logging: tab("logging", "Logging"),
  options: tab("options", "the options block (All options)"),
  "statistics-channels": tab("logging", "Logging (statistics channel)"),
  view: tab("views", "Views"),
  zone: { label: "the Zones page", to: "/zones" },
  include: fixed("EasyDNS (the files it renders)"),
  masters: { label: "each zone's primaries (Zones)", to: "/zones" },
  primaries: { label: "each zone's primaries (Zones)", to: "/zones" },
};

export function ownedOf(scope: OptionScope): Record<string, OwnedPlace> {
  return { options: SERVER_OWNED, view: VIEW_OWNED, zone: ZONE_OWNED, top: STATEMENTS_OWNED }[scope];
}

/** Options holding secret material: never kept in the plan
 * (secretOptions; the catalog marks others secret too). */
export const SECRET_OPTIONS: ReadonlySet<string> = new Set(["cookie-secret", "secret"]);

/* ---------- Which catalog entries a scope lists ---------- */

/** Options-block options BIND takes only server-wide, never in a view;
 * a view's list leaves them out (they stay on the server's list). */
export const SERVER_ONLY: ReadonlySet<string> = new Set([
  "answer-cookie", "automatic-interface-scan", "avoid-v4-udp-ports", "avoid-v6-udp-ports", "bindkeys-file",
  "blackhole", "cookie-algorithm", "cookie-secret", "directory", "dnsrps-library", "dnstap-identity",
  "dnstap-output", "dnstap-version", "dump-file", "flush-zones-on-shutdown", "fstrm-set-buffer-hint",
  "fstrm-set-flush-timeout", "fstrm-set-input-queue-size", "fstrm-set-output-notify-threshold",
  "fstrm-set-output-queue-model", "fstrm-set-output-queue-size", "fstrm-set-reopen-interval", "geoip-directory",
  "heartbeat-interval", "hostname", "http-listener-clients", "http-port", "http-streams-per-connection",
  "https-port", "interface-interval", "keep-response-order", "listen-on", "listen-on-v6", "managed-keys-directory",
  "match-mapped-addresses", "max-rsa-exponent-size", "memstatistics", "memstatistics-file", "notify-rate",
  "pid-file", "port", "querylog", "recursing-file", "recursive-clients", "reuseport", "secroots-file",
  "serial-query-rate", "server-id", "session-keyalg", "session-keyfile", "session-keyname", "sig0checks-quota",
  "sig0checks-quota-exempt", "startup-notify-rate", "statistics-file", "tcp-advertised-timeout", "tcp-clients",
  "tcp-idle-timeout", "tcp-initial-timeout", "tcp-keepalive-timeout", "tcp-listen-queue", "tcp-receive-buffer",
  "tcp-send-buffer", "tkey-domain", "tkey-gssapi-credential", "tkey-gssapi-keytab", "tls-port", "transfers-in",
  "transfers-out", "transfers-per-ns", "udp-receive-buffer", "udp-send-buffer", "update-quota",
  "use-v4-udp-ports", "use-v6-udp-ports", "version",
]);

/** Options-block options BIND also takes in a zone statement that the
 * catalog's zone grammar (the primary zone's) doesn't list: the
 * transfer-in options of secondary, stub and mirror zones. */
export const ZONE_FROM_OPTIONS: readonly string[] = [
  "allow-notify", "allow-update-forwarding", "max-refresh-time", "max-retry-time", "max-transfer-idle-in",
  "max-transfer-time-in", "min-refresh-time", "min-retry-time", "min-transfer-rate-in", "multi-master",
  "request-expire", "request-ixfr", "transfer-source", "transfer-source-v6", "try-tcp-refresh",
];

const fromPrimaries = ["secondary", "stub", "mirror", "redirect"];

/** The zone types an option applies to; undefined = every type. */
export const ZONE_OPTION_TYPES: Record<string, readonly string[]> = {
  ...Object.fromEntries(ZONE_FROM_OPTIONS.map((n) => [n, fromPrimaries])),
  "allow-notify": ["secondary", "mirror"],
  "allow-update-forwarding": ["secondary"],
  "update-policy": ["primary"],
};

/** zoneTypeNote says which zone types an option is for when the zone's
 * type isn't one of them ("" = it applies). */
export function zoneTypeNote(name: string, zoneType: string | undefined): string {
  const types = ZONE_OPTION_TYPES[name];
  if (!types || !zoneType || types.includes(zoneType)) return "";
  return `For ${types.join(", ")} zones; this zone is ${zoneType}.`;
}

/** The catalog keys an option of a scope is looked up under, in order
 * (internal/dnscatalog Option). */
export function catalogKeys(scope: OptionScope, name: string): string[] {
  if (!name || /[.:# ]/.test(name)) return [];
  switch (scope) {
    case "options":
    case "view":
      return [`bind:options.${name}`];
    case "zone":
      return [`bind:zone.${name}`, `bind:options.${name}`];
    case "top":
      return [`bind:${name}`];
  }
}

export type CatalogIndex = ReadonlyMap<string, CatalogEntry>;

export function catalogIndex(entries: readonly CatalogEntry[]): CatalogIndex {
  return new Map(entries.map((e) => [e.key, e]));
}

/** entryFor is the catalog's entry of an option in a scope. */
export function entryFor(scope: OptionScope, name: string, idx: CatalogIndex): CatalogEntry | undefined {
  for (const k of catalogKeys(scope, name)) {
    const e = idx.get(k);
    if (e) return e;
  }
  return undefined;
}

const reTop = /^bind:[a-z0-9-]+$/;

/** scopeEntries are the catalog entries a scope lists, by name. */
export function scopeEntries(scope: OptionScope, entries: readonly CatalogEntry[]): CatalogEntry[] {
  let out: CatalogEntry[];
  switch (scope) {
    case "options":
      out = entries.filter((e) => e.key.startsWith("bind:options."));
      break;
    case "view":
      out = entries.filter((e) => e.key.startsWith("bind:options.") && !SERVER_ONLY.has(e.name));
      break;
    case "zone": {
      const zone = entries.filter((e) => e.key.startsWith("bind:zone."));
      const names = new Set(zone.map((e) => e.name));
      const extra = entries.filter(
        (e) => e.key.startsWith("bind:options.") && ZONE_FROM_OPTIONS.includes(e.name) && !names.has(e.name),
      );
      out = [...zone, ...extra];
      break;
    }
    case "top":
      out = entries.filter((e) => reTop.test(e.key));
      break;
  }
  return out.sort((a, b) => a.name.localeCompare(b.name));
}

/* ---------- Rows ---------- */

export type RowKind = "set" | "unset" | "owned" | "secret";

export interface OptionRow {
  /** Stable key: "set:<index>" for a set option, "<catalog key>" for an
   * unset one, "more:<catalog key>" for another instance of a multi option. */
  id: string;
  kind: RowKind;
  name: string;
  entry?: CatalogEntry;
  /** Set rows: the position in the list and the value. */
  index?: number;
  value?: string;
  /** Where an owned option is edited (owned rows, and a set row that
   * names an owned option, which the plan refuses). */
  owned?: OwnedPlace;
  /** A set row naming a secret option (refused by the plan). */
  secret?: boolean;
  /** A set row whose name BIND has no option of in this scope. */
  unknown?: boolean;
  /** An unset row that adds one more instance of a multi option. */
  another?: boolean;
  group: string;
}

/** groupTitle names an entry's group without the "Options: " prefix. */
export function groupTitle(entry: CatalogEntry | undefined): string {
  if (!entry) return "Not in BIND's catalog";
  const g = (entry.group ?? "").replace(/^Options: /, "");
  if (!g || g === "Options") return "General";
  return g;
}

/** optionRows are every option of a scope: the list's options in plan
 * order, then the catalog's unset ones (owned and secret ones listed as
 * such). A multi option that is set gets one more row to add another. */
export function optionRows(
  scope: OptionScope,
  list: readonly PlanOption[] | undefined,
  entries: readonly CatalogEntry[],
  idx: CatalogIndex = catalogIndex(entries),
): OptionRow[] {
  const owned = ownedOf(scope);
  const rows: OptionRow[] = [];
  const setNames = new Set<string>();
  (list ?? []).forEach((o, i) => {
    const entry = entryFor(scope, o.name, idx);
    setNames.add(o.name);
    const row: OptionRow = { id: `set:${i}`, kind: "set", name: o.name, entry, index: i, value: o.value, group: groupTitle(entry) };
    if (owned[o.name]) row.owned = owned[o.name];
    if (SECRET_OPTIONS.has(o.name) || entry?.secret) row.secret = true;
    if (!entry) row.unknown = true;
    rows.push(row);
  });
  for (const e of scopeEntries(scope, entries)) {
    const base = { name: e.name, entry: e, group: groupTitle(e) };
    if (owned[e.name]) {
      if (!setNames.has(e.name)) rows.push({ ...base, id: e.key, kind: "owned", owned: owned[e.name] });
      continue;
    }
    if (SECRET_OPTIONS.has(e.name) || e.secret) {
      if (!setNames.has(e.name)) rows.push({ ...base, id: e.key, kind: "secret" });
      continue;
    }
    if (!setNames.has(e.name)) rows.push({ ...base, id: e.key, kind: "unset" });
    else if (e.multi) rows.push({ ...base, id: `more:${e.key}`, kind: "unset", another: true });
  }
  return rows;
}

/** listFromRows is the list the set rows stand for (plan order). */
export function listFromRows(rows: readonly OptionRow[]): PlanOption[] {
  return rows
    .filter((r) => r.kind === "set")
    .sort((a, b) => a.index! - b.index!)
    .map((r) => ({ name: r.name, value: r.value ?? "" }));
}

export interface OptionGroup {
  title: string;
  rows: OptionRow[];
  /** Set rows in the group. */
  set: number;
}

const lastGroups = ["Deprecated", "Not in BIND's catalog"];

/** groupRows puts rows under their group: groups by title (deprecated
 * and unknown options last); set rows first in plan order, then the
 * others by name. */
export function groupRows(rows: readonly OptionRow[]): OptionGroup[] {
  const m = new Map<string, OptionRow[]>();
  for (const r of rows) {
    const g = m.get(r.group);
    if (g) g.push(r);
    else m.set(r.group, [r]);
  }
  const rank = (t: string) => lastGroups.indexOf(t) + 1;
  return [...m.entries()]
    .map(([title, rs]) => ({
      title,
      rows: [...rs].sort((a, b) => {
        const sa = a.kind === "set" ? 0 : 1;
        const sb = b.kind === "set" ? 0 : 1;
        if (sa !== sb) return sa - sb;
        if (sa === 0) return a.index! - b.index!;
        return a.name.localeCompare(b.name) || Number(!!a.another) - Number(!!b.another);
      }),
      set: rs.filter((r) => r.kind === "set").length,
    }))
    .sort((a, b) => rank(a.title) - rank(b.title) || a.title.localeCompare(b.title));
}

export type RowFilter = "all" | "set" | "unset" | "changed";

/** isDefault: a set row whose value is the catalog's default. */
export function isDefault(r: OptionRow): boolean {
  return r.kind === "set" && !!r.entry?.default && (r.value ?? "").trim() === r.entry.default;
}

/** filterRows keeps the rows a search and filter match. */
export function filterRows(rows: readonly OptionRow[], q: string, filter: RowFilter): OptionRow[] {
  const ql = q.trim().toLowerCase();
  return rows.filter((r) => {
    if (filter === "set" && r.kind !== "set") return false;
    if (filter === "unset" && r.kind === "set") return false;
    if (filter === "changed" && (r.kind !== "set" || isDefault(r))) return false;
    if (!ql) return true;
    return [r.name, r.value, r.entry?.description, r.group].some((s) => !!s && s.toLowerCase().includes(ql));
  });
}

/* ---------- Changes ---------- */

/** setValue changes the value of the option at index. */
export function setValue(list: readonly PlanOption[] | undefined, index: number, value: string): PlanOption[] {
  return (list ?? []).map((o, i) => (i === index ? { ...o, value } : o));
}

/** addOption adds an option after the last one of the same name (a
 * multi option's instances stay together), else at the end. */
export function addOption(list: readonly PlanOption[] | undefined, name: string, value: string): PlanOption[] {
  const l = [...(list ?? [])];
  let at = -1;
  l.forEach((o, i) => o.name === name && (at = i));
  const o = { name, value };
  if (at < 0) l.push(o);
  else l.splice(at + 1, 0, o);
  return l;
}

/** removeAt removes the option at index. */
export function removeAt(list: readonly PlanOption[] | undefined, index: number): PlanOption[] {
  return (list ?? []).filter((_, i) => i !== index);
}

/* ---------- Values ---------- */

export type ControlKind = "enum" | "int" | "text";

export interface Control {
  kind: ControlKind;
  values?: string[];
  min?: number;
  max?: number;
}

/** parseRange reads a catalog range ("0-65535"). */
export function parseRange(r: string | undefined): { min: number; max: number } | undefined {
  const m = /^\s*(-?\d+)\s*-\s*(-?\d+)\s*$/.exec(r ?? "");
  return m ? { min: Number(m[1]), max: Number(m[2]) } : undefined;
}

/** splitEnum: the catalog's enum values are single words (a grammar it
 * couldn't split has spaces or parentheses: then the value is typed). */
function splitEnum(e: CatalogEntry | undefined): string[] | undefined {
  const v = e?.values ?? [];
  if (e?.type !== "enum" || !v.length || v.some((x) => /[ ()]/.test(x))) return undefined;
  return v;
}

/** controlOf picks the control for an option's value. */
export function controlOf(e: CatalogEntry | undefined): Control {
  const values = splitEnum(e);
  if (values) return { kind: "enum", values };
  if (e?.type === "int") return { kind: "int", ...parseRange(e.range) };
  return { kind: "text" };
}

/** exampleValue is the value part of the catalog's example or syntax
 * ("server 192.0.2.1 { keys "x"; };" → "192.0.2.1 { keys "x"; }"). */
export function exampleValue(e: CatalogEntry | undefined): string {
  const ex = (e?.example ?? "").split("\n")[0].trim();
  if (!ex) return "";
  let v = e && ex.startsWith(e.name + " ") ? ex.slice(e.name.length + 1) : ex;
  v = v.replace(/;\s*$/, "").trim();
  return v;
}

/** defaultText is what BIND uses when the option is unset ("" = the
 * catalog doesn't say). */
export function defaultText(e: CatalogEntry | undefined): string {
  return e?.default_text || e?.default || "";
}

/** placeholderOf is an unset value box's hint: the default, else an
 * example of the syntax. */
export function placeholderOf(e: CatalogEntry | undefined): string {
  const d = defaultText(e);
  if (d) return `default: ${d}`;
  const ex = exampleValue(e);
  return ex ? `e.g. ${ex}` : "value in BIND syntax";
}

/** lexProblem makes sure a value stays inside its statement (lexCheck):
 * quotes close, braces balance, ";" only inside braces, no comments, no
 * control characters. "" when fine. */
export function lexProblem(v: string): string {
  let depth = 0;
  let inQ = false;
  for (let i = 0; i < v.length; i++) {
    const ch = v[i];
    const code = v.charCodeAt(i);
    if ((code < 0x20 && ch !== "\t" && ch !== "\n") || code === 0x7f) return "control characters are not allowed";
    if (inQ) {
      if (ch === "\\") i++;
      else if (ch === '"') inQ = false;
      else if (ch === "\n") return "a quoted string spans lines";
      continue;
    }
    switch (ch) {
      case '"':
        inQ = true;
        break;
      case "{":
        depth++;
        break;
      case "}":
        depth--;
        if (depth < 0) return 'a "}" closes nothing';
        break;
      case ";":
        if (depth === 0) return '";" ends the statement: only use it inside { }';
        break;
      case "#":
        return "comments are not allowed";
      case "/":
        if (v[i + 1] === "/" || v[i + 1] === "*") return "comments are not allowed";
        break;
    }
  }
  if (inQ) return "a quoted string is not closed";
  if (depth !== 0) return 'a "{" is not closed';
  return "";
}

/** valueProblem checks a value against its catalog type
 * (checkOptionValue). "" when fine. */
export function valueProblem(v: string, e: CatalogEntry | undefined): string {
  if (v.trim() === "") return e?.type === "flag" ? "" : "a value is needed";
  const lex = lexProblem(v);
  if (lex) return lex;
  const t = v.trim();
  if (e?.type === "int") {
    if (!/^-?\d+$/.test(t)) return `"${t}" is not a whole number`;
    const r = parseRange(e.range);
    const n = Number(t);
    if (r && (n < r.min || n > r.max)) return `${n} is outside ${e.range}`;
  }
  if (e?.type === "enum") {
    const values = splitEnum(e);
    if (values && !values.includes(t)) return `the value is one of ${values.join(", ")}`;
  }
  return "";
}

/** ownedText says where an owned option is set. */
export function ownedText(name: string, p: OwnedPlace): string {
  return p.fixed ? `${name} is set by ${p.label}.` : `${name} is set through ${p.label}.`;
}

/* ---------- Words ---------- */

/** The words the editor shows beside an option, explained. */
export const OPTION_TERMS: Record<"set" | "unset" | "default" | "multi" | "another" | "owned" | "fixed" | "secret" | "unknown", Term> = {
  set: { label: "set", help: "The draft sets this option; deployment writes it into the block." },
  unset: { label: "not set", help: "The draft leaves this option out: BIND uses its default." },
  default: { label: "default", help: "The value is BIND's default: leaving the option out does the same." },
  multi: { label: "repeatable", help: "BIND takes this option more than once (one per name or address)." },
  another: { label: "add another", help: "Adds one more instance of an option BIND takes more than once." },
  owned: { label: "set elsewhere", help: "A structured field of the plan writes this option: edit it there, so the GUI and the file agree." },
  fixed: { label: "set by EasyDNS", help: "EasyDNS writes this option itself (paths it manages); it can't be changed." },
  secret: { label: "secret", help: "Holds secret material, which the DNS plan never keeps; BIND makes its own when it is unset." },
  unknown: { label: "not in BIND's catalog", help: "BIND has no option of this name here: deployment refuses it. Remove it." },
};
