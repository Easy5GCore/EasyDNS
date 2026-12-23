// Run: npm --prefix web test. The High availability page's logic: tabs, the
// takeover answer, the picture, the pairing wizards' checks, confirmations,
// history filters, the pair deploy, and the coverage of every explanation
// (fields, states, alerts, rules, prerequisites, error codes and audit
// actions, read from the OpenAPI document and the Go sources).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import type { HAStatusLike } from "./ha.ts";
import { roleView } from "./ha.ts";
import {
  ACTION_TEXT,
  ALERT_HELP,
  EVENT_KIND_WORD,
  FILE_OWNER_HELP,
  HA_ERROR_HELP,
  PAIR_DEPLOY_HELP,
  PREREQ_TEXT,
  RENDER_STATE,
  RULE_HELP,
  STEP_DOWN_HELP,
  haErrorHelp,
  nameServerOf,
  pairDeployView,
  renderState,
  ruleHelp,
  syncNeeded,
  zoneLabel,
  LEAVE_PHRASE,
  leaveOutcome,
  unfinishedTakeOut,
  liveJoin,
  HA_FIELD_HELP,
  blockingCheck,
  countdown,
  eventTone,
  filterEvents,
  fieldHelp,
  neededWord,
  REASON_CODE,
  ZONE_COMPARE,
  reasonCode,
  zoneCompare,
  roleIdentities,
  fingerprintsMatch,
  settingsReview,
  forceReleasePhrase,
  formatCode,
  haTabs,
  holderTone,
  maintenanceReason,
  normCode,
  normFingerprint,
  offerStateText,
  pairFormErrors,
  peerAddressError,
  pairPicture,
  pairDiagramModel,
  pairNotices,
  replicationView,
  peerSilentNow,
  progressView,
  settingsFieldKeys,
  takeoverView,
  typedOK,
  validateHASearch,
  DISSOLVE_PHRASE,
  type PairForm,
} from "./hapage.ts";

