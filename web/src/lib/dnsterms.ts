// The explain database of the DNS plan's own words: every zone type, record
// type, origin, scope, listener role, listener HA node and setting value
// the DNS pages show gets a sentence here, shown in a tooltip or a hint
// beside it. Pure; the coverage test (dnsterms.test.ts) fails on a word
// without an explanation. Page-specific words live beside their page's
// logic (dnsrecords, dnsserver, dnsreview, dnswizard, dnslookup) with
// their own coverage tests.
import { ORIGIN_KINDS, ZONE_TYPES } from "./dnsplan.ts";

export interface Term {
  /** The word as shown. */
  label: string;
  /** What it means, in a sentence or two. */
  help: string;
}

export const ZONE_TYPE_TERMS: Record<(typeof ZONE_TYPES)[number], Term> = {
  primary: { label: "Primary", help: "This server holds the zone's records and is the source of truth for them; secondaries copy it by zone transfer." },
  secondary: { label: "Secondary", help: "A copy of a zone another server holds: BIND transfers it from the primaries and answers authoritatively from the copy." },
  forward: { label: "Forward", help: "Queries for names in this zone go to the listed forwarders instead of being resolved from the root. No records are held here." },
  stub: { label: "Stub", help: "Keeps only the zone's NS records, copied from the primaries, so recursion knows where the zone's servers are." },
  "static-stub": { label: "Static stub", help: "Like a stub zone, but the zone's servers are listed here (addresses or names) instead of being copied from a primary." },
  mirror: { label: "Mirror", help: "A DNSSEC-validated copy of a zone (usually the root) kept for faster recursion; it is not served to clients as authoritative." },
  redirect: { label: "Redirect", help: "The root zone used to answer queries that would otherwise get NXDOMAIN (no such name), with records held here or copied from primaries." },
};

export const RECORD_TYPE_TERMS: Record<string, Term> = {
  A: { label: "A", help: "An IPv4 address of the name." },
  AAAA: { label: "AAAA", help: "An IPv6 address of the name." },
  CNAME: { label: "CNAME", help: "Canonical name: the name is an alias of another name. A name with a CNAME holds no other records." },
  PTR: { label: "PTR", help: "Pointer: the name an address belongs to, in reverse zones (in-addr.arpa, ip6.arpa)." },
  MX: { label: "MX", help: "Mail exchanger: the host that takes mail for the name, with a preference (lower is tried first)." },
  TXT: { label: "TXT", help: "Text strings, such as SPF, DKIM or site verification; each string holds up to 255 bytes." },
  SRV: { label: "SRV", help: "Service location: the host and port of a service (_service._proto owner), with priority and weight." },
  NAPTR: { label: "NAPTR", help: "Naming authority pointer: rewrite rules that map a name to a service and the next name to look up (used for SIP, ENUM and 3GPP service discovery)." },
  NS: { label: "NS", help: "Name server: a server authoritative for the zone (at the apex) or for a delegated child zone (below it)." },
  CAA: { label: "CAA", help: "Certification authority authorization: which CAs may issue certificates for the name." },
  TLSA: { label: "TLSA", help: "DANE: the certificate or key a TLS service on the name must present (_port._proto owner)." },
  DS: { label: "DS", help: "Delegation signer: the digest of a child zone's key, placed at the delegation so DNSSEC validation can trust the child." },
  SOA: { label: "SOA", help: "Start of authority: the zone's primary server, the mailbox of its administrator, the serial and the timers secondaries use." },
  DNSKEY: { label: "DNSKEY", help: "A public DNSSEC key of the zone; published by signing, not typed in." },
};

export const ORIGIN_TERMS: Record<(typeof ORIGIN_KINDS)[number], Term> = {
  admin: { label: "Admin", help: "Typed in by an administrator, here or through the API." },
  generated: { label: "Generated", help: "Made by EasyDNS from a paired appliance's telecom facts; sync keeps it up to date. Override pins it to edit it." },
  imported: { label: "Imported", help: "Read from a paired appliance's own DNS during the handover; sync keeps it up to date. Override pins it to edit it." },
};

