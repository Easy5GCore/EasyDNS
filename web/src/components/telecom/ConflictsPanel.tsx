// Telecom DNS, Conflicts: the same name and type with other data from
// another origin (an administrator's set, an import, another appliance).
// Sync never picks one: each conflict lists its versions, and offers one
// way out per keep value the API allows, each confirmed with what it does
// (POST /telecom/conflicts/resolve; the draft changes and a deployment
// follows). Conflicts in the draft hold every deployment until resolved.
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Combine, Split } from "lucide-react";
import { api } from "@/lib/api";
import { MISC_TERMS, ORIGIN_TERMS } from "@/lib/dnsterms";
import { CONFLICT_TERMS, keepOptions, resolveBlocked, setName, sourceNames, type ConflictView, type KeepOption, type TelecomView } from "@/lib/telecom";
import { Button, Card, CardHeader, Confirm, Empty, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { useDnsAccess } from "@/components/dns/useDnsDraft";
import { problemOf, useRefreshTelecom } from "@/components/integrations/common";
import { useOwnedNote } from "@/components/owner/useOwner";

type Ask = { c: ConflictView; o: KeepOption };

function ConflictCard({ c, names, blocked, onAsk }: { c: ConflictView; names: Record<string, string>; blocked: string; onAsk: (a: Ask) => void }) {
  const opts = keepOptions(c, names);
  const offered = new Set<string>();
  const all = opts.find((o) => o.keep === "all");
  return (
    <Card>
      <CardHeader
        title={<span className="mono">{setName(c)}</span>}
        description={`In ${c.zone}: ${c.sides.length} versions. Sync doesn't choose; pick the one to serve.`}
        actions={<TermBadge t={c.held ? CONFLICT_TERMS.held : CONFLICT_TERMS.holding} />}
      />
      <Table>
        <thead>
          <tr>
            <Th>Version of</Th>
            <Th>Origin</Th>
            <Th>Scope</Th>
            <Th>Data</Th>
            <Th>Now</Th>
            <Th className="w-0" />
          </tr>
        </thead>
        <tbody>
          {c.sides.map((sd, i) => {
            const kind = sd.origin.kind === "generated" || sd.origin.kind === "imported" ? sd.origin.kind : "admin";
            const o = !offered.has(sd.keep) ? opts.find((x) => x.keep === sd.keep) : undefined;
            if (o) offered.add(sd.keep);
            return (
              <tr key={i} className="align-top">
                <Td>
                  <span className="block font-medium">{sd.who}</span>
                </Td>
                <Td>
                  <span className="inline-flex flex-wrap gap-1">
                    <Explained term={ORIGIN_TERMS[kind]} raw={kind} tone={kind === "admin" ? "neutral" : "violet"} />
                    {sd.origin.rule && <span className="mono text-[11.5px] text-fg-muted">{sd.origin.rule}</span>}
                  </span>
                  {sd.origin.reason && <p className="mt-0.5 text-[11.5px] text-fg-subtle">{sd.origin.reason}</p>}
                </Td>
                <Td>
                  <span className="inline-flex flex-wrap items-center gap-1">
                    <Explained term={MISC_TERMS[sd.scope]} raw={sd.scope} tone={sd.scope === "host-local" ? "info" : "neutral"} />
                    {(sd.views ?? []).map((v) => (
                      <span key={v} className="mono text-[12px] text-fg-muted">
                        {v}
                      </span>
                    ))}
                  </span>
                </Td>
                <Td>
                  <ul className="space-y-0.5">
                    {(sd.data ?? []).map((d, j) => (
                      <li key={j} className="mono text-[12px] break-all">
                        {d}
                      </li>
                    ))}
                  </ul>
                </Td>
                <Td>{sd.in_plan ? <TermBadge t={CONFLICT_TERMS.inPlan} /> : <span className="text-fg-subtle">—</span>}</Td>
                <Td className="w-0 whitespace-nowrap">
                  {o && (
                    <Button size="sm" variant="outline" disabled={!!blocked} title={blocked || o.effect} onClick={() => onAsk({ c, o })}>
                      <Split className="size-3.5" /> {o.label}
                    </Button>
                  )}
                </Td>
              </tr>
            );
          })}
        </tbody>
      </Table>
      {all && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-2.5 text-[12.5px] text-fg-muted">
          <span>Every version is global: they can also be served together, in one pinned set.</span>
          <Button size="sm" variant="outline" disabled={!!blocked} title={blocked || all.effect} onClick={() => onAsk({ c, o: all })}>
            <Combine className="size-3.5" /> {all.label}
          </Button>
        </div>
      )}
    </Card>
  );
}

export function ConflictsPanel({ v, onJob }: { v: TelecomView; onJob: (job: number, what: string) => void }) {
  const dns = useDnsAccess();
  const refresh = useRefreshTelecom();
  const blocked = useOwnedNote("sources") || resolveBlocked(dns);
  const names = sourceNames(v);
  const [ask, setAsk] = useState<Ask>();
  const resolve = useMutation({
    mutationFn: async ({ c, o }: Ask) => {
      const r = await api.POST("/telecom/conflicts/resolve", { body: { zone: c.zone, owner: c.owner, type: c.type, keep: o.keep } });
      if (!r.response.ok || !r.data) throw new Error(problemOf(r.error, r.response.status));
      return r.data;
    },
    onSuccess: (r, a) => {
      setAsk(undefined);
      onJob(r.job_id, `${setName(a.c)}: ${a.o.label.toLowerCase()}`);
    },
    onSettled: refresh,
  });

  if (!v.conflicts.length) {
    return (
      <Card>
        <Empty icon={<Split className="size-6" />} title="No conflicts">
          A conflict is the same name and type with other data from two origins: an administrator's set, an import or another appliance. Sync never picks
          one; the conflict waits here, and while one is in the draft every deployment waits too.
        </Empty>
      </Card>
    );
  }
  const holding = v.conflicts.filter((c) => !c.held);
  const held = v.conflicts.filter((c) => c.held);
  return (
    <div className="space-y-4">
      {holding.length > 0 && (
        <p className="text-[12.5px] text-fg-muted">
          {holding.length === 1 ? "This conflict holds" : `These ${holding.length} conflicts hold`} every deployment until resolved.
        </p>
      )}
      {[...holding, ...held].map((c) => (
        <ConflictCard key={`${c.zone}/${c.owner}/${c.type}`} c={c} names={names} blocked={blocked} onAsk={(a) => {
            resolve.reset();
            setAsk(a);
          }}
        />
      ))}
      <Confirm
        open={!!ask}
        onOpenChange={(o) => !o && setAsk(undefined)}
        title={ask ? `${ask.o.label} for ${setName(ask.c)}?` : ""}
        confirmLabel={ask?.o.label ?? "Resolve"}
        loading={resolve.isPending}
        onConfirm={() => ask && resolve.mutate(ask)}
      >
        <p>{ask?.o.effect}</p>
        {resolve.error && <p className="mt-2 text-err">{resolve.error.message}</p>}
      </Confirm>
    </div>
  );
}
