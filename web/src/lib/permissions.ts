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

/** The permission each DNS page needs (the sidebar hides the others). */
export const DNS_PAGE_PERMS: Record<string, string> = {
  "/zones": DNS_READ,
  "/server": DNS_READ,
  "/dnssec": DNS_READ,
  "/deployments": DNS_READ,
  "/lookup": DNS_READ,
  "/dns-setup": DNS_READ,
};

/** pagePermission is what a DNS page (or a page below one, /zones/x)
 * needs; "" for pages outside DNS. */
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
