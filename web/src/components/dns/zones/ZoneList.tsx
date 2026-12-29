// The zones of the working copy as a table: type, views, record sets,
// DNSSEC policy, what named serves (serials, loaded, errors) and how the
// draft compares with the zone in force; zones the draft removes are listed
// too, and zones a paired appliance brings are marked generated. Add zone
// and Delete edit the working copy.
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import { Globe, Plus, Trash2, TriangleAlert } from "lucide-react";
import { Badge, Button, Card, CardHeader, Confirm, Dot, Empty, Table, Td, Th, Tip } from "@/components/ui";
import { POLICY_TERMS } from "@/lib/dnsterms";
import { generatedZoneTerm } from "@/lib/telecom";
import { problemsAt, zoneFields, type DnsState, type DnsStatus, type Plan, type Zone } from "@/lib/dnsplan";
import { fmtRelative } from "@/lib/utils";
import { DRAFT_STATE_TERMS, LIVE_STATE_TERMS, draftState, liveState, setCount, unsavedZone, zoneParam, zoneStatuses, type LiveState } from "@/lib/dnszones";
import { Explained } from "../parts";
import { ViewName, ZoneTypeBadge } from "./common";
import { AddZoneDialog } from "./AddZoneDialog";

const liveTone: Record<LiveState, "ok" | "warn" | "err" | "neutral" | "info"> = {
  loaded: "ok",
  serial: "warn",
  error: "err",
  down: "err",
  nofile: "ok",
  undeployed: "neutral",
};

const draftTone = { new: "info", changed: "warn", same: "neutral", removed: "err" } as const;

