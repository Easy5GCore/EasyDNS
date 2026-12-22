// Run: npm --prefix web test. Every word of the DNS plan the pages show is
// explained (owner rule: every token in the app has an explanation).
import { test } from "node:test";
import assert from "node:assert/strict";
import { ORIGIN_KINDS, ZONE_TYPES } from "./dnsplan.ts";
import { ACL_TERMS, LISTENER_NODES, LISTENER_NODE_TERMS, LISTENER_ROLE_TERMS, MISC_TERMS, ORIGIN_TERMS, POLICY_TERMS, RECORD_TYPE_TERMS, TSIG_ALGORITHMS, TSIG_TERMS, VALUE_TERMS, ZONE_TYPE_TERMS, aclElementHelp, term, valueTerm, type Term } from "./dnsterms.ts";

const explained = (t: Term | undefined, what: string) => {
  assert.ok(t, `${what} has no explanation`);
  assert.ok(t.label.trim(), `${what} has no label`);
  assert.ok(t.help.trim().length >= 10, `${what}'s explanation is too short`);
};

test("every zone type, record type, origin and role is explained", () => {
  for (const z of ZONE_TYPES) explained(ZONE_TYPE_TERMS[z], `zone type ${z}`);
  for (const r of ["A", "AAAA", "CNAME", "PTR", "MX", "TXT", "SRV", "NAPTR", "NS", "CAA", "TLSA", "DS", "SOA", "DNSKEY"]) explained(RECORD_TYPE_TERMS[r], `record type ${r}`);
  for (const o of ORIGIN_KINDS) explained(ORIGIN_TERMS[o], `origin ${o}`);
  for (const r of ["auth", "recursive", "both"]) explained(LISTENER_ROLE_TERMS[r], `listener role ${r}`);
  for (const n of ["", "a", "b", "floating", "loopback"] as const) explained(LISTENER_NODE_TERMS[n], `listener node ${n || "(both nodes)"}`);
  assert.deepEqual([...LISTENER_NODES].sort(), Object.keys(LISTENER_NODE_TERMS).sort(), "every listener node offered is explained, and only those");
  for (const a of TSIG_ALGORITHMS) explained(TSIG_TERMS[a], `TSIG algorithm ${a}`);
  for (const p of ["default", "insecure", "none"]) explained(POLICY_TERMS[p], `policy ${p}`);
  for (const a of ["any", "none", "localhost", "localnets", "!", "key", "prefix", "acl"]) explained(ACL_TERMS[a], `ACL element ${a}`);
  for (const m of ["pinned", "global", "host-local", "apex", "ttl", "error", "warning"]) explained(MISC_TERMS[m], m);
});

test("every value of the enumerated settings is explained", () => {
  const values: Record<string, string[]> = {
    forward: ["", "first", "only"],
    dnssec_validation: ["auto", "yes", "no"],
    notify: ["", "yes", "no", "explicit", "primary-only"],
    inline_signing: ["", "yes", "no"],
    recursion: ["", "yes", "no"],
  };
  for (const [k, vs] of Object.entries(values)) {
    for (const v of vs) explained(valueTerm(k as keyof typeof VALUE_TERMS, v), `${k}=${v || "(default)"}`);
    assert.deepEqual(Object.keys(VALUE_TERMS[k]).sort(), [...vs].sort(), `${k} lists exactly its values`);
  }
});

test("lookups by kind", () => {
  assert.equal(term("zone", "primary")?.label, "Primary");
  assert.equal(term("record", "NAPTR")?.label, "NAPTR");
  assert.equal(term("zone", "bogus"), undefined);
  assert.equal(term("node", "loopback")?.label, "Node loopback");
});

test("each element of an address match list is explained", () => {
  assert.match(aclElementHelp("any"), /Every address/);
  assert.match(aclElementHelp("!192.0.2.7"), /^Refused: The address 192\.0\.2\.7/);
  assert.match(aclElementHelp("192.0.2.0/24"), /Addresses in 192\.0\.2\.0\/24/);
  assert.match(aclElementHelp("2001:db8::/32"), /Addresses in/);
  assert.match(aclElementHelp("key xfr"), /TSIG key xfr/);
  assert.match(aclElementHelp("secondaries"), /The ACL secondaries/);
  assert.equal(aclElementHelp(" "), "");
});
