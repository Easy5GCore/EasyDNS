// The review's record changes: per zone, the record sets added, changed and
// removed (before and after, TTL, where each comes from), unchanged zones
// folded; and the serial each changed zone goes to. ZoneChanges is the same
// list without its card, for the telecom changes that wait (Telecom DNS,
// Deployments).
import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Card, CardHeader, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { cn } from "@/lib/utils";
import type { SerialBump, ZoneDiff } from "@/lib/dnsplan";
import { MISC_TERMS, ORIGIN_TERMS, RECORD_TYPE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { SET_CHANGE_TERMS, STATE_TERMS, ZONE_DIFF_TERMS, zoneRow, type SetRow, type ZoneRow } from "@/lib/dnsreview";
import { Serial, ShowMore, TermBadge } from "./parts";

function Ttl({ v }: { v?: number }) {
  return v === undefined ? <TermBadge t={STATE_TERMS.ttlDefault} /> : <span className="mono">{v}</span>;
}

function Data({ list, tone }: { list: string[]; tone?: "add" | "del" }) {
  if (!list.length) return <span className="text-fg-subtle">none</span>;
  return (
    <ul className="space-y-0.5">
      {list.map((d, i) => (
        <li key={i} className={cn("mono text-[12px] break-all", tone === "add" && "text-ok", tone === "del" && "text-err line-through decoration-err/50")}>
          {d}
        </li>
      ))}
    </ul>
  );
}

function OriginCell({ s }: { s: SetRow }) {
  const kind = s.origin.kind === "generated" || s.origin.kind === "imported" ? s.origin.kind : "admin";
  const why = [s.origin.source, s.origin.rule].filter(Boolean).join(" · ");
  return (
    <div className="space-y-0.5">
      <div className="flex flex-wrap gap-1">
        <Explained term={ORIGIN_TERMS[kind]} raw={kind} tone={kind === "admin" ? "neutral" : "accent"} />
        {s.pinned && <Explained term={MISC_TERMS.pinned} raw="pinned" tone="violet" />}
        <Explained term={MISC_TERMS[s.scope]} raw={s.scope} />
      </div>
      {s.views.length > 0 && <p className="text-[11.5px] text-fg-muted">views: {s.views.join(", ")}</p>}
      {why && <p className="text-[11.5px] text-fg-muted">{why}</p>}
      {s.origin.reason && <p className="text-[11.5px] text-fg-subtle">{s.origin.reason}</p>}
    </div>
  );
}

function SetsTable({ sets }: { sets: SetRow[] }) {
  return (
    <Table>
      <thead>
        <tr>
          <Th>Owner</Th>
          <Th>Type</Th>
          <Th>Change</Th>
          <Th>Before</Th>
          <Th>After</Th>
          <Th>TTL</Th>
          <Th>Origin</Th>
        </tr>
      </thead>
      <tbody>
        {sets.map((s) => (
          <tr key={s.key} className="align-top">
            <Td className="mono text-[12.5px]">{s.owner}</Td>
            <Td>
              <Explained term={RECORD_TYPE_TERMS[s.type]} raw={s.type} />
            </Td>
            <Td>
              <TermBadge t={SET_CHANGE_TERMS[s.change]} />
            </Td>
            <Td>{s.change === "added" ? <span className="text-fg-subtle">none</span> : <Data list={s.before} tone={s.dataChanged ? "del" : undefined} />}</Td>
            <Td>{s.change === "removed" ? <span className="text-fg-subtle">none</span> : <Data list={s.after} tone={s.dataChanged ? "add" : undefined} />}</Td>
            <Td className="text-[12.5px] whitespace-nowrap">
              {s.change === "changed" && s.ttlChanged ? (
                <span className="inline-flex items-center gap-1">
                  <Ttl v={s.ttlBefore} /> → <Ttl v={s.ttlAfter} />
                </span>
              ) : (
                <Ttl v={s.change === "removed" ? s.ttlBefore : s.ttlAfter} />
              )}
            </Td>
            <Td>
              <OriginCell s={s} />
            </Td>
          </tr>
        ))}
      </tbody>
    </Table>
  );
}

function ZoneBlock({ z, open, onToggle }: { z: ZoneRow; open: boolean; onToggle: () => void }) {
  const can = z.sets.length > 0;
  return (
    <li className="border-t border-line first:border-t-0">
      <button
        type="button"
        disabled={!can}
        onClick={onToggle}
        className={cn("flex w-full flex-wrap items-center gap-2 px-4 py-2 text-left", can && "hover:bg-surface-2/60")}
      >
        {can ? open ? <ChevronDown className="size-3.5 text-fg-subtle" /> : <ChevronRight className="size-3.5 text-fg-subtle" /> : <span className="w-3.5" />}
        <span className="mono text-[13px] font-medium">{z.zone}</span>
        <Explained term={ZONE_TYPE_TERMS[z.type as keyof typeof ZONE_TYPE_TERMS]} raw={z.type} />
        <TermBadge t={ZONE_DIFF_TERMS[z.status]} />
        {z.settingsChanged && <TermBadge t={STATE_TERMS.settings} />}
        {z.views.length > 0 && <span className="text-[12px] text-fg-muted">views: {z.views.join(", ")}</span>}
        <span className="ml-auto text-[12px] text-fg-muted">{z.summary}</span>
      </button>
      {open && can && (
        <div className="border-t border-line bg-surface-2/30">
          <SetsTable sets={z.sets} />
        </div>
      )}
    </li>
  );
}

/** ZoneChanges lists ZoneDiffs (a held or waiting telecom change) zone by
 * zone, each folding open to its record sets; small ones start open. */
export function ZoneChanges({ zones }: { zones: readonly ZoneDiff[] }) {
  const rows = zones.map(zoneRow).filter((z) => z.status !== "unchanged");
  const [open, setOpen] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(rows.map((z) => [z.zone + "/" + z.views.join(","), z.sets.length > 0 && z.sets.length <= 8 && rows.length <= 3])),
  );
  if (!rows.length) return <p className="px-4 py-3 text-[12.5px] text-fg-muted">No zone changes.</p>;
  return (
    <ul>
      {rows.map((z) => {
        const k = z.zone + "/" + z.views.join(",");
        return <ZoneBlock key={k} z={z} open={!!open[k]} onToggle={() => setOpen((o) => ({ ...o, [k]: !o[k] }))} />;
      })}
    </ul>
  );
}

