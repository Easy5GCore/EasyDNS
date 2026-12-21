// Run: npm --prefix web test. The DNSSEC page's words (a coverage test:
// every key role, algorithm and policy field is explained, and the lists
// match internal/dnsplan) and its logic.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  ALGORITHM_TERMS,
  BUILTIN_POLICIES,
  BUILTIN_POLICY_DETAILS,
  CDS_DIGEST_TERMS,
  CDS_DIGEST_TYPES,
  DENIAL_TERMS,
  DNSSEC_ALGORITHMS,
  DURATION_FIELDS,
  DURATION_GROUPS,
  KEY_FIELD_TERMS,
  KEY_ROLES,
  KEY_ROLE_TERMS,
  OFFERED_ALGORITHMS,
  POLICY_FIELD_TERMS,
  PRESET_TERMS,
  YESNO_TERMS,
  bitsProblem,
  durationProblem,
  durationSeconds,
  durationText,
  keysProblem,
  lifetimeProblem,
  newPolicy,
  policyNameProblem,
  renamePolicy,
  zonesUsing,
} from "./dnsdnssec.ts";
import { POLICY_TERMS } from "./dnsterms.ts";
import type { Plan } from "./dnsplan.ts";

const root = new URL("../../../", import.meta.url);
const validateGo = readFileSync(new URL("internal/dnsplan/validate.go", root), "utf8");
const modelGo = readFileSync(new URL("internal/dnsplan/model.go", root), "utf8");

