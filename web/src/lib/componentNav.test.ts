// Run: npm --prefix web test. The sidebar's component subgroups.
import { test } from "node:test";
import assert from "node:assert/strict";
import { groupComponents } from "./componentNav.ts";

const names = ["grafana", "dns", "chrony", "prometheus", "newthing"];
const comps = names.map((n) => ({ name: n, title: n === "dns" ? "DNS (BIND)" : n }));

test("places every component exactly once", () => {
  const all = groupComponents(comps).flatMap((g) => g.entries.map((e) => e.name));
  assert.deepEqual([...all].sort(), [...names].sort());
});

test("orders groups and members, unknown components last in Other", () => {
  assert.deepEqual(
    groupComponents(comps).map((g) => [g.key, g.entries.map((e) => e.name)]),
    [
      ["dns", ["dns"]],
      ["platform", ["chrony", "prometheus", "grafana"]],
      ["other", ["newthing"]],
    ],
  );
  assert.equal(groupComponents(comps)[0].entries[0].title, "DNS (BIND)");
});

test("skips empty groups", () => {
  assert.deepEqual(groupComponents([{ name: "newthing", title: "x" }]).map((g) => g.key), ["other"]);
  assert.deepEqual(groupComponents([]), []);
});
