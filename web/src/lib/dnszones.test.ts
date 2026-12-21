// Run: npm --prefix web test. The Zones pages' logic: zone states, new-zone
// checks, type changes, SOA mailboxes and durations, policy keys, history
// deltas, and the explanation of every word the pages show.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ALGORITHM_TERMS,
  BUILTIN_POLICIES,
  DRAFT_STATE_TERMS,
  FORWARD_VALUES,
  INLINE_SIGNING_VALUES,
  KEY_ROLE_TERMS,
  LIVE_STATE_TERMS,
  NOTIFY_VALUES,
  SOA_TERMS,
  ZONE_FIELD_TERMS,
  deltaEmpty,
  draftState,
  firstListenerAddress,
  humanDuration,
  liveState,
  mailboxProblem,
  mailboxRname,
  newZoneProblems,
  normZoneName,
  planOfVersion,
  policyKeys,
  rnameMailbox,
  savedSetIndex,
  typeChange,
  typesFor,
  unsavedZone,
  viewHelp,
  zoneDelta,
  zoneStatuses,
  zoneTaken,
} from "./dnszones.ts";
import { MISC_TERMS, ORIGIN_TERMS, POLICY_TERMS, VALUE_TERMS, ZONE_TYPE_TERMS } from "./dnsterms.ts";
import { ORIGIN_KINDS, ZONE_TYPES, newZone, type Plan, type Zone, type ZoneStatus } from "./dnsplan.ts";

const base = (): Plan => ({
  schema: 1,
  server: {
    listeners: [
      { address: "127.0.0.1", role: "both" },
      { address: "192.0.2.53", role: "auth" },
    ],
    recursion: { enabled: false, dnssec_validation: "auto" },
    logging: {},
    statistics: { enabled: false },
  },
  zones: [newZone({ name: "example.net", type: "primary", ns: "ns1", nsAddress: "192.0.2.53" })],
});

test("a zone's saved draft is compared with the zone in force", () => {
  const saved = base();
  const applied = base();
  assert.equal(draftState("example.net", saved, applied), "same");
  assert.equal(draftState("example.net", saved, undefined), "new");
  assert.equal(draftState("example.net", saved, { ...applied, zones: [] }), "new");
  assert.equal(draftState("example.net", { ...saved, zones: [] }, applied), "removed");
  saved.zones[0].default_ttl = 60;
  assert.equal(draftState("example.net", saved, applied), "changed");
  // Empty lists and strings are what the API leaves out: not a change.
  const a2 = base();
  a2.zones[0].allow_query = [];
  a2.zones[0].notify = "";
  assert.equal(draftState("example.net", base(), a2), "same");
  assert.equal(unsavedZone(base().zones[0], base()), false);
  assert.equal(unsavedZone({ ...base().zones[0], default_ttl: 5 }, base()), true);
  assert.equal(unsavedZone({ name: "new.example.net", type: "primary" }, base()), true);
});

test("what named does with a zone sums up its status entries", () => {
  const e = (x: Partial<ZoneStatus>): ZoneStatus => ({ zone: "example.net", path: "/p", serial: 2026122101, live_serial: 2026122101, loaded: true, ...x });
  assert.equal(liveState([], false), "undeployed");
  assert.equal(liveState([], true), "nofile");
  assert.equal(liveState([e({})], true), "loaded");
  assert.equal(liveState([e({ live_serial: 2026122100 })], true), "serial");
  assert.equal(liveState([e({ live_serial: 0 })], true), "loaded", "0 = the serial couldn't be read");
  assert.equal(liveState([e({ loaded: false })], true), "down");
  assert.equal(liveState([e({}), e({ error: "x", view: "b" })], true), "error");
  assert.equal(zoneStatuses([e({}), e({ zone: "example.net." }), e({ zone: "other.net" })], "example.net").length, 2);
  assert.equal(zoneStatuses([e({ zone: "." })], ".").length, 1);
});

