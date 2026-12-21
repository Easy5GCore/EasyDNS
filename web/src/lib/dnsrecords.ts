// Record sets as the Zones page edits them: per record type the fields of
// one record, with help for every field and every value offered; reading
// canonical rdata into fields and writing fields back (names qualified
// with the zone, character strings quoted with their escapes); and checks
// that mirror internal/dnsplan (rdata.go CheckRData, validate.go rrset)
// before an edit reaches the draft. The server stays the final word. Pure
// (dnsrecords.test.ts, with the explanation coverage test).
import { MAX_TTL, fqdnProblem, ownerProblem, qualify, shortName, type RRSet } from "./dnsplan.ts";

/* ---------- Types ---------- */

/** The record types the Records tab edits (SOA lives in Settings, DNSKEY
 * comes from signing). */
export const EDITABLE_TYPES = ["A", "AAAA", "CNAME", "MX", "TXT", "SRV", "NAPTR", "NS", "PTR", "CAA", "TLSA", "DS"] as const;
export type EditableType = (typeof EDITABLE_TYPES)[number];

/** Types the plan holds that the Records tab shows but doesn't edit. */
export const READONLY_TYPES = ["SOA", "DNSKEY"] as const;

/** Every type the plan holds (internal/dnsplan Types). */
export const KNOWN_TYPES = ["A", "NS", "CNAME", "SOA", "PTR", "MX", "TXT", "AAAA", "SRV", "NAPTR", "DS", "DNSKEY", "TLSA", "CAA"] as const;

export function isEditableType(t: string): t is EditableType {
  return (EDITABLE_TYPES as readonly string[]).includes(t);
}

export function isKnownType(t: string): boolean {
  return (KNOWN_TYPES as readonly string[]).includes(t);
}

/* ---------- The fields of a record ---------- */

/** A value offered for a field, with what it means. */
export interface Choice {
  value: string;
  label: string;
  help: string;
}

export type FieldKind =
  | "address4" // an IPv4 address
  | "address6" // an IPv6 address
  | "name" // a domain name (relative to the zone or fully qualified)
  | "target" // a name, or "." for none
  | "number" // an unsigned number up to max
  | "choice" // one of choices (others kept when read unless strict)
  | "string" // one character string (quoted when written)
  | "strings" // one or more character strings (TXT)
  | "hex"; // hexadecimal data

export interface RecordField {
  key: string;
  label: string;
  help: string;
  kind: FieldKind;
  placeholder?: string;
  /** number: the largest value. */
  max?: number;
  /** choice: the values offered. */
  choices?: Choice[];
  /** choice: only the values offered are valid. */
  strict?: boolean;
  /** choice: the value a new record starts with. */
  initial?: string;
  /** string: values suggested while typing, each explained. */
  suggestions?: Choice[];
  /** Shown across the whole row of the record editor. */
  wide?: boolean;
}

const nameHelp = 'Type it relative to the zone ("mail"), "@" for the zone\'s apex, or fully qualified with a trailing dot ("mail.example.net.").';

/** TLSA certificate usages (RFC 6698, RFC 7218 mnemonics). */
export const TLSA_USAGES: Choice[] = [
  { value: "0", label: "0 PKIX-TA (CA constraint)", help: "The server's chain must contain this CA certificate and also validate against the public CAs a client trusts." },
  { value: "1", label: "1 PKIX-EE (service certificate)", help: "The server's own certificate must match, and also validate against the public CAs a client trusts." },
  { value: "2", label: "2 DANE-TA (trust anchor)", help: "This CA is the trust anchor of the server's chain, whether or not it is a public CA." },
  { value: "3", label: "3 DANE-EE (domain-issued certificate)", help: "The server's own certificate or key must match; no CA is checked. The usual choice (\"3 1 1\")." },
];

/** TLSA selectors. */
export const TLSA_SELECTORS: Choice[] = [
  { value: "0", label: "0 Full certificate", help: "Match the whole certificate: a renewed certificate needs a new record." },
  { value: "1", label: "1 Public key (SPKI)", help: "Match only the public key (SubjectPublicKeyInfo): a certificate renewed with the same key still matches." },
];

/** TLSA matching types. */
export const TLSA_MATCHING: Choice[] = [
  { value: "0", label: "0 Exact (no hash)", help: "The data is the whole certificate or key, in hex." },
  { value: "1", label: "1 SHA-256", help: "The data is the SHA-256 digest of the certificate or key: 32 bytes, 64 hex digits." },
  { value: "2", label: "2 SHA-512", help: "The data is the SHA-512 digest of the certificate or key: 64 bytes, 128 hex digits." },
];

/** DNSSEC algorithm numbers (IANA DNS Security Algorithm Numbers). */
export const DNSSEC_ALGORITHMS: Choice[] = [
  { value: "8", label: "8 RSASHA256", help: "RSA with SHA-256: widely supported, large keys and signatures." },
  { value: "10", label: "10 RSASHA512", help: "RSA with SHA-512." },
  { value: "13", label: "13 ECDSAP256SHA256", help: "ECDSA on curve P-256 with SHA-256: small and fast, the recommended algorithm and BIND's default." },
  { value: "14", label: "14 ECDSAP384SHA384", help: "ECDSA on curve P-384 with SHA-384." },
  { value: "15", label: "15 ED25519", help: "Edwards-curve Ed25519 (RFC 8080): small and fast; not every validator supports it yet." },
  { value: "16", label: "16 ED448", help: "Edwards-curve Ed448 (RFC 8080)." },
];

/** DS digest types. */
export const DS_DIGEST_TYPES: Choice[] = [
  { value: "1", label: "1 SHA-1", help: "Legacy: 20 bytes, 40 hex digits. Use SHA-256 where the parent takes it." },
  { value: "2", label: "2 SHA-256", help: "The usual digest: 32 bytes, 64 hex digits." },
  { value: "4", label: "4 SHA-384", help: "SHA-384: 48 bytes, 96 hex digits." },
];

/** CAA flags. */
export const CAA_FLAGS: Choice[] = [
  { value: "0", label: "0 Not critical", help: "A CA that doesn't know the tag may ignore the record." },
  { value: "128", label: "128 Critical", help: "A CA that doesn't understand the tag must not issue a certificate for the name." },
];

