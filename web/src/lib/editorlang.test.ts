// Run: npm --prefix web test. The structure the Advanced editor reads from
// YAML, BIND and chrony files (breadcrumb, outline, context).
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  chronyLines,
  chronyOutline,
  confOutline,
  confPathAt,
  cursorContext,
  formatYamlPath,
  lineStarts,
  parseCatalogPath,
  planYamlInsert,
  positionAt,
  renderYamlPath,
  yamlIndentUnit,
  yamlLineTokens,
  yamlPathAt,
} from "./editorlang.ts";

const PROM = `global:
  scrape_interval: 15s
  external_labels:
    site: example
scrape_configs:
  - job_name: node
    static_configs:
      - targets: [192.0.2.10:9100]
      - targets: [192.0.2.11:9100]
        labels:
          role: dns
  - job_name: bind
    metrics_path: /metrics
    tls_config:
      ca_file: /etc/ssl/ca.pem
      insecure_skip_verify: false
alerting:
  alertmanagers:
    - static_configs:
        - targets: [192.0.2.20:9093]
`.split("\n");

const crumbs = (lines: string[], line: number, col?: number) => formatYamlPath(yamlPathAt(lines, line, col)).map((s) => s.label).join(" › ");

test("yaml line tokens: dashes and keys", () => {
  assert.deepEqual(yamlLineTokens("      - address: 192.0.2.10"), [
    { col: 6, kind: "dash" },
    { col: 8, kind: "key", key: "address", inline: true, block: false },
  ]);
  assert.deepEqual(yamlLineTokens("server:"), [{ col: 0, kind: "key", key: "server", inline: false, block: false }]);
  assert.equal(yamlLineTokens("  url: http://192.0.2.10:9090")[0].key, "url");
  assert.equal(yamlLineTokens("  addr: 2001:db8::1")[0].key, "addr");
  assert.deepEqual(yamlLineTokens("  - 2001:db8::1"), [{ col: 2, kind: "dash" }]);
  assert.deepEqual(yamlLineTokens("  # a comment: here"), []);
  assert.equal(yamlLineTokens('"quoted key": 1')[0].key, "quoted key");
  assert.equal(yamlLineTokens("text: |")[0].block, true);
  assert.equal(yamlLineTokens("defaults: &defaults")[0].inline, false);
});

test("yaml path: keys, sequence items and their indices", () => {
  assert.equal(crumbs(PROM, 8), "scrape_configs[0] › static_configs[1] › targets");
  assert.equal(crumbs(PROM, 10), "scrape_configs[0] › static_configs[1] › labels › role");
  assert.equal(crumbs(PROM, 3), "global › external_labels › site");
  assert.equal(crumbs(PROM, 14), "scrape_configs[1] › tls_config › ca_file");
  assert.equal(crumbs(PROM, 19), "alerting › alertmanagers[0] › static_configs[0] › targets");
  // The cursor on the dash stops at the item.
  assert.equal(crumbs(PROM, 8, 6), "scrape_configs[0] › static_configs[1]");
  // A blank line: the parents of a key typed at the cursor column.
  const lines = [...PROM.slice(0, 4), "    ", ...PROM.slice(4)];
  assert.equal(crumbs(lines, 4, 4), "global › external_labels");
  assert.equal(crumbs(lines, 4, 2), "global");
});

test("yaml path: compact sequences, block scalars, documents", () => {
  const compact = ["server:", "- address: a", "- address: b", "  port: 1", "other: x"];
  assert.equal(crumbs(compact, 3), "server[1] › port");
  assert.equal(crumbs(compact, 4), "other");
  const block = ["a:", "  text: |", "    b: not a key", "  c: 1"];
  assert.equal(crumbs(block, 3), "a › c");
  assert.equal(crumbs(block, 2), "a › text");
  assert.equal(crumbs(["a: 1", "---", "b:", "  c: 2"], 3), "b › c");
  assert.equal(crumbs(["- x", "- y: 1"], 1), "[1] › y");
});

