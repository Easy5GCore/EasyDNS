// Run: npm --prefix web test. The Records tab's per-type record fields:
// reading canonical rdata into fields and back, the checks that mirror
// internal/dnsplan, and the explanation of every field and value shown.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  EDITABLE_TYPES,
  KNOWN_TYPES,
  NAPTR_SERVICES,
  RECORD_FIELDS,
  THREEGPP_TOKENS,
  checkRData,
  displayRData,
  emptyFields,
  formatRData,
  hasSetProblems,
  isIPv4,
  isIPv6,
  naptrServiceHelp,
  parseRData,
  rawProblem,
  recordProblem,
  splitText,
  toRRSet,
  validateFields,
  validateSet,
  type EditableType,
  type Fields,
} from "./dnsrecords.ts";
import { RECORD_TYPE_TERMS } from "./dnsterms.ts";
import { qualify, type RRSet } from "./dnsplan.ts";

const Z = "example.net";
const sha256 = "0D6F4ED1A2B3C4D5E6F708192A3B4C5D6E7F8091A2B3C4D5E6F708192A3B4C5D";

// Canonical rdata of every editable type, with the fields it reads as.
const cases: [EditableType, string, Fields][] = [
  ["A", "192.0.2.10", { address: "192.0.2.10" }],
  ["AAAA", "2001:DB8::10", { address: "2001:DB8::10" }],
  ["AAAA", "2001:db8:0:0:0:0:0:1", { address: "2001:db8:0:0:0:0:0:1" }],
  ["AAAA", "::ffff:192.0.2.1", { address: "::ffff:192.0.2.1" }],
  ["CNAME", "www.example.net.", { target: "www" }],
  ["CNAME", "host.example.org.", { target: "host.example.org." }],
  ["PTR", "host.example.net.", { target: "host" }],
  ["NS", "example.net.", { target: "@" }],
  ["MX", "10 mail.example.net.", { preference: "10", exchange: "mail" }],
  ["MX", "0 .", { preference: "0", exchange: "." }],
  ["TXT", '"v=spf1 include:example.net ~all"', { strings: ["v=spf1 include:example.net ~all"] }],
  ["TXT", '"say \\"hi\\" \\\\ there"', { strings: ['say "hi" \\ there'] }],
  ["TXT", '"part one" "part two"', { strings: ["part one", "part two"] }],
  ["TXT", '""', { strings: [""] }],
  ["TXT", '"caf\\195\\169"', { strings: ["café"] }],
  ["SRV", "10 60 5060 sip1.example.net.", { priority: "10", weight: "60", port: "5060", target: "sip1" }],
  ["SRV", "0 0 0 .", { priority: "0", weight: "0", port: "0", target: "." }],
  [
    "NAPTR",
    '100 10 "U" "E2U+sip" "!^.*$!sip:info@example.net!" .',
    { order: "100", preference: "10", flags: "U", service: "E2U+sip", regexp: "!^.*$!sip:info@example.net!", replacement: "." },
  ],
  [
    "NAPTR",
    '100 10 "U" "E2U+sip" "!^\\\\+1(.*)$!sip:\\\\1@example.net!" .',
    { order: "100", preference: "10", flags: "U", service: "E2U+sip", regexp: "!^\\+1(.*)$!sip:\\1@example.net!", replacement: "." },
  ],
  [
    "NAPTR",
    '10 100 "S" "SIP+D2U" "" _sip._udp.example.net.',
    { order: "10", preference: "100", flags: "S", service: "SIP+D2U", regexp: "", replacement: "_sip._udp" },
  ],
  [
    "NAPTR",
    '10 10 "a" "x-3gpp-pgw:x-s5-gtp:x-s8-gtp:x-s2b-gtp" "" topon.pgw1.example.org.',
    { order: "10", preference: "10", flags: "a", service: "x-3gpp-pgw:x-s5-gtp:x-s8-gtp:x-s2b-gtp", regexp: "", replacement: "topon.pgw1.example.org." },
  ],
  ["CAA", '0 issue "letsencrypt.org"', { flags: "0", tag: "issue", value: "letsencrypt.org" }],
  ["CAA", '0 issue ";"', { flags: "0", tag: "issue", value: ";" }],
  ["CAA", '128 iodef "mailto:security@example.net"', { flags: "128", tag: "iodef", value: "mailto:security@example.net" }],
  ["TLSA", `3 1 1 ${sha256}`, { usage: "3", selector: "1", matching: "1", data: sha256 }],
  ["DS", `12345 13 2 ${sha256}`, { keytag: "12345", algorithm: "13", digesttype: "2", digest: sha256 }],
];

