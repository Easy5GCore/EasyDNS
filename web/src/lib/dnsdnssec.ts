// The DNSSEC page's words and logic: key roles, signing algorithms, every
// field of a dnssec-policy with BIND's default and examples, NSEC/NSEC3,
// CDS digest types, BIND's built-in policies, durations, and the zones a
// policy signs (renamed with it). Pure; the coverage test
// (dnsdnssec.test.ts) fails on a role, algorithm or field without an
// explanation and checks the lists against internal/dnsplan.
import type { DNSSECPolicy, Plan, PolicyKey } from "./dnsplan.ts";
import type { Term } from "./dnsterms.ts";

/* ---------- Keys ---------- */

export const KEY_ROLES = ["csk", "ksk", "zsk"] as const;
export type KeyRole = (typeof KEY_ROLES)[number];

export const KEY_ROLE_TERMS: Record<KeyRole, Term> = {
  csk: { label: "CSK", help: "Combined signing key: one key signs the whole zone and is the one the parent's DS points at. The simplest setup." },
  ksk: { label: "KSK", help: "Key signing key: signs only the DNSKEY set; the parent's DS points at it. Rolling it means updating the DS at the parent." },
  zsk: { label: "ZSK", help: "Zone signing key: signs the zone's records; rolls without involving the parent. Goes with a KSK." },
};

/** Every algorithm the plan takes (validate.go dnssecAlgorithms). */
export const DNSSEC_ALGORITHMS = [
  "ecdsap256sha256", "ecdsap384sha384", "ed25519", "ed448", "rsasha256", "rsasha512", "rsasha1", "nsec3rsasha1",
] as const;
export type DnssecAlgorithm = (typeof DNSSEC_ALGORITHMS)[number];

/** The algorithms offered for new keys (the SHA-1 ones only when set). */
export const OFFERED_ALGORITHMS: readonly DnssecAlgorithm[] = ["ecdsap256sha256", "ecdsap384sha384", "ed25519", "ed448", "rsasha256", "rsasha512"];

export const ALGORITHM_TERMS: Record<DnssecAlgorithm, Term> = {
  ecdsap256sha256: { label: "ECDSA P-256 / SHA-256 (13)", help: "The recommended algorithm and BIND's default: small keys and signatures, validated everywhere." },
  ecdsap384sha384: { label: "ECDSA P-384 / SHA-384 (14)", help: "ECDSA on the larger P-384 curve: bigger signatures than P-256 for little practical gain." },
  ed25519: { label: "Ed25519 (15)", help: "EdDSA on Curve25519: small and fast; most validators support it, a few old ones don't." },
  ed448: { label: "Ed448 (16)", help: "EdDSA on Curve448: the strongest curve here, but fewer validators support it." },
  rsasha256: { label: "RSA / SHA-256 (8)", help: "RSA with SHA-256: validated everywhere, but large keys and signatures (bigger responses). Takes a key size." },
  rsasha512: { label: "RSA / SHA-512 (10)", help: "RSA with SHA-512: like RSA/SHA-256 with a longer digest. Takes a key size." },
  rsasha1: { label: "RSA / SHA-1 (5)", help: "Deprecated (RFC 8624): many validators treat SHA-1 signatures as insecure. Move to ECDSA P-256." },
  nsec3rsasha1: { label: "RSA / SHA-1, NSEC3 (7)", help: "Deprecated (RFC 8624): SHA-1 like algorithm 5, with NSEC3. Move to ECDSA P-256." },
};

export const isRSA = (alg: string) => alg.startsWith("rsa") || alg === "nsec3rsasha1";

export const KEY_FIELD_TERMS: Record<"role" | "algorithm" | "bits" | "lifetime", Term> = {
  role: { label: "Role", help: "What the key signs: CSK (everything), or a KSK and a ZSK pair." },
  algorithm: { label: "Algorithm", help: "The signing algorithm, by BIND's name; the number is its DNSSEC code." },
  bits: { label: "Bits", help: "RSA key size, 1024 to 4096; empty = BIND's default (2048). Other algorithms have a fixed size." },
  lifetime: { label: "Lifetime", help: 'How long a key is used before BIND rolls it to a new one: a duration ("P90D", "1y") or unlimited; empty = unlimited.' },
};

/** bitsProblem says what is wrong with a key size ("" = fine). */
export function bitsProblem(k: Pick<PolicyKey, "algorithm" | "bits">): string {
  if (!k.bits) return "";
  if (!isRSA(k.algorithm)) return "Only RSA keys take a size.";
  if (k.bits < 1024 || k.bits > 4096) return "RSA keys are 1024 to 4096 bits.";
  return "";
}