test("catalog paths parse into keys and items", () => {
  assert.deepEqual(parseCatalogPath("yaml:scrape_configs[].static_configs[].targets"), [
    { key: "scrape_configs" },
    { item: true },
    { key: "static_configs" },
    { item: true },
    { key: "targets" },
  ]);
});

test("yaml insert: at the cursor, only the missing levels", () => {
  const lines = [...PROM.slice(0, 13), "    ", ...PROM.slice(13)];
  const plan = planYamlInsert(lines, 13, 4, parseCatalogPath("scrape_configs[].oauth2.tls_config.ca_file"));
  assert.deepEqual(plan, { kind: "insert", line: 13, replace: true, indent: 4, toks: [{ key: "oauth2" }, { key: "tls_config" }, { key: "ca_file" }] });
  assert.deepEqual(renderYamlPath(plan.kind === "insert" ? plan.toks : [], 4, { inline: "/etc/ssl/ca.pem" }), [
    "    oauth2:",
    "      tls_config:",
    "        ca_file: /etc/ssl/ca.pem",
  ]);
  // On "external_labels:" the slot is its first child.
  const child = planYamlInsert(PROM, 2, 3, parseCatalogPath("global.external_labels.region"));
  assert.deepEqual(child, { kind: "insert", line: 3, replace: false, indent: 4, toks: [{ key: "region" }] });
  // Inside an item: a sibling of its keys.
  const sib = planYamlInsert(PROM, 12, 10, parseCatalogPath("scrape_configs[].scheme"));
  assert.deepEqual(sib, { kind: "insert", line: 13, replace: false, indent: 4, toks: [{ key: "scheme" }] });
});

test("yaml insert: reuses what the file has below the cursor (no second labels:)", () => {
  const lines = [...PROM.slice(0, 7), "      ", ...PROM.slice(7)];
  assert.deepEqual(planYamlInsert(lines, 7, 6, parseCatalogPath("scrape_configs[].static_configs[].labels.env")), {
    kind: "insert",
    line: 12,
    replace: false,
    indent: 10,
    toks: [{ key: "env" }],
  });
});

test("yaml insert: elsewhere goes under the deepest parent, or jumps to the key", () => {
  // Cursor in global.external_labels; scrape_configs[].tls_config exists: append to its block.
  const plan = planYamlInsert(PROM, 3, 8, parseCatalogPath("scrape_configs[].tls_config.cert_file"));
  assert.deepEqual(plan, { kind: "insert", line: 16, replace: false, indent: 6, toks: [{ key: "cert_file" }] });
  assert.deepEqual(planYamlInsert(PROM, 3, 8, parseCatalogPath("scrape_configs[].metrics_path")), { kind: "existing", line: 12, col: 4 });
  // Nothing of the path: the end of the file.
  assert.deepEqual(planYamlInsert(PROM, 3, 8, parseCatalogPath("storage.tsdb.out_of_order_time_window")), {
    kind: "insert",
    line: 20,
    replace: false,
    indent: 0,
    toks: [{ key: "storage" }, { key: "tsdb" }, { key: "out_of_order_time_window" }],
  });
  assert.equal(yamlIndentUnit(PROM), 2);
  assert.equal(yamlIndentUnit(["a:", "    b: 1"]), 4);
});

test("yaml render: lists of mappings, scalar lists, blocks", () => {
  assert.deepEqual(renderYamlPath([{ key: "server" }, { item: true }, { key: "address" }], 4, { inline: "x" }), ["    server:", "      - address: x"]);
  assert.deepEqual(renderYamlPath([{ key: "dns" }], 2, { block: ["- 8.8.8.8"] }), ["  dns:", "    - 8.8.8.8"]);
  assert.deepEqual(renderYamlPath([{ key: "dns" }, { item: true }], 0, { inline: "1.1.1.1" }), ["dns:", "  - 1.1.1.1"]);
});

const NAMED = `options {
    directory "/var/cache/bind";
    recursion yes;
    allow-query { any; localhost; };
};
// zones
zone "example.net" {
    type master; /* primary */
    file "/etc/bind/db.example.net";
};
include "/etc/bind/named.conf.local";
`;

