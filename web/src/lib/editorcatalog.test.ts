// Run: npm --prefix web test. The settings catalog in the Advanced editor:
// directive scopes, snippets, hover text, search and the light checks.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  bindSnippet,
  chronySnippet,
  directiveOf,
  findDirective,
  hoverMarkdown,
  lintConf,
  searchEntries,
  statementEntries,
  valueChoices,
  yamlValue,
  type Entry,
} from "./editorcatalog.ts";

const bind = (key: string, type: string, syntax: string, extra: Partial<Entry> = {}): Entry => ({
  key,
  kind: "bind",
  name: key.split(/[:.]/).pop()!,
  type,
  // As the catalog writes it: what it does, then the grammar.
  description: `What it does.\n\nSyntax: ${syntax}`,
  ...extra,
});

const BIND: Entry[] = [
  bind("bind:options", "string", "options { ... };"),
  bind("bind:zone", "string", "zone <string> [ <class> ] { type primary; file <quoted_string>; ... };"),
  bind("bind:acl", "string", "acl <string> { <address_match_element>; ... };"),
  bind("bind:include", "string", "include <quoted_string>;"),
  bind("bind:options.recursion", "enum", "recursion <boolean>;", { values: ["yes", "no"], default: "yes" }),
  bind("bind:options.check-names", "enum", "check-names ( primary | master | secondary | slave | response ) ( fail | warn | ignore );", {
    values: ["primary", "response ) ( fail", "warn"],
  }),
  bind("bind:options.listen-on", "string", "listen-on [ port <integer> ] [ tls <string> ] { <address_match_element>; ... };"),
  bind("bind:options.forward", "enum", "forward ( first | only );", { values: ["first", "only"] }),
  bind("bind:options.max-cache-size", "string", "max-cache-size ( default | unlimited | <sizeval> | <percentage> );"),
  bind("bind:options.forwarders", "string", "forwarders [ port <integer> ] { ( <ipv4_address> | <ipv6_address> ) [ port <integer> ]; ... };"),
  bind("bind:zone.file", "string", "file <quoted_string>;"),
  bind("bind:zone.notify-delay", "int", "notify-delay <integer>;", { default: "5" }),
  bind("bind:zone.forward", "enum", "forward ( first | only );", { values: ["first", "only"] }),
];

const CHRONY: Entry[] = [
  { key: "chrony:server", kind: "chrony", name: "server", type: "string", example: "presend 9" },
  { key: "chrony:makestep", kind: "chrony", name: "makestep", type: "string", example: "makestep 0.1 3" },
  {
    key: "chrony:driftfile",
    kind: "chrony",
    name: "driftfile",
    type: "string",
    default_text: "no drift file",
    example: "driftfile @CHRONYVARDIR@/drift",
    url: "https://example.org/chrony",
  },
  { key: "chrony:rtcsync", kind: "chrony", name: "rtcsync", type: "flag" },
  { key: "chrony:allow", kind: "chrony", name: "allow", type: "string", description: "Syntax: allow [all] [subnet]\n\nAllows NTP clients." },
];

test("directives: name and scope from the catalog key", () => {
  assert.deepEqual(directiveOf(BIND[4]), { name: "recursion", block: "options" });
  assert.deepEqual(directiveOf(BIND[0]), { name: "options", block: null });
  assert.deepEqual(directiveOf(CHRONY[1]), { name: "makestep", block: null });
  const y = directiveOf({ key: "yaml:scrape_configs[].static_configs[].targets", kind: "yaml", name: "targets", type: "list" });
  assert.equal(y.name, "targets");
  assert.equal(y.path?.length, 5);
});

test("BIND statements fit their block", () => {
  const names = (blocks: string[]) => statementEntries("bind", BIND, blocks).map((e) => directiveOf(e).name);
  assert.deepEqual(names([]), ["options", "zone", "acl", "include"]);
  assert.deepEqual(names(["options"]), ["recursion", "check-names", "listen-on", "forward", "max-cache-size", "forwarders"]);
  assert.deepEqual(names(["zone"]), ["file", "notify-delay", "forward"]);
  assert.deepEqual(names(["options", "allow-query"]), []);
  assert.ok(names(["view"]).includes("zone"));
  assert.equal(findDirective("bind", BIND, ["zone"], "forward")?.key, "bind:zone.forward");
  assert.equal(findDirective("chrony", CHRONY, [], "rtcsync")?.key, "chrony:rtcsync");
});