const now = Date.parse("2026-01-02T03:04:05Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();

function status(over: Partial<HAStatusLike> = {}, peer: Partial<HAStatusLike["peer"]> = {}): HAStatusLike {
  return {
    node: "a",
    role: "active",
    term: 3,
    cost: 59997,
    data_term: 3,
    served_term: 3,
    maintenance: false,
    isolated: false,
    updated: ago(1),
    routing: {
      known: true,
      attached: true,
      upstream: "198.51.100.1",
      exclusive: true,
      peer_routed: true,
      peer_holds: false,
      own_cost: 59997,
      floating: ["203.0.113.10", "203.0.113.11"],
    },
    health: { ok: true },
    position: { mariadb: "0-1-120" },
    eligible: false,
    watchdog: { feeding: true, softdog: "armed" },
    peer: {
      node: "b",
      role: "standby",
      term: 3,
      data_term: 3,
      management: "198.51.100.11",
      seen_link: ago(1),
      seen_mgmt: ago(1),
      bad_mac: false,
      lost: false,
      attached: true,
      eligible: true,
      caught_up: true,
      identity_ok: true,
      position: { mariadb: "0-1-120" },
      health: { ok: true },
      ...peer,
    },
    last_transition: { from: "promoting", to: "active", at: ago(600), reason: "promoted" },
    ...over,
  };
}

test("a single node shows Overview, Pairing and History; a pair all five tabs", () => {
  assert.deepEqual(haTabs(false), ["overview", "pairing", "history"]);
  assert.deepEqual(haTabs(true), ["overview", "settings", "actions", "pairing", "history"]);
  assert.deepEqual(validateHASearch({ tab: "pairing" }), { tab: "pairing" });
  assert.deepEqual(validateHASearch({ tab: "nope" }), {});
});

test("takeover: a healthy pair can, and every reason it cannot is listed", () => {
  assert.equal(takeoverView(status(), now).ok, true);
  const t = takeoverView(status({}, { caught_up: false, attached: false }), now);
  assert.equal(t.ok, false);
  assert.ok(t.reasons.some((r) => r.includes("behind")));
  assert.ok(t.reasons.some((r) => r.includes("not attached")));
  const silent = takeoverView(status({}, { seen_link: ago(30), seen_mgmt: ago(40) }), now);
  assert.deepEqual(silent.reasons, ["the standby is not heard on either heartbeat path"]);
  const maint = takeoverView(status({ maintenance: true }), now);
  assert.ok(maint.reasons[0].startsWith("maintenance mode is on"));
  const standby = takeoverView(status({ role: "standby", eligible: false, not_eligible: "data term behind" }), now);
  assert.deepEqual(standby.reasons, ["data term behind"]);
  const fault = takeoverView(status({ role: "fault", eligible: false }), now);
  assert.ok(fault.reasons.includes("this node is in FAULT"));
  // Said once, when the eligibility already names the fault.
  const fault2 = takeoverView(status({ role: "fault", eligible: false, not_eligible: "the node is in FAULT" }), now);
  assert.deepEqual(fault2.reasons, ["the node is in FAULT"]);
});

test("the peer is silent when neither path was heard within 10 s", () => {
  assert.equal(peerSilentNow(status(), now), false);
  assert.equal(peerSilentNow(status({}, { seen_link: ago(95), seen_mgmt: ago(95) }), now), true);
  assert.equal(peerSilentNow(status({}, { seen_link: "0001-01-01T00:00:00Z", seen_mgmt: "0001-01-01T00:00:00Z" }), now), true);
  assert.equal(peerSilentNow(status({}, { seen_link: ago(95), seen_mgmt: ago(3) }), now), false);
});

test("the picture shows who announces the service addresses", () => {
  const p = pairPicture(status());
  assert.equal(p.holder, "self");
  assert.deepEqual(p.addresses, ["203.0.113.10", "203.0.113.11"]);
  assert.equal(p.peer.id, "b");
  const both = pairPicture(status({ routing: { ...status().routing, peer_holds: true, peer_cost: 59998 } }));
  assert.equal(both.holder, "both");
  assert.equal(holderTone(both.holder, false), "err");
  const none = pairPicture(status({ routing: { ...status().routing, own_cost: 0 } }));
  assert.equal(none.holder, "none");
  assert.equal(holderTone("none", true), "warn");
  const foreign = pairPicture(status({ routing: { ...status().routing, foreign: ["198.51.100.99"] } }));
  assert.equal(foreign.holder, "foreign");
  // A standby that reads no floating set falls back to its local addresses.
  const local = pairPicture(status({ routing: { ...status().routing, floating: undefined, local: ["203.0.113.10"] } }));
  assert.deepEqual(local.addresses, ["203.0.113.10"]);
});

test("join codes and fingerprints read as typed", () => {
  assert.equal(formatCode("ABCDEFGH12345678JKMN"), "ABCD-EFGH-1234-5678-JKMN");
  assert.equal(normCode("abcd-efgh-1234-5678-jkmn"), "ABCDEFGH12345678JKMN");
  assert.equal(normCode("ABCD EFGH IL0O 5678 JKMN"), "ABCDEFGH11005678JKMN");
  assert.equal(normCode("short"), "");
  assert.equal(normCode("ABCDEFGH12345678JKMU"), ""); // U is not Crockford
  const fp = "ab".repeat(32);
  assert.equal(normFingerprint(fp), Array(32).fill("AB").join(":"));
  assert.ok(fingerprintsMatch(fp, Array(32).fill("ab").join(":")));
  assert.ok(!fingerprintsMatch(fp, "cd".repeat(32)));
  assert.ok(!fingerprintsMatch("", ""));
  assert.equal(countdown(new Date(now + 65_000).toISOString(), now), "1:05");
  assert.equal(countdown(new Date(now - 1000).toISOString(), now), "expired");
});

const goodForm = (): PairForm => ({
  peer_address: "198.51.100.11",
  fingerprint: "AB".repeat(32),
  code: "ABCD-EFGH-1234-5678-JKMN",
  upstream_rid: "198.51.100.1",
  own: { management: "198.51.100.10", transit: "203.0.113.2", loopback: "203.0.113.30", link: "203.0.113.40" },
  peer: { management: "198.51.100.11", transit: "203.0.113.3", loopback: "203.0.113.31", link: "203.0.113.41" },
});

test("the joining node's address is an IPv4 address the node will probe", () => {
  assert.equal(peerAddressError(" 198.51.100.11 "), undefined);
  for (const [v, want] of [
    ["", /required/],
    ["198.51.100.11:8443", /port/],
    ["node-b.example.net", /IPv4/],
    ["https://198.51.100.11/", /IPv4/],
    ["0.0.0.0", /unspecified/],
    ["127.0.0.1", /loopback/],
    ["169.254.1.1", /link-local/],
    ["224.0.0.5", /multicast/],
    ["239.255.255.250", /multicast/],
    ["255.255.255.255", /broadcast/],
  ] as const) {
    assert.match(peerAddressError(v) ?? "", want, v);
  }
});

test("the Make a pair form checks every field before sending", () => {
  assert.deepEqual(pairFormErrors(goodForm(), "pair"), {});
  const f = goodForm();
  f.peer.link = f.own.link;
  f.own.transit = "not-an-ip";
  f.fingerprint = "AB:CD";
  f.code = "x";
  f.peer_address = "https://198.51.100.11/";
  const e = pairFormErrors(f, "pair");
  assert.match(e["peer.link"], /Also used for own.link/);
  assert.equal(e["own.transit"], "An IPv4 address.");
  assert.ok(e.fingerprint && e.code && e.peer_address);
  const g = goodForm();
  g.upstream_rid = g.own.loopback;
  assert.ok(pairFormErrors(g, "pair").upstream_rid);
  // Replace asks no addresses: the pair keeps its own.
  const r = goodForm();
  r.own.link = "";
  r.upstream_rid = "";
  assert.deepEqual(pairFormErrors(r, "replace"), {});
});

test("a failed check blocks the pairing, a warning does not", () => {
  assert.equal(blockingCheck([{ name: "a", ok: true }, { name: "b", ok: false, warning: true }]), null);
  assert.equal(blockingCheck([{ name: "a", ok: false }])?.name, "a");
  assert.equal(blockingCheck(undefined), null);
});

test("progress sums the steps up", () => {
  const v = progressView({
    kind: "join",
    state: "running",
    steps: [
      { name: "one", state: "done" },
      { name: "two", state: "running" },
      { name: "three", state: "pending" },
    ],
  });
  assert.equal(v.done, 1);
  assert.equal(v.total, 3);
  assert.equal(v.pct, 33);
  assert.equal(v.current?.name, "two");
  assert.equal(progressView(null).total, 0);
  assert.equal(offerStateText("burnt").tone, "err");
});

test("typed confirmations", () => {
  assert.equal(forceReleasePhrase("a"), "release node a");
  assert.ok(typedOK("  Release Node A ", forceReleasePhrase("a")));
  assert.ok(!typedOK("release node b", forceReleasePhrase("a")));
  assert.ok(typedOK("dissolve the pair", DISSOLVE_PHRASE));
});

test("history filters by kind and text", () => {
  const ev = [
    { at: ago(1), kind: "role", level: "warning", title: "standby → promoting", detail: "peer lost" },
    { at: ago(2), kind: "alert", level: "critical", title: "no standby", key: "pair-degraded" },
    { at: ago(3), kind: "alert_cleared", level: "info", title: "cleared: pair-degraded", key: "pair-degraded" },
    { at: ago(4), kind: "action", level: "info", title: "ha.maintenance", actor: "pat", data: { on: true, reason: "upgrade" } },
  ];
  assert.equal(filterEvents(ev, "all", "").length, 4);
  assert.equal(filterEvents(ev, "alert", "").length, 2);
  assert.equal(filterEvents(ev, "role", "").length, 1);
  assert.equal(filterEvents(ev, "all", "PAT").length, 1);
  assert.equal(filterEvents(ev, "all", "degraded").length, 2);
  assert.equal(eventTone(ev[1]), "err");
  assert.equal(eventTone(ev[2]), "ok");
  assert.equal(maintenanceReason(ev), "upgrade");
  assert.equal(maintenanceReason([{ ...ev[3], data: { on: false, reason: "done" } }]), "");
});

test("every field the page shows is explained", () => {
  // A settings body as GET /ha/settings returns it.
  const body = {
    paired: true,
    node: {
      hostname: "core-a",
      paired: true,
      interfaces: [],
      self: { id: "a", hostname: "core-a", management: "", transit: "", loopback: "", link: "", wireguard_public_key: "" },
      peer: { id: "b", hostname: "core-b", management: "", transit: "", loopback: "", link: "", wireguard_public_key: "" },
      upstream_rid: "198.51.100.1",
      transit_bfd: false,
    },
    peer_reported: { known: true, upstream_rid: "198.51.100.1", transit_bfd: false },
    routing_bfd: { interface: "eth1", ospf: true, enabled: true, rx_ms: 300, tx_ms: 300, multiplier: 3, effective: false },
    heartbeat_paths: [{ id: "link" }, { id: "management" }],
    pair_link: { interface: "ha0", port: 51844, local: "", peer: "", carries: "" },
    timers: [],
    files: [],
    alert_delivery: { channels: [], where: [] },
  };
  const missing = settingsFieldKeys(body).filter((k) => !fieldHelp(k));
  assert.deepEqual(missing, []);
  // The pairing form.
  const form = goodForm();
  const formKeys = ["peer_address", "fingerprint", "code", "upstream_rid", ...["own", "peer"].flatMap((s) => Object.keys(form.own).map((k) => `${s}.${k}`))];
  assert.deepEqual(
    formKeys.filter((k) => !fieldHelp(k)),
    [],
  );
  // No explanation is a stub.
  for (const [k, v] of Object.entries(HA_FIELD_HELP)) assert.ok(v.length >= 20, `${k} is not explained`);
  // Every controller alert key has its explanation.
  for (const k of [
    "archive-failed", "data-behind", "floating-outside-active", "implausible-cost", "override-routing", "peer-cost", "reseed-archived", "sysrq",
    "bad-peer", "clock", "dr-not-upstream", "foreign-holder", "identity", "isolated", "maintenance-long", "own-cost", "pair-degraded",
    "peer-silent-routed", "reboot-loop", "term-high", "waiting-routers", "watchdog", "heartbeat-path", "replication",
  ])
    assert.ok(ALERT_HELP[k], `alert ${k} is not explained`);
});

test("settingsReview works from the reviewed snapshot: applied stays applied after the settings refresh", () => {
  const step = { name: "Set transit_bfd", state: "done" };
  const done = { kind: "transit-bfd", state: "done", steps: [step] };
  const dry = { kind: "transit-bfd", state: "done", dry_run: true, steps: [step] };
  const reviewed = [{ key: "transit_bfd" }];
  // Opened: the dry run is still running.
  assert.deepEqual(settingsReview(reviewed, {}, {}, true), { planFailed: false, applied: false, canApply: false });
  // Planned: Apply is offered.
  assert.deepEqual(settingsReview(reviewed, { transit_bfd: dry }, {}, false), { planFailed: false, applied: false, canApply: true });
  // Applied: the refreshed settings have no change left, but the snapshot still says applied, and Apply is gone.
  assert.deepEqual(settingsReview(reviewed, { transit_bfd: dry }, { transit_bfd: done }, false), { planFailed: false, applied: true, canApply: false });
  // A refused dry run blocks Apply.
  const refused = { kind: "upstream", state: "failed", steps: [{ name: "Check the router", state: "failed" }] };
  assert.deepEqual(settingsReview([{ key: "upstream" }], { upstream: refused }, {}, false), { planFailed: true, applied: false, canApply: false });
  assert.equal(settingsReview([{ key: "upstream" }], { upstream: new Error("503") }, {}, false).canApply, false);
  // A failed apply is not applied.
  assert.equal(settingsReview(reviewed, { transit_bfd: dry }, { transit_bfd: { ...done, state: "failed" } }, false).applied, false);
  // Nothing reviewed: nothing to apply.
  assert.deepEqual(settingsReview([], {}, {}, false), { planFailed: false, applied: false, canApply: false });
});

test("leaveOutcome: checked, left, needs force, refused", () => {
  const steps = [{ name: "Check this node and the peer", state: "done", notes: [] }];
  assert.equal(leaveOutcome({ progress: { kind: "leave", state: "done", dry_run: true, steps }, needs_force: false }).kind, "ready");
  assert.equal(leaveOutcome({ progress: { kind: "leave", state: "done", steps }, needs_force: false }).kind, "done");
  const f = leaveOutcome({
    progress: { kind: "leave", state: "failed", steps, error: "step 1 (Check this node and the peer): leaving needs --force: node a answers on neither path" },
    needs_force: true,
  });
  assert.deepEqual(f, { kind: "force", text: "node a answers on neither path" });
  const r = leaveOutcome({ progress: { kind: "leave", state: "failed", steps, error: "step 1 (Check this node and the peer): this node is active" }, needs_force: false });
  assert.deepEqual(r, { kind: "refused", text: "this node is active" });
  assert.equal(typedOK(" Leave the Pair ", LEAVE_PHRASE), true);
});

test("unfinishedTakeOut: the newest dissolve or leave whose marker stayed", () => {
  assert.equal(unfinishedTakeOut([{ kind: "leave", unfinished: true }, { kind: "dissolve" }]), "leave");
  assert.equal(unfinishedTakeOut([{ kind: "data" }, { kind: "dissolve", unfinished: true }]), "dissolve");
  assert.equal(unfinishedTakeOut([{ kind: "data", unfinished: true }, { kind: "leave" }]), "");
  assert.equal(unfinishedTakeOut([]), "");
  assert.equal(unfinishedTakeOut(null), "");
});

test("liveJoin: a finished join (the node left since) does not block a new code", () => {
  assert.equal(liveJoin({ state: "done" }), "");
  assert.equal(liveJoin({ state: "idle" }), "");
  assert.equal(liveJoin(null), "");
  assert.equal(liveJoin({ state: "running" }), "running");
  assert.equal(liveJoin({ state: "failed" }), "failed");
});

test("pairDiagramModel puts node a left and the addresses on the announcing node", () => {
  const m = pairDiagramModel(status());
  assert.equal(m.nodes[0].id, "a");
  assert.equal(m.nodes[0].self, true);
  assert.equal(m.nodes[0].holds, true);
  assert.equal(m.nodes[1].holds, false);
  assert.deepEqual(m.nodes[1].addresses, []);
  assert.equal(m.holderTone, "ok");
  assert.match(m.holderWords, /Node A/);
  // node b's own view: itself on the right
  const b = pairDiagramModel(status({ node: "b", role: "standby", routing: { ...status().routing, own_cost: 0, peer_holds: true, peer_cost: 59997 } }, { node: "a" }));
  assert.equal(b.nodes[0].id, "a");
  assert.equal(b.nodes[0].self, false);
  assert.equal(b.nodes[0].holds, true);
  assert.equal(b.nodes[1].self, true);
});

test("pairDiagramModel flags a double or missing announcement", () => {
  const both = pairDiagramModel(status({ routing: { ...status().routing, peer_holds: true, peer_cost: 59998 } }));
  assert.equal(both.holderTone, "err");
  assert.equal(both.nodes[0].holdsOk, false);
  const none = pairDiagramModel(status({ maintenance: true, routing: { ...status().routing, own_cost: 0, peer_holds: false } }));
  assert.equal(none.holderTone, "warn");
  assert.match(none.holderWords, /no node/);
  const foreign = pairDiagramModel(status({ routing: { ...status().routing, foreign: ["203.0.113.9"] } }));
  assert.match(foreign.holderWords, /203\.0\.113\.9/);
});

test("pairDiagramModel carries each node's /32, ha0 and management addresses by node id", () => {
  const ids = [
    { id: "a", loopback: "192.0.2.10", link: "10.99.0.1", management: "198.51.100.1" },
    { id: "b", loopback: "192.0.2.11", link: "10.99.0.2", management: "198.51.100.2" },
  ];
  const m = pairDiagramModel(status(), ids);
  assert.equal(m.nodes[0].loopback, "192.0.2.10");
  assert.equal(m.nodes[0].link, "10.99.0.1");
  assert.equal(m.nodes[0].management, "198.51.100.1");
  assert.equal(m.nodes[1].link, "10.99.0.2");
  // without identities the addresses are empty, never invented
  assert.equal(pairDiagramModel(status()).nodes[0].loopback, "");
});

test("pairNotices calls out failover, a lost peer, maintenance, ineligibility and isolation", () => {
  assert.deepEqual(pairNotices(status()), []);
  const f = pairNotices(status({ action: { kind: "promote", started: "", deadline: "", reason: "peer silent" } }));
  assert.equal(f[0].tone, "warn");
  assert.match(f[0].text, /Failover in progress: promote \(peer silent\)/);
  const lost = pairNotices(status({}, { lost: true }));
  assert.equal(lost[0].tone, "err");
  assert.match(lost[0].text, /Peer lost/);
  assert.match(pairNotices(status({ maintenance: true }))[0].text, /Maintenance/);
  const inel = pairNotices(status({ role: "standby", eligible: false, not_eligible: "data behind" }));
  assert.match(inel[0].text, /cannot take over: data behind/);
  assert.match(pairNotices(status({ isolated: true }))[0].text, /Isolated/);
  assert.equal(pairDiagramModel(status({ maintenance: true })).notices.length, 1);
});

test("replicationView is live while a heartbeat is fresh and unknown once the peer is silent", () => {
  const now = Date.parse("2026-01-01T00:10:00Z");
  const ago = (n: number) => new Date(now - n * 1000).toISOString();
  const live = replicationView(status({}, { seen_link: ago(1), seen_mgmt: ago(2), lost: false }), now);
  assert.equal(live.stale, false);
  assert.match(live.lines.join(" "), /in step|differ|no position/);
  // one path still heard: still live
  assert.equal(replicationView(status({}, { seen_link: ago(40), seen_mgmt: ago(2) }), now).stale, false);
  // both silent: unknown, with the last known state and its age
  const silent = replicationView(status({}, { seen_link: ago(40), seen_mgmt: ago(45) }), now);
  assert.equal(silent.stale, true);
  assert.match(silent.lines[1], /^last known: /);
  assert.match(silent.lines[silent.lines.length - 1], /heard 40 s ago/);
  // lost flag alone
  assert.equal(replicationView(status({}, { lost: true, seen_link: ago(1), seen_mgmt: ago(1) }), now).stale, true);
  assert.match(replicationView(status({}, { lost: true, seen_link: "", seen_mgmt: "" }), now).lines.at(-1) ?? "", /never heard/);
});

/* ------------------------------------------------------------ EasyDNS: name servers, pair deploy */

test("each node is its own name server: node a ns1, node b ns2", () => {
  assert.equal(nameServerOf("a"), "ns1");
  assert.equal(nameServerOf("b"), "ns2");
  assert.equal(nameServerOf(""), "");
  const m = pairDiagramModel(status({ node: "b", role: "standby" }, { node: "a", role: "active" }));
  assert.deepEqual(
    m.nodes.map((n) => [n.id, n.nameServer]),
    [
      ["a", "ns1"],
      ["b", "ns2"],
    ],
  );
});

const report = (over = {}) => ({
  id: "r1",
  state: "done",
  started: ago(30),
  finished: ago(28),
  version: 7,
  zones: [{ zone: "example.net", serial: 2026122201 }],
  lines: ["rendered 1 zone"],
  ...over,
});

test("pairDeployView: in step, rendering, behind, failed, degraded, nothing, no report, not reported", () => {
  assert.equal(pairDeployView(undefined).kind, "none");
  assert.equal(pairDeployView({ degraded: false, version: 0 }).kind, "nothing");
  assert.equal(pairDeployView({ degraded: false, version: 7 }).kind, "waiting");
  const ok = pairDeployView({ degraded: false, version: 7, standby: report() });
  assert.deepEqual([ok.kind, ok.tone], ["in_step", "ok"]);
  assert.match(ok.text, /serves version 7/);
  assert.equal(pairDeployView({ degraded: false, version: 7, standby: report({ state: "started" }) }).kind, "rendering");
  const behind = pairDeployView({ degraded: false, version: 8, standby: report() });
  assert.deepEqual([behind.kind, behind.tone], ["behind", "warn"]);
  const failed = pairDeployView({ degraded: false, version: 7, standby: report({ state: "failed", error: "named-checkconf refused" }) });
  assert.match(failed.text, /named-checkconf refused/);
  // The active node's degraded flag wins, with its reason and the version the standby serves.
  const deg = pairDeployView({ degraded: true, reason: "the standby did not answer", since: ago(60), version: 8, standby: report() });
  assert.deepEqual([deg.kind, deg.tone], ["degraded", "err"]);
  assert.equal(deg.text, "The standby does not serve DNS version 8 (it serves version 7): the standby did not answer");
  for (const k of ["degraded", "waiting", "behind", "failed"] as const) assert.ok(PAIR_DEPLOY_HELP[k]);
  assert.equal(syncNeeded({ degraded: true, version: 8, standby: report() }), true);
  assert.equal(syncNeeded({ degraded: false, version: 8, standby: report() }), true);
  assert.equal(syncNeeded({ degraded: false, version: 7, standby: report() }), false);
  assert.equal(syncNeeded({ degraded: false, version: 7, standby: report({ state: "started" }) }), false);
  assert.equal(syncNeeded(undefined), false);
  assert.equal(zoneLabel({ zone: "example.net", serial: 1 }), "example.net");
  assert.equal(zoneLabel({ zone: "example.net", view: "internal", serial: 1 }), "example.net (view internal)");
  assert.equal(renderState("done").tone, "ok");
  assert.equal(renderState("odd").word, "odd");
});

test("a reason naming a rule D1-D5 is explained", () => {
  assert.match(ruleHelp("D3 isolated: not attached for 30s while the peer is attached and healthy"), /^D3: Isolated/);
  assert.match(ruleHelp("D1 outranked: the peer is a routed holder at cost 59996, this node's is 59997"), /^D1: Outranked/);
  assert.equal(ruleHelp("peer lost on both paths"), "");
  assert.equal(ruleHelp(undefined), "");
});

/* ------------------------------------------------------------ coverage: every token is explained */

type Schema = { properties?: Record<string, { enum?: string[]; $ref?: string }>; required?: string[] };
const openapi = JSON.parse(readFileSync(new URL("../../../api/openapi.json", import.meta.url), "utf8")) as { components: { schemas: Record<string, Schema> } };
const schema = (name: string) => openapi.components.schemas[name];
const props = (name: string) => Object.keys(schema(name).properties ?? {}).filter((k) => k !== "$schema");
const enumOf = (name: string, field: string) => schema(name).properties?.[field]?.enum ?? [];

test("every field of the pair deploy and the prerequisites is explained", () => {
  for (const k of props("HAPairState")) assert.ok(fieldHelp(`pair.${k}`), `pair.${k} is not explained`);
  for (const k of props("HARenderStatus")) assert.ok(fieldHelp(`pair.standby.${k}`), `pair.standby.${k} is not explained`);
  for (const k of ["ready_to_pair", "ready_to_join", "checks", "version", "management", "ospf"]) assert.ok(props("HAPrerequisitesBody").includes(k), k);
  for (const k of ["ready_to_pair", "ready_to_join", "checks", "version", "management", "ospf"]) assert.ok(fieldHelp(`prereq.${k}`), `prereq.${k}`);
  assert.ok(props("HAPrerequisite").includes("needed_for") && fieldHelp("prereq.needed_for"), "prereq.needed_for");
  assert.equal(neededWord(["pair", "join"]), "both nodes");
  assert.equal(neededWord(["pair"]), "node a");
  assert.equal(neededWord(["join"]), "node b");
  for (const k of ["node.name_server", "node.floating", "node.secondaries"]) assert.ok(fieldHelp(k), k);
});

test("every state and kind the API can send is explained", () => {
  for (const v of enumOf("HARenderStatus", "state")) assert.ok(RENDER_STATE[v]?.help, `render state ${v}`);
  for (const v of enumOf("HAPrerequisite", "name")) assert.ok(PREREQ_TEXT[v]?.help, `prerequisite ${v}`);
  for (const v of enumOf("HAEvent", "kind")) assert.ok(EVENT_KIND_WORD[v], `event kind ${v}`);
  for (const v of enumOf("HAFile", "owner")) assert.ok(FILE_OWNER_HELP[v], `file owner ${v}`);
  for (const v of enumOf("HAHeartbeatPath", "id")) assert.ok(fieldHelp(`heartbeat.${v}`), `heartbeat path ${v}`);
  // Offer states, as GET /ha/pairing's description lists them.
  for (const v of ["waiting", "contacted", "accepted", "expired", "burnt"]) assert.notEqual(offerStateText(v).tone, "neutral", `offer state ${v}`);
  // Roles: each is worded and the role's explanation names it.
  for (const r of ["active", "standby", "promoting", "demoting", "fault"]) {
    assert.notEqual(roleView(r).word, "Unknown", r);
    assert.match(fieldHelp("status.role").toLowerCase(), new RegExp(r), `status.role explains ${r}`);
  }
  for (const r of ["D1", "D2", "D3", "D4", "D5"]) assert.ok(RULE_HELP[r], r);
  for (const k of ["release", "kill"]) assert.ok(STEP_DOWN_HELP[k], k);
  for (const t of ["term", "cost", "attached", "exclusive", "maintenance"]) assert.ok(Object.keys(HA_FIELD_HELP).some((k) => k.includes(t)), t);
});

/** The "ha.*" literals of the Go API: audit actions and error codes. */
function goHALiterals(): Set<string> {
  const dir = new URL("../../../internal/api/", import.meta.url);
  const out = new Set<string>();
  for (const f of readdirSync(dir)) {
    if (!f.endsWith(".go") || f.endsWith("_test.go") || !(f.startsWith("ha_") || f.startsWith("standby"))) continue;
    for (const m of readFileSync(new URL(f, dir), "utf8").matchAll(/"(ha\.[a-z_]+(?:\.[a-z_]+)*)"/g)) out.add(m[1]);
  }
  return out;
}

test("every HA error code and audit action of the API is explained", () => {
  const lits = goHALiterals();
  assert.ok(lits.has("ha.standby") && lits.has("ha.switchover"), "the Go sources were read");
  const permissions = new Set(["ha.read", "ha.write"]);
  const missing = [...lits].filter((k) => !permissions.has(k) && !ACTION_TEXT[k] && !HA_ERROR_HELP[k]);
  assert.deepEqual(missing, []);
  assert.match(haErrorHelp("ha.standby"), /active node/);
  assert.equal(haErrorHelp("nope"), "");
  for (const [k, v] of Object.entries(HA_ERROR_HELP)) assert.ok(v.length >= 20, `${k} is not explained`);
});

test("every reason code of a degraded pair is explained", () => {
  const codes = enumOf("HAPairState", "reason_code");
  assert.ok(codes.includes("serial_mismatch") && codes.includes(""), "the API's enum");
  for (const v of codes) assert.ok(REASON_CODE[v]?.help && REASON_CODE[v]?.word, `reason code ${JSON.stringify(v)}`);
  assert.equal(reasonCode("peer_lost").word, "Peer lost");
  assert.equal(reasonCode("other").word, "other");
  for (const [k, v] of Object.entries(ZONE_COMPARE)) assert.ok(v.help && v.word, `zone state ${k}`);
});

test("zoneCompare lines up the active node's and the standby's serials", () => {
  const p = {
    degraded: true,
    reason_code: "serial_mismatch",
    version: 7,
    zones: [
      { zone: "example.net", serial: 5 },
      { zone: "b.example.net", serial: 9 },
      { zone: "example.net", view: "internal", serial: 3 },
    ],
    standby: {
      id: "r1",
      state: "done",
      started: "2026-12-22T10:00:00Z",
      version: 7,
      lines: [],
      zones: [
        { zone: "example.net", serial: 5 },
        { zone: "b.example.net", serial: 8 },
        { zone: "old.example.net", serial: 1 },
      ],
    },
  };
  const rows = zoneCompare(p);
  const by = Object.fromEntries(rows.map((r) => [r.label, r]));
  assert.equal(by["example.net"].state, "same");
  assert.equal(by["b.example.net"].state, "differs");
  assert.equal(by["b.example.net"].active, 9);
  assert.equal(by["b.example.net"].standby, 8);
  assert.equal(by["example.net (view internal)"].state, "active_only");
  assert.equal(by["old.example.net"].state, "standby_only");
  assert.deepEqual(
    rows.map((r) => r.label),
    ["b.example.net", "example.net", "example.net (view internal)", "old.example.net"],
  );
  // No standby report: the active node's zones, serials unknown.
  assert.deepEqual(
    zoneCompare({ ...p, standby: null }).map((r) => r.state),
    ["no_report", "no_report", "no_report"],
  );
  assert.deepEqual(zoneCompare(null), []);
});

test("the standby page's name servers come from GET /ha/role", () => {
  for (const k of ["loopback", "link", "peer_loopback", "peer_link"]) assert.ok(props("HARoleInfo").includes(k), k);
  const ids = roleIdentities({ paired: true, node: "b", peer_management: "192.0.2.10", loopback: "203.0.113.12", link: "203.0.113.22", peer_loopback: "203.0.113.11", peer_link: "203.0.113.21" });
  assert.deepEqual(ids, [
    { id: "b", loopback: "203.0.113.12", link: "203.0.113.22" },
    { id: "a", loopback: "203.0.113.11", link: "203.0.113.21", management: "192.0.2.10" },
  ]);
  assert.equal(roleIdentities({ paired: false, node: "" }), undefined);
});
