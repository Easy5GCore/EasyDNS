// A page's sections (its second navbar), from the sidebar's definition (nav.json) so that this UI's SectionLayout and
// EasyManager's tree (GET /ui/nav children) list the same ids and labels. The first section is the page's default
// and has no ?tab= in its URL.

import { navSections } from './nav.ts'
import type { SectionItem } from './sectionnav.ts'

/** pageSections: the sections nav.json defines for the page at path, in order. */
export function pageSections<T extends string = string>(path: string): SectionItem<T>[] {
  for (const s of navSections) {
    for (const i of s.items) {
      if (i.path === path) return (i.sections ?? []).map((c) => ({ id: c.id as T, label: c.label }))
    }
  }
  return []
}

/** sectionPermissions: the permission some sections of the page need (id to permission). */
export function sectionPermissions(path: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const s of navSections) {
    for (const i of s.items) {
      if (i.path === path) for (const c of i.sections ?? []) if (c.permission) out[c.id] = c.permission
    }
  }
  return out
}

/** withSections: the page's sections with hidden/badge adjustments by id. */
export function withSections<T extends string>(path: string, adjust: Partial<Record<T, Partial<SectionItem<T>>>> = {}): SectionItem<T>[] {
  return pageSections<T>(path).map((s) => ({ ...s, ...(adjust[s.id] ?? {}) }))
}
