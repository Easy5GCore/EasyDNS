// Pairing: paste one or more pairing links (each made on an EasyOpen5GS
// core: IMS & voice → Pair → EasyDNS; single use, valid 15 minutes), pick
// the deploy policy, Pair. Each link is checked as the API checks it before
// anything is sent; each is then paired in turn (POST /sources/pair) and
// its outcome shown in the API's own words. Used by the Pair appliance
// dialog (Integrations) and the setup wizard's Appliances step.
import { useState } from "react";
import { CircleCheck, CircleX, Link2 } from "lucide-react";
import { api } from "@/lib/api";
import { fmtTime } from "@/lib/utils";
import { SOURCE_POLICY_TERMS, SOURCE_STATE_TERMS, parsePairingLink, splitLinks, type SourcePolicy, type SourceView } from "@/lib/telecom";
import { Button, Field, Select, Textarea } from "@/components/ui";
import { TermBadge } from "@/components/dns/review/parts";
import { problemOf, useRefreshTelecom, useSourcesAccess } from "./common";

export interface PairOutcome {
  link: string;
  host: string;
  source?: SourceView;
  error?: string;
}

export function PairForm({
  before,
  onPaired,
}: {
  /** Runs first (the wizard saves its draft); false stops the pairing. */
  before?: () => Promise<boolean>;
  /** After each appliance paired. */
  onPaired?: (s: SourceView) => void;
}) {
  const sa = useSourcesAccess();
  // While a core owns the node, pairing is its job.
  const access = { ...sa, write: sa.write && !sa.managed };
  const refresh = useRefreshTelecom();
  const [text, setText] = useState("");
  const [policy, setPolicy] = useState<SourcePolicy>("auto");
  const [busy, setBusy] = useState(false);
  const [outcomes, setOutcomes] = useState<PairOutcome[]>([]);
  const links = splitLinks(text).map((link) => ({ link, p: parsePairingLink(link) }));
  const bad = links.filter((l) => l.p.problem);

  const pair = async () => {
    setBusy(true);
    setOutcomes([]);
    try {
      if (before && !(await before())) return;
      const out: PairOutcome[] = [];
      for (const { link, p } of links) {
        const r = await api.POST("/sources/pair", { body: { link, policy } });
        if (r.response.ok && r.data) {
          out.push({ link, host: p.host, source: r.data });
          onPaired?.(r.data);
        } else {
          out.push({ link, host: p.host, error: problemOf(r.error, r.response.status) });
        }
        setOutcomes([...out]);
      }
      // The links that failed stay in the box, to fix or replace.
      setText(out.filter((o) => o.error).map((o) => o.link).join("\n"));
    } catch (e) {
      setOutcomes((o) => [...o, { link: "", host: "", error: e instanceof Error ? e.message : String(e) }]);
    } finally {
      setBusy(false);
      refresh();
    }
  };

  return (
    <div className="space-y-3">
      <Field
        label="Pairing links"
        hint="Make one on each EasyOpen5GS core: IMS & voice → Pair → EasyDNS. A link works once, for 15 minutes. Paste one per line to pair several."
      >
        <Textarea
          rows={3}
          className="mono text-[12px]"
          placeholder="eo5glink://core.example.net:8443?v=1&code=…&pin=sha256:…&exp=…&kind=easydns"
          value={text}
          onChange={(e) => setText(e.target.value)}
          disabled={!access.write || busy}
          spellCheck={false}
        />
      </Field>
      {links.length > 0 && (
        <ul className="space-y-1 text-[12.5px]">
          {links.map(({ link, p }) => (
            <li key={link} className="flex items-start gap-1.5">
              <Link2 className="mt-0.5 size-3.5 shrink-0 text-fg-subtle" />
              <span className="min-w-0">
                {p.host && <span className="mono font-medium">{p.host}</span>}
                {p.problem ? (
                  <span className="text-err">{p.host ? ": " : ""}{p.problem}</span>
                ) : p.expired ? (
                  <span className="text-warn">: expired at {fmtTime(p.exp)}; make a new one on the appliance.</span>
                ) : (
                  <span className="text-fg-muted">{p.exp ? `: valid until ${fmtTime(p.exp)}` : ""}</span>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <Field label="Deploy policy" hint={SOURCE_POLICY_TERMS[policy].help}>
        <Select value={policy} onChange={(e) => setPolicy(e.target.value as SourcePolicy)} disabled={!access.write || busy} className="max-w-64">
          {(Object.keys(SOURCE_POLICY_TERMS) as SourcePolicy[]).map((k) => (
            <option key={k} value={k}>
              {SOURCE_POLICY_TERMS[k].label}
            </option>
          ))}
        </Select>
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="primary"
          size="sm"
          loading={busy}
          disabled={!access.write || links.length === 0 || bad.length > 0}
          title={!access.write ? sa.managed || "Pairing needs the sources.write permission." : bad.length ? "Fix the links above first." : undefined}
          onClick={() => void pair()}
        >
          {links.length > 1 ? `Pair ${links.length} appliances` : "Pair"}
        </Button>
        {!access.write && <span className="text-[12px] text-fg-muted">{sa.managed || "Pairing needs the sources.write permission."}</span>}
      </div>
      {outcomes.length > 0 && (
        <ul className="space-y-1.5 rounded-md border border-line px-3 py-2 text-[12.5px]">
          {outcomes.map((o, i) => (
            <li key={i} className="flex items-start gap-1.5">
              {o.source ? <CircleCheck className="mt-0.5 size-3.5 shrink-0 text-ok" /> : <CircleX className="mt-0.5 size-3.5 shrink-0 text-err" />}
              {o.source ? (
                <span className="flex min-w-0 flex-wrap items-center gap-1.5">
                  <span>
                    Paired <span className="font-medium">{o.source.name}</span> ({o.source.product} {o.source.version}):{" "}
                    {o.source.zones} {o.source.zones === 1 ? "zone" : "zones"}, {o.source.records} {o.source.records === 1 ? "record" : "records"}.
                  </span>
                  <TermBadge t={SOURCE_STATE_TERMS[o.source.state]} />
                </span>
              ) : (
                <span className="min-w-0 text-err">
                  {o.host && <span className="mono font-medium text-fg">{o.host}: </span>}
                  {o.error}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