test("new zones are checked before they reach the draft", () => {
  const plan = base();
  const ok = (n: Parameters<typeof newZoneProblems>[0]) => newZoneProblems(n, plan);
  assert.deepEqual(ok({ name: "example.org", type: "primary", ns: "ns1", nsAddress: "192.0.2.53" }), {});
  assert.ok(ok({ name: "example.net", type: "primary", ns: "ns1", nsAddress: "192.0.2.53" }).name, "duplicate");
  assert.ok(ok({ name: "Example.org", type: "primary", ns: "ns1", nsAddress: "192.0.2.53" }).name, "lower case");
  assert.ok(ok({ name: "", type: "primary" }).name);
  assert.ok(ok({ name: "example.org", type: "primary", ns: "ns1" }).nsAddress, "glue for an in-zone server");
  assert.ok(ok({ name: "example.org", type: "primary", ns: "ns1", nsAddress: "192.0.2" }).nsAddress);
  assert.deepEqual(ok({ name: "example.org", type: "primary", ns: "ns1.example.net." }), {}, "out-of-zone server needs no glue");
  assert.ok(ok({ name: "example.org", type: "primary", ns: "ns_1", nsAddress: "192.0.2.1" }).ns);
  assert.ok(ok({ name: "example.org", type: "secondary" }).primaries);
  assert.ok(ok({ name: "example.org", type: "stub", primaries: [{ address: "x" }] }).primaries);
  assert.deepEqual(ok({ name: "example.org", type: "secondary", primaries: [{ address: "198.51.100.1", key: "xfr" }] }), {});
  assert.deepEqual(ok({ name: ".", type: "mirror" }), {}, "a root mirror needs no primaries");
  assert.ok(ok({ name: "example.org", type: "mirror" }).primaries);
  assert.deepEqual(ok({ name: "example.org", type: "forward", forwarders: [] }), {}, "an empty forwarder list turns forwarding off");
  assert.ok(ok({ name: "example.org", type: "forward", forwarders: [{ address: "198.51.100.1", port: 70000 }] }).forwarders);
  assert.ok(ok({ name: "example.org", type: "static-stub" }).serverAddresses);
  assert.ok(ok({ name: "example.org", type: "static-stub", serverAddresses: ["nope"] }).serverAddresses);
  assert.ok(ok({ name: "example.org", type: "static-stub", serverNames: ["ns1.example.org"] }).serverNames);
  assert.deepEqual(ok({ name: "example.org", type: "static-stub", serverNames: ["ns1.example.org."] }), {});
  assert.ok(ok({ name: "example.org", type: "redirect" }).name, "redirect is the root");
  assert.ok(ok({ name: ".", type: "redirect", ns: "a.example.net." }).nsAddress, "in the root zone every name is inside");
  assert.deepEqual(ok({ name: ".", type: "redirect", ns: "a.example.net.", nsAddress: "192.0.2.53" }), {});
  // With views, a zone needs a view, and the same name may sit in another view.
  const vp: Plan = { ...base(), views: [{ name: "inside" }, { name: "outside" }] };
  vp.zones[0].views = ["inside"];
  assert.ok(newZoneProblems({ name: "example.org", type: "forward" }, vp).views);
  assert.deepEqual(newZoneProblems({ name: "example.net", type: "forward", views: ["outside"] }, vp), {});
  assert.ok(newZoneProblems({ name: "example.net", type: "forward", views: ["inside", "outside"] }, vp).name);
  assert.equal(zoneTaken(vp, "example.net", ["outside"]), false);
  assert.equal(normZoneName(" Example.NET. "), "example.net");
  assert.equal(normZoneName("."), ".");
});

test("the first listener address that isn't loopback prefills the name server's", () => {
  assert.equal(firstListenerAddress(base()), "192.0.2.53");
  const p = base();
  p.server.listeners = [{ address: "::1", role: "both" }, { address: "2001:db8::53", role: "auth" }];
  assert.equal(firstListenerAddress(p), "2001:db8::53");
  p.server.listeners = [];
  assert.equal(firstListenerAddress(p), "");
});