/** CAA property tags. */
export const CAA_TAGS: Choice[] = [
  { value: "issue", label: "issue", help: 'The CA allowed to issue certificates for the name: its domain, such as "letsencrypt.org"; ";" alone allows none.' },
  { value: "issuewild", label: "issuewild", help: "Like issue, for wildcard certificates only; when present it overrides issue for them." },
  { value: "iodef", label: "iodef", help: 'Where CAs report a refused certificate request: a "mailto:" or "https:" URL.' },
  { value: "contactemail", label: "contactemail", help: "An e-mail address CAs may use to reach the domain's owner while validating a request." },
  { value: "contactphone", label: "contactphone", help: "A phone number CAs may use to reach the domain's owner while validating a request." },
  { value: "issuemail", label: "issuemail", help: "The CA allowed to issue S/MIME (e-mail) certificates for addresses at the name (RFC 9495)." },
  { value: "issuevmc", label: "issuevmc", help: "The CA allowed to issue verified mark certificates (BIMI logos) for the name." },
];

/** NAPTR flags (RFC 3403, RFC 3404). */
export const NAPTR_FLAGS: Choice[] = [
  { value: "", label: "None (non-terminal)", help: "Not the last step: look up the NAPTR records of the replacement name next." },
  { value: "S", label: "S (SRV)", help: "The last step: look up the SRV records of the replacement name next." },
  { value: "A", label: "A (address)", help: "The last step: look up the A and AAAA records of the replacement name next." },
  { value: "U", label: "U (URI)", help: 'The last step: the regexp yields a URI (sip:, mailto:, ...); the replacement is ".".' },
  { value: "P", label: "P (protocol)", help: "The service's own protocol says what happens next." },
];

/** NAPTR services EasyDNS knows, as the telecom rules and SIP use them. */
export const NAPTR_SERVICES: Choice[] = [
  { value: "SIP+D2U", label: "SIP+D2U", help: "SIP over UDP (RFC 3263): the replacement is the _sip._udp SRV name." },
  { value: "SIP+D2T", label: "SIP+D2T", help: "SIP over TCP (RFC 3263): the replacement is the _sip._tcp SRV name." },
  { value: "SIPS+D2T", label: "SIPS+D2T", help: "SIP over TLS (RFC 3263): the replacement is the _sips._tcp SRV name." },
  { value: "E2U+sip", label: "E2U+sip", help: "ENUM (RFC 6116): the regexp turns a telephone number into a SIP URI." },
  { value: "E2U+tel", label: "E2U+tel", help: "ENUM (RFC 6116): the regexp turns a telephone number into a tel: URI." },
  {
    value: "x-3gpp-pgw:x-s5-gtp:x-s8-gtp:x-s2b-gtp",
    label: "x-3gpp-pgw:x-s5-gtp:x-s8-gtp:x-s2b-gtp",
    help: "3GPP gateway selection (TS 29.303): a PGW reachable over S5, S8 and S2b GTP; the MME picks it for an APN.",
  },
  {
    value: "x-3gpp-sgw:x-s5-gtp:x-s11",
    label: "x-3gpp-sgw:x-s5-gtp:x-s11",
    help: "3GPP gateway selection (TS 29.303): an SGW reachable over S5 GTP and S11 for a tracking area.",
  },
  { value: "x-3gpp-mme:x-s10", label: "x-3gpp-mme:x-s10", help: "3GPP node selection (TS 29.303): an MME reachable over S10, from another MME." },
  { value: "x-3gpp-amf:x-n2", label: "x-3gpp-amf:x-n2", help: "3GPP node selection (TS 29.303): an AMF reachable over N2 (NGAP from the gNBs)." },
];

/** The 3GPP node and interface tokens of an "x-3gpp-..." NAPTR service. */
export const THREEGPP_TOKENS: Record<string, string> = {
  "x-3gpp-pgw": "a PDN gateway (PGW)",
  "x-3gpp-sgw": "a serving gateway (SGW)",
  "x-3gpp-ggsn": "a GGSN (2G/3G gateway)",
  "x-3gpp-sgsn": "an SGSN (2G/3G serving node)",
  "x-3gpp-mme": "an MME",
  "x-3gpp-amf": "an AMF",
  "x-3gpp-upf": "a UPF",
  "x-s5-gtp": "S5 over GTP",
  "x-s8-gtp": "S8 over GTP (roaming)",
  "x-s2b-gtp": "S2b over GTP (untrusted Wi-Fi through an ePDG)",
  "x-s2a-gtp": "S2a over GTP (trusted Wi-Fi)",
  "x-s11": "S11 (from the MME)",
  "x-s10": "S10 (MME to MME)",
  "x-s4": "S4 (from an SGSN)",
  "x-gn": "Gn (2G/3G)",
  "x-gp": "Gp (2G/3G roaming)",
  "x-n2": "N2 (NGAP from the gNBs)",
  "x-sxa": "Sxa (from the SGW control plane)",
  "x-sxb": "Sxb (from the PGW control plane)",
  "x-n4": "N4 (from the SMF)",
};

/** naptrServiceHelp explains a NAPTR service ("" when EasyDNS doesn't know
 * it). An x-3gpp service is explained token by token. */
export function naptrServiceHelp(service: string): string {
  const s = service.trim();
  if (!s) return "No service: an intermediate rule that leads to further NAPTR records.";
  const known = NAPTR_SERVICES.find((c) => c.value.toLowerCase() === s.toLowerCase());
  if (known) return known.help;
  const parts = s.toLowerCase().split(":");
  if (parts[0].startsWith("x-3gpp-") && parts.every((p) => THREEGPP_TOKENS[p])) {
    const [node, ...ifs] = parts;
    return `3GPP selection (TS 29.303): ${THREEGPP_TOKENS[node]}${ifs.length ? ` reachable over ${ifs.map((i) => THREEGPP_TOKENS[i]).join(", ")}` : ""}.`;
  }
  return "";
}

