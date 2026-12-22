// Run: npm --prefix web test. The integration's words are all explained
// (owner rule: every token in the app has an explanation), read from the
// API schema, the Go constants and the telecom golden data; and its pure
// logic.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import {
  CONFLICT_TERMS,
  HELD_REASON_TERMS,
  LINK_SCOPE_TERMS,
  NODE_ROLE_TERMS,
  NODE_TERMS,
  PIN_STATE_TERMS,
  nodeRoleTerm,
  pinStateTerm,
  LINK_STATE_TERMS,
  PURPOSE_TERMS,
  RULE_TERMS,
  SET_STATUS_TERMS,
  SOURCE_KIND_TERMS,
  SOURCE_POLICY_TERMS,
  SOURCE_STATE_TERMS,
  TELECOM_DEPLOY_TERMS,
  TELECOM_TERMS,
  WAITING_TERMS,
  approveBlocked,
  changeSummary,
  describeIntegrationChange,
  generatedZoneTerm,
  keepOptions,
  linkStateTerm,
  parsePairingLink,
  policyChangeNote,
  purposeTerm,
  resolveBlocked,
  revisionLine,
  ruleTerm,
  scopeTerm,
  setName,
  sourceNames,
  splitLinks,
  telecomCounts,
  type ConflictView,
  type TelecomView,
} from "./telecom.ts";
import { MISC_TERMS, ORIGIN_TERMS } from "./dnsterms.ts";

const root = new URL("../../../", import.meta.url);
const read = (p: string) => readFileSync(new URL(p, root), "utf8");

/** enumOf reads a string union of the generated API schema. */
function enumOf(type: string, field: string): string[] {
  const s = read("web/src/api/schema.d.ts");
  const start = s.indexOf(`\n        ${type}: {`);
  assert.ok(start >= 0, `schema type ${type}`);
  const end = s.indexOf("\n        };", start);
  const m = new RegExp(`\\n\\s+${field}\\??: ([^;]+);`).exec(s.slice(start, end));
  assert.ok(m, `${type}.${field}`);
  return [...m[1].matchAll(/"([^"]*)"/g)].map((x) => x[1]);
}

/** goConsts reads the string constants of a Go file whose names start with prefix. */
function goConsts(file: string, prefix: string): string[] {
  return [...read(file).matchAll(new RegExp(`\\n\\s+${prefix}[A-Za-z]*\\s*=\\s*"([^"]+)"`, "g"))].map((x) => x[1]);
}

/** jsonValues collects every value of a key in the telecom golden data. */
function jsonValues(key: string): string[] {
  const dir = new URL("internal/telecom/testdata/", root);
  const out = new Set<string>();
  for (const f of readdirSync(dir).filter((f) => f.endsWith(".json"))) {
    for (const m of readFileSync(new URL(f, dir), "utf8").matchAll(new RegExp(`"${key}":\\s*"([^"]+)"`, "g"))) out.add(m[1]);
  }
  return [...out];
}

const explained = (db: Record<string, { label: string; help: string }>, tokens: string[], what: string) => {
  assert.ok(tokens.length > 0, `${what}: no tokens read`);
  for (const t of tokens) {
    assert.ok(db[t]?.label?.trim(), `${what} "${t}" has no label`);
    assert.ok((db[t]?.help ?? "").trim().length >= 10, `${what} "${t}" has no explanation`);
  }
};

test("every state, policy, reason and status the API sends is explained", () => {
  explained(SOURCE_STATE_TERMS, enumOf("SourceView", "state"), "appliance state");
  explained(SOURCE_POLICY_TERMS, enumOf("SourceView", "policy"), "policy");
  explained(SOURCE_POLICY_TERMS, enumOf("SourceRecords", "policy"), "policy");
  explained(SOURCE_KIND_TERMS, enumOf("SourceView", "kind"), "appliance kind");
  explained(HELD_REASON_TERMS, enumOf("HeldChange", "reason"), "held reason");
  explained(HELD_REASON_TERMS, enumOf("SourceView", "held_reason").filter(Boolean), "held reason");
  explained(WAITING_TERMS, enumOf("TelecomWaiting", "reason"), "waiting reason");
  explained(SET_STATUS_TERMS, enumOf("RecordSet", "status"), "set status");
  explained(TELECOM_DEPLOY_TERMS, enumOf("TelecomDeploy", "status"), "telecom deployment status");
  explained(MISC_TERMS, enumOf("SideView", "scope"), "scope");
  explained(MISC_TERMS, enumOf("RecordSet", "scope"), "scope");
  // Each table lists exactly the API's values: none left over.
  assert.deepEqual(Object.keys(SOURCE_STATE_TERMS).sort(), enumOf("SourceView", "state").sort());
  assert.deepEqual(Object.keys(WAITING_TERMS).sort(), enumOf("TelecomWaiting", "reason").sort());
  assert.deepEqual(Object.keys(SET_STATUS_TERMS).sort(), enumOf("RecordSet", "status").sort());
});