/** keysProblem checks a policy's keys as a set ("" = fine). */
export function keysProblem(keys: readonly PolicyKey[]): string {
  if (!keys.length) return "A policy has at least one key (a CSK, or a KSK and a ZSK).";
  const roles = new Set(keys.map((k) => k.role));
  if (roles.has("ksk") !== roles.has("zsk")) return "A KSK needs a ZSK and a ZSK needs a KSK (or use one CSK).";
  return "";
}

/* ---------- Durations ---------- */

const reDuration = /^(P([0-9]+Y)?([0-9]+M)?([0-9]+W)?([0-9]+D)?(T([0-9]+H)?([0-9]+M)?([0-9]+S)?)?|[0-9]+[smhdwy]?)$/i;

/** durationProblem: a BIND duration is ISO 8601 ("P14D", "PT1H") or a
 * number with an optional unit s, m, h, d, w or y ("14d", "3600"). */
export function durationProblem(v: string | undefined): string {
  const t = v ?? "";
  if (!t) return "";
  if (!reDuration.test(t) || /^p$/i.test(t) || /t$/i.test(t)) return `"${t}" is not a duration ("P14D", "14d", "PT1H", "3600").`;
  return "";
}

/** lifetimeProblem: a duration or unlimited. */
export function lifetimeProblem(v: string | undefined): string {
  if (v === "unlimited") return "";
  return durationProblem(v) ? 'The lifetime is a duration ("P90D", "90d") or unlimited.' : "";
}

const unitSeconds: Record<string, number> = { s: 1, m: 60, h: 3600, d: 86400, w: 604800, y: 31536000 };

/** durationSeconds reads a valid duration (months count 30 days, years
 * 365); undefined when it isn't one. */