/** The fields of one record, per type, in rdata order. */
export const RECORD_FIELDS: Record<EditableType, RecordField[]> = {
  A: [{ key: "address", label: "IPv4 address", kind: "address4", placeholder: "192.0.2.10", help: "The IPv4 address the name resolves to." }],
  AAAA: [{ key: "address", label: "IPv6 address", kind: "address6", placeholder: "2001:db8::10", help: "The IPv6 address the name resolves to." }],
  CNAME: [
    { key: "target", label: "Canonical name", kind: "name", placeholder: "www", wide: true, help: `The name the owner is an alias of. ${nameHelp}` },
  ],
  PTR: [
    {
      key: "target",
      label: "Host name",
      kind: "name",
      placeholder: "host.example.net.",
      wide: true,
      help: `The name the address belongs to; usually fully qualified (trailing dot), since it lies outside the reverse zone. ${nameHelp}`,
    },
  ],
  NS: [
    {
      key: "target",
      label: "Name server",
      kind: "name",
      placeholder: "ns1",
      wide: true,
      help: `A server authoritative for the zone (at "@") or for the child zone delegated at this owner; inside the zone it needs an A or AAAA record (glue). ${nameHelp}`,
    },
  ],
  MX: [
    { key: "preference", label: "Preference", kind: "number", max: 65535, placeholder: "10", help: "Lower values are tried first; mail exchangers with the same value share the load." },
    {
      key: "exchange",
      label: "Mail exchanger",
      kind: "target",
      placeholder: "mail",
      help: `The host that takes mail for the owner; "." alone says the name takes no mail (null MX, RFC 7505). ${nameHelp}`,
    },
  ],
  TXT: [
    {
      key: "strings",
      label: "Text",
      kind: "strings",
      wide: true,
      help: "One or more strings of text. Each string holds up to 255 bytes: longer text is split into 255-byte strings when saved, which SPF and DKIM readers join back together.",
    },
  ],
  SRV: [
    { key: "priority", label: "Priority", kind: "number", max: 65535, placeholder: "10", help: "Clients try the lowest priority first and the next only when none of those answer." },
    { key: "weight", label: "Weight", kind: "number", max: 65535, placeholder: "10", help: "Among targets of the same priority, the share of clients each gets (0 = only when no other is left)." },
    { key: "port", label: "Port", kind: "number", max: 65535, placeholder: "5060", help: "The TCP or UDP port the service listens on at the target." },
    {
      key: "target",
      label: "Target",
      kind: "target",
      placeholder: "sip1",
      help: `The host offering the service; it needs addresses and must not be a CNAME. "." alone says the service is not offered at this name. ${nameHelp}`,
    },
  ],
  NAPTR: [
    { key: "order", label: "Order", kind: "number", max: 65535, placeholder: "100", help: "Rules are applied lowest order first; a later order is used only when no rule of a lower order fits." },
    { key: "preference", label: "Preference", kind: "number", max: 65535, placeholder: "10", help: "Among rules of the same order, the one to try first (lower first)." },
    { key: "flags", label: "Flags", kind: "choice", choices: NAPTR_FLAGS, initial: "", help: "What the next lookup is, and whether this rule is the last step." },
    {
      key: "service",
      label: "Service",
      kind: "string",
      placeholder: "SIP+D2U",
      suggestions: NAPTR_SERVICES,
      help: "The service and protocol this rule leads to, such as SIP+D2U for SIP over UDP or x-3gpp-pgw:x-s5-gtp for a 3GPP gateway.",
    },
    {
      key: "regexp",
      label: "Regexp",
      kind: "string",
      placeholder: "!^.*$!sip:info@example.net!",
      wide: true,
      help: 'A substitution applied to the queried name, written delimiter, regexp, delimiter, result, delimiter ("!^.*$!sip:info@example.net!"). Leave it empty when the rule uses a replacement name.',
    },
    {
      key: "replacement",
      label: "Replacement",
      kind: "target",
      placeholder: "_sip._udp",
      help: `The next name to look up, or "." when the regexp gives the result. ${nameHelp}`,
    },
  ],
  CAA: [
    { key: "flags", label: "Flags", kind: "choice", choices: CAA_FLAGS, initial: "0", help: "Whether a CA that doesn't know the tag must refuse to issue (critical)." },
    { key: "tag", label: "Tag", kind: "choice", choices: CAA_TAGS, initial: "issue", help: "What the record says: who may issue, or how to report and contact." },
    { key: "value", label: "Value", kind: "string", placeholder: "letsencrypt.org", wide: true, help: "The tag's value: a CA's domain for issue and issuewild, a URL for iodef, an address or number for contacts." },
  ],
  TLSA: [
    { key: "usage", label: "Certificate usage", kind: "choice", choices: TLSA_USAGES, strict: true, initial: "3", help: "Which certificate of the server's chain the record pins, and whether public CAs are checked too." },
    { key: "selector", label: "Selector", kind: "choice", choices: TLSA_SELECTORS, strict: true, initial: "1", help: "Whether the record matches the whole certificate or only its public key." },
    { key: "matching", label: "Matching type", kind: "choice", choices: TLSA_MATCHING, initial: "1", help: "Whether the data is the certificate or key itself or a digest of it." },
    {
      key: "data",
      label: "Certificate association data",
      kind: "hex",
      wide: true,
      placeholder: "hex digits",
      help: "The certificate, key or digest the selector and matching type describe, in hexadecimal.",
    },
  ],
  DS: [
    { key: "keytag", label: "Key tag", kind: "number", max: 65535, placeholder: "12345", help: "The tag of the child zone's key-signing key the digest is of (dnssec-dsfromkey prints it)." },
    { key: "algorithm", label: "Algorithm", kind: "choice", choices: DNSSEC_ALGORITHMS, initial: "13", help: "The DNSSEC algorithm of that key." },
    { key: "digesttype", label: "Digest type", kind: "choice", choices: DS_DIGEST_TYPES, initial: "2", help: "The hash the digest is made with." },
    { key: "digest", label: "Digest", kind: "hex", wide: true, placeholder: "hex digits", help: "The digest of the child zone's key, in hexadecimal, as the child's operator gives it." },
  ],
};

/** The values of one record's fields: text per field, a list for TXT. */
export type Fields = Record<string, string | string[]>;

export const fstr = (f: Fields, k: string): string => {
  const v = f[k];
  return typeof v === "string" ? v : "";
};
export const flist = (f: Fields, k: string): string[] => {
  const v = f[k];
  return Array.isArray(v) ? v : typeof v === "string" ? [v] : [];
};

