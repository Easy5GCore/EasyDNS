// The wizard's optional First zone step: a primary zone, its name server
// and that server's address (its glue), up to two first address records,
// and the reverse zone of the name server's network with its PTR. The zone
// goes into the draft as the answers are filled in; switching it off (or
// leaving the name empty) skips the step.
import { Link } from "@tanstack/react-router";
import { Plus, Trash2 } from "lucide-react";
import { Button, Card, CardHeader, Field, Input, Switch } from "@/components/ui";
import { Explained, FieldError } from "@/components/dns/parts";
import { problemsAt, zoneIndex, type Plan, type PlanProblem } from "@/lib/dnsplan";
import { RECORD_TYPE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { firstZones, listenerPicks, nsInZone, reverseOf, zoneAnswersOK, zoneProblems, type ZoneAnswers } from "@/lib/dnswizard";
import { ProblemList } from "@/components/dns/DnsActionBar";

export function ZoneStep({
  plan,
  on,
  setOn,
  answers,
  setAnswers,
  own,
  problems,
}: {
  plan: Plan;
  on: boolean;
  setOn: (v: boolean) => void;
  answers: ZoneAnswers;
  setAnswers: (a: ZoneAnswers) => void;
  own: readonly string[];
  problems: readonly PlanProblem[];
}) {
  const a = answers;
  const put = (x: Partial<ZoneAnswers>) => setAnswers({ ...a, ...x });
  const pr = zoneProblems(a);
  const existing = (plan.zones ?? []).filter((z) => !own.includes(z.name));
  const already = !!a.name && existing.some((z) => z.name === a.name);
  const rev = a.nsAddress && !pr.nsAddress ? reverseOf(a.nsAddress) : undefined;
  const built = on && zoneAnswersOK(a) ? firstZones(a) : [];
  const addresses = listenerPicks(plan).map((l) => l.address);
  // The saved draft's problems on the zones this step added.
  const saved = own.flatMap((n) => {
    const i = zoneIndex(plan, n);
    return i >= 0 ? problemsAt(problems, `zones[${i}]`) : [];
  });

  return (
    <Card>
      <CardHeader
        title="A first zone"
        description="Optional: a zone this server is the primary for, ready to answer. Add more zones, and every record type, on the Zones page."
        actions={<Switch checked={on} onCheckedChange={setOn} label="Add a first zone" />}
      />
      {existing.length > 0 && (
        <p className="border-b border-line px-4 py-2.5 text-[12.5px] text-fg-muted">
          The draft already has {existing.length === 1 ? "a zone" : `${existing.length} zones`}: {existing.map((z) => z.name).join(", ")}. They stay as they are.
        </p>
      )}
      {!on ? (
        <p className="px-4 py-4 text-[13px] text-fg-muted">
          Skipped: the setup adds no zone. Turn it on to add one, or add zones later on the{" "}
          <Link to="/zones" className="text-accent hover:underline">
            Zones
          </Link>{" "}
          page.
        </p>
      ) : (
        <div className="space-y-4 p-4">
          <div className="grid gap-4 lg:grid-cols-3">
            <Field label="Zone name" error={pr.name} hint={already ? "Already in the draft: it is kept as it is, not added again." : "A domain you run, such as example.net."}>
              <Input className="mono" value={a.name} placeholder="example.net" aria-invalid={!!pr.name} onChange={(e) => put({ name: e.target.value.trim().toLowerCase() })} />
            </Field>
            <Field label="Name server" error={pr.ns} hint="Its name: relative to the zone (ns1) or fully qualified with a final dot.">
              <Input className="mono" value={a.ns} placeholder="ns1" aria-invalid={!!pr.ns} onChange={(e) => put({ ns: e.target.value.trim() })} />
            </Field>
            <Field
              label="Name server address"
              error={pr.nsAddress}
              hint={a.name && nsInZone(a) ? "Inside the zone: its address record (glue) is added." : "This server's address, usually a listener."}
            >
              <Input
                className="mono"
                value={a.nsAddress}
                placeholder={addresses[0] ?? "192.0.2.53"}
                list="dns-setup-addresses"
                aria-invalid={!!pr.nsAddress}
                onChange={(e) => put({ nsAddress: e.target.value.trim() })}
              />
              <datalist id="dns-setup-addresses">
                {addresses.map((x) => (
                  <option key={x} value={x} />
                ))}
              </datalist>
            </Field>
          </div>

          <div className="space-y-1.5">
            <p className="text-xs font-medium text-fg-muted">First address records (optional)</p>
            {a.records.map((r, i) => (
              <div key={i} className="space-y-0.5">
                <div className="flex flex-wrap items-center gap-1.5">
                  <Input
                    className="mono w-44 text-[12.5px]"
                    value={r.owner}
                    placeholder="www"
                    aria-label="Name"
                    onChange={(e) => put({ records: a.records.map((x, j) => (j === i ? { ...x, owner: e.target.value.trim() } : x)) })}
                  />
                  <Input
                    className="mono w-60 text-[12.5px]"
                    value={r.address}
                    placeholder="192.0.2.80"
                    aria-label="Address"
                    onChange={(e) => put({ records: a.records.map((x, j) => (j === i ? { ...x, address: e.target.value.trim() } : x)) })}
                  />
                  {r.address && (
                    <Explained term={RECORD_TYPE_TERMS[r.address.includes(":") ? "AAAA" : "A"]} raw={r.address.includes(":") ? "AAAA" : "A"} />
                  )}
                  <Button variant="ghost" size="sm" aria-label="Remove" onClick={() => put({ records: a.records.filter((_, j) => j !== i) })}>
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
                <FieldError text={pr.records[i]} />
              </div>
            ))}
            {a.records.length < 2 && (
              <Button variant="outline" size="sm" onClick={() => put({ records: [...a.records, { owner: "", address: "" }] })}>
                <Plus className="size-3.5" /> Add an address record
              </Button>
            )}
          </div>

          {rev?.zone && (
            <label className="flex cursor-pointer items-start gap-2 text-[13px]">
              <input type="checkbox" className="mt-0.5" checked={a.reverse} onChange={(e) => put({ reverse: e.target.checked })} />
              <span>
                Also add the reverse zone <span className="mono">{rev.zone}</span>, with the name server's{" "}
                <Explained term={RECORD_TYPE_TERMS.PTR} raw="PTR" badge={false} /> record, so its address looks up to its name.
              </span>
            </label>
          )}

          <div className="rounded-md border border-line bg-surface-2/40 px-3 py-2.5 text-[12.5px]">
            {built.length ? (
              <>
                <p className="mb-1 font-medium">Added to the draft:</p>
                <ul className="space-y-0.5">
                  {built.map((z) => (
                    <li key={z.name} className="flex flex-wrap items-center gap-1.5">
                      <span className="mono">{z.name}</span>
                      <Explained term={ZONE_TYPE_TERMS.primary} raw="primary" />
                      {existing.some((x) => x.name === z.name) ? (
                        <span className="text-fg-muted">already in the draft: kept as it is</span>
                      ) : (
                        <span className="inline-flex flex-wrap items-center gap-1 text-fg-muted">
                          with <Explained term={RECORD_TYPE_TERMS.SOA} raw="SOA" />
                          {(z.records ?? []).map((r) => (
                            <span key={`${r.owner}/${r.type}`} className="inline-flex items-center gap-1">
                              <span className="mono">{r.owner}</span>
                              <Explained term={RECORD_TYPE_TERMS[r.type]} raw={r.type} />
                            </span>
                          ))}
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              </>
            ) : (
              <p className="text-fg-muted">Nothing is added until the zone name and the name server's address are filled in correctly.</p>
            )}
          </div>
          {saved.length > 0 && (
            <div className="text-[12.5px]">
              <p className="mb-1 font-medium text-warn">The saved draft's problems with this zone:</p>
              <ProblemList plan={plan} problems={saved} />
            </div>
          )}
        </div>
      )}
    </Card>
  );
}
