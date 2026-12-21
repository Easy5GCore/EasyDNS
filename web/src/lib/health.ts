// The Health page's problem list: what needs a look on this host, from the
// managed units, the appliance's own links and the clock. Pure (tested in
// health.test.ts).
import { idleByDesign, type UnitState } from "./servicegroups.ts";

export interface Problem {
  /** What the problem is about: a unit name, "Database", "Agent", "Time". */
  where: string;
  text: string;
  tone: "warn" | "err";
  /** The unit, when the problem is a unit's. */
  unit?: string;
}

export interface HealthInput {
  units?: UnitState[];
  /** GET /system: db_ok and agent_error; undefined while unknown. */
  system?: { db_ok: boolean; agent_error?: string };
  /** GET /system/time's state; undefined while unknown. */
  time?: { chrony_active: boolean; synchronized: boolean };
}

/** problems lists what needs a look, errors first. */
export function problems(h: HealthInput): Problem[] {
  const out: Problem[] = [];
  if (h.system && !h.system.db_ok) out.push({ where: "Database", text: "MariaDB doesn't answer: sign-ins, jobs and history fail", tone: "err" });
  if (h.system?.agent_error) out.push({ where: "Agent", text: `the root agent doesn't answer: ${h.system.agent_error}`, tone: "err" });
  for (const u of h.units ?? []) {
    const name = u.name.replace(/\.service$/, "");
    if (u.active_state === "failed") out.push({ where: name, text: `failed${u.sub_state && u.sub_state !== "failed" ? ` (${u.sub_state})` : ""}`, tone: "err", unit: u.name });
    else if (u.load_state === "not-found") out.push({ where: name, text: "not installed", tone: "warn", unit: u.name });
    else if (u.active_state === "inactive" && !idleByDesign(u)) out.push({ where: name, text: "starts at boot but isn't running", tone: "warn", unit: u.name });
  }
  if (h.time && !h.time.chrony_active) out.push({ where: "Time", text: "chrony isn't running: the clock is not kept in step", tone: "warn" });
  else if (h.time && !h.time.synchronized) out.push({ where: "Time", text: "the clock isn't synchronised to any time source", tone: "warn" });
  return out.sort((a, b) => (a.tone === b.tone ? 0 : a.tone === "err" ? -1 : 1));
}

/** lastStarted is the running unit that started most recently. */
export function lastStarted<T extends { active_state: string; active_since?: string }>(units: T[]): T | undefined {
  let best: T | undefined;
  let bestT = -Infinity;
  for (const u of units) {
    if (u.active_state !== "active" || !u.active_since) continue;
    const t = new Date(u.active_since).getTime();
    if (Number.isFinite(t) && t > bestT) {
      best = u;
      bestT = t;
    }
  }
  return best;
}