export function durationSeconds(v: string | undefined): number | undefined {
  const t = (v ?? "").trim();
  if (!t || durationProblem(t)) return undefined;
  const n = /^(\d+)([smhdwy]?)$/i.exec(t);
  if (n) return Number(n[1]) * unitSeconds[(n[2] || "s").toLowerCase()];
  const m = /^P(?:(\d+)Y)?(?:(\d+)M)?(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/i.exec(t);
  if (!m) return undefined;
  const [y, mo, w, d, h, mi, s] = m.slice(1).map((x) => Number(x ?? 0));
  return y * 31536000 + mo * 2592000 + w * 604800 + d * 86400 + h * 3600 + mi * 60 + s;
}

/** durationText says a duration in words ("P14D" → "14 days"). */
export function durationText(v: string | undefined): string {
  const s = durationSeconds(v);
  if (s === undefined) return "";
  if (s === 0) return "0 seconds";
  const units: [number, string][] = [[31536000, "year"], [86400, "day"], [3600, "hour"], [60, "minute"], [1, "second"]];
  const parts: string[] = [];
  let rest = s;
  for (const [n, w] of units) {
    const q = Math.floor(rest / n);
    if (q) {
      parts.push(`${q} ${w}${q === 1 ? "" : "s"}`);
      rest -= q * n;
    }
  }
  return parts.slice(0, 2).join(" ");
}

/* ---------- Policy fields ---------- */

export type DurationField =
  | "signatures_validity"
  | "signatures_validity_dnskey"
  | "signatures_refresh"
  | "signatures_jitter"
  | "dnskey_ttl"
  | "max_zone_ttl"
  | "publish_safety"
  | "retire_safety"
  | "purge_keys"
  | "zone_propagation_delay"
  | "parent_ds_ttl"
  | "parent_propagation_delay";

export interface FieldHelp {
  /** BIND's option name. */
  label: string;
  help: string;
  /** What BIND uses when it's left empty. */
  def: string;
  /** Example values. */
  examples: string[];
}

/** Every duration field of a policy, in the order the page shows them. */
export const DURATION_FIELDS: Record<DurationField, FieldHelp> = {
  signatures_validity: { label: "signatures-validity", help: "How long a signature (RRSIG) on the zone's records stays valid.", def: "P14D", examples: ["P14D", "14d"] },
  signatures_validity_dnskey: { label: "signatures-validity-dnskey", help: "How long a signature on the DNSKEY set stays valid.", def: "P14D", examples: ["P14D", "21d"] },
  signatures_refresh: { label: "signatures-refresh", help: "How long before a signature expires BIND signs it again; shorter than the validity.", def: "P5D", examples: ["P5D", "5d"] },
  signatures_jitter: { label: "signatures-jitter", help: "Spreads signature expiry over this window, so the whole zone isn't re-signed at once.", def: "PT12H", examples: ["PT12H", "12h"] },
  dnskey_ttl: { label: "dnskey-ttl", help: "The TTL of the zone's DNSKEY records.", def: "PT1H", examples: ["PT1H", "3600"] },
  max_zone_ttl: { label: "max-zone-ttl", help: "The largest TTL in the zone: BIND caps records at it and times key rolls with it. Zones with longer TTLs fail to load.", def: "PT24H", examples: ["PT24H", "1d"] },
  publish_safety: { label: "publish-safety", help: "Extra time a new key is published before it is used, for delays in propagation.", def: "PT1H", examples: ["PT1H", "1h"] },
  retire_safety: { label: "retire-safety", help: "Extra time an old key stays published after it stops being used.", def: "PT1H", examples: ["PT1H", "2h"] },
  purge_keys: { label: "purge-keys", help: "How long after a key is removed from the zone its files are deleted from the key directory; 0 keeps them.", def: "P90D", examples: ["P90D", "0"] },
  zone_propagation_delay: { label: "zone-propagation-delay", help: "How long a change takes to reach every secondary of the zone.", def: "PT5M", examples: ["PT5M", "300"] },
  parent_ds_ttl: { label: "parent-ds-ttl", help: "The TTL of the DS record at the parent zone (the registry's).", def: "P1D", examples: ["P1D", "PT1H"] },
  parent_propagation_delay: { label: "parent-propagation-delay", help: "How long a DS change takes to reach every server of the parent zone.", def: "PT1H", examples: ["PT1H", "PT2H"] },
};

export const DURATION_GROUPS: { title: string; help: string; fields: DurationField[] }[] = [
  {
    title: "Signatures",
    help: "How long signatures last and when BIND renews them.",
    fields: ["signatures_validity", "signatures_validity_dnskey", "signatures_refresh", "signatures_jitter"],
  },
  {
    title: "Zone timing",
    help: "The zone's TTLs and the safety margins key rolls wait for.",
    fields: ["dnskey_ttl", "max_zone_ttl", "publish_safety", "retire_safety", "zone_propagation_delay", "purge_keys"],
  },
  {
    title: "Parent zone",
    help: "The parent's DS record: key signing key rolls wait for it.",
    fields: ["parent_ds_ttl", "parent_propagation_delay"],
  },
];

/** The other fields of a policy, explained. */
export const POLICY_FIELD_TERMS: Record<"name" | "keys" | "nsec3" | "cdnskey" | "cds_digest_types" | "inline_signing" | "offline_ksk", Term> = {
  name: { label: "Name", help: "Zones name the policy (zone DNSSEC section). Letters, digits, hyphen and underscore." },
  keys: { label: "Keys", help: "The keys BIND creates, uses and rolls for each zone of the policy: one CSK, or a KSK and a ZSK." },
  nsec3: { label: "Denial of existence", help: "How the signed zone proves a name or type doesn't exist: NSEC or NSEC3." },
  cdnskey: { label: "cdnskey", help: "Publish CDNSKEY records, so a parent that scans for them (RFC 7344, RFC 8078) can update the DS by itself." },
  cds_digest_types: { label: "cds-digest-types", help: "The digests of the CDS records published for the parent; empty = SHA-256." },
  inline_signing: { label: "inline-signing", help: "Sign a copy of the zone and keep the zone file unsigned (BIND's default with a policy), or sign the zone in place." },
  offline_ksk: { label: "offline-ksk", help: "The KSK's private key is kept offline: BIND gets pre-signed DNSKEY sets (key signing requests) instead of signing them itself." },
};

export const DENIAL_TERMS: Record<"nsec" | "nsec3" | "iterations" | "optout" | "salt_length", Term> = {
  nsec: { label: "NSEC", help: "Proves non-existence by naming the next name in the zone: simple and fast, but lets anyone list the zone's names." },
  nsec3: { label: "NSEC3", help: "Proves non-existence with hashed names, so walking the zone gives hashes instead of names." },
  iterations: { label: "Iterations", help: "Extra hash rounds; BIND 9.20 takes 0 only (RFC 9276: more rounds cost validators without protecting the names)." },
  optout: { label: "Opt-out", help: "Leaves unsigned delegations out of the NSEC3 chain: for large zones of mostly unsigned delegations (TLD-like)." },
  salt_length: { label: "Salt length", help: "Length of a random salt in bytes, 0 to 255; RFC 9276 recommends 0 (no salt)." },
};

export const CDS_DIGEST_TYPES = ["sha-256", "sha-384", "2", "4"] as const;

export const CDS_DIGEST_TERMS: Record<(typeof CDS_DIGEST_TYPES)[number], Term> = {
  "sha-256": { label: "SHA-256", help: "Digest type 2: what parents expect (BIND's default)." },
  "sha-384": { label: "SHA-384", help: "Digest type 4: a longer digest; few parents need it." },
  "2": { label: "2", help: "Digest type 2, SHA-256, by its number." },
  "4": { label: "4", help: "Digest type 4, SHA-384, by its number." },
};

export const YESNO_TERMS: Record<"cdnskey" | "inline_signing" | "offline_ksk", Record<"" | "yes" | "no", Term>> = {
  cdnskey: {
    "": { label: "BIND's default (yes)", help: "CDNSKEY records are published along with CDS." },
    yes: { label: "Yes", help: "Publish CDNSKEY records for the parent." },
    no: { label: "No", help: "Publish CDS records only." },
  },
  inline_signing: {
    "": { label: "BIND's default (yes)", help: "A policy signs inline: the zone file stays unsigned, BIND serves a signed copy." },
    yes: { label: "Yes", help: "Keep the zone file unsigned and serve a signed copy BIND maintains beside it." },
    no: { label: "No", help: "Sign the zone in place; needs dynamic updates allowed for BIND to write the signatures." },
  },
  offline_ksk: {
    "": { label: "BIND's default (no)", help: "BIND holds every private key and signs the DNSKEY set itself." },
    yes: { label: "Yes", help: "The KSK is kept offline; import signed key bundles with dnssec-ksr. Advanced." },
    no: { label: "No", help: "BIND holds every private key and signs the DNSKEY set itself." },
  },
};

/* ---------- Built-in policies ---------- */

export const BUILTIN_POLICIES = ["default", "insecure", "none"] as const;

export const BUILTIN_POLICY_DETAILS: Record<(typeof BUILTIN_POLICIES)[number], string> = {
  default:
    "One CSK, ecdsap256sha256, lifetime unlimited; NSEC; signatures valid 14 days and refreshed 5 days before they expire; DNSKEY TTL 1 hour; max zone TTL 1 day. Publish the DS at the parent once the zone is signed.",
  insecure:
    "Use it to turn signing off safely: BIND keeps the keys and signatures while the parent still has the DS and removes them once it is gone (remove the DS at the parent first). Then switch the zone to none.",
  none: "The zone is not signed. Switching a signed zone straight to none breaks validation while the parent still has its DS: go through insecure.",
};

/* ---------- Policies and zones ---------- */

export const rePolicyName = /^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$/;

/** policyNameProblem says what is wrong with a policy name ("" = fine). */
export function policyNameProblem(name: string, others: readonly string[]): string {
  if (!rePolicyName.test(name)) return "Policy names are letters, digits, hyphen and underscore (63 at most), starting with a letter or digit.";
  if ((BUILTIN_POLICIES as readonly string[]).includes(name)) return `"${name}" is one of BIND's built-in policies: use it without defining it.`;
  if (others.includes(name)) return `There is already a policy named "${name}".`;
  return "";
}

/** zonesUsing are the zones signed with a policy. */
export function zonesUsing(p: Plan | undefined, policy: string): string[] {
  return (p?.zones ?? []).filter((z) => z.dnssec?.policy === policy).map((z) => z.name);
}

/** renamePolicy renames a policy and the zones using it; returns how
 * many zones changed. Changes p. */
export function renamePolicy(p: Plan, from: string, to: string): number {
  let n = 0;
  for (const d of p.dnssec_policies ?? []) if (d.name === from) d.name = to;
  for (const z of p.zones ?? []) {
    if (z.dnssec?.policy === from) {
      z.dnssec.policy = to;
      n++;
    }
  }
  return n;
}

export type PolicyPreset = "csk" | "ksk-zsk";

export const PRESET_TERMS: Record<PolicyPreset, Term> = {
  csk: { label: "One CSK", help: "One ECDSA P-256 combined signing key that never rolls, like BIND's default policy: simple, the DS at the parent never changes." },
  "ksk-zsk": { label: "KSK + ZSK", help: "An ECDSA P-256 KSK that never rolls and a ZSK rolled every 90 days: the zone's signing key changes without touching the parent." },
};

/** newPolicy is a policy that validates as it stands. */
export function newPolicy(name: string, preset: PolicyPreset): DNSSECPolicy {
  const keys: PolicyKey[] =
    preset === "csk"
      ? [{ role: "csk", algorithm: "ecdsap256sha256", lifetime: "unlimited" }]
      : [
          { role: "ksk", algorithm: "ecdsap256sha256", lifetime: "unlimited" },
          { role: "zsk", algorithm: "ecdsap256sha256", lifetime: "P90D" },
        ];
  return { name, keys };
}