export function ZoneList({
  work,
  state,
  status,
  writable,
  blocked,
  set,
}: {
  work: Plan;
  state: DnsState;
  status?: DnsStatus;
  writable: boolean;
  /** Why editing is off ("" = it isn't). */
  blocked: string;
  set: (fn: (p: Plan) => void) => void;
}) {
  const [adding, setAdding] = useState(false);
  const [del, setDel] = useState<number>();
  const zones = work.zones ?? [];
  const applied = state.deployed ? state.applied : undefined;
  const removed = (applied?.zones ?? []).filter((a) => !zones.some((z) => z.name === a.name));
  const hasViews = (work.views ?? []).length > 0;
  const savedIdx = (name: string) => (state.plan.zones ?? []).findIndex((z) => z.name === name);
  const sorted = zones
    .map((z, i) => ({ z, i }))
    .sort((a, b) => (a.z.name === "." ? -1 : b.z.name === "." ? 1 : a.z.name.localeCompare(b.z.name)));
  const cols = hasViews ? 8 : 7;

  const row = (z: Zone, gone: boolean, i = -1) => {
    const inApplied = !!applied?.zones?.some((a) => a.name === z.name);
    const entries = zoneStatuses(status?.zones, z.name);
    const live = liveState(entries, inApplied);
    const ds = gone ? "removed" : draftState(z.name, state.plan, applied);
    const unsaved = !gone && unsavedZone(z, state.plan);
    const si = savedIdx(z.name);
    const ps = si >= 0 && !gone ? problemsAt(state.problems, `zones[${si}]`) : [];
    const policy = z.dnssec?.policy;
    return (
      <tr key={(gone ? "gone:" : "") + z.name + "/" + (z.views ?? []).join(",")} className={gone ? "text-fg-subtle" : undefined}>
        <Td>
          <span className="inline-flex items-center gap-1.5">
            {gone ? (
              <span className="mono font-medium line-through">{z.name}</span>
            ) : (
              <Link to="/zones/$zone" params={{ zone: zoneParam(z.name) }} className="mono font-medium text-accent hover:underline">
                {z.name === "." ? ". (root)" : z.name}
              </Link>
            )}
            {z.origin?.kind === "generated" && <Explained term={generatedZoneTerm(z.origin.reason)} raw="generated" tone="violet" />}
            {ps.length > 0 && (
              <Tip content={[...new Set(ps.map((p) => p.message))].join(" ")}>
                <TriangleAlert className={ps.some((p) => p.severity === "error") ? "size-3.5 text-err" : "size-3.5 text-warn"} aria-label="Problems" />
              </Tip>
            )}
          </span>
        </Td>
        <Td>
          <ZoneTypeBadge type={z.type} />
        </Td>
        {hasViews && (
          <Td>
            <span className="flex flex-wrap gap-x-2">
              {(z.views ?? []).map((v) => (
                <ViewName key={v} name={v} plan={work} />
              ))}
              {!(z.views ?? []).length && <span className="text-fg-subtle">—</span>}
            </span>
          </Td>
        )}
        <Td className="text-right tabular-nums">{zoneFields(z).data ? setCount(z) : <span className="text-fg-subtle">—</span>}</Td>
        <Td>
          {policy ? (
            <Explained term={POLICY_TERMS[policy] ?? { label: policy, help: `The plan's DNSSEC policy ${policy}.` }} raw={policy} tone={policy === "none" ? "neutral" : "ok"} />
          ) : (
            <Explained term={{ label: "unsigned", help: "No DNSSEC policy: the zone is served unsigned (DNSSEC section of the zone)." }} raw="unsigned" badge={false} className="text-fg-subtle" />
          )}
        </Td>
        <Td className="text-[12.5px]">
          <Tip
            content={
              <span className="block space-y-0.5">
                <span className="block">{LIVE_STATE_TERMS[live].help}</span>
                {entries.map((e, i) => (
                  <span key={i} className="block">
                    {e.view ? `View ${e.view}: ` : ""}deployed serial {e.serial}, named serves {e.live_serial || "unknown"}
                    {e.last_loaded ? `, loaded ${fmtRelative(e.last_loaded)}` : ""}
                    {e.error ? `: ${e.error}` : ""}
                  </span>
                ))}
              </span>
            }
          >
            <span className="inline-flex cursor-help items-center gap-1.5">
              <Dot tone={liveTone[live] === "info" ? "neutral" : liveTone[live]} />
              {LIVE_STATE_TERMS[live].label}
              {entries[0]?.serial ? <span className="mono text-fg-subtle">{entries[0].serial}</span> : null}
            </span>
          </Tip>
          {entries.find((e) => e.error) && <p className="mt-0.5 max-w-72 truncate text-[11.5px] text-err">{entries.find((e) => e.error)?.error}</p>}
        </Td>
        <Td>
          <span className="inline-flex flex-wrap items-center gap-1">
            <Explained term={DRAFT_STATE_TERMS[ds]} raw={ds} tone={draftTone[ds]} />
            {unsaved && <Explained term={DRAFT_STATE_TERMS.unsaved} raw="unsaved" tone="warn" />}
          </span>
        </Td>
        <Td className="w-0">
          {!gone && (
            <Button variant="ghost" size="sm" aria-label={`Delete ${z.name}`} title={blocked || "Delete the zone from the draft"} disabled={!writable} onClick={() => setDel(i)}>
              <Trash2 className="size-3.5" />
            </Button>
          )}
        </Td>
      </tr>
    );
  };

  return (
    <Card>
      <CardHeader
        title="Zones in the draft"
        description={`${zones.length} ${zones.length === 1 ? "zone" : "zones"}. Open one for its records, settings, DNSSEC and history.`}
        actions={
          <Button variant="primary" size="sm" disabled={!writable} title={blocked || undefined} onClick={() => setAdding(true)}>
            <Plus className="size-3.5" /> Add zone
          </Button>
        }
      />
      <Table>
        <thead>
          <tr>
            <Th>Zone</Th>
            <Th>Type</Th>
            {hasViews && <Th>Views</Th>}
            <Th className="text-right">Record sets</Th>
            <Th>DNSSEC</Th>
            <Th>BIND (named)</Th>
            <Th>Draft</Th>
            <Th className="w-0" />
          </tr>
        </thead>
        <tbody>
          {sorted.map(({ z, i }) => row(z, false, i))}
          {removed.map((z) => row(z, true))}
          {!zones.length && !removed.length && (
            <tr>
              <Td colSpan={cols}>
                <Empty icon={<Globe className="size-6" />} title="No zones yet">
                  Add the zones this server answers for: a primary zone holds its records here; a secondary copies them from another server.
                </Empty>
              </Td>
            </tr>
          )}
        </tbody>
      </Table>
      {status?.named && !status.named.active && zones.length > 0 && (
        <p className="border-t border-line px-4 py-2 text-[12px] text-warn">
          <Badge tone="err">named stopped</Badge> BIND is not running: no zone is served until it is started (Services) or a deployment restarts it.
        </p>
      )}
      {adding && (
        <AddZoneDialog
          plan={work}
          onClose={() => setAdding(false)}
          onAdd={(z) => {
            set((p) => {
              p.zones = [...(p.zones ?? []), z];
            });
            setAdding(false);
            toast.success(`Zone ${z.name} added to the working copy. Save the draft, then open the zone for its records and settings.`);
          }}
        />
      )}
      <Confirm
        open={del !== undefined}
        onOpenChange={(v) => !v && setDel(undefined)}
        title={`Delete zone ${del !== undefined ? zones[del]?.name : ""}?`}
        confirmLabel="Delete zone"
        danger
        onConfirm={() => {
          set((p) => {
            p.zones = (p.zones ?? []).filter((_, j) => j !== del);
          });
          setDel(undefined);
        }}
      >
        The zone, its records and its settings are removed from the working copy. BIND keeps serving it until the next deployment.
      </Confirm>
    </Card>
  );
}