/** emptyFields are the fields of a new record of type t. */
export function emptyFields(t: EditableType): Fields {
  const f: Fields = {};
  for (const fd of RECORD_FIELDS[t]) {
    if (fd.kind === "strings") f[fd.key] = [""];
    else f[fd.key] = fd.initial ?? "";
  }
  if (t === "MX") f.preference = "10";
  return f;
}

/* ---------- Presentation tokens (mirrors rdata.go tokenize) ---------- */

export interface Token {
  /** As written, quotes kept. */
  text: string;
  quoted: boolean;
}

/** tokenize splits rdata into tokens; a quoted string is one token. Throws
 * with the server's message on what a zone file can't hold. */
export function tokenize(s: string): Token[] {
  const out: Token[] = [];
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === " " || c === "\t") {
      i++;
    } else if (c === "\n" || c === "\r") {
      throw new Error("record data is one line");
    } else if (c === "(" || c === ")") {
      throw new Error("record data is one line, without parentheses");
    } else if (c === ";") {
      throw new Error('";" starts a comment in a zone file: quote it ("...") or escape it (\\;)');
    } else if (c === '"') {
      let j = i + 1;
      for (; j < s.length; j++) {
        if (s[j] === "\\") {
          j++;
          continue;
        }
        if (s[j] === '"') break;
        if (s[j] === "\n" || s[j] === "\r") throw new Error("record data is one line");
      }
      if (j >= s.length) throw new Error("a quoted string is not closed");
      out.push({ text: s.slice(i, j + 1), quoted: true });
      i = j + 1;
    } else {
      let j = i;
      for (; j < s.length; j++) {
        if (s[j] === "\\") {
          j++;
          continue;
        }
        if (" \t\"();\n\r".includes(s[j])) break;
      }
      if (j > s.length) j = s.length;
      out.push({ text: s.slice(i, j), quoted: false });
      i = j;
    }
  }
  return out;
}

const isDigit = (c: string | undefined) => !!c && c >= "0" && c <= "9";

/** charStringBytes decodes a character string token (quoted or not) to its
 * bytes, checking its escapes as the server does. */
export function charStringBytes(t: Token): number[] {
  const s = t.quoted ? t.text.slice(1, -1) : t.text;
  // The token's text is UTF-16; the zone file is UTF-8 bytes.
  const raw = Array.from(new TextEncoder().encode(s));
  const out: number[] = [];
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i];
    if (c < 0x20 || c === 0x7f) throw new Error("control characters must be escaped (\\DDD)");
    if (c !== 0x5c) {
      out.push(c);
      continue;
    }
    if (i + 1 >= raw.length) throw new Error("a backslash ends the string");
    const d = (k: number) => String.fromCharCode(raw[k] ?? 0);
    if (isDigit(d(i + 1))) {
      if (i + 3 >= raw.length || !isDigit(d(i + 2)) || !isDigit(d(i + 3))) throw new Error("\\DDD escapes take three digits");
      const n = Number(d(i + 1) + d(i + 2) + d(i + 3));
      if (n > 255) throw new Error(`\\${d(i + 1) + d(i + 2) + d(i + 3)} is not a byte`);
      out.push(n);
      i += 3;
      continue;
    }
    out.push(raw[i + 1]);
    i++;
  }
  return out;
}

const utf8 = new TextDecoder("utf-8", { fatal: true });

/** decodeCharString is a character string's text; undefined when its bytes
 * aren't UTF-8 text (then the record is edited as zone file text). */
function decodeCharString(t: Token): string | undefined {
  try {
    return utf8.decode(new Uint8Array(charStringBytes(t)));
  } catch {
    return undefined;
  }
}

/** byteLength is the length of text in a zone file (UTF-8 bytes). */
export const byteLength = (s: string) => new TextEncoder().encode(s).length;

/** quoteBytes writes bytes as a quoted character string: '"' and '\'
 * escaped, control and non-ASCII bytes as \DDD (as BIND prints them). */
function quoteBytes(bytes: readonly number[]): string {
  let out = '"';
  for (const b of bytes) {
    if (b === 0x22 || b === 0x5c) out += "\\" + String.fromCharCode(b);
    else if (b < 0x20 || b >= 0x7f) out += "\\" + String(b).padStart(3, "0");
    else out += String.fromCharCode(b);
  }
  return out + '"';
}

/** quote writes text as one quoted character string. */
export function quote(text: string): string {
  return quoteBytes(Array.from(new TextEncoder().encode(text)));
}

/** splitText cuts text into strings of at most 255 bytes, never inside a
 * UTF-8 character. */
export function splitText(text: string): number[][] {
  const bytes = Array.from(new TextEncoder().encode(text));
  if (bytes.length <= 255) return [bytes];
  const out: number[][] = [];
  let i = 0;
  while (i < bytes.length) {
    let end = Math.min(i + 255, bytes.length);
    // Back off while the next byte continues a character.
    while (end < bytes.length && end > i + 1 && (bytes[end] & 0xc0) === 0x80) end--;
    out.push(bytes.slice(i, end));
    i = end;
  }
  return out;
}

/* ---------- Addresses ---------- */

/** isIPv4 accepts a dotted quad as Go's netip does (no leading zeros). */
export function isIPv4(s: string): boolean {
  const p = s.split(".");
  return p.length === 4 && p.every((o) => /^(0|[1-9]\d{0,2})$/.test(o) && Number(o) <= 255);
}

/** isIPv6 accepts an IPv6 address without a zone, as Go's netip does. */
export function isIPv6(s: string): boolean {
  if (!s.includes(":") || s.includes("%")) return false;
  const groups = 8;
  let text = s;
  const lastColon = text.lastIndexOf(":");
  const tail = text.slice(lastColon + 1);
  if (tail.includes(".")) {
    // An IPv4 tail stands for the last two groups.
    if (!isIPv4(tail)) return false;
    text = text.slice(0, lastColon + 1) + "0:0";
  }
  const halves = text.split("::");
  if (halves.length > 2) return false;
  const part = (h: string) => (h === "" ? [] : h.split(":"));
  const head = part(halves[0]);
  const rest = halves.length === 2 ? part(halves[1]) : [];
  const all = [...head, ...rest];
  if (!all.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g))) return false;
  if (halves.length === 1) return all.length === groups;
  return all.length < groups;
}

