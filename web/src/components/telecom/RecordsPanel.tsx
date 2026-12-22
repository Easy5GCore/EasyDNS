// Telecom DNS, Records: the records the paired appliances bring, by
// appliance, zone and rule; each set with its data, scope (host-local sets
// are served only in the appliance's own view), status and the reason the
// appliance gave. Read-only: generated records follow the appliance;
// Override in the zone's Records pins one.
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronRight, RadioTower } from "lucide-react";
import { cn } from "@/lib/utils";
import { MISC_TERMS, RECORD_TYPE_TERMS } from "@/lib/dnsterms";
import { zoneParam } from "@/lib/dnszones";
import {
  SET_STATUS_TERMS,
  SOURCE_KIND_TERMS,
  SOURCE_POLICY_TERMS,
  SOURCE_STATE_TERMS,
  TELECOM_TERMS,
  purposeTerm,
  revisionLine,
  ruleTerm,
  sourceSetCount,
  type GeneratedSet,
  type RecordZone,
  type SourceRecords,
  type TelecomView,
} from "@/lib/telecom";
import { Card, CardHeader, Empty, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";

function SetRow({ s }: { s: GeneratedSet }) {
  return (
    <tr className="align-top">
      <Td className="mono text-[12.5px]">{s.owner === "@" ? <Explained term={MISC_TERMS.apex} raw="@" badge={false} /> : s.owner}</Td>
      <Td>
        <Explained term={RECORD_TYPE_TERMS[s.type]} raw={s.type} tone="accent" className="mono" />
      </Td>
      <Td className="text-[12.5px] tabular-nums">{s.ttl || <Explained term={MISC_TERMS.ttl} raw="default" badge={false} />}</Td>
      <Td>
        <ul className="space-y-0.5">
          {(s.data ?? []).map((d, i) => (
            <li key={i} className="mono text-[12px] break-all">
              {d}
            </li>
          ))}
        </ul>
      </Td>
      <Td>
        <span className="inline-flex flex-wrap items-center gap-1">
          <Explained term={MISC_TERMS[s.scope]} raw={s.scope} tone={s.scope === "host-local" ? "info" : "neutral"} />
          {(s.views ?? []).map((v) => (
            <span key={v} className="mono text-[12px] text-fg-muted">
              {v}
            </span>
          ))}
        </span>
      </Td>
      <Td>
        <TermBadge t={SET_STATUS_TERMS[s.status]} />
      </Td>
      <Td className="text-[12px] text-fg-muted">{s.reason}</Td>
    </tr>
  );
}

function ZoneBlock({ z, open, onToggle }: { z: RecordZone; open: boolean; onToggle: () => void }) {
  const sets = z.rules.flatMap((r) => r.sets ?? []);
  const by = new Map<GeneratedSet["status"], number>();
  for (const s of sets) by.set(s.status, (by.get(s.status) ?? 0) + 1);
  return (
    <li className="border-t border-line first:border-t-0">
      <div className="flex flex-wrap items-center gap-2 px-4 py-2">
        <button type="button" onClick={onToggle} className="inline-flex items-center gap-2 text-left" aria-expanded={open}>
          {open ? <ChevronDown className="size-3.5 text-fg-subtle" /> : <ChevronRight className="size-3.5 text-fg-subtle" />}
          <span className="mono text-[13px] font-medium">{z.zone}</span>
        </button>
        <Explained term={purposeTerm(z.purpose)} raw={z.purpose} tone="violet" />
        {[...by].map(([st, n]) => {
          const t = SET_STATUS_TERMS[st];
          return <TermBadge key={st} t={{ ...t, label: `${n} ${t.label}` }} />;
        })}
        <Link to="/zones/$zone" params={{ zone: zoneParam(z.zone) }} className="ml-auto text-[12.5px] text-accent hover:underline">
          Zone's records
        </Link>
      </div>
      {open && (
        <div className="border-t border-line bg-surface-2/30">
          <Table>
            <thead>
              <tr>
                <Th>Owner</Th>
                <Th>Type</Th>
                <Th>TTL</Th>
                <Th>Data</Th>
                <Th>Scope</Th>
                <Th>Status</Th>
                <Th>Reason</Th>
              </tr>
            </thead>
            <tbody>
              {z.rules.map((r) => (
                <RuleRows key={r.rule} rule={r.rule} sets={r.sets ?? []} />
              ))}
            </tbody>
          </Table>
        </div>
      )}
    </li>
  );
}

function RuleRows({ rule, sets }: { rule: string; sets: GeneratedSet[] }) {
  return (
    <>
      <tr>
        <Td colSpan={7} className="bg-surface-2/60 py-1.5">
          <span className="inline-flex items-center gap-2 text-[12px] text-fg-muted">
            <Explained term={ruleTerm(rule)} raw={rule} className="mono" />
            {sets.length} {sets.length === 1 ? "set" : "sets"}
          </span>
        </Td>
      </tr>
      {sets.map((s, i) => (
        <SetRow key={`${s.owner}/${s.type}/${(s.views ?? []).join(",")}/${i}`} s={s} />
      ))}
    </>
  );
}

function SourceCard({ s }: { s: SourceRecords }) {
  const total = sourceSetCount(s);
  const [open, setOpen] = useState<Record<string, boolean>>(() => Object.fromEntries(s.zones.map((z) => [z.zone, total <= 40])));
  const state = SOURCE_STATE_TERMS[s.state as keyof typeof SOURCE_STATE_TERMS];
  return (
    <Card>
      <CardHeader
        title={
          <span className="inline-flex flex-wrap items-center gap-2">
            {s.name}
            {state ? <TermBadge t={state} /> : <Explained raw={s.state} />}
            <TermBadge t={SOURCE_POLICY_TERMS[s.policy]} />
          </span>
        }
        description={`${SOURCE_KIND_TERMS[s.kind].label} · ${revisionLine({ ...s, held: s.revision !== s.accepted_revision })} · ${total} ${total === 1 ? "record set" : "record sets"} in ${s.zones.length} ${s.zones.length === 1 ? "zone" : "zones"}`}
        actions={
          <Link to="/integrations" search={{ source: s.id }} className="text-[12.5px] text-accent hover:underline">
            Appliance
          </Link>
        }
      />
      {s.view && (
        <p className="border-b border-line px-4 py-2 text-[12.5px] text-fg-muted">
          Host-local sets are served only in the <Explained term={TELECOM_TERMS.view} raw="view" badge={false} />{" "}
          <span className="mono text-fg">{s.view}</span>, to {s.client_addresses.length ? <span className="mono text-fg">{s.client_addresses.join(", ")}</span> : "the appliance's addresses"}.
        </p>
      )}
      {s.zones.length ? (
        <ul>
          {s.zones.map((z) => (
            <ZoneBlock key={z.zone} z={z} open={!!open[z.zone]} onToggle={() => setOpen((o) => ({ ...o, [z.zone]: !o[z.zone] }))} />
          ))}
        </ul>
      ) : (
        <p className="px-4 py-3 text-[12.5px] text-fg-muted">No records accepted yet: they appear once the appliance's first DNS manifest is accepted.</p>
      )}
      {s.notes.length > 0 && (
        <div className="border-t border-line px-4 py-2.5">
          <p className="text-[12px] font-medium text-fg-muted">What the appliance's manifest left out or changed</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5 text-[12.5px]">
            {s.notes.map((n, i) => (
              <li key={i}>{n}</li>
            ))}
          </ul>
        </div>
      )}
    </Card>
  );
}

export function RecordsPanel({ v }: { v: TelecomView }) {
  if (!v.sources.length) {
    return (
      <Card>
        <Empty icon={<RadioTower className="size-6" />} title="No appliance paired">
          Pair an EasyOpen5GS core in{" "}
          <Link to="/integrations" className="text-accent hover:underline">
            Appliances
          </Link>
          : the records it brings (its network functions, APNs, ePDG and local records) are listed here.
        </Empty>
      </Card>
    );
  }
  return (
    <div className={cn("space-y-4")}>
      <p className="text-[12.5px] text-fg-muted">
        <Explained term={TELECOM_TERMS.generatedReadOnly} raw="Read-only" badge={false} />: generated records follow the appliance. Override in
        the zone's Records pins a set to edit it.
      </p>
      {v.sources.map((s) => (
        <SourceCard key={s.id} s={s} />
      ))}
    </div>
  );
}