test("canonical rdata reads as fields and writes back unchanged, for every type", () => {
  const seen = new Set<string>();
  for (const [t, data, fields] of cases) {
    seen.add(t);
    const f = parseRData(t, data, Z);
    assert.deepEqual(f, fields, `${t} ${data}`);
    assert.equal(formatRData(t, f!, Z), data, `${t} ${data}`);
    assert.equal(checkRData(t, data), "", `${t} ${data}`);
    assert.deepEqual(validateFields(t, f!, Z), {}, `${t} ${data}`);
    assert.equal(recordProblem(t, f!, Z), "", `${t} ${data}`);
  }
  assert.deepEqual([...seen].sort(), [...EDITABLE_TYPES].sort(), "a round trip for every editable type");
});

test("names typed relative are qualified with the zone; absolute ones are kept", () => {
  assert.equal(formatRData("CNAME", { target: "www" }, Z), "www.example.net.");
  assert.equal(formatRData("CNAME", { target: "@" }, Z), "example.net.");
  assert.equal(formatRData("CNAME", { target: "host.example.org." }, Z), "host.example.org.");
  assert.equal(formatRData("MX", { preference: "10", exchange: "mail" }, Z), "10 mail.example.net.");
  assert.equal(formatRData("SRV", { priority: "1", weight: "2", port: "5060", target: "pcscf.ims" }, Z), "1 2 5060 pcscf.ims.example.net.");
  assert.equal(formatRData("NS", { target: "ns1" }, "."), "ns1.");
  assert.equal(qualify(" mail ", Z), "mail.example.net.");
  // Names in another case read back as typed.
  assert.deepEqual(parseRData("CNAME", "WWW.example.net.", Z), { target: "WWW" });
  // The root zone: relative names hang off ".".
  assert.deepEqual(parseRData("NS", "a.root-servers.net.", "."), { target: "a.root-servers.net" });
  assert.equal(formatRData("NS", { target: "a.root-servers.net" }, "."), "a.root-servers.net.");
});

test("TXT text over 255 bytes is split into 255-byte strings, never inside a character", () => {
  const long = "a".repeat(300);
  const data = formatRData("TXT", { strings: [long] }, Z);
  assert.equal(data, `"${"a".repeat(255)}" "${"a".repeat(45)}"`);
  assert.equal(checkRData("TXT", data), "");
  assert.deepEqual(parseRData("TXT", data, Z), { strings: ["a".repeat(255), "a".repeat(45)] });
  const parts = splitText("a".repeat(254) + "é");
  assert.deepEqual(parts.map((p) => p.length), [254, 2]);
  assert.equal(checkRData("TXT", `"${"b".repeat(256)}"`), "Each TXT string holds 255 bytes at most: split longer text into several quoted strings.");
  // Control characters are escaped.
  assert.equal(formatRData("TXT", { strings: ["a\tb"] }, Z), '"a\\009b"');
});

test("data that doesn't read as fields is edited as text", () => {
  assert.equal(parseRData("MX", "10", Z), null);
  assert.equal(parseRData("A", '"192.0.2.1"', Z), null);
  assert.equal(parseRData("TXT", '"\\255"', Z), null, "not UTF-8 text");
  assert.equal(parseRData("TXT", '"open', Z), null);
  assert.equal(parseRData("SOA", "ns1.example.net. hostmaster.example.net. 1 2 3 4 5", Z), null);
});