test("bind: outline of statements, blocks nested, address lists folded", () => {
  const out = confOutline(NAMED, "bind");
  assert.deepEqual(
    out.map((s) => [s.name, s.kind, s.detail]),
    [
      ["options", "block", ""],
      ["zone", "block", '"example.net"'],
      ["include", "statement", '"/etc/bind/named.conf.local"'],
    ],
  );
  assert.deepEqual(out[0].children.map((c) => c.name), ["directory", "recursion", "allow-query"]);
  assert.deepEqual(out[0].children[2].children, []);
  assert.deepEqual(out[1].children.map((c) => c.name), ["type", "file"]);
  assert.equal(NAMED.slice(out[1].start, out[1].end).endsWith("};"), true);
});

test("bind: cursor context and breadcrumb", () => {
  const at = (needle: string) => NAMED.indexOf(needle) + needle.length;
  const c = cursorContext("bind", NAMED, at("    rec"));
  assert.equal(c.atStart, true);
  assert.equal(c.prefix, "rec");
  assert.deepEqual(c.blocks, ["options"]);
  const v = cursorContext("bind", NAMED, at("recursion y"));
  assert.equal(v.atStart, false);
  assert.equal(v.directive, "recursion");
  assert.equal(v.prefix, "y");
  assert.deepEqual(cursorContext("bind", NAMED, at("allow-query { an")).blocks, ["options", "allow-query"]);
  assert.equal(cursorContext("bind", NAMED, at("// zo")).inComment, true);
  assert.equal(cursorContext("bind", NAMED, at("/* pri")).inComment, true);
  assert.deepEqual(confPathAt("bind", NAMED, at("recursion y")).map((s) => s.label), ["options", "recursion"]);
  assert.deepEqual(confPathAt("bind", NAMED, at("file")).map((s) => s.label), ['zone "example.net"', "file"]);
  const str = cursorContext("bind", NAMED, at('file "/etc/bind/db.ex'));
  assert.deepEqual(str.blocks, ["zone"]);
  assert.equal(str.inString, true);
  assert.equal(str.prefix, "/etc/bind/db.ex");
  assert.equal(str.directive, "file");
});

const CHRONY = `# Welcome
pool 2.debian.pool.ntp.org iburst
! old style comment
server ntp.example.org iburst prefer # nearby
makestep 1 3
rtcsync
`;

test("chrony: directive lines, outline and context", () => {
  assert.deepEqual(chronyLines(CHRONY).map((d) => [d.name, d.args.join(" ")]), [
    ["pool", "2.debian.pool.ntp.org iburst"],
    ["server", "ntp.example.org iburst prefer"],
    ["makestep", "1 3"],
    ["rtcsync", ""],
  ]);
  assert.deepEqual(chronyOutline(CHRONY).map((d) => d.kind), ["statement", "statement", "statement", "flag"]);
  const at = (needle: string) => CHRONY.indexOf(needle) + needle.length;
  assert.deepEqual(cursorContext("chrony", CHRONY, at("make")), { atStart: true, prefix: "make", blocks: [], words: [], inComment: false, inString: false });
  const v = cursorContext("chrony", CHRONY, at("ntp.example.org ib"));
  assert.equal(v.directive, "server");
  assert.equal(v.prefix, "ib");
  assert.equal(cursorContext("chrony", CHRONY, at("# near")).inComment, true);
  assert.deepEqual(confPathAt("chrony", CHRONY, at("makestep 1")).map((s) => s.label), ["makestep 1"]);
});

test("offsets map to lines and columns", () => {
  const starts = lineStarts("ab\ncd\n\nef");
  assert.deepEqual(positionAt(starts, 0), { line: 0, col: 0 });
  assert.deepEqual(positionAt(starts, 4), { line: 1, col: 1 });
  assert.deepEqual(positionAt(starts, 6), { line: 2, col: 0 });
  assert.deepEqual(positionAt(starts, 8), { line: 3, col: 1 });
});
