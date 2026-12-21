// Lookup: ask a DNS server one question with dig, from this host (POST
// /dns/lookup): a listener of the deployed plan or any server, any type,
// +dnssec/+norec/+tcp and an optional TSIG key by name. The answer's
// sections, flags, response code and timing, every token explained.
import { useState } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Search, Terminal } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { Page } from "@/components/layout/AppShell";
import { Badge, Button, Callout, Card, CardHeader, Empty, ErrorBox, Field, Input, PageHeader, Select, Switch, Table, Td, Th, Tip } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { tsigKeysKey, useDnsAccess, useDnsPlan } from "@/components/dns/useDnsDraft";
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
  lookupServers,
  resultSummary,
  type LookupForm,
  type LookupRecord,
  type LookupResult,
} from "@/lib/dnslookup";

const OTHER = "other";

export function LookupPage() {
  const search = useSearch({ strict: false }) as { name?: string; type?: string; server?: string };
  const navigate = useNavigate();
  const access = useDnsAccess();
  const plan = useDnsPlan(access.read);
  const keys = useQuery({ queryKey: tsigKeysKey, queryFn: () => unwrap(api.GET("/dns/tsig-keys")), enabled: access.read });
  const servers = lookupServers(plan.data?.state.applied);
  const [form, setForm] = useState<LookupForm>({
    name: search.name ?? "",
    type: search.type && (LOOKUP_TYPES as readonly string[]).includes(search.type) ? search.type : "A",
    server: search.server ?? "",
    port: "",
    dnssec: false,
    norec: false,
    tcp: false,
    key: "",
  });
  // Which server choice is picked: a listener ("address|port") or other.
  const [choice, setChoice] = useState<string>(search.server ? OTHER : "");
  const [problems, setProblems] = useState<Partial<Record<keyof LookupForm, string>>>({});
  const [recent, setRecent] = useState<LookupResult[]>([]);
  const run = useMutation({
    mutationFn: (body: NonNullable<ReturnType<typeof buildLookup>["req"]>) => unwrap(api.POST("/dns/lookup", { body })),
    onSuccess: (r) => setRecent((x) => [r, ...x.filter((y) => y !== r)].slice(0, 6)),
  });
  const set = <K extends keyof LookupForm>(k: K, v: LookupForm[K]) => setForm((f) => ({ ...f, [k]: v }));

  const picked = choice || (servers[0] ? `${servers[0].address}|${servers[0].port}` : OTHER);
  const submit = () => {
    let f = form;
    if (picked !== OTHER) {
      const [address, port] = picked.split("|");
      f = { ...form, server: address, port: port === "53" ? "" : port };
    }
    const { req, problems } = buildLookup(f);
    setProblems(problems);
    if (!req) return;
    void navigate({ to: "/lookup", search: { name: req.name, type: req.type, server: picked === OTHER ? f.server || undefined : undefined }, replace: true });
    run.mutate(req);
  };
  const inForce = (keys.data ?? []).filter((k) => k.in_force);
  const result = run.data;

  return (
    <Page>
      <PageHeader
        icon={<Search className="size-4.5" />}
        title="Lookup"
        description="Ask a DNS server one question from this host, as dig would: one of this server's listeners or any other server. Use it to check a record after a deployment, a zone transfer key, or what a resolver answers."
      />
      {!access.read && (
        <Callout tone="warn" title="Needs the dns.read permission" className="mb-4">
          Lookups run dig on the appliance; your role doesn't include dns.read.
        </Callout>
      )}
      <Card className="mb-4">
        <CardHeader title="Question" description="The name, the record type, the server and how to ask." />
        <form
          className="grid gap-4 p-4 md:grid-cols-[2fr_1fr_2fr]"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <Field label="Name" error={problems.name} hint="A name such as www.example.net; a trailing dot is optional.">
            <Input className="mono" value={form.name} placeholder="www.example.net" onChange={(e) => set("name", e.target.value)} autoFocus />
          </Field>
          <Field label="Type" error={problems.type} hint={ANSWER_TYPE_TERMS[form.type]?.help}>
            <Select value={form.type} onChange={(e) => set("type", e.target.value)}>
              {LOOKUP_TYPES.map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
            </Select>
          </Field>
          <Field
            label="Server"
            error={problems.server || problems.port}
            hint={picked === OTHER ? "Any DNS server's IPv4 or IPv6 address, and its port (empty = 53)." : "A listener of the DNS plan in force."}
          >
            <div className="flex gap-1.5">
              <Select className="min-w-0 flex-1" value={picked} onChange={(e) => setChoice(e.target.value)}>
                {servers.map((s) => (
                  <option key={s.address + s.port} value={`${s.address}|${s.port}`}>
                    {s.label}
                  </option>
                ))}
                <option value={OTHER}>Another server…</option>
              </Select>
              {picked === OTHER && (
                <>
                  <Input className="mono w-40" value={form.server} placeholder="192.0.2.53" onChange={(e) => set("server", e.target.value)} aria-label="Server address" />
                  <Input className="mono w-20" value={form.port} placeholder="53" inputMode="numeric" onChange={(e) => set("port", e.target.value)} aria-label="Port" />
                </>
              )}
            </div>
          </Field>
          <div className="flex flex-wrap items-center gap-5 md:col-span-2">
            {(["dnssec", "norec", "tcp"] as const).map((k) => (
              <Tip key={k} content={OPTION_TERMS[k].help}>
                <label className="inline-flex cursor-pointer items-center gap-2 text-[13px]">
                  <Switch checked={form[k]} onCheckedChange={(v) => set(k, v)} label={OPTION_TERMS[k].label} />
                  <span className="mono">{OPTION_TERMS[k].label}</span>
                </label>
              </Tip>
            ))}
            <label className="inline-flex items-center gap-2 text-[13px]">
              <span className="text-fg-muted">TSIG key</span>
              <Select className="w-48" value={form.key} onChange={(e) => set("key", e.target.value)} aria-label="TSIG key">
                <option value="">No key (unsigned)</option>
                {inForce.map((k) => (
                  <option key={k.name} value={k.name}>
                    {k.name} ({k.algorithm})
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <div className="flex items-end justify-end">
            <Button type="submit" variant="primary" loading={run.isPending} disabled={!access.read}>
              <Search className="size-4" /> Look up
            </Button>
          </div>
        </form>
        {form.key && (
          <p className="border-t border-line px-4 py-2 text-[12px] text-fg-muted">
            The query is signed with the deployed key {form.key}: the agent hands dig the key in a root-only file for the run.
            The secret is never sent to this page or written to a log.
          </p>
        )}
      </Card>

      <ErrorBox error={run.error} className="mb-4" />
      {result && <Result r={result} />}
      {!result && !run.isPending && (
        <Card>
          <Empty icon={<Search className="size-6" />} title="No lookup yet">
            Type a name and press Look up. The answer shows here with its sections, flags and timing.
          </Empty>
        </Card>
      )}
      {recent.length > 1 && (
        <Card className="mt-4">
          <CardHeader title="Recent lookups" description="This page's earlier answers; they are not kept after you leave." />
          <ul className="divide-y divide-line">
            {recent.slice(1).map((r, i) => (
              <li key={i} className="flex flex-wrap items-center gap-2 px-4 py-2 text-[12.5px]">
                <span className="mono">{r.question[0] ? `${r.question[0].name} ${r.question[0].type}` : r.command.slice(-2).join(" ")}</span>
                <span className="text-fg-muted">@{r.server}</span>
                <span className="text-fg-muted">{resultSummary(r)}</span>
              </li>
            ))}
          </ul>
        </Card>
      )}
    </Page>
  );
}

function Result({ r }: { r: LookupResult }) {
  const tone = r.error ? "err" : r.status === "NOERROR" ? "ok" : r.status === "NXDOMAIN" ? "warn" : "err";
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Answer"
          description={resultSummary(r)}
          actions={r.status ? <Explained term={RCODE_TERMS[r.status]} raw={r.status} tone={tone} /> : undefined}
        />
        {r.error ? (
          <div className="p-4">
            <Callout tone="err" title="No answer">
              {r.error}
            </Callout>
          </div>
        ) : (
          <dl className="grid gap-x-6 gap-y-2 px-4 py-3 text-[13px] sm:grid-cols-2 lg:grid-cols-4">
            <Item term="flags">
              <span className="inline-flex flex-wrap gap-1">
                {r.flags.map((f) => (
                  <Explained key={f} term={FLAG_TERMS[f]} raw={f} tone="info" />
                ))}
                {r.opcode && <Explained term={OPCODE_TERMS[r.opcode]} raw={r.opcode} />}
              </span>
            </Item>
            <Item term="rtt">{r.rtt_ms} ms</Item>
            <Item term="duration">{r.duration_ms} ms</Item>
            <Item term="size">
              {r.message_size ? `${r.message_size} bytes` : "—"}{" "}
              {r.protocol && <Explained term={PROTOCOL_TERMS[r.protocol]} raw={r.protocol} />}
            </Item>
            {r.edns && (
              <Item term="edns">
                <span className="inline-flex flex-wrap items-center gap-1">
                  <Tip content={RESULT_TERMS.version.help}>
                    <span className="cursor-help">v{r.edns.version}</span>
                  </Tip>
                  <Tip content={RESULT_TERMS.udp.help}>
                    <span className="cursor-help text-fg-muted">udp {r.edns.udp}</span>
                  </Tip>
                  {r.edns.flags.map((f) => (
                    <Explained key={f} term={EDNS_FLAG_TERMS[f]} raw={f} tone="info" />
                  ))}
                </span>
              </Item>
            )}
            {r.signed && (
              <Item term="signed">
                <Badge tone="ok">TSIG</Badge>
              </Item>
            )}
          </dl>
        )}
        {(r.notes ?? []).length > 0 && (
          <ul className="border-t border-line px-4 py-2 text-[12px] text-warn">
            {r.notes!.map((n, i) => (
              <li key={i}>{n}</li>
            ))}
          </ul>
        )}
        <div className="flex flex-wrap items-center gap-1 border-t border-line px-4 py-2 text-[12px]">
          <Terminal className="mr-1 size-3.5 text-fg-subtle" />
          {commandTokens(r.command).map((t, i) => (
            <Tip key={i} content={t.help}>
              <span className="mono cursor-help rounded bg-surface-2 px-1 text-fg-muted">{t.text}</span>
            </Tip>
          ))}
        </div>
      </Card>
      {!r.error && (
        <>
          <Section kind="question" rows={r.question} question />
          <Section kind="answer" rows={r.answer} />
          <Section kind="authority" rows={r.authority} />
          <Section kind="additional" rows={r.additional} />
        </>
      )}
    </div>
  );
}

function Item({ term, children }: { term: keyof typeof RESULT_TERMS; children: React.ReactNode }) {
  return (
    <div>
      <dt className="text-[11.5px] text-fg-subtle">
        <Tip content={RESULT_TERMS[term].help}>
          <span className="cursor-help">{RESULT_TERMS[term].label}</span>
        </Tip>
      </dt>
      <dd>{children}</dd>
    </div>
  );
}

function Section({ kind, rows, question }: { kind: keyof typeof SECTION_TERMS; rows: LookupRecord[]; question?: boolean }) {
  if (!rows.length && kind !== "answer") return null;
  const t = SECTION_TERMS[kind];
  return (
    <Card>
      <CardHeader title={`${t.label} (${rows.length})`} description={t.help} />
      {rows.length === 0 ? (
        <p className="px-4 py-3 text-[12.5px] text-fg-muted">Empty.</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              {!question && (
                <Th>
                  <Tip content={RESULT_TERMS.ttl.help}>
                    <span className="cursor-help">TTL</span>
                  </Tip>
                </Th>
              )}
              <Th>Class</Th>
              <Th>Type</Th>
              {!question && <Th>Data</Th>}
            </tr>
          </thead>
          <tbody>
            {rows.map((x, i) => (
              <tr key={i}>
                <Td className="mono text-[12.5px]">{x.name}</Td>
                {!question && <Td className="mono text-[12.5px] text-fg-muted">{x.ttl}</Td>}
                <Td>
                  <Explained term={CLASS_TERMS[x.class]} raw={x.class} badge={false} className="mono text-[12.5px]" />
                </Td>
                <Td>
                  <Explained term={ANSWER_TYPE_TERMS[x.type]} raw={x.type} tone="accent" />
                </Td>
                {!question && <Td className="mono text-[12.5px] break-all">{x.data}</Td>}
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </Card>
  );
}
