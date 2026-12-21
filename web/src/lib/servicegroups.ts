// The Services and Health pages' groups: by role (the DNS server, the
// platform it runs on, the appliance itself), and the counts the Overview and
// Health pages show. Pure (tested in servicegroups.test.ts).

export interface ServiceGroup {
  key: string
  title: string
  /** One line on what the group's units do. */
  description: string
}

export const SERVICE_GROUPS: ServiceGroup[] = [
  {
    key: 'dns',
    title: 'DNS',
    description:
      'BIND (named), the name server itself: it answers queries for the zones it holds and, when allowed, resolves other names for its clients. It stays stopped until a DNS configuration is deployed.',
  },
  {
    key: 'platform',
    title: 'Platform',
    description:
      'Host services the appliance relies on: Chrony keeps time, FRR routes, Prometheus and its exporters collect the metrics and Grafana shows them.',
  },
  {
    key: 'management',
    title: 'EasyDNS',
    description:
      'This appliance: the API and web interface, and the root agent that applies changes.',
  },
  { key: 'other', title: 'Other', description: 'Units EasyDNS manages that fit none of the groups above.' },
]

/** serviceGroup is a unit's group key, from its name and the API's group
 * (dns, host, management). */
export function serviceGroup(name: string, group?: string | null): string {
  if (group === 'dns' || /^(named|bind9)(\.service)?$/.test(name)) return 'dns'
  if (group === 'management' || name.startsWith('easydns-')) return 'management'
  if (group === 'host' || /^(chrony|chronyd|frr|grafana-server|prometheus.*)(\.service)?$/.test(name)) return 'platform'
  return 'other'
}

/** UNIT_TITLES name the units that share a component's title (the
 * Prometheus component runs Prometheus and two exporters) or have none
 * (FRR, the appliance's own units). */
const UNIT_TITLES: Record<string, string> = {
  'prometheus.service': 'Prometheus',
  'prometheus-node-exporter.service': 'Node exporter',
  'prometheus-bind-exporter.service': 'BIND exporter',
  'prometheus-frr-exporter.service': 'FRR exporter',
  'frr.service': 'FRR (routing)',
  'easydns-api.service': 'EasyDNS API',
  'easydns-agent.service': 'EasyDNS agent',
}

/** unitTitle is a unit's name as shown: its own title when several units
 * share a component (the exporters), else the component's title, else the
 * unit name without ".service". */
export function unitTitle(u: { name: string; title?: string | null }): string {
  return UNIT_TITLES[u.name] ?? (u.title || u.name.replace(/\.service$/, ''))
}

/** groupServices groups and orders units for the page: groups in
 * SERVICE_GROUPS order, units by name inside a group. */
export function groupServices<T extends { name: string; group?: string | null }>(units: T[]): { group: ServiceGroup; units: T[] }[] {
  const by = new Map<string, T[]>()
  for (const u of units) {
    const k = serviceGroup(u.name, u.group)
    by.set(k, [...(by.get(k) ?? []), u])
  }
  return SERVICE_GROUPS.filter((g) => by.has(g.key)).map((g) => ({
    group: g,
    units: [...by.get(g.key)!].sort((a, b) => a.name.localeCompare(b.name)),
  }))
}

/** Units that run only on demand: easydns-net-guard runs while a network
 * change waits for confirmation. */
const onDemandUnits = new Set(['easydns-net-guard.service'])

export interface UnitState {
  name: string
  active_state: string
  sub_state?: string
  load_state: string
  unit_file_state: string
  n_restarts?: number
}

/** idleByDesign: stopped and meant to be: not enabled at boot (BIND before
 * the first DNS deploy, an optional exporter that is switched off) or an
 * on-demand unit. The Overview, Health and Services pages count only the
 * other units. */
export function idleByDesign(s: UnitState) {
  if (s.load_state === 'not-found' || s.active_state !== 'inactive') return false
  return onDemandUnits.has(s.name) || (s.unit_file_state !== 'enabled' && s.unit_file_state !== 'enabled-runtime')
}

export interface ServiceCounts {
  /** Every unit reported. */
  units: number
  /** Units expected to run: installed and not idle by design. */
  expected: number
  running: number
  /** Unit names (without ".service") in the failed state. */
  failed: string[]
  /** Unit names that should run but are inactive. */
  stopped: string[]
  /** Automatic restarts systemd made, summed. */
  restarts: number
}

const short = (n: string) => n.replace(/\.service$/, '')

/** serviceCounts sums the units' states for the Overview and Health pages. */
export function serviceCounts(units: UnitState[]): ServiceCounts {
  const expected = units.filter((u) => u.load_state !== 'not-found' && !idleByDesign(u))
  return {
    units: units.length,
    expected: expected.length,
    running: expected.filter((u) => u.active_state === 'active').length,
    failed: units.filter((u) => u.active_state === 'failed').map((u) => short(u.name)),
    stopped: expected.filter((u) => u.active_state === 'inactive').map((u) => short(u.name)),
    restarts: units.reduce((a, u) => a + (u.n_restarts ?? 0), 0),
  }
}
