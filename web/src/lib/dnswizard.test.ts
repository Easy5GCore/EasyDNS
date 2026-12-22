// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { Plan } from "./dnsplan.ts";
import {
  MODES,
  MODE_TERMS,
  WIZARD_STEPS,
  WIZARD_STEP_TITLES,
  applyFirstZone,
  applyListeners,
  applyResolver,
  firstZones,
  hostAddresses,
  isLinkLocal,
  isKeptListener,
  isLoopback,
  listenerPicks,
  resolverAnswers,
  reverseOf,
  setListener,
  stepOfField,
  wizardSteps,
  zoneAnswersOK,
  zoneDefaults,
  zoneProblems,
  type ZoneAnswers,
} from "./dnswizard.ts";

/** The plan a fresh appliance starts with (internal/dnsplan Default). */
function defaultPlan(): Plan {
  return {
    schema: 1,
    server: {
      listeners: [
        { address: "127.0.0.1", port: 53, role: "both" },
        { address: "::1", port: 53, role: "both" },
      ],
      recursion: { enabled: true, allow_recursion: ["localhost"], dnssec_validation: "auto" },
      allow_transfer: ["none"],
      logging: {} as Plan["server"]["logging"],
      statistics: { enabled: true, address: "127.0.0.1", port: 8053, allow: ["127.0.0.1"] } as Plan["server"]["statistics"],
    },
    zones: [],
  };
}

const links = [
  { name: "lo", addresses: [{ cidr: "127.0.0.1/8" }, { cidr: "::1/128" }] },
  {
    name: "ens18",
    addresses: [{ cidr: "192.0.2.53/24" }, { cidr: "fe80::be24:11ff:fe00:1/64" }, { cidr: "2001:db8::53/64", dynamic: true }],
  },
  { name: "ens19", addresses: [{ cidr: "198.51.100.53/24" }, { cidr: "192.0.2.53/24" }] },
];

test("the steps, their titles and the modes", () => {
  // Standalone is unchanged; Integrated pairs appliances after the resolver.
  assert.deepEqual(wizardSteps("standalone"), ["mode", "listeners", "resolver", "zone", "review", "deploy"]);
  assert.deepEqual(wizardSteps("integrated"), ["mode", "listeners", "resolver", "appliances", "zone", "review", "deploy"]);
  for (const s of WIZARD_STEPS) assert.ok(WIZARD_STEP_TITLES[s]);
  for (const m of MODES) assert.ok(MODE_TERMS[m].label && MODE_TERMS[m].help);
  assert.match(MODE_TERMS.integrated.help, /pair/);
  assert.doesNotMatch(MODE_TERMS.integrated.help, /Pairing comes in a later release/);
});

test("host addresses: no loopback, no link-local, each once, IPv4 first", () => {
  const hs = hostAddresses(links);
  assert.deepEqual(hs.map((h) => h.address), ["192.0.2.53", "198.51.100.53", "2001:db8::53"]);
  assert.equal(hs[0].link, "ens18");
  assert.equal(hs[0].prefix, 24);
  assert.equal(hs[2].dynamic, true);
  assert.equal(hs[2].family, 6);
  assert.deepEqual(hostAddresses(undefined), []);
  assert.ok(isLoopback("::1") && isLoopback("127.0.0.53") && !isLoopback("192.0.2.1"));
  assert.ok(isLinkLocal("fe80::1") && isLinkLocal("febf::1") && !isLinkLocal("fec0::1") && !isLinkLocal("2001:db8::1"));
});

test("listeners: applied on the default plan, loopback kept, each address once", () => {
  const p = applyListeners(defaultPlan(), [
    { address: "192.0.2.53", role: "both" },
    { address: "2001:db8::53", role: "auth" },
    { address: "192.0.2.53", role: "recursive" },
  ]);
  assert.deepEqual(p.server.listeners, [
    { address: "127.0.0.1", port: 53, role: "both" },
    { address: "::1", port: 53, role: "both" },
    { address: "192.0.2.53", port: 53, role: "both" },
    { address: "2001:db8::53", port: 53, role: "auth" },
  ]);
  assert.equal(defaultPlan().server.listeners.length, 2, "the input plan is untouched");
  assert.deepEqual(listenerPicks(p), [
    { address: "192.0.2.53", role: "both" },
    { address: "2001:db8::53", role: "auth" },
  ]);
  // Toggling one address: its role changes in place, then it goes.
  const q = setListener(p, "192.0.2.53", "recursive");
  assert.deepEqual(listenerPicks(q).map((l) => [l.address, l.role]), [["192.0.2.53", "recursive"], ["2001:db8::53", "auth"]]);
  const r = setListener(q, "192.0.2.53", null);
  assert.deepEqual(listenerPicks(r).map((l) => l.address), ["2001:db8::53"]);
  // A plan without loopback gets it back; a listener keeps its service.
  const bare = defaultPlan();
  bare.server.listeners = [{ address: "192.0.2.10", port: 53, role: "auth", service: "dns-auth" }];
  const s = applyListeners(bare, [{ address: "192.0.2.10", role: "both" }]);
  assert.equal(s.server.listeners.length, 3);
  assert.equal(s.server.listeners[2].service, "dns-auth");
  assert.equal(s.server.listeners[2].role, "both");
});

