// Run: npm --prefix web test. The Lookup page: the request, the servers
// offered, and an explanation for every token of dig's answer.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  ANSWER_TYPE_TERMS,
  CLASS_TERMS,
  EDNS_FLAG_TERMS,
  FLAG_TERMS,
  LOOKUP_TYPES,
  OPCODE_TERMS,
  OPTION_TERMS,
  PROTOCOL_TERMS,
  RCODE_TERMS,
  RESULT_TERMS,
  SECTION_TERMS,
  buildLookup,
  commandTokens,
  isIP,
  lookupServers,
  resultSummary,
  type LookupForm,
  type LookupResult,
} from "./dnslookup.ts";
import type { Plan } from "./dnsplan.ts";

const ok = (help: string | undefined, what: string) => assert.ok(help && help.trim().length >= 5, `${what} is not explained`);

test("the page offers exactly the types the agent takes", () => {
  const go = readFileSync(new URL("../../../internal/agentapi/bind.go", import.meta.url), "utf8");
  const m = /var LookupTypes = \[\]string\{([^}]*)\}/s.exec(go);
  assert.ok(m, "agentapi.LookupTypes");
  const goTypes = [...m[1].matchAll(/"([A-Z0-9]+)"/g)].map((x) => x[1]);
  assert.deepEqual([...LOOKUP_TYPES], goTypes);
  for (const t of LOOKUP_TYPES) ok(ANSWER_TYPE_TERMS[t]?.help, `type ${t}`);
});

test("every response token is explained", () => {
  for (const r of ["NOERROR", "FORMERR", "SERVFAIL", "NXDOMAIN", "NOTIMP", "REFUSED", "YXDOMAIN", "YXRRSET", "NXRRSET", "NOTAUTH", "NOTZONE", "BADVERS", "BADSIG", "BADKEY", "BADTIME", "BADCOOKIE"]) ok(RCODE_TERMS[r]?.help, r);
  for (const f of ["qr", "aa", "tc", "rd", "ra", "ad", "cd"]) ok(FLAG_TERMS[f]?.help, `flag ${f}`);
  ok(EDNS_FLAG_TERMS.do.help, "EDNS do");
  for (const o of ["QUERY", "IQUERY", "STATUS", "NOTIFY", "UPDATE"]) ok(OPCODE_TERMS[o]?.help, o);
  for (const c of ["IN", "CH", "HS", "ANY"]) ok(CLASS_TERMS[c]?.help, c);
  for (const p of ["UDP", "TCP"]) ok(PROTOCOL_TERMS[p]?.help, p);
  for (const s of ["question", "answer", "authority", "additional"]) ok(SECTION_TERMS[s]?.help, s);
  for (const r of ["status", "flags", "rtt", "duration", "size", "edns", "udp", "version", "signed", "ttl"]) ok(RESULT_TERMS[r]?.help, r);
  for (const o of ["dnssec", "norec", "tcp"] as const) ok(OPTION_TERMS[o].help, o);
  for (const t of ["RRSIG", "NSEC", "NSEC3", "OPT", "TSIG", "SOA", "DNSKEY"]) ok(ANSWER_TYPE_TERMS[t]?.help, t);
});

test("every argument of the dig command line is explained", () => {
  const cmd = ["dig", "+yaml", "+time=3", "+tries=1", "+dnssec", "+norec", "+tcp", "-k", "(key xfr)", "-p", "5353", "@2001:db8::53", "example.net", "SOA"];
  const toks = commandTokens(cmd);
  assert.equal(toks.length, cmd.length);
  for (const t of toks) ok(t.help, t.text);
  assert.match(toks[8].help, /TSIG key xfr/);
  assert.match(toks[10].help, /Port 5353/);
  assert.match(toks[12].help, /name asked for: example\.net/);
  assert.match(toks[13].help, /type asked for/);
});

test("the request is checked and built", () => {
  const f: LookupForm = { name: "www.example.net", type: "A", server: "", port: "", dnssec: false, norec: false, tcp: false, key: "" };
  assert.deepEqual(buildLookup(f).req, { name: "www.example.net", type: "A" });
  assert.deepEqual(buildLookup({ ...f, server: "192.0.2.53", port: "5353", dnssec: true, norec: true, tcp: true, key: "xfr" }).req, {
    name: "www.example.net", type: "A", server: "192.0.2.53", port: 5353, dnssec: true, norec: true, tcp: true, key: "xfr",
  });
  assert.ok(buildLookup({ ...f, name: "" }).problems.name);
  assert.ok(buildLookup({ ...f, name: "a b" }).problems.name);
  assert.ok(buildLookup({ ...f, type: "AXFR" }).problems.type);
  assert.ok(buildLookup({ ...f, server: "ns1.example.net" }).problems.server);
  assert.ok(buildLookup({ ...f, port: "70000" }).problems.port);
  assert.equal(buildLookup({ ...f, name: "." }).req?.name, ".");
  assert.ok(isIP("2001:db8::53"));
  assert.ok(isIP("192.0.2.1"));
  assert.ok(!isIP("192.0.2.256"));
  assert.ok(!isIP("2001:db8::1::2"));
});

test("servers are the deployed listeners, loopback first, node loopback left out", () => {
  const plan = { server: { listeners: [{ address: "192.0.2.53", role: "auth" }, { address: "127.0.0.1", port: 53, role: "both" }, { address: "2001:db8::53", port: 5353, role: "recursive" }, { address: "", role: "both", node: "loopback" }] } } as unknown as Plan;
  assert.deepEqual(lookupServers(plan).map((s) => s.label), ["127.0.0.1:53 (both)", "192.0.2.53:53 (auth)", "[2001:db8::53]:5353 (recursive)"]);
  assert.deepEqual(lookupServers(undefined), []);
});

test("one-line summaries", () => {
  const base = { command: [], server: "127.0.0.1", port: 53, flags: [], question: [], answer: [], authority: [], additional: [], rtt_ms: 2, duration_ms: 9 } as unknown as LookupResult;
  assert.equal(resultSummary({ ...base, status: "NOERROR" }), "NOERROR, no records of that type, 2 ms");
  assert.equal(resultSummary({ ...base, status: "NOERROR", answer: [{ name: "a.", ttl: 1, class: "IN", type: "A", data: "192.0.2.1" }] }), "NOERROR, 1 answer, 2 ms");
  assert.equal(resultSummary({ ...base, status: "NXDOMAIN" }), "NXDOMAIN, no answer, 2 ms");
  assert.equal(resultSummary({ ...base, error: "dig: no servers could be reached" }), "dig: no servers could be reached");
});
