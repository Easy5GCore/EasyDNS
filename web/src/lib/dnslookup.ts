// The Lookup page's logic: the question as POST /dns/lookup takes it, the
// servers to ask (the listeners of the deployed plan, or any address), and
// the explain database for every token of dig's answer: response codes,
// header and EDNS flags, opcodes, classes, sections and each argument of
// the dig command line. Pure; the coverage test (dnslookup.test.ts) fails
// on an unexplained token.
import type { Schemas } from "./api";
import type { Plan } from "./dnsplan";
import { RECORD_TYPE_TERMS, type Term } from "./dnsterms.ts";

export type LookupRequest = Schemas["LookupRequest"];
export type LookupResult = Schemas["BindLookupResult"];
export type LookupRecord = Schemas["BindLookupRecord"];

/** The types a lookup may ask for (agentapi.LookupTypes). */
export const LOOKUP_TYPES = ["A", "AAAA", "ANY", "CAA", "CDNSKEY", "CDS", "CNAME", "DNSKEY", "DS", "HTTPS", "MX", "NAPTR",
  "NS", "NSEC", "NSEC3PARAM", "PTR", "RRSIG", "SOA", "SRV", "SVCB", "TLSA", "TXT"] as const;

/** Record types answers carry beyond what the zones hold. */
export const ANSWER_TYPE_TERMS: Record<string, Term> = {
  ...RECORD_TYPE_TERMS,
  ANY: { label: "ANY", help: "Every type the server is willing to return for the name (many servers answer with a minimal set, RFC 8482)." },
  CDNSKEY: { label: "CDNSKEY", help: "Child DNSKEY: the key a signed zone asks its parent to publish a DS for (RFC 7344)." },
  CDS: { label: "CDS", help: "Child DS: the DS a signed zone asks its parent to publish (RFC 7344)." },
  HTTPS: { label: "HTTPS", help: "HTTPS service binding: where and how to reach the name's web service (ALPN, ports, hints; RFC 9460)." },
  SVCB: { label: "SVCB", help: "Service binding: the endpoints and parameters of a service (RFC 9460)." },
  NSEC: { label: "NSEC", help: "Next secure: proves which names and types don't exist in a signed zone." },
  NSEC3: { label: "NSEC3", help: "Hashed next secure: proves non-existence in a signed zone without listing its names." },
  NSEC3PARAM: { label: "NSEC3PARAM", help: "The NSEC3 parameters (hash, iterations, salt) a signed zone uses." },
  RRSIG: { label: "RRSIG", help: "A DNSSEC signature over a record set, with the key tag and validity period." },
  OPT: { label: "OPT", help: "The EDNS pseudo-record: buffer size and extended flags." },
  TSIG: { label: "TSIG", help: "A transaction signature: the message was signed with a shared TSIG key." },
};

export const RCODE_TERMS: Record<string, Term> = {
  NOERROR: { label: "NOERROR", help: "The query succeeded. With an empty answer section, the name exists but has no records of that type (NODATA)." },
  FORMERR: { label: "FORMERR", help: "Format error: the server could not read the query." },
  SERVFAIL: { label: "SERVFAIL", help: "Server failure: the server could not answer, for example a zone that didn't load or a DNSSEC validation failure." },
  NXDOMAIN: { label: "NXDOMAIN", help: "No such name: the name doesn't exist in the zone." },
  NOTIMP: { label: "NOTIMP", help: "Not implemented: the server doesn't support this kind of query." },
  REFUSED: { label: "REFUSED", help: "The server refuses to answer this client: not allowed by allow-query or allow-recursion, or not authoritative and not recursing for it." },
  YXDOMAIN: { label: "YXDOMAIN", help: "A name exists that should not (dynamic updates)." },
  YXRRSET: { label: "YXRRSET", help: "A record set exists that should not (dynamic updates)." },
  NXRRSET: { label: "NXRRSET", help: "A record set that should exist doesn't (dynamic updates)." },
  NOTAUTH: { label: "NOTAUTH", help: "Not authorized: the server is not authoritative for the zone, or the TSIG signature didn't verify." },
  NOTZONE: { label: "NOTZONE", help: "A name in the request is outside the zone (dynamic updates)." },
  BADVERS: { label: "BADVERS", help: "The server doesn't support the EDNS version asked for (also BADSIG: a TSIG signature that failed)." },
  BADSIG: { label: "BADSIG", help: "The TSIG signature didn't verify: the key's secret differs on the two sides." },
  BADKEY: { label: "BADKEY", help: "The server doesn't know the TSIG key (name or algorithm)." },
  BADTIME: { label: "BADTIME", help: "The TSIG signature is outside its time window: the two clocks differ too much." },
  BADCOOKIE: { label: "BADCOOKIE", help: "The DNS cookie was wrong; the client retries with the server's cookie." },
};