test("listeners: an HA pair's node-loopback listener and nodes are kept", () => {
  const p = defaultPlan();
  p.server.listeners = [
    { address: "127.0.0.1", port: 53, role: "both" },
    { address: "", role: "auth", node: "loopback" },
    { address: "192.0.2.53", port: 53, role: "auth", node: "floating", service: "dns-auth" },
  ];
  assert.ok(isKeptListener(p.server.listeners[1]));
  assert.deepEqual(listenerPicks(p), [{ address: "192.0.2.53", role: "auth" }]);
  const q = setListener(p, "198.51.100.53", "recursive");
  assert.deepEqual(q.server.listeners, [
    { address: "127.0.0.1", port: 53, role: "both" },
    { address: "", role: "auth", node: "loopback" },
    { address: "192.0.2.53", port: 53, role: "auth", node: "floating", service: "dns-auth" },
    { address: "198.51.100.53", port: 53, role: "recursive" },
  ]);
});

test("resolver: answers read from and written to the plan", () => {
  const a = resolverAnswers(defaultPlan());
  assert.deepEqual(a, { recursion: true, forwarders: [], forward: "", allowQuery: [], allowRecursion: ["localhost"], dnssecValidation: "auto" });
  const p = applyResolver(defaultPlan(), {
    recursion: true,
    forwarders: [{ address: "198.51.100.53" }],
    forward: "only",
    allowQuery: ["localhost", "localnets"],
    allowRecursion: ["localhost", "localnets"],
    dnssecValidation: "no",
  });
  assert.deepEqual(p.server.recursion, {
    enabled: true,
    allow_recursion: ["localhost", "localnets"],
    dnssec_validation: "no",
    forwarders: [{ address: "198.51.100.53" }],
    forward: "only",
  });
  assert.deepEqual(p.server.allow_query, ["localhost", "localnets"]);
  const off = applyResolver(p, { ...resolverAnswers(p), recursion: false, forwarders: [], forward: "", allowQuery: [] });
  assert.equal(off.server.recursion.enabled, false);
  assert.equal(off.server.recursion.forwarders, undefined);
  assert.equal(off.server.recursion.forward, undefined);
  assert.equal(off.server.allow_query, undefined, "an empty list is BIND's default");
  assert.deepEqual(resolverAnswers(off).allowRecursion, ["localhost", "localnets"]);
  // A new forwarder row starts empty and stays while it is typed in.
  const row = applyResolver(p, { ...resolverAnswers(p), forwarders: [...resolverAnswers(p).forwarders, { address: "" }] });
  assert.equal(row.server.recursion.forwarders?.length, 2);
});

const zoneA = (over: Partial<ZoneAnswers> = {}): ZoneAnswers => ({
  name: "example.net",
  ns: "ns1",
  nsAddress: "192.0.2.53",
  reverse: false,
  records: [],
  ...over,
});

test("first zone: a primary zone with its SOA, NS, glue and first records", () => {
  const withListener = applyListeners(defaultPlan(), [{ address: "192.0.2.53", role: "both" }]);
  assert.deepEqual(zoneDefaults(withListener), { name: "", ns: "ns1", nsAddress: "192.0.2.53", reverse: false, records: [] });
  const zs = firstZones(zoneA({ records: [{ owner: "www", address: "192.0.2.80" }, { owner: "ns1", address: "2001:db8::53" }] }));
  assert.equal(zs.length, 1);
  const z = zs[0];
  assert.equal(z.type, "primary");
  assert.equal(z.soa?.mname, "ns1.example.net.");
  assert.deepEqual(z.records, [
    { owner: "@", type: "NS", data: ["ns1.example.net."] },
    { owner: "ns1", type: "A", data: ["192.0.2.53"] },
    { owner: "www", type: "A", data: ["192.0.2.80"] },
    { owner: "ns1", type: "AAAA", data: ["2001:db8::53"] },
  ]);
});

test("first zone: the reverse zone of the name server's network", () => {
  assert.deepEqual(reverseOf("192.0.2.53"), { zone: "2.0.192.in-addr.arpa", owner: "53" });
  const v6 = reverseOf("2001:db8::53");
  assert.equal(v6?.zone, "0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa");
  assert.equal(v6?.owner, "3.5.0.0.0.0.0.0.0.0.0.0.0.0.0.0");
  const zs = firstZones(zoneA({ reverse: true }));
  assert.equal(zs.length, 2);
  assert.equal(zs[1].name, "2.0.192.in-addr.arpa");
  assert.equal(zs[1].soa?.rname, "hostmaster.example.net.");
  assert.deepEqual(zs[1].records, [
    { owner: "@", type: "NS", data: ["ns1.example.net."] },
    { owner: "53", type: "PTR", data: ["ns1.example.net."] },
  ]);
});