/** jsonFields reads the JSON names of a Go struct in model.go. */
function jsonFields(name: string): string[] {
  const m = new RegExp(`type ${name} struct \\{([\\s\\S]*?)\\n\\}`).exec(modelGo);
  assert.ok(m, `struct ${name}`);
  return [...m[1].matchAll(/json:"([a-z0-9_]+)/g)].map((x) => x[1]);
}

const words = (re: RegExp) => [...re.exec(validateGo)![1].matchAll(/"([^"]+)"/g)].map((x) => x[1]);

test("the lists match the plan's validation", () => {
  assert.deepEqual([...DNSSEC_ALGORITHMS].sort(), words(/dnssecAlgorithms\s*=\s*\[\]string\{([^}]*)\}/).sort());
  assert.deepEqual([...KEY_ROLES].sort(), words(/\[\]string\{("ksk", "zsk", "csk")\}/).sort());
  assert.deepEqual([...CDS_DIGEST_TYPES], words(/cds_digest_types\[%d\]", f, j\), t, ([^)]*)\)/));
  assert.deepEqual([...BUILTIN_POLICIES].sort(), words(/builtinPolicies = map\[string\]bool\{([^}]*)\}/).sort());
  for (const a of OFFERED_ALGORITHMS) assert.ok((DNSSEC_ALGORITHMS as readonly string[]).includes(a));
});

function explained(terms: Record<string, { label: string; help: string }>, list: readonly string[], what: string) {
  for (const w of list) {
    assert.ok(terms[w], `${what} "${w}" has no explanation`);
    assert.ok(terms[w].label.trim() && terms[w].help.trim().length > 10, `${what} "${w}"`);
  }
}

test("every role, algorithm and policy field is explained", () => {
  explained(KEY_ROLE_TERMS, KEY_ROLES, "key role");
  explained(ALGORITHM_TERMS, DNSSEC_ALGORITHMS, "algorithm");
  explained(KEY_FIELD_TERMS, jsonFields("PolicyKey"), "key field");
  explained(DENIAL_TERMS, ["nsec", "nsec3", ...jsonFields("NSEC3")], "denial field");
  explained(CDS_DIGEST_TERMS, CDS_DIGEST_TYPES, "CDS digest type");
  explained(POLICY_TERMS, BUILTIN_POLICIES, "built-in policy");
  explained(PRESET_TERMS, Object.keys(PRESET_TERMS), "preset");
  for (const p of BUILTIN_POLICIES) assert.ok(BUILTIN_POLICY_DETAILS[p].length > 20, p);
  for (const [f, v] of Object.entries(YESNO_TERMS)) explained(v, ["", "yes", "no"], f);
  // Every field of a policy: a duration with its default and examples, or
  // another explained field.
  for (const f of jsonFields("DNSSECPolicy")) {
    const d = DURATION_FIELDS[f as keyof typeof DURATION_FIELDS];
    if (d) {
      assert.ok(d.help.length > 10 && d.label, f);
      assert.equal(durationProblem(d.def), "", `${f} default`);
      assert.ok(d.examples.length && d.examples.every((x) => durationProblem(x) === ""), `${f} examples`);
      continue;
    }
    explained(POLICY_FIELD_TERMS, [f], "policy field");
  }
  // Every duration field is on the page once.
  const shown = DURATION_GROUPS.flatMap((g) => g.fields);
  assert.deepEqual([...shown].sort(), Object.keys(DURATION_FIELDS).sort());
});

test("durations", () => {
  for (const ok of ["P14D", "PT1H", "14d", "3600", "1y", "P1Y2M3DT4H5M6S", "0"]) assert.equal(durationProblem(ok), "", ok);
  for (const bad of ["P", "PT", "14 days", "1x", "-1"]) assert.notEqual(durationProblem(bad), "", bad);
  assert.equal(durationProblem(""), "");
  assert.equal(lifetimeProblem("unlimited"), "");
  assert.equal(lifetimeProblem("P90D"), "");
  assert.match(lifetimeProblem("forever"), /unlimited/);
  assert.equal(durationSeconds("P14D"), 14 * 86400);
  assert.equal(durationSeconds("PT1H30M"), 5400);
  assert.equal(durationSeconds("3600"), 3600);
  assert.equal(durationSeconds("2w"), 14 * 86400);
  assert.equal(durationSeconds("bad"), undefined);
  assert.equal(durationText("P14D"), "14 days");
  assert.equal(durationText("PT1H30M"), "1 hour 30 minutes");
  assert.equal(durationText("1y"), "1 year");
  assert.equal(durationText("0"), "0 seconds");
  assert.equal(durationText(""), "");
});

test("keys", () => {
  assert.equal(bitsProblem({ algorithm: "rsasha256", bits: 2048 }), "");
  assert.match(bitsProblem({ algorithm: "ecdsap256sha256", bits: 256 }), /Only RSA/);
  assert.match(bitsProblem({ algorithm: "rsasha512", bits: 512 }), /1024 to 4096/);
  assert.equal(keysProblem([{ role: "csk", algorithm: "ed25519" }]), "");
  assert.match(keysProblem([{ role: "ksk", algorithm: "ed25519" }]), /needs a ZSK/);
  assert.match(keysProblem([]), /at least one key/);
  assert.equal(keysProblem(newPolicy("p", "ksk-zsk").keys), "");
  assert.equal(keysProblem(newPolicy("p", "csk").keys), "");
});

test("policies and the zones using them", () => {
  const p = {
    schema: 1,
    server: { listeners: [], recursion: { enabled: false, dnssec_validation: "auto" }, logging: {}, statistics: { enabled: false } },
    dnssec_policies: [newPolicy("signed", "csk")],
    zones: [
      { name: "example.net", type: "primary", dnssec: { policy: "signed" } },
      { name: "example.org", type: "primary", dnssec: { policy: "default" } },
      { name: "example.com", type: "primary" },
    ],
  } as Plan;
  assert.deepEqual(zonesUsing(p, "signed"), ["example.net"]);
  assert.deepEqual(zonesUsing(p, "default"), ["example.org"]);
  assert.equal(renamePolicy(p, "signed", "ecdsa"), 1);
  assert.equal(p.dnssec_policies![0].name, "ecdsa");
  assert.deepEqual(zonesUsing(p, "ecdsa"), ["example.net"]);
  assert.equal(policyNameProblem("ecdsa-90d", []), "");
  assert.match(policyNameProblem("default", []), /built-in/);
  assert.match(policyNameProblem("x", ["x"]), /already/);
  assert.match(policyNameProblem("-x", []), /letters/);
});
