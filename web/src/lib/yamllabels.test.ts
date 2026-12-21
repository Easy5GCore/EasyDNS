// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import { yamlRowLabels, yamlSegments } from "./yamllabels.ts";

test("segments drop the kind and the repeat suffix", () => {
  assert.deepEqual(yamlSegments("yaml:alerting.alertmanagers[1].timeout#2"), ["alerting", "alertmanagers[1]", "timeout"]);
});

test("labels are the path below the shared prefix", () => {
  assert.deepEqual(yamlRowLabels(["yaml:global.external_labels.site", "yaml:global.query_log_file", "yaml:global.scrape_interval"]), [
    "external_labels.site",
    "query_log_file",
    "scrape_interval",
  ]);
  assert.deepEqual(yamlRowLabels(["yaml:alerting.alertmanagers[0].timeout", "yaml:alerting.alertmanagers[1].timeout"]), [
    "alertmanagers[0].timeout",
    "alertmanagers[1].timeout",
  ]);
});

test("a single row or identical parents keep the last segment", () => {
  assert.deepEqual(yamlRowLabels(["yaml:storage.tsdb.out_of_order_time_window"]), ["out_of_order_time_window"]);
  assert.deepEqual(yamlRowLabels(["yaml:global.external_labels.site", "yaml:global.external_labels.role"]), ["site", "role"]);
  assert.deepEqual(yamlRowLabels([]), []);
});
