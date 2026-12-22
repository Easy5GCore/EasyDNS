// Run: npm --prefix web test. The DNS server page's words (a coverage test:
// every value the page shows is explained, and the lists match
// internal/dnsplan's validation) and its logic.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  BUILTIN_ACLS,
  BUILTIN_CHANNELS,
  BUILTIN_CHANNEL_TERMS,
  LISTENER_FIELD_TERMS,
  LOG_CATEGORIES,
  LOG_CATEGORY_TERMS,
  LOG_DESTINATIONS,
  LOG_DESTINATION_TERMS,
  LOG_FIELD_TERMS,
  LOG_SEVERITIES,
  LOG_SEVERITY_TERMS,
  NAME_SERVER_NODES,
  NAME_SERVER_NODE_TERMS,
  NAME_SERVER_TERMS,
  STATISTICS_TERMS,
  SYSLOG_FACILITIES,
  SYSLOG_FACILITY_TERMS,
  TSIG_STATUS_TERMS,
  VIEW_TERMS,
  aclNameProblem,
  aclReferences,
  base64Problem,
  channelNameProblem,
  hostAddresses,
  newNameServer,
  removeView,
  renameAcl,
  renameView,
  serveEverywhere,
  setListenerNode,
  severityParts,
  suggestNameServers,
  severityText,
  tsigNameProblem,
  tsigStatus,
  viewNameProblem,
  viewReferences,
  zonesWithoutViews,
  type TsigStatus,
} from "./dnsserver.ts";
import { LISTENER_NODES, LISTENER_NODE_TERMS, LISTENER_ROLE_TERMS, VALUE_TERMS } from "./dnsterms.ts";
import type { Plan } from "./dnsplan.ts";

const validateGo = readFileSync(new URL("../../../internal/dnsplan/validate.go", import.meta.url), "utf8");
const nodeGo = readFileSync(new URL("../../../internal/dnsplan/node.go", import.meta.url), "utf8");

/** goConst reads a Go string constant of node.go. */
function goConst(name: string): string {
  const m = new RegExp(`\\b${name}\\s*=\\s*"([^"]*)"`).exec(nodeGo);
  assert.ok(m, `${name} in node.go`);
  return m[1];
}

/** goStrings reads a Go []string literal of validate.go. */
function goStrings(name: string): string[] {
  const m = new RegExp(`${name}\\s*=\\s*\\[\\]string\\{([\\s\\S]*?)\\}`).exec(validateGo);
  assert.ok(m, `${name} in validate.go`);
  return [...m[1].matchAll(/"([^"]+)"/g)].map((x) => x[1]);
}

/** oneOfValues reads the values a c.oneOf call of validate.go allows. */
function oneOfValues(field: string): string[] {
  const m = new RegExp(`c\\.oneOf\\("${field.replace(/\./g, "\\.")}", [^,]+, ([^)]*)\\)`).exec(validateGo);
  assert.ok(m, `oneOf ${field} in validate.go`);
  return [...m[1].matchAll(/"([^"]+)"/g)].map((x) => x[1]);
}

function explained(terms: Record<string, { label: string; help: string }>, words: readonly string[], what: string) {
  for (const w of words) {
    const t = terms[w];
    assert.ok(t, `${what} "${w}" has no explanation`);
    assert.ok(t.label.trim() && t.help.trim().length > 10, `${what} "${w}" is explained in words`);
  }
}