export function ReviewZones({ changed, unchanged, serials }: { changed: ZoneRow[]; unchanged: ZoneRow[]; serials: SerialBump[] }) {
  // Zones with few changes start open.
  const [open, setOpen] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(changed.map((z) => [z.zone, z.sets.length > 0 && z.sets.length <= 12])),
  );
  const [all, setAll] = useState(false);
  const shown = all ? [...changed, ...unchanged] : changed;
  return (
    <Card>
      <CardHeader
        title="Zones"
        description={`${changed.length} ${changed.length === 1 ? "zone changes" : "zones change"}, ${unchanged.length} unchanged. Each record set with what it was, what it becomes and where it comes from.`}
      />
      {shown.length > 0 ? (
        <ul>
          {shown.map((z) => (
            <ZoneBlock key={z.zone} z={z} open={!!open[z.zone]} onToggle={() => setOpen((o) => ({ ...o, [z.zone]: !o[z.zone] }))} />
          ))}
        </ul>
      ) : (
        <p className="px-4 py-3 text-[12.5px] text-fg-muted">No zone changes.</p>
      )}
      <ShowMore
        open={all}
        onToggle={() => setAll((v) => !v)}
        more={`Show the ${unchanged.length} unchanged ${unchanged.length === 1 ? "zone" : "zones"}`}
        less="Show only the zones that change"
        hidden={unchanged.length === 0}
      />
      {serials.length > 0 && (
        <div className="border-t border-line">
          <p className="px-4 pt-2.5 text-[12px] font-medium text-fg-muted">
            Serials: each changed zone's SOA serial goes up, so secondaries and caches see the change.
          </p>
          <Table>
            <thead>
              <tr>
                <Th>Zone</Th>
                <Th>View</Th>
                <Th>Deployed</Th>
                <Th>Becomes</Th>
              </tr>
            </thead>
            <tbody>
              {serials.map((s) => (
                <tr key={s.path}>
                  <Td className="mono text-[12.5px]">{s.zone}</Td>
                  <Td className="text-[12.5px] text-fg-muted">{s.view || "—"}</Td>
                  <Td className="text-[12.5px]">
                    <Serial n={s.from} none="new zone file" />
                  </Td>
                  <Td className="text-[12.5px]">
                    <Serial n={s.to} />
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </div>
      )}
    </Card>
  );
}
