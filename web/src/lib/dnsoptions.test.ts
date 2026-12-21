// Run: npm --prefix web test. The catalog-driven BIND options editor's
// model: rows from the plan's options and the BIND catalog, and back.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { gunzipSync } from "node:zlib";
import {
  OPTION_TERMS,
  SECRET_OPTIONS,
  SERVER_ONLY,
  SERVER_OWNED,
  STATEMENTS_OWNED,
  VIEW_OWNED,
  ZONE_FROM_OPTIONS,
  ZONE_OWNED,
  addOption,
  catalogIndex,
  controlOf,
  entryFor,
  exampleValue,
  filterRows,
  groupRows,
  lexProblem,
  listFromRows,
  optionRows,
  placeholderOf,
  removeAt,
  scopeEntries,
  setValue,
  valueProblem,
  zoneTypeNote,
  type CatalogEntry,
} from "./dnsoptions.ts";

const root = new URL("../../../", import.meta.url);
const validateGo = readFileSync(new URL("internal/dnsplan/validate.go", root), "utf8");
const catalog: CatalogEntry[] = JSON.parse(gunzipSync(readFileSync(new URL("internal/catalog/data/bind.json.gz", root))).toString()).entries;

/** goMapKeys reads the keys of a Go map literal in validate.go. */
function goMapKeys(name: string): string[] {
  const m = new RegExp(`var ${name} = map\\[string\\](?:string|bool)\\{([\\s\\S]*?)\\n\\}`).exec(validateGo)
    ?? new RegExp(`var ${name} = map\\[string\\](?:string|bool)\\{([^\\n]*)\\}`).exec(validateGo);
  assert.ok(m, `map ${name} in validate.go`);
  return [...m[1].matchAll(/"([a-z0-9-]+)":/g)].map((x) => x[1]).sort();
}

const keys = (o: Record<string, unknown>) => Object.keys(o).sort();

test("the owned and secret options match the plan's validation", () => {
  assert.deepEqual(keys(SERVER_OWNED), goMapKeys("serverOwned"));
  assert.deepEqual(keys(VIEW_OWNED), goMapKeys("viewOwned"));
  assert.deepEqual(keys(ZONE_OWNED), goMapKeys("zoneOwned"));
  assert.deepEqual(keys(STATEMENTS_OWNED), goMapKeys("statementsOwned"));
  assert.deepEqual([...SECRET_OPTIONS].sort(), goMapKeys("secretOptions"));
});

test("the hand lists name options the catalog has", () => {
  const opts = new Set(catalog.filter((e) => e.key.startsWith("bind:options.")).map((e) => e.name));
  const zone = new Set(catalog.filter((e) => e.key.startsWith("bind:zone.")).map((e) => e.name));
  for (const n of SERVER_ONLY) assert.ok(opts.has(n), `server-only ${n}`);
  for (const n of ZONE_FROM_OPTIONS) {
    assert.ok(opts.has(n), `zone option ${n} in the options block`);
    assert.ok(!zone.has(n), `zone option ${n} already in the zone grammar`);
  }
});

test("scope filtering", () => {
  const options = scopeEntries("options", catalog);
  const view = scopeEntries("view", catalog);
  const zone = scopeEntries("zone", catalog);
  const top = scopeEntries("top", catalog);
  assert.equal(options.length, catalog.filter((e) => e.key.startsWith("bind:options.")).length);
  assert.ok(options.every((e) => e.key.startsWith("bind:options.")));
  assert.equal(view.length, options.length - SERVER_ONLY.size);
  assert.ok(!view.some((e) => e.name === "listen-on" || e.name === "pid-file"));
  assert.ok(view.some((e) => e.name === "max-cache-size"));
  assert.ok(zone.some((e) => e.key === "bind:zone.update-policy"));
  assert.ok(zone.some((e) => e.key === "bind:options.max-refresh-time"));
  assert.ok(!zone.some((e) => e.key === "bind:options.recursion"));
  assert.ok(top.every((e) => /^bind:[a-z0-9-]+$/.test(e.key)));
  assert.ok(top.some((e) => e.name === "trust-anchors"));
  assert.ok(!top.some((e) => e.key === "bind:logging.channel"));
  // Names are unique within a scope and sorted.
  for (const s of [options, view, zone, top]) {
    const names = s.map((e) => e.name);
    assert.equal(new Set(names).size, names.length);
    assert.deepEqual(names, [...names].sort((a, b) => a.localeCompare(b)));
  }
});