export const MISC_TERMS: Record<string, Term> = {
  pinned: { label: "Pinned", help: "An administrator's override: sync never changes or removes a pinned set. Unpin to hand it back to sync." },
  global: { label: "Global", help: "Served in every view of the zone." },
  "host-local": { label: "Host-local", help: "Served only in the views listed with the set." },
  apex: { label: "@", help: "The zone's apex: the zone's own name." },
  ttl: { label: "TTL", help: "Time to live: how many seconds resolvers may cache the records. Empty = the zone's default TTL." },
  error: { label: "Error", help: "Deployment refuses a draft with errors." },
  warning: { label: "Warning", help: "Worth checking; a warning doesn't stop a deployment." },
};

export const LISTENER_ROLE_TERMS: Record<string, Term> = {
  auth: { label: "Authoritative", help: "Answers for the zones this server holds; recursion and cached answers are refused on this address." },
  recursive: { label: "Recursive", help: "The resolver address: clients send any question and BIND looks the answer up (or forwards it)." },
  both: { label: "Both", help: "Answers for its own zones and resolves anything else for the clients allowed to recurse." },
};

/** Where a listener lives in an HA pair (Listener.node; "" = both
 * nodes). A standalone server takes "" and floating only. */
export const LISTENER_NODES = ["", "a", "b", "floating", "loopback"] as const;
export type ListenerNode = (typeof LISTENER_NODES)[number];

export const LISTENER_NODE_TERMS: Record<ListenerNode, Term> = {
  "": { label: "Both nodes", help: "Every node of an HA pair listens on it (a standalone server too); where the plan holds the peer's loopback or HA link address, each node puts its own." },
  a: { label: "Node a", help: "Only node a of the HA pair listens on it: one of node a's own addresses. A standalone server refuses it." },
  b: { label: "Node b", help: "Only node b of the HA pair listens on it: one of node b's own addresses. A standalone server refuses it." },
  floating: { label: "Floating", help: "A service address only the active node holds: named listens on it on both nodes and picks it up when it arrives at a promotion." },
  loopback: { label: "Node loopback", help: "Each node's own loopback, filled in per node: the listener has no address and no service. HA pair only." },
};

export const VALUE_TERMS: Record<string, Record<string, Term>> = {
  forward: {
    "": { label: "BIND's default (first)", help: "Ask the forwarders first and resolve from the root when they don't answer." },
    first: { label: "First", help: "Ask the forwarders first and resolve from the root when they don't answer." },
    only: { label: "Only", help: "Ask only the forwarders; when they don't answer, the query fails." },
  },
  dnssec_validation: {
    auto: { label: "Auto", help: "Validate DNSSEC with the root trust anchor BIND ships and keeps up to date (RFC 5011)." },
    yes: { label: "Yes", help: "Validate DNSSEC with the trust anchors configured by hand (trust-anchors in All options)." },
    no: { label: "No", help: "Don't validate DNSSEC: answers are passed on unchecked." },
  },
  notify: {
    "": { label: "BIND's default (yes)", help: "Send NOTIFY to the zone's name servers and the also-notify list when a zone changes." },
    yes: { label: "Yes", help: "Send NOTIFY to the zone's name servers (NS records, except the SOA's primary) and the also-notify list when a zone changes." },
    no: { label: "No", help: "Never send NOTIFY; secondaries pick up changes at their refresh time." },
    explicit: { label: "Explicit", help: "Send NOTIFY only to the also-notify list, not to the zone's name servers." },
    "primary-only": { label: "Primary only", help: "Send NOTIFY only for zones this server is primary for." },
  },
  inline_signing: {
    "": { label: "BIND's choice", help: "BIND signs inline (a signed copy beside the zone file) when the zone takes no dynamic updates." },
    yes: { label: "Yes", help: "Keep the zone file unsigned and serve a signed copy that BIND maintains beside it." },
    no: { label: "No", help: "Sign the zone in place; needs dynamic updates allowed (allow-update) for BIND to write the signatures." },
  },
  recursion: {
    "": { label: "The server's setting", help: "The view recurses when the server does." },
    yes: { label: "Yes", help: "The view resolves names for its clients." },
    no: { label: "No", help: "The view answers only for its own zones." },
  },
};