test("each type's fields are checked as the server checks them", () => {
  const bad: [EditableType, Fields, string][] = [
    ["A", { address: "192.0.2.256" }, "address"],
    ["A", { address: "192.0.02.1" }, "address"],
    ["A", { address: "" }, "address"],
    ["AAAA", { address: "2001:db8::g" }, "address"],
    ["AAAA", { address: "192.0.2.1" }, "address"],
    ["AAAA", { address: "1:2:3:4:5:6:7::8" }, "address"],
    ["CNAME", { target: "bad name" }, "target"],
    ["CNAME", { target: "" }, "target"],
    ["NS", { target: "ns_1" }, "target"],
    ["PTR", { target: "a..b." }, "target"],
    ["MX", { preference: "70000", exchange: "mail" }, "preference"],
    ["MX", { preference: "10", exchange: "_mail" }, "exchange"],
    ["SRV", { priority: "1", weight: "1", port: "x", target: "sip" }, "port"],
    ["SRV", { priority: "1", weight: "1", port: "5060", target: "under_score" }, "target"],
    ["NAPTR", { order: "1", preference: "1", flags: "S", service: "SIP+D2U", regexp: "!^.*$!sip:a@example.net!", replacement: "_sip._udp" }, "replacement"],
    ["NAPTR", { order: "1", preference: "1", flags: "S!", service: "", regexp: "", replacement: "." }, "flags"],
    ["NAPTR", { order: "", preference: "1", flags: "", service: "", regexp: "", replacement: "." }, "order"],
    ["NAPTR", { order: "1", preference: "1", flags: "", service: "x".repeat(256), regexp: "", replacement: "." }, "service"],
    ["CAA", { flags: "0", tag: "bad-tag", value: "x" }, "tag"],
    ["CAA", { flags: "256", tag: "issue", value: "x" }, "flags"],
    ["CAA", { flags: "0", tag: "issue", value: "" }, "value"],
    ["TLSA", { usage: "4", selector: "1", matching: "1", data: sha256 }, "usage"],
    ["TLSA", { usage: "3", selector: "2", matching: "1", data: sha256 }, "selector"],
    ["TLSA", { usage: "3", selector: "1", matching: "1", data: sha256.slice(2) }, "data"],
    ["TLSA", { usage: "3", selector: "1", matching: "2", data: sha256 }, "data"],
    ["TLSA", { usage: "3", selector: "1", matching: "0", data: "ABC" }, "data"],
    ["DS", { keytag: "12345", algorithm: "13", digesttype: "2", digest: sha256.slice(0, 40) }, "digest"],
    ["DS", { keytag: "12345", algorithm: "13", digesttype: "1", digest: "zz" }, "digest"],
    ["DS", { keytag: "70000", algorithm: "13", digesttype: "2", digest: sha256 }, "keytag"],
    ["DS", { keytag: "1", algorithm: "300", digesttype: "2", digest: sha256 }, "algorithm"],
  ];
  for (const [t, f, field] of bad) {
    const p = validateFields(t, f, Z);
    assert.ok(p[field], `${t} ${JSON.stringify(f)}: a problem on ${field}, got ${JSON.stringify(p)}`);
    assert.notEqual(recordProblem(t, f, Z), "");
  }
  // Unknown digest and matching types take any length, as the server does.
  assert.deepEqual(validateFields("DS", { keytag: "1", algorithm: "253", digesttype: "9", digest: "ABCD" }, Z), {});
  assert.deepEqual(validateFields("TLSA", { usage: "3", selector: "0", matching: "0", data: "ABCD" }, Z), {});
});

test("the server's rdata checks are mirrored", () => {
  assert.match(checkRData("TXT", '"open'), /not closed/);
  assert.match(checkRData("TXT", "a;b"), /comment/);
  assert.match(checkRData("MX", "10"), /<preference> <exchange>/);
  assert.match(checkRData("MX", '10 "mail.example.net."'), /without quotes/);
  assert.match(checkRData("CNAME", "www"), /fully qualified/);
  assert.match(checkRData("A", "2001:db8::1"), /not an IPv4/);
  assert.match(checkRData("NAPTR", '1 1 "S" "SIP+D2U" "!a!b!" _sip._udp.example.net.'), /either a regexp or a replacement/);
  assert.match(checkRData("DNSKEY", "257 2 13 AAAA"), /protocol is 3/);
  assert.equal(checkRData("DNSKEY", "257 3 13 mdsswUyr3DPW132mOi8V9xESWE8jTo0dxCjjnopKl+GqJxpVXckHAeF+KkxLbxILfDLUT0rAK9iUzy1L53eKGQ=="), "");
  assert.match(checkRData("HINFO", "x"), /no HINFO/);
  assert.match(rawProblem("MX", "10 mail_1.example.net."), /not a host name/);
  assert.equal(rawProblem("MX", "10 mail.example.net."), "");
  assert.equal(rawProblem("A", " "), "Needed.");
});

test("addresses are read as Go's netip reads them", () => {
  for (const a of ["192.0.2.1", "0.0.0.0", "255.255.255.255"]) assert.ok(isIPv4(a), a);
  for (const a of ["192.0.2", "192.0.2.1.1", "256.0.0.1", "01.2.3.4", "a.b.c.d"]) assert.ok(!isIPv4(a), a);
  for (const a of ["::", "::1", "2001:db8::", "2001:DB8:0:0:0:0:0:1", "::ffff:192.0.2.1", "fe80::1:2"]) assert.ok(isIPv6(a), a);
  for (const a of ["2001:db8:::1", "1:2:3:4:5:6:7:8:9", "fe80::1%eth0", "2001:db8::12345", "192.0.2.1", "1:2:3:4:5:6:7"]) assert.ok(!isIPv6(a), a);
});