/* ---------- Names ---------- */

const reHostLabel = /^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/;

/** isHostname: every label letters, digits and hyphens (BIND's
 * check-names), a leading "*" allowed when wildcard. */
export function isHostname(n: string, wildcard: boolean): boolean {
  const t = n.replace(/\.$/, "");
  if (t === "" || t === "@") return true;
  return t.split(".").every((l, i) => (wildcard && i === 0 && l === "*") || reHostLabel.test(l));
}

/** The positions of names in each type's rdata. */
const NAME_AT: Record<string, number> = { NS: 0, CNAME: 0, PTR: 0, MX: 1, SRV: 3, NAPTR: 5 };

/* ---------- Check (mirrors rdata.go CheckRData) ---------- */

const capital = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : s);

function uintField(s: string, bits: number, what: string): number {
  const max = 2 ** bits - 1;
  if (!/^\d+$/.test(s) || Number(s) > max) throw new Error(`${what} "${s}" is not a number from 0 to ${max}`);
  return Number(s);
}

function nameField(s: string, what: string) {
  const p = fqdnProblem(s);
  if (p) throw new Error(`${what} "${s}": ${p}`);
}

function targetField(s: string, what: string) {
  if (s !== ".") nameField(s, what);
}

function hexBlob(ts: Token[]): number {
  const s = ts.map((t) => t.text).join("");
  if (!/^[0-9a-fA-F]+$/.test(s) || s.length % 2 !== 0) throw new Error("the data is not hexadecimal (an even number of 0-9 and A-F)");
  return s.length / 2;
}

/** checkRData says what is wrong with one record's rdata in canonical
 * form ("" = fine), in the server's words. */
export function checkRData(typ: string, data: string): string {
  try {
    checkOrThrow(typ, data);
    return "";
  } catch (e) {
    return capital((e as Error).message) + ".";
  }
}

function checkOrThrow(typ: string, data: string) {
  if (!isKnownType(typ)) throw new Error(`EasyDNS holds no ${typ} records`);
  const ts = tokenize(data);
  if (!ts.length) throw new Error("the record data is empty");
  const need = (n: number, form: string) => {
    if (ts.length !== n) throw new Error(`${typ} data is ${form}`);
  };
  const atLeast = (n: number, form: string) => {
    if (ts.length < n) throw new Error(`${typ} data is ${form}`);
  };
  const plain = (...idx: number[]) => {
    for (const i of idx) if (ts[i].quoted) throw new Error(`${typ} data field ${i + 1} is written without quotes`);
  };
  const plainAll = () => plain(...ts.map((_, i) => i));
  switch (typ) {
    case "A":
    case "AAAA": {
      need(1, "one address");
      const ok = !ts[0].quoted && (typ === "A" ? isIPv4(ts[0].text) : isIPv6(ts[0].text));
      if (!ok) throw new Error(`"${ts[0].text}" is not an ${typ === "A" ? "IPv4" : "IPv6"} address`);
      return;
    }
    case "CNAME":
    case "PTR":
    case "NS":
      need(1, "one fully qualified name");
      plain(0);
      return nameField(ts[0].text, "the name");
    case "MX":
      need(2, "<preference> <exchange>");
      plain(0, 1);
      uintField(ts[0].text, 16, "the preference");
      return targetField(ts[1].text, "the exchange");
    case "TXT":
      for (const t of ts) {
        if (charStringBytes(t).length > 255) throw new Error("each TXT string holds 255 bytes at most: split longer text into several quoted strings");
      }
      return;
    case "SRV":
      need(4, "<priority> <weight> <port> <target>");
      plain(0, 1, 2, 3);
      ["the priority", "the weight", "the port"].forEach((w, i) => uintField(ts[i].text, 16, w));
      return targetField(ts[3].text, "the target");
    case "NAPTR": {
      need(6, '<order> <preference> "<flags>" "<service>" "<regexp>" <replacement>');
      plain(0, 1, 5);
      ["the order", "the preference"].forEach((w, i) => uintField(ts[i].text, 16, w));
      const cs = [2, 3, 4].map((i) => {
        const b = charStringBytes(ts[i]);
        if (b.length > 255) throw new Error("NAPTR strings hold 255 bytes at most");
        return String.fromCharCode(...b);
      });
      if (!/^[A-Za-z0-9]*$/.test(cs[0])) throw new Error(`NAPTR flags "${cs[0]}" are letters and digits only`);
      targetField(ts[5].text, "the replacement");
      if (cs[2] !== "" && ts[5].text !== ".") throw new Error('a NAPTR record uses either a regexp or a replacement: with a regexp the replacement is "."');
      return;
    }
    case "SOA":
      need(7, "<mname> <rname> <serial> <refresh> <retry> <expire> <minimum>");
      plain(0, 1, 2, 3, 4, 5, 6);
      nameField(ts[0].text, "the primary server (mname)");
      nameField(ts[1].text, "the mailbox (rname)");
      ["the serial", "the refresh", "the retry", "the expire", "the minimum"].forEach((w, i) => uintField(ts[2 + i].text, 32, w));
      return;
    case "CAA":
      need(3, '<flags> <tag> "<value>"');
      plain(0, 1);
      uintField(ts[0].text, 8, "the flags");
      if (!/^[A-Za-z0-9]{1,15}$/.test(ts[1].text)) throw new Error(`CAA tag "${ts[1].text}" is 1 to 15 letters and digits (issue, issuewild, iodef, ...)`);
      charStringBytes(ts[2]);
      return;
    case "TLSA": {
      atLeast(4, "<usage> <selector> <matching type> <hex data>");
      plainAll();
      if (uintField(ts[0].text, 8, "the usage") > 3) throw new Error(`TLSA usage ${ts[0].text} is not 0 to 3`);
      if (uintField(ts[1].text, 8, "the selector") > 1) throw new Error(`TLSA selector ${ts[1].text} is not 0 or 1`);
      const mt = uintField(ts[2].text, 8, "the matching type");
      const n = hexBlob(ts.slice(3));
      const want = ({ 1: 32, 2: 64 } as Record<number, number>)[mt];
      if (want && n !== want) throw new Error(`a TLSA matching type ${mt} digest is ${want} bytes, not ${n}`);
      return;
    }
    case "DS": {
      atLeast(4, "<key tag> <algorithm> <digest type> <hex digest>");
      plainAll();
      uintField(ts[0].text, 16, "the key tag");
      uintField(ts[1].text, 8, "the algorithm");
      const dt = uintField(ts[2].text, 8, "the digest type");
      const n = hexBlob(ts.slice(3));
      const want = ({ 1: 20, 2: 32, 4: 48 } as Record<number, number>)[dt];
      if (want && n !== want) throw new Error(`a DS digest type ${dt} digest is ${want} bytes, not ${n}`);
      return;
    }
    case "DNSKEY": {
      atLeast(4, "<flags> <protocol> <algorithm> <base64 key>");
      plainAll();
      uintField(ts[0].text, 16, "the flags");
      if (ts[1].text !== "3") throw new Error("the DNSKEY protocol is 3");
      uintField(ts[2].text, 8, "the algorithm");
      const k = ts.slice(3).map((t) => t.text).join("");
      if (!/^[A-Za-z0-9+/]+={0,2}$/.test(k) || k.length % 4 !== 0) throw new Error("the DNSKEY key is not base64");
      return;
    }
  }
}