test("a type change clears what the new type doesn't take", () => {
  const z: Zone = {
    ...base().zones[0],
    allow_update: ["key ddns"],
    notify: "explicit",
    dnssec: { policy: "default" },
  };
  const sec = typeChange(z, "secondary");
  assert.equal(sec.zone.type, "secondary");
  assert.equal(sec.zone.records, undefined);
  assert.equal(sec.zone.soa, undefined);
  assert.equal(sec.zone.allow_update, undefined);
  assert.equal(sec.zone.notify, "explicit");
  assert.deepEqual(sec.zone.dnssec, { policy: "default" });
  assert.deepEqual(sec.cleared.sort(), ["Allow update", "Records", "SOA"]);
  const fwd = typeChange({ ...sec.zone, primaries: [{ address: "198.51.100.1" }] }, "forward");
  assert.deepEqual(fwd.cleared.sort(), ["DNSSEC", "Notify", "Primaries"]);
  const back = typeChange({ name: "example.org", type: "forward", forwarders: [{ address: "198.51.100.1" }] }, "primary");
  assert.ok(back.zone.soa, "a primary gets an SOA");
  assert.deepEqual(back.cleared, ["Forwarders"]);
  assert.deepEqual(typeChange({ name: "example.org", type: "secondary" }, "stub").cleared, []);
  assert.ok(!typesFor({ name: "example.org" }).includes("redirect"));
  assert.ok(typesFor({ name: "." }).includes("redirect"));
});

test("the SOA mailbox is typed as an address and written as a name", () => {
  assert.equal(rnameMailbox("hostmaster.example.net."), "hostmaster@example.net");
  assert.equal(rnameMailbox("."), "");
  assert.equal(mailboxRname("hostmaster@example.net", "example.net"), "hostmaster.example.net.");
  assert.equal(mailboxRname("dns@example.org.", "example.net"), "dns.example.org.");
  assert.equal(mailboxRname("hostmaster", "example.net"), "hostmaster.example.net.");
  assert.equal(mailboxRname("hostmaster.example.org.", "example.net"), "hostmaster.example.org.");
  assert.equal(mailboxProblem("hostmaster@example.net", "example.net"), "");
  assert.ok(mailboxProblem("first.last@example.net", "example.net"));
  assert.ok(mailboxProblem("", "example.net"));
  assert.ok(mailboxProblem("a@b@c", "example.net"));
  assert.ok(mailboxProblem("bad name@example.net", "example.net"));
});

test("durations read as a person would", () => {
  assert.equal(humanDuration(3600), "1 hour");
  assert.equal(humanDuration(900), "15 minutes");
  assert.equal(humanDuration(1209600), "2 weeks");
  assert.equal(humanDuration(86400 + 6 * 3600), "1 day 6 hours");
  assert.equal(humanDuration(86400 + 6 * 3600 + 5), "about 1 day 6 hours");
  assert.equal(humanDuration(1), "1 second");
  assert.equal(humanDuration(0), "0 seconds");
});

test("a policy's keys: the built-ins' and the plan's", () => {
  const p: Plan = { ...base(), dnssec_policies: [{ name: "strict", keys: [{ role: "ksk", algorithm: "ed25519" }, { role: "zsk", algorithm: "ed25519", lifetime: "P90D" }] }] };
  assert.deepEqual(policyKeys(p, "default")?.map((k) => k.role), ["csk"]);
  assert.deepEqual(policyKeys(p, "none"), []);
  assert.deepEqual(policyKeys(p, "strict")?.map((k) => k.role), ["ksk", "zsk"]);
  assert.equal(policyKeys(p, "missing"), undefined);
});

