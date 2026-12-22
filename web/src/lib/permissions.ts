// The permissions the web interface checks before it shows a DNS page or a
// control. The server enforces them on every operation (internal/auth);
// these only hide what a user can't do. Pure (tested in
// permissions.test.ts).

/** Read the DNS plan, its status, history, TSIG key names and lookups. */
export const DNS_READ = "dns.read";
/** Edit the DNS draft and the TSIG keys. */
export const DNS_WRITE = "dns.write";
/** Deploy the saved draft and roll back to an earlier version. */
export const DNS_DEPLOY = "dns.deploy";

export const DNS_PERMISSIONS = [DNS_READ, DNS_WRITE, DNS_DEPLOY] as const;

/** See the paired appliances and the telecom records, conflicts and held
 * changes they bring. */
export const SOURCES_READ = "sources.read";
/** Pair and unpair appliances, sync them now, rotate their link tokens and
 * set their deploy policy. */
export const SOURCES_WRITE = "sources.write";

export const SOURCES_PERMISSIONS = [SOURCES_READ, SOURCES_WRITE] as const;

/** See the High availability page: the pair, its settings, history and
 * pairing state. */
export const HA_READ = "ha.read";
/** Act on the pair: switchover, maintenance, re-seed, bring the standby up
 * to date, settings, pairing, dissolve, leave. */
export const HA_WRITE = "ha.write";

export const HA_PERMISSIONS = [HA_READ, HA_WRITE] as const;

/** What a user may do with DNS. */
export interface DnsAccess {
  /** See the DNS pages. */
  read: boolean;
  /** Change the draft (zones, records, server settings, TSIG keys). */
  write: boolean;
  /** Deploy the saved draft and roll back. */
  deploy: boolean;
}

/** dnsAccess reads a user's permissions. Writing or deploying without
 * dns.read is nothing: every DNS page needs to read the plan first. */
export function dnsAccess(perms: readonly string[] | null | undefined): DnsAccess {
  const has = (p: string) => !!perms?.includes(p);
  const read = has(DNS_READ);
  return { read, write: read && has(DNS_WRITE), deploy: read && has(DNS_DEPLOY) };
}

/** What a user may do with the paired appliances. */
export interface SourcesAccess {
  /** See Integrations and Telecom DNS. */
  read: boolean;
  /** Pair, unpair, sync, rotate tokens, set the policy. */
  write: boolean;
}

/** sourcesAccess reads a user's permissions; writing without reading is
 * nothing (every action starts from the list). */
export function sourcesAccess(perms: readonly string[] | null | undefined): SourcesAccess {
  const read = !!perms?.includes(SOURCES_READ);
  return { read, write: read && !!perms?.includes(SOURCES_WRITE) };
}

/** Why a control of the appliances is off: "" when the user may use it. */
export function sourcesBlocked(a: SourcesAccess): string {
  if (!a.read) return "Needs the sources.read permission.";
  if (!a.write) return "Read-only: pairing and changing appliances needs the sources.write permission.";
  return "";
}

/** The permission each DNS and integration page needs (the sidebar hides
 * the others). */
export const DNS_PAGE_PERMS: Record<string, string> = {
  "/telecom": SOURCES_READ,
  "/integrations": SOURCES_READ,
  "/zones": DNS_READ,
  "/server": DNS_READ,
  "/dnssec": DNS_READ,
  "/deployments": DNS_READ,
  "/lookup": DNS_READ,
  "/dns-setup": DNS_READ,
};

/** pagePermission is what a DNS or integration page (or a page below
 * one, /zones/x) needs; "" for the other pages. */
export function pagePermission(path: string): string {
  for (const [p, perm] of Object.entries(DNS_PAGE_PERMS)) {
    if (path === p || path.startsWith(p + "/")) return perm;
  }
  return "";
}

/** Why an edit control is off: "" when the user may edit. */
export function editBlocked(a: DnsAccess): string {
  if (!a.read) return "Needs the dns.read permission.";
  if (!a.write) return "Read-only: changing DNS needs the dns.write permission.";
  return "";
}

/** Why the deploy control is off: "" when the user may deploy. */
export function deployBlocked(a: DnsAccess): string {
  if (!a.read) return "Needs the dns.read permission.";
  if (!a.deploy) return "Deploying needs the dns.deploy permission.";
  return "";
}