export const ACL_TERMS: Record<string, Term> = {
  any: { label: "any", help: "Every address." },
  none: { label: "none", help: "No address." },
  localhost: { label: "localhost", help: "The addresses of this host's own interfaces." },
  localnets: { label: "localnets", help: "The networks this host has an address in." },
  "!": { label: "!", help: "In front of an element: refuse what it matches (the first element that matches decides)." },
  key: { label: "key", help: '"key name" matches requests signed with that TSIG key.' },
  prefix: { label: "prefix", help: "An address or a prefix such as 192.0.2.0/24 or 2001:db8::/32." },
  acl: { label: "ACL name", help: "The name of an ACL defined under Access (ACLs)." },
};

export const POLICY_TERMS: Record<string, Term> = {
  default: { label: "default", help: "BIND's built-in policy: one ECDSA P-256 combined signing key (CSK) that never rolls, NSEC." },
  insecure: { label: "insecure", help: "BIND's built-in policy to unsign a zone safely: keeps the keys until the DS is gone from the parent." },
  none: { label: "none", help: "The zone is not signed." },
};

export const TSIG_ALGORITHMS = ["hmac-sha256", "hmac-sha384", "hmac-sha512", "hmac-sha224", "hmac-sha1", "hmac-md5"] as const;

export const TSIG_TERMS: Record<(typeof TSIG_ALGORITHMS)[number], Term> = {
  "hmac-sha256": { label: "HMAC-SHA256", help: "The recommended TSIG algorithm (RFC 8945); 256-bit secrets." },
  "hmac-sha384": { label: "HMAC-SHA384", help: "SHA-384 HMAC; 384-bit secrets." },
  "hmac-sha512": { label: "HMAC-SHA512", help: "SHA-512 HMAC; 512-bit secrets." },
  "hmac-sha224": { label: "HMAC-SHA224", help: "SHA-224 HMAC; 224-bit secrets." },
  "hmac-sha1": { label: "HMAC-SHA1", help: "Legacy SHA-1 HMAC, for peers that know nothing newer." },
  "hmac-md5": { label: "HMAC-MD5", help: "Legacy MD5 HMAC, for old peers only; avoid it." },
};

/** term explains a word of a list ("zone type", "record type", ...);
 * undefined when the database has none. */
export function term(kind: "zone" | "record" | "origin" | "role" | "node" | "acl" | "policy" | "tsig" | "misc", word: string): Term | undefined {
  const db: Record<string, Record<string, Term>> = {
    zone: ZONE_TYPE_TERMS,
    record: RECORD_TYPE_TERMS,
    origin: ORIGIN_TERMS,
    role: LISTENER_ROLE_TERMS,
    node: LISTENER_NODE_TERMS,
    acl: ACL_TERMS,
    policy: POLICY_TERMS,
    tsig: TSIG_TERMS,
    misc: MISC_TERMS,
  };
  return db[kind]?.[word];
}

/** valueTerm explains a setting's value ("notify" "explicit"). */
export function valueTerm(setting: keyof typeof VALUE_TERMS, value: string | undefined): Term | undefined {
  return VALUE_TERMS[setting]?.[value ?? ""];
}

/** aclElementHelp explains one element of an address match list. */
export function aclElementHelp(el: string): string {
  const e = el.trim();
  if (!e) return "";
  const neg = e.startsWith("!");
  const body = neg ? e.slice(1).trim() : e;
  let what: string;
  if (ACL_TERMS[body]) what = ACL_TERMS[body].help;
  else if (/^key\s+\S+$/.test(body)) what = `Requests signed with the TSIG key ${body.split(/\s+/)[1]}.`;
  else if (/^[0-9a-fA-F.:]+(\/\d{1,3})?$/.test(body)) what = body.includes("/") ? `Addresses in ${body}.` : `The address ${body}.`;
  else what = `The ACL ${body}.`;
  return neg ? `Refused: ${what}` : what;
}