export const FLAG_TERMS: Record<string, Term> = {
  qr: { label: "qr", help: "Query response: this message is an answer." },
  aa: { label: "aa", help: "Authoritative answer: the server holds the zone the answer comes from." },
  tc: { label: "tc", help: "Truncated: the answer didn't fit in UDP; ask again over TCP." },
  rd: { label: "rd", help: "Recursion desired: the query asked the server to recurse (cleared by +norec)." },
  ra: { label: "ra", help: "Recursion available: the server recurses for this client." },
  ad: { label: "ad", help: "Authentic data: the server validated the answer with DNSSEC." },
  cd: { label: "cd", help: "Checking disabled: the query asked the server not to validate DNSSEC." },
};

export const EDNS_FLAG_TERMS: Record<string, Term> = {
  do: { label: "do", help: "DNSSEC OK: the client accepts DNSSEC records (set by +dnssec); signatures come back." },
};

export const OPCODE_TERMS: Record<string, Term> = {
  QUERY: { label: "QUERY", help: "A standard query." },
  IQUERY: { label: "IQUERY", help: "An inverse query (obsolete)." },
  STATUS: { label: "STATUS", help: "A server status request." },
  NOTIFY: { label: "NOTIFY", help: "A zone change notification (RFC 1996)." },
  UPDATE: { label: "UPDATE", help: "A dynamic update (RFC 2136)." },
};

export const CLASS_TERMS: Record<string, Term> = {
  IN: { label: "IN", help: "Internet: the class of every ordinary record." },
  CH: { label: "CH", help: "Chaos: used for server information such as version.bind." },
  HS: { label: "HS", help: "Hesiod: a legacy class." },
  ANY: { label: "ANY", help: "Any class (in TSIG records and queries)." },
};

export const PROTOCOL_TERMS: Record<string, Term> = {
  UDP: { label: "UDP", help: "The question went over UDP, DNS's usual transport." },
  TCP: { label: "TCP", help: "The question went over TCP (+tcp, or after a truncated UDP answer)." },
};

export const SECTION_TERMS: Record<string, Term> = {
  question: { label: "Question", help: "What was asked: the name, class and type." },
  answer: { label: "Answer", help: "The records that answer the question." },
  authority: { label: "Authority", help: "Where the answer's authority lies: the zone's SOA for a negative answer, or the NS records of a referral." },
  additional: { label: "Additional", help: "Records that help with the answer, such as the addresses of the name servers named above." },
};

/** What each part of the result shows. */
export const RESULT_TERMS: Record<string, Term> = {
  status: { label: "Status", help: "The response code of the answer." },
  flags: { label: "Flags", help: "The header flags of the answer." },
  rtt: { label: "Round trip", help: "From the query leaving to the answer arriving, as dig measured it." },
  duration: { label: "Total", help: "The whole dig run on the host, including starting it." },
  size: { label: "Size", help: "The answer's size in bytes on the wire." },
  edns: { label: "EDNS", help: "Extension mechanisms for DNS: the server's EDNS version, its flags and the UDP buffer size it accepts." },
  udp: { label: "UDP buffer", help: "The largest UDP answer the server accepts, in bytes." },
  version: { label: "Version", help: "The EDNS version (0 is the only one in use)." },
  signed: { label: "Signed", help: "The answer carried a TSIG signature with the key the query used, and dig checked it." },
  ttl: { label: "TTL", help: "How many seconds resolvers may cache the record (counting down in a cache)." },
};

/** The flags the form sets, as dig's options. */
export const OPTION_TERMS: Record<"dnssec" | "norec" | "tcp", Term> = {
  dnssec: { label: "+dnssec", help: "Set the DO bit: DNSSEC signatures (RRSIG) come back with the answer." },
  norec: { label: "+norec", help: "Clear the RD bit: the server answers only from its own zones and cache, without recursing." },
  tcp: { label: "+tcp", help: "Ask over TCP instead of UDP." },
};

/** commandTokens explains every argument of the dig command line the
 * agent ran (BindLookupResult.command). */