test("a set is checked as a whole before it reaches the draft", () => {
  const others: RRSet[] = [
    { owner: "@", type: "NS", data: ["ns1.example.net."] },
    { owner: "ns1", type: "A", data: ["192.0.2.53"] },
    { owner: "alias", type: "CNAME", data: ["www.example.net."] },
    { owner: "child", type: "NS", data: ["ns.child.example.net."] },
  ];
  const ok = validateSet({ owner: "www", type: "A", ttl: "", data: ["192.0.2.10"] }, others);
  assert.equal(hasSetProblems(ok), false, JSON.stringify(ok));
  assert.ok(validateSet({ owner: "www.", type: "A", ttl: "", data: ["192.0.2.10"] }, others).owner);
  assert.ok(validateSet({ owner: "", type: "A", ttl: "", data: ["192.0.2.10"] }, others).owner);
  assert.ok(validateSet({ owner: "_sip", type: "A", ttl: "", data: ["192.0.2.10"] }, others).owner, "check-names on A owners");
  assert.equal(validateSet({ owner: "_sip._udp", type: "SRV", ttl: "", data: ["0 0 5060 sip.example.net."] }, others).owner, undefined);
  assert.ok(validateSet({ owner: "www", type: "A", ttl: "2147483648", data: ["192.0.2.10"] }, others).ttl);
  assert.ok(validateSet({ owner: "www", type: "A", ttl: "1h", data: ["192.0.2.10"] }, others).ttl);
  assert.equal(validateSet({ owner: "www", type: "A", ttl: "0", data: ["192.0.2.10"] }, others).ttl, undefined);
  assert.ok(validateSet({ owner: "www", type: "A", ttl: "", data: [] }, others).data);
  const dup = validateSet({ owner: "www", type: "CNAME", ttl: "", data: ["a.example.net.", "A.example.net."] }, others);
  assert.ok(dup.data, "a CNAME set holds one record");
  assert.ok(dup.records[1], "the second is a duplicate");
  assert.ok(validateSet({ owner: "w", type: "AAAA", ttl: "", data: ["2001:db8::1", "2001:DB8:0::1"] }, others).records[1]);
  assert.ok(validateSet({ owner: "ns1", type: "A", ttl: "", data: ["192.0.2.54"] }, others).owner, "the set exists");
  assert.ok(validateSet({ owner: "NS1", type: "A", ttl: "", data: ["192.0.2.54"] }, others).owner, "owners compare without case");
  assert.ok(validateSet({ owner: "ns1", type: "CNAME", ttl: "", data: ["www.example.net."] }, others).type, "a CNAME stands alone");
  assert.ok(validateSet({ owner: "alias", type: "TXT", ttl: "", data: ['"x"'] }, others).type, "nothing beside a CNAME");
  assert.ok(validateSet({ owner: "@", type: "CNAME", ttl: "", data: ["www.example.net."] }, others).type);
  assert.ok(validateSet({ owner: "@", type: "DS", ttl: "", data: [`1 13 2 ${sha256}`] }, others).type);
  assert.ok(validateSet({ owner: "nochild", type: "DS", ttl: "", data: [`1 13 2 ${sha256}`] }, others).type, "DS needs NS");
  assert.equal(validateSet({ owner: "child", type: "DS", ttl: "", data: [`1 13 2 ${sha256}`] }, others).type, undefined);
  assert.ok(validateSet({ owner: "www", type: "SOA", ttl: "", data: ["x"] }, others).type);
  assert.ok(validateSet({ owner: "www", type: "A", ttl: "", data: ["192.0.2.1"], scope: "host-local", views: [] }, others, ["inside"]).scope);
  assert.ok(validateSet({ owner: "www", type: "A", ttl: "", data: ["192.0.2.1"], scope: "host-local", views: ["inside"] }, others, []).scope);
  // Host-local sets of the same name and type in other views don't clash.
  const local: RRSet[] = [{ owner: "pcscf", type: "A", data: ["192.0.2.5"], scope: "host-local", views: ["site-a"] }];
  assert.equal(validateSet({ owner: "pcscf", type: "A", ttl: "", data: ["192.0.2.6"], scope: "host-local", views: ["site-b"] }, local, ["site-a", "site-b"]).owner, undefined);
  assert.ok(validateSet({ owner: "pcscf", type: "A", ttl: "", data: ["192.0.2.6"] }, local, ["site-a", "site-b"]).owner);
});

