/**
 * How the Components section of the sidebar is organised, as EasyIMS's and
 * EasyOpen5GS's lib/componentNav: the component list comes from the server
 * (the catalog of managed components); this only groups it into subgroups by
 * role.
 */

import { componentsDef } from "./nav.ts";

export type NavSub = { key: string; title: string; members: string[] };

/** Sidebar subgroups, in order, with their components in order (defined in
 * nav.json, which the navigation manifest serves too). A component no
 * subgroup lists shows in "Other" at the end. */
export const componentSubgroups: NavSub[] = componentsDef.groups.map((g) => ({ key: g.key, title: g.title, members: [...g.members] }));

export type NavEntry = { name: string; title: string };
export type NavGroupModel = { key: string; title: string; entries: NavEntry[] };

/** The sidebar's subgroups for the given components; empty subgroups are left
 * out. */
export function groupComponents(comps: { name: string; title: string }[]): NavGroupModel[] {
  const byName = new Map(comps.map((c) => [c.name, c]));
  const out: NavGroupModel[] = [];
  const known = new Set(componentSubgroups.flatMap((s) => s.members));
  const other = comps.map((c) => c.name).filter((n) => !known.has(n));
  for (const sub of [...componentSubgroups, { key: componentsDef.otherGroup.key, title: componentsDef.otherGroup.title, members: other }]) {
    const entries = sub.members.filter((n) => byName.has(n)).map((n) => ({ name: n, title: byName.get(n)!.title }));
    if (entries.length) out.push({ key: sub.key, title: sub.title, entries });
  }
  return out;
}