/** normRData is the comparable form of rdata (mirrors rdata.go normRData):
 * the duplicate check compares it. */
export function normRData(typ: string, data: string): string {
  let ts: Token[];
  try {
    ts = tokenize(data);
  } catch {
    return data;
  }
  let f = ts.map((t) => t.text);
  const lower = (...idx: number[]) => idx.forEach((i) => i < f.length && (f[i] = f[i].toLowerCase()));
  const blob = (from: number, upper: boolean) => {
    if (f.length > from) {
      let s = f.slice(from).join("");
      if (upper) s = s.toUpperCase();
      f = [...f.slice(0, from), s];
    }
  };
  switch (typ) {
    case "A":
    case "AAAA":
      if (f.length === 1) f[0] = typ === "AAAA" ? canonIPv6(f[0]) : f[0];
      break;
    case "CNAME":
    case "PTR":
    case "NS":
      lower(0);
      break;
    case "MX":
      lower(1);
      break;
    case "SRV":
      lower(3);
      break;
    case "NAPTR":
      lower(5);
      break;
    case "SOA":
      lower(0, 1);
      break;
    case "TLSA":
    case "DS":
      blob(3, true);
      break;
    case "DNSKEY":
      blob(3, false);
      break;
  }
  return f.join(" ");
}

/** canonIPv6 is an IPv6 address's comparable form (all eight groups). */
function canonIPv6(a: string): string {
  if (!isIPv6(a)) return a;
  let s = a.toLowerCase();
  const last = s.slice(s.lastIndexOf(":") + 1);
  if (last.includes(".")) {
    const o = last.split(".").map(Number);
    s = s.slice(0, s.lastIndexOf(":") + 1) + ((o[0] << 8) | o[1]).toString(16) + ":" + ((o[2] << 8) | o[3]).toString(16);
  }
  const [h, t] = s.split("::");
  const head = h ? h.split(":") : [];
  const tail = t !== undefined && t ? t.split(":") : [];
  const fill = s.includes("::") ? 8 - head.length - tail.length : 0;
  return [...head, ...Array(fill).fill("0"), ...tail].map((g) => g.replace(/^0+(?=.)/, "")).join(":");
}

/* ---------- Fields <-> rdata ---------- */

/** parseRData reads one record's canonical rdata into its fields, names
 * shown relative to zone where they lie inside it. null when the data
 * doesn't read as fields (then it is edited as zone file text). */
export function parseRData(type: string, data: string, zone: string): Fields | null {
  if (!isEditableType(type)) return null;
  let ts: Token[];
  try {
    ts = tokenize(data);
  } catch {
    return null;
  }
  const n = (k: number) => !!ts[k] && !ts[k].quoted;
  const name = (k: number) => shortName(ts[k].text, zone);
  const cs = (k: number) => decodeCharString(ts[k]);
  switch (type) {
    case "A":
    case "AAAA":
      return ts.length === 1 && n(0) ? { address: ts[0].text } : null;
    case "CNAME":
    case "PTR":
    case "NS":
      return ts.length === 1 && n(0) ? { target: name(0) } : null;
    case "MX":
      return ts.length === 2 && n(0) && n(1) ? { preference: ts[0].text, exchange: name(1) } : null;
    case "TXT": {
      if (!ts.length) return null;
      const strings = ts.map((t) => decodeCharString(t));
      return strings.every((s) => s !== undefined) ? { strings: strings as string[] } : null;
    }
    case "SRV":
      return ts.length === 4 && [0, 1, 2, 3].every(n)
        ? { priority: ts[0].text, weight: ts[1].text, port: ts[2].text, target: name(3) }
        : null;
    case "NAPTR": {
      if (ts.length !== 6 || !n(0) || !n(1) || !n(5)) return null;
      const [flags, service, regexp] = [cs(2), cs(3), cs(4)];
      if (flags === undefined || service === undefined || regexp === undefined) return null;
      return { order: ts[0].text, preference: ts[1].text, flags, service, regexp, replacement: name(5) };
    }
    case "CAA": {
      if (ts.length !== 3 || !n(0) || !n(1)) return null;
      const value = cs(2);
      return value === undefined ? null : { flags: ts[0].text, tag: ts[1].text, value };
    }
    case "TLSA":
      return ts.length >= 4 && ts.every((_, i) => n(i))
        ? { usage: ts[0].text, selector: ts[1].text, matching: ts[2].text, data: ts.slice(3).map((t) => t.text).join("") }
        : null;
    case "DS":
      return ts.length >= 4 && ts.every((_, i) => n(i))
        ? { keytag: ts[0].text, algorithm: ts[1].text, digesttype: ts[2].text, digest: ts.slice(3).map((t) => t.text).join("") }
        : null;
  }
}

