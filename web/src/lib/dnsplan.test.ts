// Run: npm --prefix web test. The DNS plan helpers.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  absName,
  canon,
  fqdnProblem,
  isLocked,
  isNodeLoopback,
  listenerAddressText,
  newZone,
  originKind,
  ownerProblem,
  pinSet,
  problemPlace,
  problemsAt,
  problemText,
  qualify,
  relName,
  reverseZone,
  shortName,
  unpinSet,
  zoneFields,
  zoneNameProblem,
  type Plan,
} from "./dnsplan.ts";

test("names relative to a zone", () => {
  assert.equal(absName("@", "example.net"), "example.net.");
  assert.equal(absName("www", "example.net"), "www.example.net.");
  assert.equal(absName("www", "."), "www.");
  assert.equal(relName("www.example.net.", "example.net"), "www");
  assert.equal(relName("EXAMPLE.net.", "example.net"), "@");
  assert.equal(relName("mail.example.org.", "example.net"), "mail.example.org.");
  assert.equal(qualify("mail", "example.net"), "mail.example.net.");
  assert.equal(qualify("@", "example.net"), "example.net.");
  assert.equal(qualify("mx.example.org.", "example.net"), "mx.example.org.");
  assert.equal(qualify("  ", "example.net"), "");
  assert.equal(shortName("ns1.example.net.", "example.net"), "ns1");
  assert.equal(shortName("ns1.example.org.", "example.net"), "ns1.example.org.");
});

test("name checks mirror the server's", () => {
  assert.equal(zoneNameProblem("example.net"), "");
  assert.equal(zoneNameProblem("."), "");
  assert.match(zoneNameProblem("example.net."), /trailing dot/);
  assert.match(zoneNameProblem("Example.net"), /lower case/);
  assert.match(zoneNameProblem(""), /needs a name/);
  assert.equal(ownerProblem("@"), "");
  assert.equal(ownerProblem("*.dev"), "");
  assert.equal(ownerProblem("_sip._udp"), "");
  assert.match(ownerProblem("www."), /trailing dot/);
  assert.match(ownerProblem("a b"), /Labels/);
  assert.equal(fqdnProblem("ns1.example.net."), "");
  assert.match(fqdnProblem("ns1.example.net"), /ending with a dot/);
});

test("fields per zone type", () => {
  assert.equal(zoneFields({ type: "primary", name: "example.net" }).data, true);
  assert.equal(zoneFields({ type: "primary", name: "example.net" }).primaries, false);
  assert.equal(zoneFields({ type: "secondary", name: "example.net" }).needsPrimaries, true);
  assert.equal(zoneFields({ type: "mirror", name: "." }).needsPrimaries, false);
  assert.equal(zoneFields({ type: "redirect", name: "." }).data, true);
  assert.equal(zoneFields({ type: "redirect", name: ".", primaries: [{ address: "192.0.2.1" }] }).data, false);
  assert.equal(zoneFields({ type: "forward", name: "example.net" }).forwarders, true);
  assert.equal(zoneFields({ type: "forward", name: "example.net" }).allowTransfer, false);
  assert.equal(zoneFields({ type: "static-stub", name: "example.net" }).staticServers, true);
  assert.equal(zoneFields({ type: "secondary", name: "example.net" }).dnssec, true);
  assert.equal(zoneFields({ type: "stub", name: "example.net" }).dnssec, false);
});

test("a new primary zone validates as it stands", () => {
  const z = newZone({ name: "example.net", type: "primary", ns: "ns1", nsAddress: "192.0.2.53" });
  assert.equal(z.soa?.mname, "ns1.example.net.");
  assert.equal(z.soa?.rname, "hostmaster.example.net.");
  assert.deepEqual(z.records, [
    { owner: "@", type: "NS", data: ["ns1.example.net."] },
    { owner: "ns1", type: "A", data: ["192.0.2.53"] },
  ]);
  const v6 = newZone({ name: "example.net", type: "primary", ns: "ns1", nsAddress: "2001:db8::53" });
  assert.equal(v6.records?.[1].type, "AAAA");
  // An outside name server needs no glue.
  const out = newZone({ name: "example.net", type: "primary", ns: "ns.example.org.", nsAddress: "192.0.2.53" });
  assert.equal(out.records?.length, 1);
  const sec = newZone({ name: "example.net", type: "secondary", primaries: [{ address: "192.0.2.1", key: "xfr" }] });
  assert.equal(sec.soa, undefined);
  assert.deepEqual(sec.primaries, [{ address: "192.0.2.1", key: "xfr" }]);
  const fwd = newZone({ name: "example.net", type: "forward", forwarders: [{ address: "192.0.2.1" }], forward: "only" });
  assert.equal(fwd.forward, "only");
  const ss = newZone({ name: "example.net", type: "static-stub", serverAddresses: ["192.0.2.1"] });
  assert.deepEqual(ss.server_addresses, ["192.0.2.1"]);
});