test("the lists match the plan's validation", () => {
  assert.deepEqual([...LOG_CATEGORIES], goStrings("logCategories"));
  assert.deepEqual([...SYSLOG_FACILITIES], goStrings("syslogFacilities"));
  const builtin = /builtinChannels = map\[string\]bool\{([^}]*)\}/.exec(validateGo)![1];
  assert.deepEqual([...builtin.matchAll(/"([^"]+)"/g)].map((x) => x[1]).sort(), [...BUILTIN_CHANNELS].sort());
  const acls = /builtinACLs = map\[string\]bool\{([^}]*)\}/.exec(validateGo)![1];
  assert.deepEqual([...acls.matchAll(/"([^"]+)"/g)].map((x) => x[1]).sort(), [...BUILTIN_ACLS].sort());
  // Severities: the words of reSeverity.
  const sev = /reSeverity\s*=\s*regexp\.MustCompile\(`\^\(([^`]*)\)\$`\)/.exec(validateGo)![1];
  assert.deepEqual(sev.replace(/\(.*$/, "").split("|").filter(Boolean), [...LOG_SEVERITIES]);
  for (const d of LOG_DESTINATIONS) assert.ok(validateGo.includes(`case "${d}"`) || validateGo.includes(`"${d}":`) || validateGo.includes(`, "${d}"`), d);
  // A listener's node: "" (both nodes), a, b, floating, loopback; a name
  // server's: a or b.
  const a = goConst("NodeA");
  const b = goConst("NodeB");
  assert.deepEqual([...LISTENER_NODES].sort(), ["", a, b, goConst("NodeFloating"), goConst("NodeLoopback")].sort());
  assert.deepEqual([...NAME_SERVER_NODES], [a, b]);
});

test("every word the page shows is explained", () => {
  explained(LOG_DESTINATION_TERMS, LOG_DESTINATIONS, "destination");
  explained(LOG_SEVERITY_TERMS, ["", ...LOG_SEVERITIES], "severity");
  explained(SYSLOG_FACILITY_TERMS, ["", ...SYSLOG_FACILITIES], "facility");
  explained(LOG_CATEGORY_TERMS, LOG_CATEGORIES, "category");
  explained(BUILTIN_CHANNEL_TERMS, BUILTIN_CHANNELS, "built-in channel");
  explained(LOG_FIELD_TERMS, Object.keys(LOG_FIELD_TERMS), "logging field");
  explained(STATISTICS_TERMS, Object.keys(STATISTICS_TERMS), "statistics field");
  explained(LISTENER_FIELD_TERMS, ["address", "port", "role", "node", "service"], "listener field");
  explained(LISTENER_ROLE_TERMS, ["auth", "recursive", "both"], "listener role");
  explained(LISTENER_NODE_TERMS, LISTENER_NODES, "listener node");
  explained(NAME_SERVER_TERMS, ["name", "node"], "name server field");
  explained(NAME_SERVER_NODE_TERMS, NAME_SERVER_NODES, "name server node");
  const statuses: TsigStatus[] = ["in_draft", "in_force", "pending", "unused", "no_secret", "added", "removed"];
  explained(TSIG_STATUS_TERMS, statuses, "TSIG key state");
  explained(VIEW_TERMS, Object.keys(VIEW_TERMS), "view field");
  explained(VALUE_TERMS.forward, ["", ...oneOfValues("server.recursion.forward")], "forward");
  explained(VALUE_TERMS.dnssec_validation, oneOfValues("server.recursion.dnssec_validation"), "dnssec-validation");
  explained(VALUE_TERMS.notify, ["", ...oneOfValues("server.notify")], "notify");
  explained(VALUE_TERMS.recursion, ["", "yes", "no"], "view recursion");
});

test("severities: debug levels", () => {
  assert.deepEqual(severityParts("debug 3"), { word: "debug", level: "3" });
  assert.deepEqual(severityParts("debug"), { word: "debug", level: "" });
  assert.deepEqual(severityParts("info"), { word: "info", level: "" });
  assert.deepEqual(severityParts(""), { word: "", level: "" });
  assert.equal(severityText("debug", "03"), "debug 3");
  assert.equal(severityText("debug", ""), "debug");
  assert.equal(severityText("debug", "x"), "debug");
  assert.equal(severityText("notice", "3"), "notice");
});

test("host addresses for listeners", () => {
  const links = [
    { name: "lo", addresses: [{ cidr: "127.0.0.1/8", scope: "host" }, { cidr: "::1/128", scope: "host" }] },
    { name: "ens18", addresses: [{ cidr: "2001:db8::53/64", scope: "global" }, { cidr: "fe80::1/64", scope: "link" }, { cidr: "192.0.2.53/24", scope: "global" }] },
    { name: "dns-auth", addresses: [{ cidr: "192.0.2.53/32", scope: "global" }] },
  ];
  assert.deepEqual(hostAddresses(links), [
    { address: "127.0.0.1", link: "lo" },
    { address: "192.0.2.53", link: "ens18" },
    { address: "::1", link: "lo" },
    { address: "2001:db8::53", link: "ens18" },
  ]);
  assert.deepEqual(hostAddresses(undefined), []);
});

test("a listener's node in an HA pair", () => {
  const l = { address: "192.0.2.53", port: 53, role: "auth", service: "dns-auth" };
  assert.deepEqual(setListenerNode(l, "floating"), { ...l, node: "floating" });
  assert.deepEqual(setListenerNode({ ...l, node: "a" }, ""), l, "both nodes: the plan omits the node");
  assert.deepEqual(setListenerNode(l, "loopback"), { address: "", port: 53, role: "auth", node: "loopback" }, "the node loopback has no address and no service");
  assert.deepEqual(setListenerNode({ address: "", role: "both", node: "loopback" }, "b"), { address: "", role: "both", node: "b" });
});

test("the HA pair's name servers", () => {
  const p = plan();
  assert.deepEqual(suggestNameServers(p), [
    { name: "ns1.example.net.", node: "a" },
    { name: "ns2.example.net.", node: "b" },
  ]);
  // Reverse zones and non-primary zones are skipped; none = no suggestion.
  p.zones = [
    { name: "2.0.192.in-addr.arpa", type: "primary" },
    { name: "example.org", type: "secondary", primaries: [{ address: "198.51.100.53" }] },
    { name: "Example.COM.", type: "primary" },
  ] as Plan["zones"];
  assert.deepEqual(suggestNameServers(p).map((n) => n.name), ["ns1.example.com.", "ns2.example.com."]);
  p.zones = p.zones.slice(0, 2);
  assert.deepEqual(suggestNameServers(p), []);
  assert.deepEqual(newNameServer([]), { name: "", node: "a" });
  assert.deepEqual(newNameServer([{ name: "ns1.example.net.", node: "a" }]), { name: "", node: "b" });
  assert.deepEqual(newNameServer([{ name: "ns1.example.net.", node: "a" }, { name: "ns2.example.net.", node: "b" }]), { name: "", node: "a" });
});

test("TSIG key states", () => {
  const k = { in_draft: true, in_force: true, pending: false, secret_set: true };
  assert.deepEqual(tsigStatus(k, true), ["in_force", "in_draft"]);
  assert.deepEqual(tsigStatus(k, false), ["in_force", "removed"]);
  assert.deepEqual(tsigStatus({ ...k, in_draft: false, in_force: false }, false), ["unused"]);
  assert.deepEqual(tsigStatus({ ...k, in_draft: false, in_force: false }, true), ["added"]);
  assert.deepEqual(tsigStatus({ ...k, pending: true }, true), ["in_force", "in_draft", "pending"]);
  assert.deepEqual(tsigStatus(undefined, true), ["added", "no_secret"]);
  assert.equal(tsigNameProblem("xfr-secondary", []), "");
  assert.match(tsigNameProblem("Xfr", []), /Lower-case/);
  assert.match(tsigNameProblem("a", ["a"]), /already/);
  assert.equal(base64Problem("c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0MTI="), "");
  assert.match(base64Problem("not base64!"), /base64/);
  assert.match(base64Problem(""), /Paste/);
});

test("names", () => {
  assert.equal(aclNameProblem("clients", []), "");
  assert.match(aclNameProblem("any", []), /built-in/);
  assert.match(aclNameProblem("-x", []), /letters/);
  assert.match(aclNameProblem("a", ["a"]), /already/);
  assert.equal(viewNameProblem("internal", []), "");
  assert.match(viewNameProblem("Internal", []), /lower-case/);
  assert.equal(channelNameProblem("queries_log", []), "");
  assert.match(channelNameProblem("null", []), /built-in/);
});

function plan(): Plan {
  return {
    schema: 1,
    server: {
      listeners: [{ address: "192.0.2.53", role: "both" }],
      recursion: { enabled: true, allow_recursion: ["clients", "!blocked"], dnssec_validation: "auto" },
      allow_query: ["any"],
      allow_transfer: ["! clients"],
      acls: [
        { name: "clients", elements: ["192.0.2.0/24"] },
        { name: "blocked", elements: ["198.51.100.7"] },
        { name: "both", elements: ["clients", "blocked"] },
      ],
      logging: {},
      statistics: { enabled: true, address: "127.0.0.1", port: 8053, allow: ["clients"] },
      extra: [{ name: "allow-query-cache", value: "{ clients; }" }, { name: "max-cache-size", value: "256m" }],
    },
    views: [
      { name: "internal", match_clients: ["clients"] },
      { name: "external", match_clients: ["any"] },
    ],
    zones: [
      {
        name: "example.net",
        type: "primary",
        views: ["internal", "external"],
        allow_update: ["key ddns", "clients"],
        records: [{ owner: "host", type: "A", data: ["192.0.2.9"], scope: "host-local", views: ["internal"] }],
      },
      { name: "example.org", type: "primary", views: ["internal"] },
    ],
  } as Plan;
}

test("ACL references and renames", () => {
  const p = plan();
  const r = aclReferences(p, "clients");
  assert.deepEqual(r.lists, [
    "server.recursion.allow_recursion[0]",
    "server.allow_transfer[0]",
    "server.statistics.allow[0]",
    "server.acls[2].elements[0]",
    "views[0].match_clients[0]",
    "zones[0].allow_update[1]",
  ]);
  assert.deepEqual(r.extra, ["server.extra[0].value"]);
  assert.deepEqual(aclReferences(p, "client").lists, []);
  assert.equal(renameAcl(p, "clients", "lan"), 6);
  assert.equal(p.server.acls![0].name, "lan");
  assert.deepEqual(p.server.allow_transfer, ["!lan"]);
  assert.deepEqual(p.server.recursion.allow_recursion, ["lan", "!blocked"]);
  assert.deepEqual(aclReferences(p, "clients").lists, []);
});

test("view references, renames and removal", () => {
  const p = plan();
  assert.deepEqual(viewReferences(p, "internal"), ["zones[0].views[0]", "zones[0].records[0].views[0]", "zones[1].views[0]"]);
  assert.equal(renameView(p, "internal", "lan"), 3);
  assert.deepEqual(p.zones[0].views, ["lan", "external"]);
  assert.deepEqual(p.zones[0].records![0].views, ["lan"]);
  const gone = removeView(p, "lan");
  assert.deepEqual(gone, { zones: ["example.org"], sets: ["host A in example.net"] });
  assert.deepEqual(p.views!.map((v) => v.name), ["external"]);
  assert.deepEqual(zonesWithoutViews(p), ["example.org"]);
  assert.equal(serveEverywhere(p, "external"), 1);
  assert.deepEqual(zonesWithoutViews(p), []);
  // The last view gone: no zone names a view any more.
  const last = removeView(p, "external");
  assert.deepEqual(last.zones, []);
  assert.ok(p.zones.every((z) => !z.views));
});
