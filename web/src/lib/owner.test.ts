// Run: npm --prefix web test. Every token of the ownership pages is
// explained (owner rule): the code states from the API schema, the owned
// areas from the Go constants, the first run's paths, each in the
// explain database and in the in-app guide; and the pure logic.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  CODE_STATE_TERMS,
  OWNED_AREAS,
  OWNED_AREA_TERMS,
  SETUP_PATHS,
  SETUP_PATH_TERMS,
  codeTimeLeft,
  describeOwnerChange,
  managedBy,
  onManagedPath,
  ownedNote,
  type OwnerStatus,
} from "./owner.ts";

const root = new URL("../../../", import.meta.url);
const read = (p: string) => readFileSync(new URL(p, root), "utf8");

function enumOf(type: string, field: string): string[] {
  const s = read("web/src/api/schema.d.ts");
  const start = s.indexOf(`\n        ${type}: {`);
  assert.ok(start >= 0, `schema type ${type}`);
  const end = s.indexOf("\n        };", start);
  const m = new RegExp(`\\n\\s+${field}\\??: ([^;]+);`).exec(s.slice(start, end));
  assert.ok(m, `${type}.${field}`);
  return [...m[1].matchAll(/"([^"]*)"/g)].map((x) => x[1]);
}

const explained = (db: Record<string, { label: string; help: string }>, tokens: readonly string[], what: string) => {
  assert.ok(tokens.length > 0, `${what}: no tokens read`);
  for (const t of tokens) {
    assert.ok(db[t]?.label?.trim(), `${what} "${t}" has no label`);
    assert.ok((db[t]?.help ?? "").trim().length >= 10, `${what} "${t}" has no explanation`);
  }
};

const goAreas = [...read("internal/owner/owner.go").matchAll(/\n\s+Area[A-Za-z]+\s+Area\s*=\s*"([^"]+)"/g)].map((m) => m[1]);
const guide = read("web/src/docs/dns/easyopen5gs-ownership.md");
const inGuide = (tokens: readonly string[]) => tokens.filter((t) => !guide.includes(`\`${t}\``));

test("every code state, owned area and setup path is explained", () => {
  explained(CODE_STATE_TERMS, enumOf("OwnerCodeInfo", "state"), "code state");
  assert.deepEqual([...goAreas].sort(), [...OWNED_AREAS].sort(), "the owned areas match internal/owner");
  explained(OWNED_AREA_TERMS, goAreas, "owned area");
  explained(SETUP_PATH_TERMS, SETUP_PATHS, "setup path");
});

test("the in-app guide covers every token", () => {
  assert.deepEqual(inGuide(enumOf("OwnerCodeInfo", "state")), []);
  assert.deepEqual(inGuide(goAreas), []);
  assert.deepEqual(inGuide(SETUP_PATHS), []);
  assert.deepEqual(inGuide(["owner.managed", "easyopen5gs-owner", "owner", "edns-owner1:", "users.manage"]), []);
});

const owned: OwnerStatus = {
  owned: true,
  areas: ["network", "ha", "sources", "handover"],
  instance_id: "dns-1",
  owner: {
    instance_id: "core-1",
    name: "core-west",
    product: "easyopen5gs",
    version: "1.4.0",
    nodes: [{ url: "https://198.51.100.5", fingerprint: "AA" }],
    caller_addresses: ["198.51.100.5/32"],
    claimed_at: "2026-12-22T10:00:00Z",
    claimed_from: "198.51.100.5",
    updated_at: "2026-12-22T10:00:00Z",
    account_id: 7,
    account: "easyopen5gs-owner",
    token_prefix: "0123abcd",
  },
};
const standalone: OwnerStatus = { owned: false, areas: [], instance_id: "dns-1" };

test("the managed note and the owned controls", () => {
  assert.equal(managedBy(owned), "Managed by EasyOpen5GS core-west");
  assert.equal(managedBy(standalone), "");
  assert.equal(managedBy(undefined), "");
  assert.match(ownedNote(owned, "network"), /^Managed by EasyOpen5GS core-west: change network there\.$/);
  assert.match(ownedNote(owned, "sources"), /appliances and telecom dns there/);
  assert.equal(ownedNote(standalone, "network"), "");
  assert.equal(ownedNote({ ...owned, areas: ["ha"] }, "network"), "");
});

test("the managed path: owned, or a code waiting for a core", () => {
  const code = (state: "waiting" | "contacted" | "expired" | "burnt" | "used") => ({
    ...standalone,
    code: { id: "a", state, address: "192.0.2.10:443", fingerprint: "AA", created_at: "", expires_at: "", created_by: "admin", failures: 0 },
  });
  assert.ok(onManagedPath(owned));
  assert.ok(onManagedPath(code("waiting")));
  assert.ok(onManagedPath(code("contacted")));
  assert.ok(!onManagedPath(code("expired")));
  assert.ok(!onManagedPath(code("burnt")));
  assert.ok(!onManagedPath(standalone));
  assert.ok(!onManagedPath(undefined));
});

test("the code's time left", () => {
  const now = Date.parse("2026-12-22T10:00:00Z");
  assert.equal(codeTimeLeft({ state: "waiting", expires_at: "2026-12-22T10:59:30Z" }, now), "59 min left");
  assert.equal(codeTimeLeft({ state: "waiting", expires_at: "2026-12-22T10:00:42Z" }, now), "42 s left");
  assert.equal(codeTimeLeft({ state: "waiting", expires_at: "2026-12-22T09:59:00Z" }, now), "expired");
  assert.equal(codeTimeLeft({ state: "used", expires_at: "2026-12-22T10:59:30Z" }, now), "");
});

test("the History words every audit action of the ownership", () => {
  const actions = [...read("internal/owner/owner.go").matchAll(/Action: "(owner\.[a-z_]+)"/g)].map((m) => m[1]);
  assert.ok(actions.length >= 6);
  for (const a of new Set(actions)) assert.notEqual(describeOwnerChange({ action: a }).what, a, `${a} is worded`);
  assert.equal(describeOwnerChange({ action: "owner.claim", result: "success", details: { name: "core-west", token_prefix: "0123abcd" } }).what, "EasyOpen5GS core-west claimed this server");
  assert.match(describeOwnerChange({ action: "owner.claim", result: "denied", error: "owner.bad_proof", details: { core: "x", failures: 2 } }).detail, /2 of 5 wrong attempts · owner.bad_proof/);
  assert.match(describeOwnerChange({ action: "owner.release", details: { name: "core-west", by: "cli" } }).detail, /easydnsctl/);
});