test("lookups follow dnscatalog: a zone falls back to the options block", () => {
  const idx = catalogIndex(catalog);
  assert.equal(entryFor("zone", "notify-delay", idx)?.key, "bind:zone.notify-delay");
  assert.equal(entryFor("zone", "max-refresh-time", idx)?.key, "bind:options.max-refresh-time");
  assert.equal(entryFor("view", "max-cache-size", idx)?.key, "bind:options.max-cache-size");
  assert.equal(entryFor("top", "trust-anchors", idx)?.key, "bind:trust-anchors");
  assert.equal(entryFor("options", "no-such-option", idx), undefined);
  assert.equal(entryFor("options", "a.b", idx), undefined);
});

test("every option of every scope has a description", () => {
  for (const scope of ["options", "view", "zone", "top"] as const) {
    for (const e of scopeEntries(scope, catalog)) assert.ok(e.description?.trim(), `${scope} ${e.name}`);
  }
});

test("rows: set in plan order, unset, owned and secret ones; every option once", () => {
  const list = [
    { name: "max-cache-size", value: "256m" },
    { name: "minimal-responses", value: "yes" },
  ];
  const rows = optionRows("options", list, catalog);
  const set = rows.filter((r) => r.kind === "set");
  assert.deepEqual(set.map((r) => [r.name, r.index, r.value]), [["max-cache-size", 0, "256m"], ["minimal-responses", 1, "yes"]]);
  const owned = rows.filter((r) => r.kind === "owned").map((r) => r.name);
  assert.ok(owned.includes("listen-on") && owned.includes("allow-query") && owned.includes("directory"));
  assert.deepEqual(rows.filter((r) => r.kind === "secret").map((r) => r.name), ["cookie-secret"]);
  assert.ok(!rows.some((r) => r.kind === "unset" && (r.name === "max-cache-size" || r.name === "listen-on" || r.name === "cookie-secret")));
  // Every catalog option of the scope is reachable exactly once (no multi set).
  const names = rows.filter((r) => r.kind !== "set").map((r) => r.name).concat(set.map((r) => r.name));
  assert.equal(new Set(names).size, names.length);
  assert.equal(names.length, scopeEntries("options", catalog).length);
});

test("owned, secret and unknown set options are flagged", () => {
  const rows = optionRows("options", [
    { name: "listen-on", value: "{ any; }" },
    { name: "cookie-secret", value: '"abc"' },
    { name: "no-such-option", value: "1" },
  ], catalog);
  const [a, b, c] = rows.filter((r) => r.kind === "set");
  assert.equal(a.owned?.tab, "listeners");
  assert.equal(b.secret, true);
  assert.equal(c.unknown, true);
  assert.equal(c.group, "Not in BIND's catalog");
  assert.equal(groupRows(rows).at(-1)?.title, "Not in BIND's catalog");
});

test("multi options may repeat: one more row adds another", () => {
  const list = [
    { name: "trust-anchors", value: '{ example.net. static-ds 12345 13 2 "AB"; }' },
    { name: "server", value: "192.0.2.1 { bogus yes; }" },
  ];
  const rows = optionRows("top", list, catalog);
  assert.ok(rows.some((r) => r.kind === "unset" && r.another && r.name === "trust-anchors"));
  assert.ok(!rows.some((r) => r.kind === "unset" && r.another && r.name === "controls"));
  const more = addOption(list, "trust-anchors", '{ example.org. static-ds 1 13 2 "CD"; }');
  assert.deepEqual(more.map((o) => o.name), ["trust-anchors", "trust-anchors", "server"]);
  const again = optionRows("top", more, catalog).filter((r) => r.kind === "set" && r.name === "trust-anchors");
  assert.deepEqual(again.map((r) => r.index), [0, 1]);
});

test("round trip: rows stand for the list, changes give the new list", () => {
  const list = [
    { name: "max-cache-size", value: "256m" },
    { name: "rate-limit", value: "{ responses-per-second 10; }" },
    { name: "minimal-responses", value: "yes" },
  ];
  assert.deepEqual(listFromRows(optionRows("options", list, catalog)), list);
  const changed = setValue(list, 1, "{ responses-per-second 20; }");
  assert.equal(changed[1].value, "{ responses-per-second 20; }");
  assert.equal(list[1].value, "{ responses-per-second 10; }", "the input is not changed");
  assert.deepEqual(listFromRows(optionRows("options", changed, catalog)), changed);
  const removed = removeAt(changed, 0);
  assert.deepEqual(removed.map((o) => o.name), ["rate-limit", "minimal-responses"]);
  const added = addOption(removed, "prefetch", "2 9");
  assert.deepEqual(listFromRows(optionRows("options", added, catalog)), added);
  assert.deepEqual(addOption(undefined, "prefetch", "2"), [{ name: "prefetch", value: "2" }]);
});