/** formatRData writes fields as canonical rdata: names qualified with the
 * zone, strings quoted with escapes, TXT text split into 255-byte strings,
 * hex in upper case. */
export function formatRData(type: EditableType, f: Fields, zone: string): string {
  const s = (k: string) => fstr(f, k).trim();
  const name = (k: string) => qualify(fstr(f, k), zone);
  const hex = (k: string) => fstr(f, k).replace(/\s+/g, "").toUpperCase();
  switch (type) {
    case "A":
    case "AAAA":
      return s("address");
    case "CNAME":
    case "PTR":
    case "NS":
      return name("target");
    case "MX":
      return `${s("preference")} ${name("exchange")}`;
    case "TXT":
      return flist(f, "strings")
        .flatMap((t) => splitText(t))
        .map(quoteBytes)
        .join(" ");
    case "SRV":
      return `${s("priority")} ${s("weight")} ${s("port")} ${name("target")}`;
    case "NAPTR":
      return `${s("order")} ${s("preference")} ${quote(fstr(f, "flags"))} ${quote(fstr(f, "service"))} ${quote(fstr(f, "regexp"))} ${name("replacement")}`;
    case "CAA":
      return `${s("flags")} ${s("tag")} ${quote(fstr(f, "value"))}`;
    case "TLSA":
      return `${s("usage")} ${s("selector")} ${s("matching")} ${hex("data")}`;
    case "DS":
      return `${s("keytag")} ${s("algorithm")} ${s("digesttype")} ${hex("digest")}`;
  }
}

/* ---------- Field checks ---------- */

function numberProblem(v: string, max: number): string {
  const t = v.trim();
  if (t === "") return "Needed.";
  if (!/^\d+$/.test(t) || Number(t) > max) return `A number from 0 to ${max}.`;
  return "";
}

function nameProblem(v: string, zone: string, target: boolean, host: boolean): string {
  const t = v.trim();
  if (!t) return target ? 'Needed ("." for none).' : "Needed.";
  if (/\s/.test(t)) return "A name has no spaces.";
  if (target && t === ".") return "";
  const q = qualify(t, zone);
  const p = fqdnProblem(q);
  if (p) return p;
  if (host && !isHostname(q, false)) return "Not a host name (letters, digits and hyphens): BIND's check-names refuses it here.";
  return "";
}

function hexProblem(v: string, want?: number): string {
  const t = v.replace(/\s+/g, "");
  if (!t) return "Needed.";
  if (!/^[0-9a-fA-F]+$/.test(t)) return "Hexadecimal digits only (0-9, A-F).";
  if (t.length % 2) return "An even number of hex digits (whole bytes).";
  if (want && t.length / 2 !== want) return `${want} bytes (${want * 2} hex digits) for this type; this is ${t.length / 2}.`;
  return "";
}

/** validateFields checks one record's fields, per field (mirrors
 * rdata.go and validate.go's host name checks); {} = fine. */
export function validateFields(type: EditableType, f: Fields, zone: string): Record<string, string> {
  const out: Record<string, string> = {};
  const put = (k: string, p: string) => {
    if (p) out[k] = p;
  };
  const host = type === "NS" || type === "MX" || type === "SRV";
  for (const fd of RECORD_FIELDS[type]) {
    const v = fstr(f, fd.key);
    switch (fd.kind) {
      case "address4":
        put(fd.key, !v.trim() ? "Needed." : isIPv4(v.trim()) ? "" : "Not an IPv4 address (four numbers 0-255, such as 192.0.2.10).");
        break;
      case "address6":
        put(fd.key, !v.trim() ? "Needed." : isIPv6(v.trim()) ? "" : "Not an IPv6 address (such as 2001:db8::10).");
        break;
      case "name":
        put(fd.key, nameProblem(v, zone, false, host));
        break;
      case "target":
        put(fd.key, nameProblem(v, zone, true, host));
        break;
      case "number":
        put(fd.key, numberProblem(v, fd.max ?? 65535));
        break;
      case "choice": {
        const t = v.trim();
        if (fd.strict && !fd.choices?.some((c) => c.value === t)) put(fd.key, `One of ${fd.choices?.map((c) => c.value).join(", ")}.`);
        break;
      }
      case "string":
        if (byteLength(v) > 255) put(fd.key, `${byteLength(v)} bytes: a string holds 255 at most.`);
        break;
      case "strings":
        if (!flist(f, fd.key).length) put(fd.key, "At least one string.");
        break;
      case "hex":
        break;
    }
  }
  switch (type) {
    case "CAA": {
      if (numberProblem(fstr(f, "flags"), 255)) put("flags", "A number from 0 to 255.");
      if (!/^[A-Za-z0-9]{1,15}$/.test(fstr(f, "tag").trim())) put("tag", "1 to 15 letters and digits (issue, issuewild, iodef, ...).");
      if (!fstr(f, "value").trim()) put("value", "Needed.");
      break;
    }
    case "NAPTR": {
      if (!/^[A-Za-z0-9]*$/.test(fstr(f, "flags"))) put("flags", "Letters and digits only.");
      if (fstr(f, "regexp") !== "" && fstr(f, "replacement").trim() !== ".") {
        put("replacement", 'With a regexp the replacement is "." (a rule uses one or the other).');
      }
      break;
    }
    case "TLSA": {
      if (numberProblem(fstr(f, "matching"), 255)) put("matching", "A number from 0 to 255.");
      const want = ({ "1": 32, "2": 64 } as Record<string, number>)[fstr(f, "matching").trim()];
      put("data", hexProblem(fstr(f, "data"), want));
      break;
    }
    case "DS": {
      if (numberProblem(fstr(f, "algorithm"), 255)) put("algorithm", "A number from 0 to 255.");
      if (numberProblem(fstr(f, "digesttype"), 255)) put("digesttype", "A number from 0 to 255.");
      const want = ({ "1": 20, "2": 32, "4": 48 } as Record<string, number>)[fstr(f, "digesttype").trim()];
      put("digest", hexProblem(fstr(f, "digest"), want));
      break;
    }
  }
  return out;
}

/** recordProblem is a record's first problem: its fields', then the
 * server's check of the rdata they make ("" = fine). */
