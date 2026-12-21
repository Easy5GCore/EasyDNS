// Run: npm --prefix web test. The Network page's list boxes (the firewall's
// management sources, DNS servers, rule sources).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { listText, parseList } from "./listfield.ts";

const reloaded = ["198.51.100.0/24", "203.0.113.0/24"];

test("one entry per line or comma, blanks dropped", () => {
  assert.deepEqual(parseList(""), []);
  assert.deepEqual(parseList("192.0.2.0/24\n\n 198.51.100.0/24 ,203.0.113.0/24,"), [
    "192.0.2.0/24",
    "198.51.100.0/24",
    "203.0.113.0/24",
  ]);
});

test("the box keeps what is being typed", () => {
  // A new line just started, a half-typed address, a trailing comma.
  assert.equal(listText("192.0.2.0/24\n", ["192.0.2.0/24"]), "192.0.2.0/24\n");
  assert.equal(listText("192.0.2.0/24\n198.5", ["192.0.2.0/24", "198.5"]), "192.0.2.0/24\n198.5");
  assert.equal(listText("192.0.2.0/24, ", ["192.0.2.0/24"]), "192.0.2.0/24, ");
  assert.equal(listText("", []), "");
});

test("a list changed elsewhere shows in the box", () => {
  // The box was empty ("anywhere") and a reload after Apply brought entries.
  assert.equal(listText("", reloaded), "198.51.100.0/24\n203.0.113.0/24");
  // Added after an entry typed by hand.
  assert.equal(
    listText("192.0.2.0/24", ["192.0.2.0/24", ...reloaded]),
    "192.0.2.0/24\n198.51.100.0/24\n203.0.113.0/24",
  );
});

test("typing after the change keeps the entries it brought", () => {
  // The next keystroke edits what the box shows, not the old text, so the
  // entries that arrived are not silently dropped.
  const shown = listText("", reloaded);
  assert.deepEqual(parseList(`${shown}\n192.0.2.0/24`), [...reloaded, "192.0.2.0/24"]);
});

test("Discard empties the box with the list", () => {
  assert.equal(listText("192.0.2.0/24", []), "");
});

test("the Network page's list boxes show the list, not a stale copy", () => {
  const src = readFileSync(new URL("../routes/network.tsx", import.meta.url), "utf8");
  const field = /function ListField\([\s\S]*?\n}\n/.exec(src)?.[0] ?? "";
  assert.ok(field, "network.tsx has ListField");
  assert.match(field, /value=\{listText\(text, value\)\}/);
  assert.doesNotMatch(field, /value=\{text\}/);
});
