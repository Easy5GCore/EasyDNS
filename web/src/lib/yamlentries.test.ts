// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  addEntryChanges,
  entryFields,
  entryOfKey,
  flattenItems,
  groupEntries,
  keyInEntry,
  nextEntryIndex,
  removeEntryChange,
} from "./yamlentries.ts";

type R = { key: string; value?: string };
const rows = (kv: [string, string][]): R[] => kv.map(([key, value]) => ({ key, value }));
const id = (r: R) => r;

const prom = rows([
  ["yaml:global.scrape_interval", "15s"],
  ["yaml:alerting.alertmanagers[0].scheme", "http"],
  ["yaml:alerting.alertmanagers[0].timeout", "10s"],
  ["yaml:scrape_configs[0].scrape_interval", "30s"],
  ["yaml:scrape_configs[0].metrics_path", "/metrics"],
  ["yaml:scrape_configs[0].job_name", "node"],
  ["yaml:scrape_configs[0].scheme", "http"],
  ["yaml:scrape_configs[1].scrape_interval", "15s"],
  ["yaml:scrape_configs[1].metrics_path", "/metrics"],
  ["yaml:scrape_configs[1].job_name", "bind"],
  ["yaml:scrape_configs[1].scheme", "https"],
  ["yaml:remote_write[0].url", "https://192.0.2.30/api/v1/write"],
  ["yaml:remote_write[0].name", "archive"],
  ["yaml:rule_files[0]", "/etc/prometheus/rules/dns.yml"],
  ["yaml:rule_files[1]", "/etc/prometheus/rules/host.yml"],
  ["yaml:global.evaluation_interval#1", "1m"],
]);

test("each list entry is one group, named by its job_name", () => {
  const items = groupEntries(prom, id);
  const entries = items.filter((i) => i.type === "entry");
  const jobs = entries.filter((e) => e.list === "scrape_configs");
  assert.equal(jobs.length, 2);
  assert.deepEqual(jobs.map((e) => e.title), ["node", "bind"]);
  assert.deepEqual(jobs.map((e) => e.rows.length), [4, 4]);
  assert.deepEqual(jobs[0].rows.map((r) => keyInEntry(r.key, jobs[0].path)), ["scrape_interval", "metrics_path", "job_name", "scheme"]);
  // other lists of mappings group too, one entry each, named by name or position
  assert.deepEqual(
    entries.filter((e) => e.list !== "scrape_configs").map((e) => [e.path, e.title]),
    [
      ["alerting.alertmanagers[0]", "alertmanagers 1"],
      ["remote_write[0]", "archive"],
    ],
  );
});

test("lists of plain values and other keys stay single rows", () => {
  const items = groupEntries(prom, id);
  const single = items.filter((i) => i.type === "row").map((i) => (i as { row: R }).row.key);
  assert.deepEqual(single, ["yaml:global.scrape_interval", "yaml:rule_files[0]", "yaml:rule_files[1]", "yaml:global.evaluation_interval#1"]);
  assert.equal(entryOfKey("yaml:rule_files[0]"), undefined);
  assert.equal(entryOfKey("yaml:scrape_configs[].job_name"), undefined); // catalog form: not an entry
});

test("entries without a name key are labelled by list and position", () => {
  const items = groupEntries(rows([["yaml:remote_read[2].read_recent", "true"], ["yaml:remote_read[2].remote_timeout", "1m"]]), id);
  assert.equal((items[0] as { title: string }).title, "remote_read 3");
});

