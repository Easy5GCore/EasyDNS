// The sidebar's definition: sections of pages, each with its icon, the
// permission that shows it and its scope. It lives in nav.json, which
// GET /api/v1/ui/nav serves too (internal/api/ui_nav.go), so EasyManager's
// navigation and this sidebar are one list. nav.test.ts fails when the
// sidebar, the router and this file disagree.

import navJson from './nav.json' with { type: 'json' }

export type NavScope = 'pair' | 'node'

export type NavDefItem = {
  path: string
  label: string
  icon: string
  permission?: string
  scope: NavScope
  /** Highlight only on this exact path (the Overview). */
  exact?: boolean
  /** The page's sections (its second navbar), the default first; EasyManager lists them as children of the page. */
  sections?: NavDefSection2[]
}

export type NavDefSection2 = { id: string; label: string; /** Permission that shows the section (absent: the page's). */ permission?: string }

export type NavDefSection = { id: string; title: string; items: NavDefItem[] }

export const navSections: NavDefSection[] = navJson.sections as NavDefSection[]

/** The lucide icon names the sidebar uses: every one needs an entry in AppShell's icon map. */
export function navIconNames(): string[] {
  const c = navJson.components
  const names = new Set<string>(navSections.flatMap((s) => s.items.map((i) => i.icon)))
  for (const g of c.groups) names.add(g.icon)
  names.add(c.otherGroup.icon)
  for (const i of Object.values(c.memberIcons)) names.add(i)
  return [...names].sort()
}

/** The Components section's definition (the entries come from the server). */
export const componentsDef = navJson.components

export const productName: string = navJson.product

/** The page title for a router path: the sidebar's label for it (the
 * longest path that prefixes it), else the product's name. */
export function titleFor(pathname: string): string {
  const items: { path: string; label: string }[] = [
    ...navSections.flatMap((s) => s.items),
    { path: '/profile', label: 'Profile' },
    { path: '/docs', label: 'Documentation' },
    { path: '/config', label: 'Components' },
  ]
  let best = ''
  let label = ''
  for (const i of items) {
    const hit = i.path === '/' ? pathname === '/' : pathname === i.path || pathname.startsWith(i.path + '/')
    if (hit && i.path.length > best.length) {
      best = i.path
      label = i.label
    }
  }
  return label ? `${label} · EasyDNS` : 'EasyDNS'
}
