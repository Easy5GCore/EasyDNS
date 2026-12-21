// Run: npm --prefix web test. The Services page's role groups and the
// counts of the Overview and Health pages.
import { test } from "node:test";
import assert from "node:assert/strict";
import { groupServices, idleByDesign, serviceCounts, serviceGroup, unitTitle } from "./servicegroups.ts";

test("units fall into role groups", () => {
  assert.equal(serviceGroup("named.service", "dns"), "dns");
  assert.equal(serviceGroup("named.service", ""), "dns");
  assert.equal(serviceGroup("chrony.service", "host"), "platform");
  assert.equal(serviceGroup("prometheus-node-exporter.service", "host"), "platform");
  assert.equal(serviceGroup("frr.service", "host"), "platform");
  assert.equal(serviceGroup("prometheus-frr-exporter.service", "host"), "platform");
  assert.equal(serviceGroup("easydns-api.service", "management"), "management");
  assert.equal(serviceGroup("easydns-net-guard.service", ""), "management");
  assert.equal(serviceGroup("something.service", ""), "other");
});

test("groups come in page order, units by name", () => {
  const g = groupServices([
    { name: "prometheus.service", group: "host" },
    { name: "easydns-api.service", group: "management" },
    { name: "chrony.service", group: "host" },
    { name: "named.service", group: "dns" },
  ]);
  assert.deepEqual(
    g.map((x) => [x.group.key, x.units.map((u) => u.name)]),
    [
      ["dns", ["named.service"]],
      ["platform", ["chrony.service", "prometheus.service"]],
      ["management", ["easydns-api.service"]],
    ],
  );
});

test("units that share a component's title get their own", () => {
  assert.equal(unitTitle({ name: "prometheus.service", title: "Prometheus" }), "Prometheus");
  assert.equal(unitTitle({ name: "prometheus-node-exporter.service", title: "Prometheus" }), "Node exporter");
  assert.equal(unitTitle({ name: "prometheus-bind-exporter.service", title: "Prometheus" }), "BIND exporter");
  assert.equal(unitTitle({ name: "prometheus-frr-exporter.service", title: "FRR" }), "FRR exporter");
  assert.equal(unitTitle({ name: "frr.service", title: "FRR" }), "FRR (routing)");
  assert.equal(unitTitle({ name: "named.service", title: "DNS (BIND)" }), "DNS (BIND)");
  assert.equal(unitTitle({ name: "something.service" }), "something");
});

const unit = (name: string, active_state: string, unit_file_state = "enabled", n_restarts = 0) => ({
  name,
  active_state,
  load_state: "loaded",
  unit_file_state,
  n_restarts,
});

test("a disabled, stopped unit is idle by design; a stopped enabled one is not", () => {
  assert.equal(idleByDesign(unit("named.service", "inactive", "disabled")), true);
  assert.equal(idleByDesign(unit("easydns-net-guard.service", "inactive", "static")), true);
  assert.equal(idleByDesign(unit("chrony.service", "inactive")), false);
  assert.equal(idleByDesign(unit("chrony.service", "failed", "disabled")), false);
  assert.equal(idleByDesign({ ...unit("x.service", "inactive", "disabled"), load_state: "not-found" }), false);
});

test("counts leave idle units out and name the failed and stopped ones", () => {
  const c = serviceCounts([
    unit("named.service", "inactive", "disabled"),
    unit("chrony.service", "active", "enabled", 2),
    unit("frr.service", "failed", "enabled", 5),
    unit("grafana-server.service", "inactive"),
    unit("easydns-api.service", "active"),
    { ...unit("gone.service", "inactive", ""), load_state: "not-found" },
  ]);
  assert.deepEqual(c, {
    units: 6,
    expected: 4,
    running: 2,
    failed: ["frr"],
    stopped: ["grafana-server"],
    restarts: 7,
  });
});