test("every Go constant the pages show is explained", () => {
  explained(SOURCE_STATE_TERMS, goConsts("internal/sources/store.go", "State"), "appliance state");
  explained(SOURCE_POLICY_TERMS, goConsts("internal/sources/store.go", "Policy"), "policy");
  explained(SET_STATUS_TERMS, goConsts("internal/sources/telecom.go", "Set"), "set status");
  explained(RULE_TERMS, goConsts("internal/telecom/generate.go", "Rule"), "rule");
  // The appliance's link states (EasyOpen5GS: linked, unlinked).
  explained(LINK_STATE_TERMS, ["linked", "unlinked"], "link state");
  // The scopes the appliance grants (the API's example lists them).
  const sv = read("web/src/api/schema.d.ts");
  const scopes = /scopes: string\[\];/.test(sv) ? ["link.peer", "dns.read"] : [];
  explained(LINK_SCOPE_TERMS, scopes, "link scope");
  assert.ok(scopeTerm("link.future").help.length > 10);
});

test("every rule and zone purpose of the appliances' manifests is explained", () => {
  const rules = ["nf.address", "nf.ran-binding", "nf.metrics", "mme.gummei", "amf.guami", "epc.apn", "epc.gw-alias", "ims.delegation", "epdg.name", "local.record", "zone.ns", "zone.child"];
  explained(RULE_TERMS, rules, "rule");
  // Every rule the golden manifests and plans carry (zone: a zone's own origin).
  explained(RULE_TERMS, jsonValues("rule"), "rule (golden data)");
  const purposes = ["core-5gc", "core-epc", "plmn-parent", "plmn-pub-parent", "local"];
  explained(PURPOSE_TERMS, purposes, "zone purpose");
  // Every purpose the Go side words (zoneReason in merge.go).
  const merge = read("internal/telecom/merge.go");
  const fn = merge.slice(merge.indexOf("func zoneReason"), merge.indexOf("func mergeViews"));
  explained(PURPOSE_TERMS, [...fn.matchAll(/case "([^"]+)"/g)].map((m) => m[1]), "zone purpose (merge.go)");
  // Unknown words still get an explanation.
  assert.ok(ruleTerm("nf.future").help.length > 10);
  assert.equal(ruleTerm("zone.ns").label, "zone.ns");
  assert.ok(purposeTerm("ut").help.length > 10);
  assert.equal(purposeTerm("core-5gc").label, "5GC zone");
  assert.equal(linkStateTerm("pending").label, "pending");
  assert.equal(linkStateTerm("").label, "unknown");
});

test("the other words the pages show are explained", () => {
  for (const [k, t] of Object.entries({ ...CONFLICT_TERMS, ...TELECOM_TERMS })) {
    assert.ok(t.label && t.help.length >= 10, k);
  }
  for (const k of ["generated", "admin", "imported"] as const) assert.ok(ORIGIN_TERMS[k]);
  assert.match(generatedZoneTerm("The core's 5GC zone").help, /^The core's 5GC zone: a zone/);
  assert.match(generatedZoneTerm().help, /^A zone a paired appliance brings/);
});

test("pairing links are read as the API reads them", () => {
  const now = new Date("2026-12-17T08:00:00Z");
  const good = "eo5glink://core.example.net:8443?v=1&code=K7QF-9MZD&pin=sha256:3q2-7wQ9uYdM0kW1Z1o1n7b6q6m1e9cX0kq2b3b4d5c&exp=2026-12-17T08:15:00Z&kind=easydns";
  const p = parsePairingLink(`  ${good} `, now);
  assert.equal(p.problem, "");
  assert.equal(p.host, "core.example.net:8443");
  assert.equal(p.exp, "2026-12-17T08:15:00Z");
  assert.equal(p.expired, false);
  assert.equal(parsePairingLink(good, new Date("2026-12-17T09:00:00Z")).expired, true);
  assert.match(parsePairingLink("", now).problem, /eo5glink:\/\//);
  assert.match(parsePairingLink("https://core.example.net", now).problem, /eo5glink:\/\//);
  assert.match(parsePairingLink(good.replace("kind=easydns", "kind=easyims"), now).problem, /EasyIMS/);
  assert.match(parsePairingLink(good.replace("&kind=easydns", ""), now).problem, /EasyIMS/);
  assert.match(parsePairingLink(good.replace("kind=easydns", "kind=other"), now).problem, /for other, not EasyDNS/);
  assert.match(parsePairingLink(good.replace("code=K7QF-9MZD", "code="), now).problem, /code is missing/);
  assert.match(parsePairingLink(good.replace(/pin=[^&]+/, "pin=x"), now).problem, /pin is missing/);
  assert.match(parsePairingLink(good.replace("v=1", "v=2"), now).problem, /version 2/);
  assert.match(parsePairingLink(good.replace(/exp=[^&]+/, "exp=soon"), now).problem, /expiry/);
  // The server's error file (client.go) says the same things.
  const go = read("internal/sources/client.go");
  for (const w of ["must start with eo5glink://", "the code is missing", "the CA pin is missing", "this pairing link is for EasyIMS"]) assert.ok(go.includes(w), w);
  assert.deepEqual(splitLinks(`${good}\n\n  ${good}\neo5glink://b.example.net`), [good, "eo5glink://b.example.net"]);
});

test("appliance lines: revisions and what a policy change does", () => {
  assert.equal(revisionLine({ revision: 0, accepted_revision: 0, held: false }), "no manifest yet");
  assert.equal(revisionLine({ revision: 7, accepted_revision: 7, held: false }), "revision 7, served");
  assert.equal(revisionLine({ revision: 8, accepted_revision: 7, held: true }), "revision 8 received, 7 served");
  assert.equal(revisionLine({ revision: 1, accepted_revision: 0, held: true }), "revision 1 received, none served yet");
  assert.equal(policyChangeNote({ policy: "auto", held: false, held_reason: "" }, "auto"), "");
  assert.match(policyChangeNote({ policy: "hold", held: true, held_reason: "policy" }, "auto"), /held change is deployed now/);
  assert.match(policyChangeNote({ policy: "hold", held: false, held_reason: "" }, "auto"), /deployed at once/);
  assert.match(policyChangeNote({ policy: "auto", held: false, held_reason: "" }, "hold"), /waits for approval/);
});

const conflict = (sides: Partial<ConflictView["sides"][number]>[], keep: string[], held = false): ConflictView => ({
  zone: "5gc.mnc001.mcc001.3gppnetwork.org",
  owner: "amf",
  name: "amf.5gc.mnc001.mcc001.3gppnetwork.org.",
  type: "A",
  held,
  keep,
  sides: sides.map((s) => ({ data: [], in_plan: false, keep: "", origin: {}, scope: "global", sources: [], views: [], who: "", ...s })),
});

test("one way of resolving a conflict per keep value, each saying what it does", () => {
  const names = { a: "core1.example.net", b: "core2.example.net" };
  const c = conflict(
    [
      { origin: { kind: "admin" }, who: "Administrator", keep: "admin", data: ["192.0.2.10"] },
      { origin: { kind: "generated", source: "a" }, sources: ["a"], who: "core1.example.net", keep: "a", data: ["192.0.2.11"] },
      { origin: { kind: "generated", source: "b" }, sources: ["b"], who: "core2.example.net", keep: "b", data: ["192.0.2.12"] },
    ],
    ["admin", "a", "b", "all"],
  );
  const opts = keepOptions(c, names);
  assert.deepEqual(opts.map((o) => o.keep), ["admin", "a", "b", "all"]);
  assert.equal(opts[0].label, "Keep the administrator's set");
  assert.match(opts[0].effect, /pinned/);
  assert.equal(opts[1].label, "Serve core1.example.net's version");
  assert.match(opts[1].effect, /It is pinned, since other appliances/);
  assert.equal(opts[3].label, "Serve every version");
  for (const o of opts) assert.match(o.effect, /deployment/);
  // One appliance against the administrator: serving it pins nothing.
  const one = keepOptions(conflict([{ who: "Imported", keep: "admin", origin: { kind: "imported" } }, { sources: ["a"], keep: "a" }], ["admin", "a"]), names);
  assert.equal(one[0].label, "Keep the imported set");
  assert.doesNotMatch(one[1].effect, /It is pinned/);
  // An appliance this page has no name for is named by its side.
  assert.equal(keepOptions(conflict([{ sources: ["z"], keep: "z", who: "core9.example.net" }], ["z"]), {})[0].label, "Serve core9.example.net's version");
  assert.equal(setName(c), "amf.5gc.mnc001.mcc001.3gppnetwork.org A");
  assert.equal(setName({ ...c, owner: "@" }), "5gc.mnc001.mcc001.3gppnetwork.org A");
});

test("counts and what holds an approval", () => {
  assert.deepEqual(telecomCounts(undefined), { blocking: 0, heldConflicts: 0, held: 0, sets: 0, overrides: 0, notes: 0 });
  const set = { owner: "amf", name: "amf.", type: "A", ttl: 300, data: ["192.0.2.104"], reason: "AMF address", scope: "global" as const, views: [], status: "served" as const };
  const v = {
    auth_address: "198.51.100.53",
    deployed: true,
    sources: [
      {
        id: "src_1",
        name: "core1.example.net",
        kind: "core" as const,
        instance_id: "a",
        policy: "auto" as const,
        state: "linked",
        revision: 3,
        accepted_revision: 3,
        view: "",
        client_addresses: [],
        notes: ["note"],
        zones: [{ zone: "5gc.mnc001.mcc001.3gppnetwork.org", purpose: "core-5gc", rules: [{ rule: "nf.address", sets: [set, set] }] }],
      },
    ],
    conflicts: [conflict([], ["admin"], false), conflict([], ["admin"], true)],
    held: [{ source_id: "src_1", name: "core1.example.net", revision: 4, accepted_revision: 3, reason: "conflict" as const, conflicts: 1, changes: [] }],
    overrides: [],
    notes: [{ source: "a", source_name: "core1.example.net", message: "m" }],
  } as unknown as TelecomView;
  assert.deepEqual(telecomCounts(v), { blocking: 1, heldConflicts: 1, held: 1, sets: 2, overrides: 0, notes: 2 });
  assert.deepEqual(sourceNames(v), { a: "core1.example.net" });
  assert.match(approveBlocked({ reason: "conflict", conflicts: 2 }, true), /2 conflicts/);
  assert.match(approveBlocked({ reason: "policy", conflicts: 0 }, false), /dns\.deploy/);
  assert.equal(approveBlocked({ reason: "policy", conflicts: 0 }, true), "");
  assert.match(resolveBlocked({ write: true, deploy: false }), /dns\.write and dns\.deploy/);
  assert.equal(changeSummary([]), "No zone changes.");
  const zd = (status: "new" | "changed" | "unchanged", added = 0, changed = 0) => ({
    zone: `${status}.example.net`,
    type: "primary",
    status,
    settings_changed: false,
    added: Array.from({ length: added }, (_, i) => ({ owner: `a${i}`, type: "A", after: ["192.0.2.1"] })),
    changed: Array.from({ length: changed }, (_, i) => ({ owner: `c${i}`, type: "A", before: ["192.0.2.1"], after: ["192.0.2.2"] })),
  });
  assert.equal(changeSummary([zd("new", 3), zd("changed", 0, 1), zd("unchanged")] as never), "2 zones change: 3 added · 1 changed (record sets).");
  assert.equal(changeSummary([zd("changed")] as never), "1 zone changes.");
  assert.equal(resolveBlocked({ write: true, deploy: true }), "");
});

test("the History words every audit action of the integration", () => {
  const actions = [...read("internal/sources/service.go").matchAll(/Action: "((?:sources|telecom)\.[a-z_]+)"/g), ...read("internal/sources/telecom.go").matchAll(/Action: "((?:sources|telecom)\.[a-z_]+)"/g)].map((m) => m[1]);
  assert.ok(actions.length >= 6);
  for (const a of new Set(actions)) assert.notEqual(describeIntegrationChange({ action: a }).what, a, `${a} is worded`);
  assert.equal(describeIntegrationChange({ action: "sources.pair", details: { name: "core1.example.net", policy: "hold" } }).what, "Paired core1.example.net");
  assert.match(describeIntegrationChange({ action: "telecom.resolve", details: { zone: "epc.example.net", owner: "mme", type: "A", keep: "admin" } }).detail, /mme A · keep admin/);
});

test("every node role, pin state and the answering marker are explained", () => {
  explained(NODE_ROLE_TERMS, enumOf("SourceNode", "role"), "node role");
  explained(PIN_STATE_TERMS, enumOf("SourceNode", "pin_state"), "pin state");
  for (const [k, t] of Object.entries(NODE_TERMS)) assert.ok(t.label && t.help.length >= 10, k);
  assert.equal(nodeRoleTerm("").label, "single");
  assert.equal(nodeRoleTerm("future").label, "future");
  assert.equal(pinStateTerm("mismatch").tone, "err");
  assert.ok(pinStateTerm("future").help.length > 10);
});