test("BIND snippets follow the Syntax line", () => {
  const s = (key: string) => bindSnippet(BIND.find((e) => e.key === key)!);
  assert.equal(s("bind:options"), "options {\n\t$0\n};");
  assert.equal(s("bind:zone"), 'zone "${1:example.org}" {\n\ttype primary;\n\tfile "$2";\n};');
  assert.equal(s("bind:acl"), "acl ${1:name} { ${2:any}; };");
  assert.equal(s("bind:include"), 'include "$1";');
  assert.equal(s("bind:options.recursion"), "recursion ${1|yes,no|};");
  assert.equal(s("bind:options.check-names"), "check-names ${1|primary,master,secondary,slave,response|} ${2|fail,warn,ignore|};");
  assert.equal(s("bind:options.listen-on"), "listen-on { ${1:any}; };");
  assert.equal(s("bind:options.max-cache-size"), "max-cache-size ${1|default,unlimited|};");
  assert.equal(s("bind:options.forwarders"), "forwarders { ${1:127.0.0.1}; };");
  assert.equal(s("bind:zone.notify-delay"), "notify-delay ${1:5};");
  assert.deepEqual(valueChoices(BIND[5]), ["primary", "warn"]);
});

test("chrony snippets: directive and arguments", () => {
  const s = (name: string) => chronySnippet(CHRONY.find((e) => e.name === name)!);
  assert.equal(s("server"), "server ${1:ntp.example.org} iburst");
  assert.equal(s("makestep"), "makestep ${1:0.1 3}");
  assert.equal(s("driftfile"), "driftfile ${1:/var/lib/chrony/drift}");
  assert.equal(s("rtcsync"), "rtcsync");
  assert.equal(s("allow"), "allow $1");
});

test("YAML values: defaults, choices, lists and example blocks", () => {
  const e = (x: Partial<Entry>): Entry => ({ key: "yaml:a.b", kind: "yaml", name: "b", type: "string", ...x });
  assert.deepEqual(yamlValue(e({ type: "int", default: "38412" })), { inline: "${1:38412}" });
  assert.deepEqual(yamlValue(e({ type: "bool", default: "true" })), { inline: "${1|true,false|}" });
  assert.deepEqual(yamlValue(e({ type: "enum", values: ["debug", "info"], default: "info" })), { inline: "${1|info,debug|}" });
  assert.deepEqual(yamlValue(e({ example: "70" })), { inline: '"${1:70}"' });
  assert.deepEqual(yamlValue(e({ type: "list", example: "192.0.2.5" })), { inline: "${1:192.0.2.5}" });
  assert.deepEqual(yamlValue(e({ type: "list", example: "- a\n- b" })), { block: ["- ${1:a}"] });
  assert.deepEqual(yamlValue(e({ type: "section", example: "value: 3240" })), { block: ["value: 3240$0"] });
  assert.deepEqual(yamlValue(e({ type: "section" })), { block: ["$0"] });
});

test("hover text: name, type, default, syntax, values, link", () => {
  const md = hoverMarkdown(BIND[4], "BIND");
  assert.match(md, /^\*\*recursion\*\* · `enum` · default: `yes`/);
  assert.match(md, /```\nrecursion <boolean>;\n```/);
  assert.match(md, /What it does\./);
  assert.match(md, /Values: `yes` · `no`/);
  const ch = hoverMarkdown(CHRONY[2], "chrony");
  assert.match(ch, /default: no drift file/);
  assert.match(ch, /\[chrony documentation ↗\]\(https:\/\/example\.org\/chrony\)/);
  assert.match(hoverMarkdown({ key: "chrony:x", kind: "chrony", name: "x", type: "string", description: "a_b *c*" }), /a\\_b \\\*c\\\*/);
});

test("Insert option search ranks names over descriptions", () => {
  const hits = searchEntries(BIND, "forward");
  assert.deepEqual(hits.slice(0, 2).map((e) => e.key).sort(), ["bind:options.forward", "bind:zone.forward"]);
  assert.equal(hits[2].key, "bind:options.forwarders");
  assert.deepEqual(searchEntries(BIND, "forward zone").map((e) => e.key), ["bind:zone.forward"]);
  assert.equal(searchEntries(BIND, "what it does").length, BIND.length);
  assert.equal(searchEntries(BIND, "forward", (e) => e.key.startsWith("bind:zone"))[0].key, "bind:zone.forward");
});

test("checks: unknown directives, values off the list", () => {
  const chrony = "server a iburst\nmakestp 1 3\n# x\n";
  assert.deepEqual(lintConf("chrony", chrony, CHRONY).map((p) => chrony.slice(p.start, p.end)), ["makestp"]);
  const named = "options {\n  recursion maybe;\n  forward only;\n};\nzone \"x\" { forward sometimes; };\n";
  assert.deepEqual(lintConf("bind", named, BIND).map((p) => named.slice(p.start, p.end)), ["maybe", "sometimes"]);
  assert.deepEqual(lintConf("chrony", chrony, []), []);
});