test("reverse zones of a prefix", () => {
  assert.equal(reverseZone("192.0.2.0/24"), "2.0.192.in-addr.arpa");
  assert.equal(reverseZone("198.51.0.0/16"), "51.198.in-addr.arpa");
  assert.equal(reverseZone("192.0.2.0/25"), "");
  assert.equal(reverseZone("2001:db8::/32"), "8.b.d.0.1.0.0.2.ip6.arpa");
  assert.equal(reverseZone("2001:db8::/30"), "");
  assert.equal(reverseZone("bogus"), "");
});

test("origins and overrides", () => {
  assert.equal(originKind({}), "admin");
  assert.equal(originKind({ origin: { kind: "generated" } }), "generated");
  assert.equal(isLocked({ origin: { kind: "generated" } }), true);
  assert.equal(isLocked({ origin: { kind: "imported" }, pinned: true }), false);
  assert.equal(isLocked({ origin: { kind: "admin" } }), false);
  const set = { owner: "pcscf", type: "A", data: ["192.0.2.10"], origin: { kind: "generated", source: "core-1", reason: "P-CSCF" } };
  const pinned = pinSet(set);
  assert.equal(pinned.pinned, true);
  assert.deepEqual(pinned.origin, set.origin);
  assert.equal("pinned" in unpinSet(pinned), false);
});

test("problems by field path", () => {
  const ps = [
    { field: "zones[0].soa.mname", message: "bad mname", severity: "error" },
    { field: "zones[0].records[1].data[0]", message: "bad data", severity: "error" },
    { field: "zones[10].name", message: "other zone", severity: "warning" },
  ];
  assert.equal(problemsAt(ps, "zones[0]").length, 2);
  assert.equal(problemsAt(ps, "zones[1]").length, 0);
  assert.equal(problemsAt(ps, "zones[0].soa.mname", true).length, 1);
  assert.equal(problemText(ps, "zones[0].records[1].data[0]"), "bad data");
  const plan = { schema: 1, server: { listeners: [], recursion: { enabled: false, dnssec_validation: "auto" }, logging: {}, statistics: { enabled: false } }, zones: [{ name: "example.net", type: "primary" }] } as Plan;
  assert.deepEqual(problemPlace(plan, "zones[0].records[1].data[0]"), { to: "/zones/$zone", zone: "example.net", tab: "records", label: "example.net: Records" });
  assert.equal(problemPlace(plan, "zones[0].soa.mname").tab, "settings");
  assert.equal(problemPlace(plan, "zones[0].dnssec.policy").tab, "dnssec");
  assert.equal(problemPlace(plan, "server.keys[0].name").tab, "tsig");
  assert.equal(problemPlace(plan, "server.recursion.forwarders[0]").tab, "recursion");
  assert.equal(problemPlace(plan, "server.extra[2].value").tab, "options");
  assert.equal(problemPlace(plan, "views[0].name").tab, "views");
  assert.equal(problemPlace(plan, "dnssec_policies[0].keys").to, "/dnssec");
  assert.deepEqual(problemPlace(plan, "server.name_servers[1].node"), { to: "/server", tab: "listeners", label: "DNS server: Name servers" });
  assert.equal(problemPlace(plan, "server.listeners[2].node").tab, "listeners");
});

test("node-loopback listeners have no address", () => {
  assert.ok(isNodeLoopback({ node: "loopback" }));
  assert.ok(!isNodeLoopback({ node: "floating" }));
  assert.ok(!isNodeLoopback({}));
  assert.equal(listenerAddressText(""), "this node's loopback");
  assert.equal(listenerAddressText("192.0.2.53"), "192.0.2.53");
});

test("canon ignores what the API omits", () => {
  assert.equal(canon({ b: 1, a: [], c: "", d: false, e: null, f: {} }), canon({ b: 1 }));
  assert.notEqual(canon({ a: [1] }), canon({ a: [2] }));
  assert.equal(canon({ x: { z: 1, y: 2 } }), canon({ x: { y: 2, z: 1 } }));
});