test("what a version changed in one zone", () => {
  const before = base().zones[0];
  const after: Zone = structuredClone(before);
  after.records!.push({ owner: "www", type: "A", data: ["192.0.2.10"] });
  after.records![1].data = ["192.0.2.54"];
  after.default_ttl = 300;
  const d = zoneDelta(before, after);
  assert.deepEqual(d.sets.map((s) => `${s.kind} ${s.set.owner} ${s.set.type}`).sort(), ["added www A", "changed ns1 A"]);
  assert.deepEqual(d.settings, ["default_ttl"]);
  assert.ok(zoneDelta(undefined, after).created);
  assert.ok(zoneDelta(before, undefined).deleted);
  assert.ok(deltaEmpty(zoneDelta(before, structuredClone(before))));
  assert.ok(deltaEmpty(zoneDelta(before, { ...structuredClone(before), notify: "" })), "empty values aren't changes");
  const plan = base();
  assert.equal(planOfVersion(JSON.stringify(plan))?.zones.length, 1);
  assert.equal(planOfVersion(JSON.stringify({ plan }))?.zones.length, 1);
  assert.equal(planOfVersion("not json"), undefined);
  assert.equal(savedSetIndex(before, { owner: "NS1", type: "A" }), 1);
  assert.equal(savedSetIndex(before, { owner: "www", type: "A" }), -1);
});

test("views are explained by whom they serve", () => {
  const p: Plan = { ...base(), views: [{ name: "inside", match_clients: ["192.0.2.0/24"] }, { name: "all" }] };
  assert.match(viewHelp(p, "inside"), /192\.0\.2\.0\/24/);
  assert.match(viewHelp(p, "all"), /every client/);
  assert.match(viewHelp(p, "gone"), /no view/);
});

test("explanations: every word the zone pages show has one", () => {
  const ok = (t: { label: string; help: string } | undefined, what: string) => assert.ok(t?.label.trim() && t.help.trim(), what);
  for (const t of ZONE_TYPES) ok(ZONE_TYPE_TERMS[t], `zone type ${t}`);
  for (const k of ORIGIN_KINDS) ok(ORIGIN_TERMS[k], `origin ${k}`);
  for (const k of ["pinned", "global", "host-local", "apex", "ttl", "error", "warning"]) ok(MISC_TERMS[k], k);
  for (const [k, t] of Object.entries(DRAFT_STATE_TERMS)) ok(t, `draft state ${k}`);
  for (const [k, t] of Object.entries(LIVE_STATE_TERMS)) ok(t, `live state ${k}`);
  for (const [k, t] of Object.entries(SOA_TERMS)) ok(t, `SOA ${k}`);
  for (const [k, t] of Object.entries(ZONE_FIELD_TERMS)) ok(t, `setting ${k}`);
  for (const v of NOTIFY_VALUES) ok(VALUE_TERMS.notify[v], `notify ${v}`);
  for (const v of FORWARD_VALUES) ok(VALUE_TERMS.forward[v], `forward ${v}`);
  for (const v of INLINE_SIGNING_VALUES) ok(VALUE_TERMS.inline_signing[v], `inline signing ${v}`);
  for (const p of BUILTIN_POLICIES) ok(POLICY_TERMS[p], `policy ${p}`);
  for (const r of ["ksk", "zsk", "csk"]) ok(KEY_ROLE_TERMS[r], `key role ${r}`);
  for (const k of policyKeys(undefined, "default") ?? []) ok(ALGORITHM_TERMS[k.algorithm], `algorithm ${k.algorithm}`);
  for (const [k, t] of Object.entries(ALGORITHM_TERMS)) ok(t, `algorithm ${k}`);
  // Every setting a type change can clear has a label.
  for (const k of ["records", "soa", "default_ttl", "primaries", "forwarders", "forward", "server_addresses", "server_names", "allow_query", "allow_transfer", "allow_update", "notify", "also_notify", "dnssec"]) {
    ok(ZONE_FIELD_TERMS[k], `setting ${k}`);
  }
});

test("the root zone has a path parameter of its own", async () => {
  const { zoneParam, zoneFromParam } = await import("./dnszones.ts");
  assert.equal(zoneParam("."), "(root)");
  assert.equal(zoneFromParam("(root)"), ".");
  assert.equal(zoneParam("example.net"), "example.net");
  assert.equal(zoneFromParam("Example.net"), "example.net");
});
