// Run: npm --prefix web test. The High availability page's wording and rules.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ageText,
  ageTitle,
  healthText,
  heartbeatTone,
  positionText,
  replicationText,
  roleView,
  switchoverBlock,
  switchoverWarning,
  routingText,
  holdersText,
  floatingCostText,
  watchdogText,
  alertTone,
  transitionText,
  type HAStatusLike,
} from "./ha.ts";

const now = Date.parse("2026-01-02T03:04:05Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();
const ZERO = "0001-01-01T00:00:00Z";

test("ages read in the largest sensible unit, never for a zero time", () => {
  assert.equal(ageText(ago(2), now), "2 s ago");
  assert.equal(ageText(ago(180), now), "3 min ago");
  assert.equal(ageText(ago(7300), now), "2 h ago");
  assert.equal(ageText(ago(3 * 86400), now), "3 d ago");
  assert.equal(ageText(ZERO, now), "never");
  assert.equal(ageText(undefined, now), "never");
});

test("heartbeat paths: fine, late, down", () => {
  assert.equal(heartbeatTone(ago(1), now), "ok");
  assert.equal(heartbeatTone(ago(5), now), "warn");
  assert.equal(heartbeatTone(ago(30), now), "err");
  assert.equal(heartbeatTone(ZERO, now), "err");
});

test("roles", () => {
  assert.deepEqual(roleView("active"), { word: "Active", tone: "ok" });
  assert.equal(roleView("fault").tone, "err");
  assert.equal(roleView("unknown").word, "Unknown");
});

test("health names the failing units", () => {
  // States in title case, parts apart with "; " (never " · ").
  assert.equal(healthText({ ok: true }), "Healthy");
  assert.equal(healthText({ ok: false, failing: ["named"], detail: "named does not answer on 192.0.2.53" }), "Failing: named; named does not answer on 192.0.2.53");
  assert.equal(healthText({ ok: false }), "Not Healthy");
});

test("positions and replication", () => {
  // EasyDNS replicates MariaDB only: the module's MongoDB field is ignored.
  assert.equal(positionText({ mariadb: "0-1-42", mongo: ZERO }), "MariaDB: 0-1-42");
  // The module's MongoDB fields never show (EasyDNS has no MongoDB).
  const withMongo = { mariadb: "0-1-42", mongo: "7300000000000000", mongo_inc: 3, mongo_term: 4 } as unknown as Parameters<typeof positionText>[0];
  assert.doesNotMatch(positionText(withMongo) + replicationText(withMongo, withMongo), /mongo/i);
  assert.equal(positionText({ mariadb: "", mongo: ZERO }), "—");
  const a = { mariadb: "0-1-42", mongo: ZERO };
  assert.equal(replicationText(a, a), "MariaDB: In Step");
  assert.equal(replicationText(a, { mariadb: "0-1-40" }), "MariaDB: Positions Differ");
  assert.equal(replicationText(a, { mariadb: "", mongo: ZERO }), "No Position Yet");
});

function status(over: Partial<HAStatusLike> = {}, peer: Partial<HAStatusLike["peer"]> = {}): HAStatusLike {
  const pos = { mariadb: "", mongo: ZERO };
  return {
    node: "a",
    role: "active",
    term: 3,
    cost: 59997,
    data_term: 3,
    served_term: 3,
    maintenance: false,
    isolated: false,
    updated: ago(0),
    routing: { known: true, attached: true, upstream: "198.51.100.1", dr: "198.51.100.1", exclusive: true, peer_routed: true, peer_holds: false, own_cost: 59997 },
    health: { ok: true },
    position: pos,
    eligible: false,
    watchdog: { feeding: true, softdog: "armed" },
    peer: {
      node: "b",
      role: "standby",
      term: 3,
      data_term: 3,
      management: "192.0.2.11",
      seen_link: ago(1),
      seen_mgmt: ago(1),
      bad_mac: false,
      lost: false,
      attached: true,
      eligible: true,
      caught_up: true,
      identity_ok: true,
      position: pos,
      health: { ok: true },
      ...peer,
    },
    last_transition: { from: "", to: "", at: ZERO, reason: "" },
    ...over,
  };
}

test("Switch over is offered only from a healthy active with an eligible, attached standby, also in maintenance", () => {
  assert.equal(switchoverBlock(status()), null);
  assert.equal(switchoverBlock(status({ maintenance: true })), null);
  assert.match(switchoverBlock(status({ role: "standby" }))!, /active node/);
  assert.match(switchoverBlock(status({}, { role: "fault" }))!, /not a standby/);
  assert.match(switchoverBlock(status({}, { health: { ok: false } }))!, /not healthy/);
  assert.match(switchoverBlock(status({}, { attached: false }))!, /not attached/);
  assert.match(switchoverBlock(status({}, { eligible: false }))!, /not eligible/);
});

test("routing, holders, floating cost and watchdog read plainly, in title case", () => {
  const s = status();
  assert.deepEqual(routingText(s.routing), { text: "Attached to 198.51.100.1", tone: "ok" });
  assert.deepEqual(routingText({ ...s.routing, dr: "198.51.100.2" }), { text: "Attached to 198.51.100.1, DR 198.51.100.2 Is Not the Upstream Router", tone: "warn" });
  assert.match(routingText({ ...s.routing, attached: false }).text, /^Not Attached to the Upstream Router 198.51.100.1$/);
  assert.equal(routingText({ ...s.routing, known: false }).tone, "err");
  assert.deepEqual(holdersText(s), { text: "This Node (Cost 59997)", tone: "ok" });
  assert.equal(holdersText(status({ routing: { ...s.routing, own_cost: 0, peer_holds: true, peer_cost: 59996 } })).text, "The Peer (Cost 59996)");
  assert.equal(holdersText(status({ routing: { ...s.routing, peer_holds: true, peer_cost: 59996 } })).tone, "err");
  assert.match(holdersText(status({ routing: { ...s.routing, foreign: ["198.51.100.99"] } })).text, /Outside the Pair: 198.51.100.99/);
  assert.equal(holdersText(status({ routing: { ...s.routing, own_cost: 0 } })).text, "No Node");
  assert.equal(floatingCostText(59997), "59997");
  assert.equal(floatingCostText(65535), "Not Announcing");
  assert.equal(floatingCostText(undefined), "Not Announcing");
  assert.deepEqual(watchdogText({ feeding: true, softdog: "armed" }), { text: "Fed, Softdog: Armed", tone: "ok" });
  assert.equal(watchdogText({ feeding: true, softdog: "unavailable" }).tone, "warn");
  assert.match(watchdogText({ feeding: false, starved: "loop stalled", softdog: "armed" }).text, /^Not Fed: loop stalled \(Softdog: Armed\)$/);
  // No status text has a " · " in it.
  const all = [routingText({ ...s.routing, dr: "198.51.100.2" }).text, watchdogText({ feeding: true, softdog: "armed" }).text, healthText({ ok: false, failing: ["a"], detail: "b" })];
  for (const t of all) assert.doesNotMatch(t, / \u00b7 /);
  assert.equal(alertTone("critical"), "err");
  assert.equal(alertTone("warning"), "warn");
});

test("the confirmation says what happens", () => {
  assert.match(switchoverWarning(20), /about 20 s/);
  assert.match(switchoverWarning(), /own addresses \(ns1, ns2\)/);
});

test("last transition", () => {
  assert.equal(transitionText({ from: "", to: "", at: ZERO, reason: "" }, now), "None Since This Node Started");
  assert.equal(
    transitionText({ from: "standby", to: "active", at: ago(180), reason: "peer lost on both paths" }, now),
    "Standby → Active, 3 min Ago: Peer lost on both paths",
  );
  assert.equal(ageTitle(ago(2), now), "2 s Ago");
  assert.equal(ageTitle(ZERO, now), "Never");
});

import { standbyAddress } from "./ha.ts";

test("the active node's link keeps the port", () => {
  assert.equal(standbyAddress("192.0.2.11", ""), "https://192.0.2.11/");
  assert.equal(standbyAddress("192.0.2.11", "443"), "https://192.0.2.11/");
  assert.equal(standbyAddress("192.0.2.11", "8443"), "https://192.0.2.11:8443/");
  assert.equal(standbyAddress("", "443"), "");
});