test("first zone: problems, skipping, and re-running without duplicates", () => {
  assert.equal(zoneAnswersOK(zoneA()), true);
  assert.equal(zoneAnswersOK(zoneA({ name: "" })), false);
  assert.match(zoneProblems(zoneA({ name: "Example.net." })).name, /trailing dot/);
  assert.match(zoneProblems(zoneA({ nsAddress: "" })).nsAddress, /glue/);
  assert.equal(zoneProblems(zoneA({ ns: "ns.example.org.", nsAddress: "" })).nsAddress, "", "an outside name server needs no glue");
  assert.match(zoneProblems(zoneA({ nsAddress: "192.0.2.300" })).nsAddress, /Not an IPv4/);
  assert.match(zoneProblems(zoneA({ records: [{ owner: "www", address: "nope" }] })).records[0], /Not an IPv4/);
  assert.equal(zoneProblems(zoneA({ records: [{ owner: "", address: "" }] })).records[0], "", "an empty row is ignored");

  // Skipping leaves the zones empty.
  const skipped = applyFirstZone(defaultPlan(), null);
  assert.deepEqual(skipped.plan.zones, []);
  assert.deepEqual(skipped.own, []);
  assert.deepEqual(applyFirstZone(defaultPlan(), zoneA({ name: "" })).plan.zones, [], "no name is a skip");

  const once = applyFirstZone(defaultPlan(), zoneA({ reverse: true }));
  assert.deepEqual(once.plan.zones.map((z) => z.name), ["example.net", "2.0.192.in-addr.arpa"]);
  assert.deepEqual(once.own, ["example.net", "2.0.192.in-addr.arpa"]);
  // The same answers again in this run replace the wizard's own zones.
  const again = applyFirstZone(once.plan, zoneA({ reverse: true }), once.own);
  assert.equal(again.plan.zones.length, 2);
  // Re-running the wizard later on a plan that has the zone: not duplicated.
  const rerun = applyFirstZone(once.plan, zoneA({ reverse: true }));
  assert.equal(rerun.plan.zones.length, 2);
  assert.deepEqual(rerun.own, []);
  // Changing the answers replaces what this run added; turning the reverse
  // zone off removes it.
  const renamed = applyFirstZone(once.plan, zoneA({ name: "example.org" }), once.own);
  assert.deepEqual(renamed.plan.zones.map((z) => z.name), ["example.org"]);
  const cleared = applyFirstZone(renamed.plan, null, renamed.own);
  assert.deepEqual(cleared.plan.zones, []);
});

test("the whole flow on the default plan", () => {
  let p = defaultPlan();
  const host = hostAddresses(links);
  p = setListener(p, host[0].address, "both");
  p = applyResolver(p, { ...resolverAnswers(p), allowRecursion: ["localhost", "localnets"], forwarders: [{ address: "198.51.100.53" }], forward: "first" });
  const z = applyFirstZone(p, { ...zoneDefaults(p), name: "example.net", reverse: true });
  p = z.plan;
  assert.deepEqual(p.server.listeners.map((l) => l.address), ["127.0.0.1", "::1", "192.0.2.53"]);
  assert.equal(p.server.recursion.enabled, true);
  assert.deepEqual(p.server.recursion.forwarders, [{ address: "198.51.100.53" }]);
  assert.deepEqual(p.zones.map((x) => x.name), ["example.net", "2.0.192.in-addr.arpa"]);
  assert.equal(p.zones[0].records?.find((r) => r.type === "A")?.data[0], "192.0.2.53");
});

test("problems map to the step that fixes them", () => {
  assert.equal(stepOfField("server.listeners[2].address"), "listeners");
  assert.equal(stepOfField("server.listeners"), "listeners");
  assert.equal(stepOfField("server.recursion.forwarders[0]"), "resolver");
  assert.equal(stepOfField("server.allow_query[1]"), "resolver");
  assert.equal(stepOfField("zones[0].soa.mname"), "zone");
  assert.equal(stepOfField("server.keys[0]"), "", "TSIG keys are fixed on the DNS server page");
  assert.equal(stepOfField("views[0]"), "");
  assert.equal(stepOfField("server.listenersx"), "");
  // With the plan: only the wizard's own zones.
  const p = applyFirstZone(defaultPlan(), zoneA()).plan;
  p.zones.unshift({ name: "other.example.net", type: "forward", forwarders: [] });
  assert.equal(stepOfField("zones[1].records[0]", p, ["example.net"]), "zone");
  assert.equal(stepOfField("zones[0].forwarders", p, ["example.net"]), "");
});