export function commandTokens(command: readonly string[]): { text: string; help: string }[] {
  const out: { text: string; help: string }[] = [];
  let positional = 0;
  for (let i = 0; i < command.length; i++) {
    const t = command[i];
    const prev = command[i - 1];
    let help = "";
    if (i === 0 && t === "dig") help = "dig, BIND's lookup tool, run by the EasyDNS agent on this host.";
    else if (t === "+yaml") help = "Print the answer as YAML, which EasyDNS reads into the tables below.";
    else if (/^\+time=\d+$/.test(t)) help = `Wait at most ${t.slice(6)} seconds for an answer.`;
    else if (/^\+tries=\d+$/.test(t)) help = `Send the query ${t.slice(7)} time(s) in all.`;
    else if (t === "+dnssec" || t === "+norec" || t === "+tcp") help = OPTION_TERMS[t.slice(1) as "dnssec"].help;
    else if (t === "-k") help = "Sign the query with a TSIG key read from a file (the agent writes the one key to a root-only file for the run).";
    else if (prev === "-k") help = `The TSIG key ${t.replace(/^\(key |\)$/g, "")}, from the deployed keys.conf; its secret is never shown.`;
    else if (t === "-p") help = "The server's port follows.";
    else if (prev === "-p") help = `Port ${t}.`;
    else if (t.startsWith("@")) help = `Ask the server at ${t.slice(1)}.`;
    else {
      positional++;
      help = positional === 1 ? `The name asked for: ${t}.` : `The record type asked for: ${ANSWER_TYPE_TERMS[t]?.help ?? t}`;
    }
    out.push({ text: t, help });
  }
  return out;
}

/** A server the page offers: a listener of the deployed plan. */
export interface LookupServer {
  address: string;
  port: number;
  label: string;
}

/** lookupServers are the listeners of the plan in force (loopback first),
 * each "address:port (role)". A node-loopback listener of an HA pair has
 * no address in the plan: it is left out (127.0.0.1 or any address can be
 * typed). */
export function lookupServers(applied: Plan | null | undefined): LookupServer[] {
  const ls = (applied?.server?.listeners ?? []).filter((l) => l.address);
  const out = ls.map((l) => ({
    address: l.address,
    port: l.port || 53,
    label: `${l.address.includes(":") ? `[${l.address}]` : l.address}:${l.port || 53} (${l.role})`,
  }));
  const loop = (a: string) => a === "127.0.0.1" || a === "::1";
  return [...out.filter((s) => loop(s.address)), ...out.filter((s) => !loop(s.address))];
}

const reName = /^(\.|(\*\.)?([A-Za-z0-9_-]{1,63}\.)*[A-Za-z0-9_-]{1,63}\.?)$/;
const reIPv4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/;
const reIPv6 = /^[0-9a-fA-F:]+(:(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3})?$/;

export function isIP(s: string): boolean {
  return reIPv4.test(s) || (s.includes(":") && reIPv6.test(s) && (s.match(/::/g) ?? []).length <= 1);
}

/** The Lookup form as typed. */
export interface LookupForm {
  name: string;
  type: string;
  server: string;
  port: string;
  dnssec: boolean;
  norec: boolean;
  tcp: boolean;
  key: string;
}

/** buildLookup checks the form and makes the request; problems are by
 * field. */
export function buildLookup(f: LookupForm): { req?: LookupRequest; problems: Partial<Record<keyof LookupForm, string>> } {
  const problems: Partial<Record<keyof LookupForm, string>> = {};
  const name = f.name.trim();
  if (!name) problems.name = "Type a name to look up.";
  else if (name.length > 254 || !reName.test(name)) problems.name = "Not a domain name: labels of letters, digits, hyphens and underscores, separated by dots.";
  if (!(LOOKUP_TYPES as readonly string[]).includes(f.type)) problems.type = "Choose a record type.";
  const server = f.server.trim();
  if (server && !isIP(server)) problems.server = "The server is an IPv4 or IPv6 address.";
  const port = f.port.trim() === "" ? 0 : Number(f.port);
  if (!Number.isInteger(port) || port < 0 || port > 65535) problems.port = "The port is 1 to 65535 (empty = 53).";
  if (Object.keys(problems).length) return { problems };
  const req: LookupRequest = { name, type: f.type };
  if (server) req.server = server;
  if (port) req.port = port;
  if (f.dnssec) req.dnssec = true;
  if (f.norec) req.norec = true;
  if (f.tcp) req.tcp = true;
  if (f.key) req.key = f.key;
  return { req, problems };
}

/** resultSummary is the answer in one line ("NOERROR, 2 answers, 3 ms"). */
export function resultSummary(r: LookupResult): string {
  if (r.error) return r.error;
  const n = r.answer.length;
  const what = n === 0 ? (r.status === "NOERROR" ? "no records of that type" : "no answer") : n === 1 ? "1 answer" : `${n} answers`;
  return `${r.status}, ${what}, ${r.rtt_ms} ms`;
}
