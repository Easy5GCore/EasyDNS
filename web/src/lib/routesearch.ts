// The URL search validators the router needs up front. They live here, not
// in the pages, so that the router can load every page lazily (the pages
// pull in Monaco and other large modules) and still check ?tab=, ?board= and
// the log filters synchronously.

/* ---------- Logs ---------- */

export const LOGS_SEARCH_KEYS = [
  'tab',
  'fn',
  'unit',
  'prio',
  'q',
  're',
  'ip',
  'range',
  'since',
  'until',
] as const
export type LogsSearch = Partial<Record<(typeof LOGS_SEARCH_KEYS)[number], string>>

/** validateLogsSearch keeps the log filter in the URL (shareable views). */
export function validateLogsSearch(s: Record<string, unknown>): LogsSearch {
  const out: LogsSearch = {}
  for (const k of LOGS_SEARCH_KEYS) {
    const v = s[k]
    if ((typeof v === 'string' && v !== '') || typeof v === 'number') {
      out[k] = String(v)
    }
  }
  return out
}

/* ---------- System ---------- */

export type SystemTab = 'host' | 'os' | 'tls' | 'diag' | 'backup' | 'about'
// "time" is the tab that moved to the Chrony page: old links go there.
export const SYSTEM_TABS: (SystemTab | 'time')[] = ['host', 'os', 'tls', 'diag', 'backup', 'about', 'time']

/** validateSystemSearch keeps a known tab (/system?tab=tls), so docs and other pages can link to it. */
export function validateSystemSearch(s: Record<string, unknown>): {
  tab?: SystemTab | 'time'
} {
  return typeof s.tab === 'string' && SYSTEM_TABS.includes(s.tab as SystemTab) ? { tab: s.tab as SystemTab } : {}
}

/* ---------- Dashboards ---------- */

/** validateDashboardsSearch keeps ?board=<uid>, so other pages can link to a dashboard (lib/dashboards.ts). */
export function validateDashboardsSearch(s: Record<string, unknown>): {
  board?: string
} {
  return typeof s.board === 'string' && /^[a-z0-9-]{1,40}$/.test(s.board) ? { board: s.board } : {}
}

/* ---------- DNS ---------- */

export const ZONE_TABS = ['records', 'settings', 'dnssec', 'history'] as const
export type ZoneTab = (typeof ZONE_TABS)[number]

/** validateZoneSearch keeps a zone page's tab (/zones/example.net?tab=settings). */
export function validateZoneSearch(s: Record<string, unknown>): { tab?: ZoneTab } {
  return typeof s.tab === 'string' && (ZONE_TABS as readonly string[]).includes(s.tab) ? { tab: s.tab as ZoneTab } : {}
}

export const SERVER_TABS = ['listeners', 'recursion', 'access', 'tsig', 'views', 'logging', 'options'] as const
export type ServerTab = (typeof SERVER_TABS)[number]

/** validateServerSearch keeps the DNS server page's tab (/server?tab=tsig). */
export function validateServerSearch(s: Record<string, unknown>): { tab?: ServerTab } {
  return typeof s.tab === 'string' && (SERVER_TABS as readonly string[]).includes(s.tab) ? { tab: s.tab as ServerTab } : {}
}

export const DEPLOYMENT_TABS = ['pending', 'review', 'deploy', 'status'] as const
export type DeploymentTab = (typeof DEPLOYMENT_TABS)[number]

/** validateDeploymentsSearch keeps the Deployments tab and the job a
 * deployment follows (/deployments?tab=deploy&job=42). */
export function validateDeploymentsSearch(s: Record<string, unknown>): { tab?: DeploymentTab; job?: number } {
  const out: { tab?: DeploymentTab; job?: number } = {}
  if (typeof s.tab === 'string' && (DEPLOYMENT_TABS as readonly string[]).includes(s.tab)) out.tab = s.tab as DeploymentTab
  const j = typeof s.job === 'number' ? s.job : typeof s.job === 'string' ? Number(s.job) : NaN
  if (Number.isInteger(j) && j > 0) out.job = j
  return out
}

/** validateLookupSearch keeps a lookup's question in the URL, so other
 * pages can link to it (/lookup?name=www.example.net&type=A). */
export function validateLookupSearch(s: Record<string, unknown>): { name?: string; type?: string; server?: string } {
  const out: { name?: string; type?: string; server?: string } = {}
  if (typeof s.name === 'string' && s.name.length <= 255) out.name = s.name
  if (typeof s.type === 'string' && /^[A-Z0-9]{1,10}$/.test(s.type)) out.type = s.type
  if (typeof s.server === 'string' && s.server.length <= 64) out.server = s.server
  return out
}

export const DNSSEC_TABS = ['policies', 'builtin', 'zones'] as const
export type DnssecTab = (typeof DNSSEC_TABS)[number]

/** validateDnssecSearch keeps the DNSSEC page's tab (/dnssec?tab=zones). */
export function validateDnssecSearch(s: Record<string, unknown>): { tab?: DnssecTab } {
  return typeof s.tab === 'string' && (DNSSEC_TABS as readonly string[]).includes(s.tab) ? { tab: s.tab as DnssecTab } : {}
}

export const USERS_TABS = ['users', 'roles', 'tokens'] as const
export type UsersTab = (typeof USERS_TABS)[number]

/** validateUsersSearch keeps the Users page's section (/users?tab=roles). */
export function validateUsersSearch(s: Record<string, unknown>): { tab?: UsersTab } {
  return typeof s.tab === 'string' && (USERS_TABS as readonly string[]).includes(s.tab) ? { tab: s.tab as UsersTab } : {}
}

/* ---------- Integrations ---------- */

export const TELECOM_TABS = ['records', 'conflicts', 'held', 'overrides'] as const
export type TelecomTab = (typeof TELECOM_TABS)[number]

/** validateTelecomSearch keeps the Telecom DNS page's tab (/telecom?tab=conflicts). */
export function validateTelecomSearch(s: Record<string, unknown>): { tab?: TelecomTab } {
  return typeof s.tab === 'string' && (TELECOM_TABS as readonly string[]).includes(s.tab) ? { tab: s.tab as TelecomTab } : {}
}

/** validateIntegrationsSearch keeps the appliance whose details are open
 * (/integrations?source=src_1a2b3c4d5e6f). */
export function validateIntegrationsSearch(s: Record<string, unknown>): { source?: string } {
  return typeof s.source === 'string' && /^[A-Za-z0-9_-]{1,64}$/.test(s.source) ? { source: s.source } : {}
}