export function recordProblem(type: EditableType, f: Fields, zone: string): string {
  const fp = Object.values(validateFields(type, f, zone));
  if (fp.length) return fp[0];
  return checkRData(type, formatRData(type, f, zone));
}

/** rawProblem checks rdata typed as zone file text (names fully
 * qualified), including the host name rule of NS, MX and SRV targets. */
export function rawProblem(type: string, data: string): string {
  if (!data.trim()) return "Needed.";
  const p = checkRData(type, data.trim());
  if (p) return p;
  const at = NAME_AT[type];
  if ((type === "NS" || type === "MX" || type === "SRV") && at !== undefined) {
    const t = tokenize(data.trim())[at]?.text ?? "";
    if (t !== "." && !isHostname(t, false)) return `${t} is not a host name (letters, digits and hyphens): BIND's check-names refuses it as a ${type} target.`;
  }
  return "";
}

/* ---------- Showing records ---------- */

/** displayRData is a record as the table shows it: names inside the zone
 * relative ("10 mail"); the canonical text is the tooltip. */
export function displayRData(type: string, data: string, zone: string): string {
  const at = NAME_AT[type];
  if (at === undefined) return data;
  let ts: Token[];
  try {
    ts = tokenize(data);
  } catch {
    return data;
  }
  if (at >= ts.length) return data;
  return ts.map((t, i) => (i === at && !t.quoted ? shortName(t.text, zone) : t.text)).join(" ");
}

/* ---------- Record sets ---------- */

/** A set as the edit dialog holds it. */
export interface SetInput {
  owner: string;
  type: string;
  /** "" = the zone's default TTL. */
  ttl: string;
  /** Canonical rdata of each record. */
  data: string[];
  scope?: string;
  views?: string[];
}

export interface SetProblems {
  owner?: string;
  type?: string;
  ttl?: string;
  /** The set as a whole (no records, ...). */
  data?: string;
  /** Per record index. */
  records: Record<number, string>;
  scope?: string;
}

export const hasSetProblems = (p: SetProblems) => !!(p.owner || p.type || p.ttl || p.data || p.scope || Object.keys(p.records).length);

/** ttlProblem checks a typed TTL ("" = the zone's default). */
export function ttlProblem(v: string): string {
  const t = v.trim();
  if (t === "") return "";
  if (!/^\d+$/.test(t) || Number(t) > MAX_TTL) return `A TTL is 0 to ${MAX_TTL} seconds (empty = the zone's default).`;
  return "";
}

/** overlap: whether two sets are served together in some view. */
function overlap(a: Pick<RRSet, "scope" | "views">, b: Pick<RRSet, "scope" | "views">): boolean {
  if (a.scope !== "host-local" || b.scope !== "host-local") return true;
  return (a.views ?? []).some((v) => (b.views ?? []).includes(v));
}

/** validateSet checks a set before it goes into the draft (mirrors
 * validate.go rrset and the projection's per-owner rules). others are the
 * zone's other sets (the edited one left out); planViews the plan's views. */
export function validateSet(s: SetInput, others: readonly RRSet[], planViews: readonly string[] = []): SetProblems {
  const out: SetProblems = { records: {} };
  const owner = s.owner.trim();
  const op = ownerProblem(owner);
  if (op) out.owner = op;
  else if ((s.type === "A" || s.type === "AAAA" || s.type === "MX") && !isHostname(owner, true)) {
    out.owner = `Not a host name (letters, digits and hyphens): BIND's check-names refuses it as a ${s.type} owner.`;
  }
  if (!isEditableType(s.type)) out.type = s.type === "SOA" ? "The SOA comes from the zone's settings." : `${s.type} records are not edited here.`;
  else if (owner === "@" && s.type === "CNAME") out.type = "The zone's apex can't be a CNAME (it holds the SOA and NS records).";
  else if (owner === "@" && s.type === "DS") out.type = "DS records belong in the parent zone, at the delegation; not at this zone's apex.";
  const tp = ttlProblem(s.ttl);
  if (tp) out.ttl = tp;
  if (!s.data.length) out.data = "A record set holds at least one record.";
  if (s.type === "CNAME" && s.data.length > 1) out.data = "A CNAME set holds one record.";
  const seen = new Map<string, number>();
  s.data.forEach((d, k) => {
    const p = rawProblem(s.type, d);
    if (p) {
      out.records[k] = p;
      return;
    }
    const n = normRData(s.type, d);
    if (seen.has(n)) out.records[k] = "The record is listed twice in the set.";
    else seen.set(n, k);
  });
  if (!op) {
    const lo = owner.toLowerCase();
    const same = others.filter((o) => o.owner.toLowerCase() === lo && overlap(o, s));
    if (same.some((o) => o.type === s.type)) {
      out.owner = `${owner} already has a ${s.type} set: one set per name and type (edit that one).`;
    } else if (s.type === "CNAME" && same.length) {
      out.type = `${owner} has other records (${[...new Set(same.map((o) => o.type))].join(", ")}): a CNAME stands alone.`;
    } else if (same.some((o) => o.type === "CNAME")) {
      out.type = `${owner} is a CNAME: a CNAME stands alone, so it holds no ${s.type} records.`;
    }
    if (s.type === "DS" && lo !== "@" && !others.some((o) => o.owner.toLowerCase() === lo && o.type === "NS")) {
      out.type ??= `DS records sit at a delegation: ${owner} has no NS records.`;
    }
  }
  if (s.scope === "host-local") {
    if (!planViews.length) out.scope = "Host-local records need views: the plan has none.";
    else if (!(s.views ?? []).length) out.scope = "A host-local set lists the views that serve it.";
  }
  return out;
}

/** toRRSet writes the dialog's set into the plan's form, keeping what the
 * dialog doesn't edit (origin, pinned). */
export function toRRSet(s: SetInput, base?: RRSet): RRSet {
  const out: RRSet = { ...(base ?? {}), owner: s.owner.trim(), type: s.type, data: s.data.map((d) => d.trim()) };
  const ttl = s.ttl.trim();
  if (ttl === "") delete out.ttl;
  else out.ttl = Number(ttl);
  if (s.scope === "host-local") {
    out.scope = "host-local";
    out.views = [...(s.views ?? [])];
  } else {
    delete out.scope;
    delete out.views;
  }
  return out;
}