test("groups: set rows first, deprecated last", () => {
  const groups = groupRows(optionRows("options", [{ name: "minimal-responses", value: "yes" }], catalog));
  assert.equal(groups.at(-1)?.title, "Deprecated");
  assert.ok(!groups.some((g) => g.title.startsWith("Options")));
  const g = groups.find((x) => x.rows.some((r) => r.kind === "set"))!;
  assert.equal(g.rows[0].kind, "set");
  assert.equal(g.set, 1);
});

test("search and filters", () => {
  const rows = optionRows("options", [{ name: "dnssec-loadkeys-interval", value: "60" }, { name: "prefetch", value: "2" }], catalog);
  assert.deepEqual(filterRows(rows, "", "set").map((r) => r.name), ["dnssec-loadkeys-interval", "prefetch"]);
  assert.deepEqual(filterRows(rows, "", "changed").map((r) => r.name), ["prefetch"]);
  assert.ok(filterRows(rows, "", "unset").every((r) => r.kind !== "set"));
  assert.ok(filterRows(rows, "CACHE", "all").some((r) => r.name === "max-cache-size"));
});

test("controls and value checks follow the catalog type", () => {
  const idx = catalogIndex(catalog);
  assert.deepEqual(controlOf(entryFor("options", "dnssec-validation", idx)), { kind: "enum", values: ["yes", "no", "auto"] });
  assert.equal(controlOf(entryFor("options", "clients-per-query", idx)).kind, "int");
  assert.equal(controlOf(entryFor("options", "max-cache-size", idx)).kind, "text");
  assert.equal(controlOf({ key: "k", kind: "bind", name: "n", type: "int", range: "0-10" }).max, 10);
  // A grammar the catalog couldn't split is typed.
  assert.equal(controlOf({ key: "k", kind: "bind", name: "n", type: "enum", values: ["a", "b ) ( c"] }).kind, "text");
  assert.equal(valueProblem("", entryFor("options", "prefetch", idx)), "a value is needed");
  assert.equal(valueProblem("x", entryFor("options", "clients-per-query", idx)), '"x" is not a whole number');
  assert.equal(valueProblem("11", { key: "k", kind: "bind", name: "n", type: "int", range: "0-10" }), "11 is outside 0-10");
  assert.equal(valueProblem("maybe", entryFor("options", "dnssec-validation", idx)), "the value is one of yes, no, auto");
  assert.equal(valueProblem("{ 192.0.2.1; }", entryFor("options", "blackhole", idx)), "");
});

test("values can't leave their statement", () => {
  assert.equal(lexProblem('"a b"'), "");
  assert.equal(lexProblem("{ 192.0.2.1; 198.51.100.0/24; }"), "");
  assert.equal(lexProblem("yes; recursion no"), '";" ends the statement: only use it inside { }');
  assert.equal(lexProblem("{ a; "), 'a "{" is not closed');
  assert.equal(lexProblem("a }"), 'a "}" closes nothing');
  assert.equal(lexProblem('"open'), "a quoted string is not closed");
  assert.equal(lexProblem("yes # no"), "comments are not allowed");
  assert.equal(lexProblem("yes // no"), "comments are not allowed");
  assert.equal(lexProblem('"a\\"b"'), "");
});

test("hints: example values and defaults", () => {
  const idx = catalogIndex(catalog);
  assert.equal(exampleValue({ key: "bind:server", kind: "bind", name: "server", type: "string", example: 'server 192.0.2.1 { keys "x"; };' }), '192.0.2.1 { keys "x"; }');
  assert.equal(placeholderOf(entryFor("options", "dnssec-validation", idx)), "default: auto");
  assert.equal(zoneTypeNote("max-refresh-time", "primary"), "For secondary, stub, mirror, redirect zones; this zone is primary.");
  assert.equal(zoneTypeNote("max-refresh-time", "secondary"), "");
  assert.equal(zoneTypeNote("notify-delay", "primary"), "");
});

test("every word the editor shows is explained", () => {
  for (const [k, t] of Object.entries(OPTION_TERMS)) assert.ok(t.label && t.help.length > 20, k);
});