test("the dialog's set becomes the plan's, keeping origin and pin", () => {
  const base: RRSet = { owner: "x", type: "A", data: ["192.0.2.1"], origin: { kind: "generated", source: "core-1", rule: "r" }, pinned: true, ttl: 60 };
  assert.deepEqual(toRRSet({ owner: " x ", type: "A", ttl: "", data: ["192.0.2.2 "] }, base), {
    owner: "x",
    type: "A",
    data: ["192.0.2.2"],
    origin: { kind: "generated", source: "core-1", rule: "r" },
    pinned: true,
  });
  assert.deepEqual(toRRSet({ owner: "x", type: "A", ttl: "300", data: ["192.0.2.2"], scope: "host-local", views: ["a"] }), {
    owner: "x",
    type: "A",
    data: ["192.0.2.2"],
    ttl: 300,
    scope: "host-local",
    views: ["a"],
  });
});

test("records show names relative to the zone", () => {
  assert.equal(displayRData("MX", "10 mail.example.net.", Z), "10 mail");
  assert.equal(displayRData("SRV", "0 5 5060 sip.example.org.", Z), "0 5 5060 sip.example.org.");
  assert.equal(displayRData("NS", "example.net.", Z), "@");
  assert.equal(displayRData("NAPTR", '10 100 "S" "SIP+D2U" "" _sip._udp.example.net.', Z), '10 100 "S" "SIP+D2U" "" _sip._udp');
  assert.equal(displayRData("A", "192.0.2.1", Z), "192.0.2.1");
});

test("a new record of each type starts with valid choices", () => {
  for (const t of EDITABLE_TYPES) {
    const f = emptyFields(t);
    for (const fd of RECORD_FIELDS[t]) {
      if (fd.kind === "choice") assert.ok(fd.choices?.some((c) => c.value === f[fd.key]), `${t}.${fd.key} starts on an offered value`);
    }
  }
});

test("explanations: every type, field and value shown has one", () => {
  for (const t of KNOWN_TYPES) assert.ok(RECORD_TYPE_TERMS[t]?.help, `type ${t}`);
  for (const t of EDITABLE_TYPES) {
    assert.ok(RECORD_FIELDS[t].length, `${t} has fields`);
    const keys = new Set<string>();
    for (const fd of RECORD_FIELDS[t]) {
      assert.ok(fd.label.trim() && fd.help.trim(), `${t}.${fd.key}`);
      assert.ok(!keys.has(fd.key), `${t}.${fd.key} once`);
      keys.add(fd.key);
      for (const c of [...(fd.choices ?? []), ...(fd.suggestions ?? [])]) {
        assert.ok(c.label.trim() && c.help.trim(), `${t}.${fd.key} value ${c.value}`);
      }
    }
  }
  // The numbered values the spec calls for are all offered.
  const values = (t: EditableType, k: string) => RECORD_FIELDS[t].find((f) => f.key === k)!.choices!.map((c) => c.value);
  assert.deepEqual(values("TLSA", "usage"), ["0", "1", "2", "3"]);
  assert.deepEqual(values("TLSA", "selector"), ["0", "1"]);
  assert.deepEqual(values("TLSA", "matching"), ["0", "1", "2"]);
  assert.deepEqual(values("DS", "digesttype"), ["1", "2", "4"]);
  assert.deepEqual(values("DS", "algorithm"), ["8", "10", "13", "14", "15", "16"]);
  assert.deepEqual(values("CAA", "tag").slice(0, 5), ["issue", "issuewild", "iodef", "contactemail", "contactphone"]);
  assert.deepEqual(values("NAPTR", "flags"), ["", "S", "A", "U", "P"]);
  for (const s of NAPTR_SERVICES) assert.ok(naptrServiceHelp(s.value), s.value);
  for (const [k, v] of Object.entries(THREEGPP_TOKENS)) assert.ok(v.trim(), k);
  assert.match(naptrServiceHelp("x-3gpp-upf:x-n4"), /UPF.*N4/);
  assert.match(naptrServiceHelp(""), /intermediate/);
  assert.equal(naptrServiceHelp("x-unknown"), "");
});