test("grouping keeps every row once, in order: rendering then saving changes nothing", () => {
  assert.deepEqual(flattenItems(groupEntries(prom, id)), prom);
  // a row's save change is its own key/value, unchanged by the grouping
  for (const r of flattenItems(groupEntries(prom, id))) {
    const e = entryOfKey(r.key);
    if (e) assert.equal(`yaml:${e.path}.${keyInEntry(r.key, e.path)}`, r.key.replace(/#\d+$/, ""));
  }
});

test("editing inside a group changes the key of the field, not the entry", () => {
  const items = groupEntries(prom, id);
  const job = items.find((i) => i.type === "entry" && i.path === "scrape_configs[1]");
  assert.ok(job && job.type === "entry");
  const name = job.rows.find((r) => keyInEntry(r.key, job.path) === "job_name")!;
  assert.equal(name.key, "yaml:scrape_configs[1].job_name"); // the key onChange gets
});

test("add an entry: next index, fields of the existing entries, one create per filled field", () => {
  const keys = prom.map((r) => r.key);
  assert.equal(nextEntryIndex(keys, "scrape_configs"), 2);
  assert.equal(nextEntryIndex(keys, "nothing"), 0);
  assert.deepEqual(entryFields(keys, "scrape_configs"), ["scrape_interval", "metrics_path", "job_name", "scheme"]);
  const ch = addEntryChanges(
    "scrape_configs",
    2,
    [
      { name: "metrics_path", value: "/metrics" },
      { name: "scheme", value: "" },
      { name: "job_name", value: " grafana " },
    ],
    (v) => (/^\d+$/.test(v) ? "int" : "string"),
  );
  assert.deepEqual(
    ch.map((c) => [c.key, c.value, c.create]),
    [
      ["yaml:scrape_configs[2].metrics_path", "/metrics", true],
      ["yaml:scrape_configs[2].job_name", "grafana", true],
    ],
  );
});

test("remove an entry sends one remove-entry change for its path", () => {
  assert.deepEqual(removeEntryChange("scrape_configs[1]"), {
    key: "yaml:scrape_configs[1]",
    value: "",
    enabled: false,
    kind: "remove-entry",
  });
});

// The Basic (settings) view of a whole prometheus.yml, as the server reads
// it into keys: nested lists inside entries stay inside them.
const PROMETHEUS_KEYS = [
  "yaml:global.scrape_interval",
  "yaml:global.evaluation_interval",
  "yaml:global.external_labels.site",
  "yaml:alerting.alertmanagers[0].static_configs[0].targets[0]",
  "yaml:alerting.alertmanagers[0].timeout",
  "yaml:rule_files[0]",
  "yaml:scrape_configs[0].job_name",
  "yaml:scrape_configs[0].static_configs[0].targets[0]",
  "yaml:scrape_configs[0].static_configs[0].targets[1]",
  "yaml:scrape_configs[0].static_configs[0].labels.role",
  "yaml:scrape_configs[1].job_name",
  "yaml:scrape_configs[1].metrics_path",
  "yaml:scrape_configs[1].relabel_configs[0].source_labels[0]",
  "yaml:scrape_configs[1].relabel_configs[0].target_label",
  "yaml:scrape_configs[1].static_configs[0].targets[0]",
  "yaml:storage.tsdb.out_of_order_time_window",
];

test("a whole prometheus.yml's Basic view groups each list of maps, one group per entry", () => {
  const items = groupEntries(PROMETHEUS_KEYS.map((key) => ({ key })), id);
  // nothing lost or reordered
  assert.deepEqual(flattenItems(items).map((r) => r.key), PROMETHEUS_KEYS);
  // no key of a list-of-maps entry is left as a flat row
  for (const it of items) {
    if (it.type === "row") assert.equal(entryOfKey(it.row.key), undefined, `${it.row.key} is flattened`);
    else {
      assert.ok(it.rows.length > 0);
      for (const r of it.rows) assert.ok(r.key.includes(`${it.path}.`), `${r.key} outside ${it.path}`);
    }
  }
  // one entry per distinct path
  const paths = items.filter((i) => i.type === "entry").map((i) => (i as { path: string }).path);
  assert.deepEqual(paths, ["alerting.alertmanagers[0]", "scrape_configs[0]", "scrape_configs[1]"]);
});

test("the settings view groups YAML rows through groupEntries", () => {
  const src = readFileSync(new URL("../components/config/SettingsView.tsx", import.meta.url), "utf8");
  assert.match(src, /g\.kind === "yaml" \? groupEntries\(/);
});
