// Run: npm --prefix web test. The Health page's problem list.
import { test } from "node:test";
import assert from "node:assert/strict";
import { lastStarted, problems } from "./health.ts";

const unit = (name: string, active_state: string, unit_file_state = "enabled", extra: Record<string, unknown> = {}) => ({
  name,
  active_state,
  load_state: "loaded",
  unit_file_state,
  ...extra,
});

test("a healthy host has no problems", () => {
  assert.deepEqual(
    problems({
      units: [unit("chrony.service", "active"), unit("named.service", "inactive", "disabled")],
      system: { db_ok: true },
      time: { chrony_active: true, synchronized: true },
    }),
    [],
  );
  assert.deepEqual(problems({}), []);
});

test("errors come first: database, agent, failed units; then warnings", () => {
  const p = problems({
    units: [
      unit("grafana-server.service", "inactive"),
      unit("frr.service", "failed", "enabled", { sub_state: "failed" }),
      { ...unit("prometheus-bind-exporter.service", "inactive", ""), load_state: "not-found" },
    ],
    system: { db_ok: false, agent_error: "connection refused" },
    time: { chrony_active: true, synchronized: false },
  });
  assert.deepEqual(
    p.map((x) => [x.where, x.tone]),
    [
      ["Database", "err"],
      ["Agent", "err"],
      ["frr", "err"],
      ["grafana-server", "warn"],
      ["prometheus-bind-exporter", "warn"],
      ["Time", "warn"],
    ],
  );
  assert.equal(p[2].text, "failed");
  assert.equal(p[2].unit, "frr.service");
  assert.match(p[1].text, /connection refused/);
});

test("chrony off is one problem, not two", () => {
  const p = problems({ time: { chrony_active: false, synchronized: false } });
  assert.equal(p.length, 1);
  assert.match(p[0].text, /chrony isn't running/);
});

test("the last started unit is the youngest running one", () => {
  const u = lastStarted([
    { name: "a", active_state: "active", active_since: "2026-01-01T10:00:00Z" },
    { name: "b", active_state: "active", active_since: "2026-01-01T12:00:00Z" },
    { name: "c", active_state: "inactive", active_since: "2026-01-02T12:00:00Z" },
    { name: "d", active_state: "active", active_since: "" },
  ]);
  assert.equal(u?.name, "b");
  assert.equal(lastStarted([]), undefined);
});
