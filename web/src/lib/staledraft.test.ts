// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import { draftWarnings, MERGED_NOTE, rebaseMessage } from "./staledraft.ts";

test("a clean rebase says where the edits went", () => {
  const m = rebaseMessage({ applied: true, files: [{ rel: "named.conf.options", result: "rebased" }, { rel: "prometheus.yml", result: "dropped" }] });
  assert.equal(m.ok, true);
  assert.match(m.text, /named\.conf\.options: your edits now sit on the current live file/);
  assert.match(m.text, /prometheus\.yml: the live file already has your edits/);
});

test("a refused rebase names the conflicts and changes nothing", () => {
  const m = rebaseMessage({
    applied: false,
    files: [
      { rel: "prometheus.yml", result: "conflict", conflicts: ['near line 9: yours "scrape_interval: 15s", new "scrape_interval: 30s"'] },
      { rel: "chrony.conf", result: "no_base" },
      { rel: "named.conf.local", result: "not_needed" },
    ],
  });
  assert.equal(m.ok, false);
  assert.match(m.text, /^Nothing was changed/);
  assert.match(m.text, /prometheus\.yml: .*near line 9/);
  assert.match(m.text, /chrony\.conf: the version the draft was made from/);
  assert.doesNotMatch(m.text, /named\.conf\.local/);
});

test("a deployment's review warns first about drafts the deployment makes stale", () => {
  const w = draftWarnings([
    { component: "chrony", title: "Chrony", files: ["/etc/chrony/chrony.conf"] },
    { component: "dns", title: "DNS", files: ["/etc/bind/named.conf.options"], touched: ["/etc/bind/named.conf.options"] },
    { component: "prometheus", title: "Prometheus", files: ["/etc/prometheus/prometheus.yml"], stale: ["/etc/prometheus/prometheus.yml"] },
  ]);
  assert.deepEqual(w.map((x) => [x.component, x.tone]), [["dns", "warn"], ["prometheus", "warn"], ["chrony", "info"]]);
  assert.match(w[0].text, /rewrites named\.conf\.options/);
  assert.match(w[1].text, /both the draft and the live file changed/);
  assert.deepEqual(draftWarnings(undefined), []);
});

test("the merged note names what happened and that nothing was overwritten", () => {
  assert.match(MERGED_NOTE, /changed outside EasyDNS/);
  assert.match(MERGED_NOTE, /merged onto it/);
});
