// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import { blockSummary, isBlockRow } from "./settingsblock.ts";

test("server-marked blocks are block rows", () => {
  // global.external_labels in a prometheus.yml: "external_labels:" with its keys commented out.
  assert.equal(isBlockRow({ kind: "yaml", type: "block", value: "" }), true);
});

test("an empty catalog block is a block row even unmarked", () => {
  assert.equal(isBlockRow({ kind: "yaml", type: "string", value: "" }, { type: "section" }), true);
  assert.equal(isBlockRow({ kind: "yaml", type: "string", value: "  " }, { type: "section" }), true);
});

test("a block that holds a value keeps its value box", () => {
  // A section the file sets to a value (a file path) instead of a mapping.
  assert.equal(isBlockRow({ kind: "yaml", type: "string", value: "/etc/prometheus/web.yml" }, { type: "section" }), false);
});

test("plain settings are not block rows", () => {
  assert.equal(isBlockRow({ kind: "yaml", type: "string", value: "" }, { type: "string" }), false);
  assert.equal(isBlockRow({ kind: "yaml", type: "string", value: "" }), false);
  assert.equal(isBlockRow({ kind: "ini", type: "string", value: "" }, { type: "section" }), false);
});

test("the summary names the block", () => {
  assert.match(blockSummary("yaml:storage.tsdb"), /storage\.tsdb/);
  assert.match(blockSummary("yaml:global.external_labels#1"), /global\.external_labels in|global\.external_labels,|global\.external_labels /);
});
