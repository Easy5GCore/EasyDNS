// The History tab: the DNS plan's versions (one per deployment and
// rollback), and for the one picked what it changed in this zone: sets
// added, removed or changed and settings changed. The full history dialog
// shows the whole plan's diff and rolls back.
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { History } from "lucide-react";
import { Badge, Button, Card, CardHeader, Empty, ErrorBox, Spinner } from "@/components/ui";
import { SettingsHistoryDialog } from "@/components/history/SettingsHistory";
import { api, unwrap } from "@/lib/api";
import { settingsSource } from "@/lib/history";
import { actorLabel } from "@/lib/labels";
import { cn, fmtRelative, fmtTime } from "@/lib/utils";
import { displayRData } from "@/lib/dnsrecords";
import { ZONE_FIELD_TERMS, deltaEmpty, planOfVersion, zoneDelta, type SetDelta } from "@/lib/dnszones";
import { RecordTypeBadge } from "./common";

export function HistoryTab({ zone }: { zone: string }) {
  const list = useQuery({
    queryKey: ["history", "dns"],
    queryFn: () => unwrap(api.GET("/history/{kind}", { params: { path: { kind: "dns" } } })),
  });
  const [sel, setSel] = useState<number>();
  const [full, setFull] = useState(false);
  const versions = list.data?.versions ?? [];
  const v = versions.find((x) => x.id === sel) ?? versions[0];

  return (
    <Card>
      <CardHeader
        title="Versions of the DNS plan"
        description="A version is recorded at every deployment and rollback. Pick one to see what it changed in this zone; the full history shows the whole plan and rolls back."
        actions={
          <Button variant="outline" size="sm" onClick={() => setFull(true)}>
            <History className="size-3.5" /> Full history and rollback
          </Button>
        }
      />
      {list.isLoading ? (
        <Spinner className="m-6" />
      ) : list.error ? (
        <ErrorBox error={list.error} className="m-4" />
      ) : !versions.length ? (
        <Empty icon={<History className="size-6" />} title="No versions yet">
          A version is recorded at every DNS deployment and rollback.
        </Empty>
      ) : (
        <div className="grid min-h-0 md:grid-cols-[300px_1fr]">
          <ul className="max-h-[32rem] overflow-y-auto border-b border-line md:border-r md:border-b-0">
            {versions.map((x) => {
              const s = settingsSource(x.source);
              return (
                <li key={x.id}>
                  <button
                    onClick={() => setSel(x.id)}
                    aria-current={v?.id === x.id ? "true" : undefined}
                    className={cn("block w-full border-b border-line/60 px-3 py-2 text-left", v?.id === x.id ? "bg-surface-3" : "hover:bg-surface-2")}
                  >
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="mono text-[12px] text-fg">#{x.id}</span>
                      <Badge tone={s.tone}>{s.label}</Badge>
                      {x.current && <Badge tone="ok">current</Badge>}
                      <span className="ml-auto shrink-0 text-[11.5px] text-fg-subtle" title={fmtTime(x.created)}>
                        {fmtRelative(x.created)}
                      </span>
                    </div>
                    <p className="mt-0.5 truncate text-[12px] text-fg-muted">{[actorLabel(x.actor_name), x.summary].filter(Boolean).join(" · ") || "—"}</p>
                  </button>
                </li>
              );
            })}
          </ul>
          <div className="min-w-0 p-4">{v && <VersionZone key={v.id} id={v.id} zone={zone} first={v.id === versions[versions.length - 1]?.id} />}</div>
        </div>
      )}
      {full && <SettingsHistoryDialog kind="dns" open onOpenChange={setFull} />}
    </Card>
  );
}

/** What version id changed in the zone, against the version before it. */
function VersionZone({ id, zone, first }: { id: number; zone: string; first: boolean }) {
  const d = useQuery({
    queryKey: ["history", "dns", "version", id],
    queryFn: () => unwrap(api.GET("/history/{kind}/versions/{id}", { params: { path: { kind: "dns", id } } })),
  });
  if (d.isLoading) return <Spinner />;
  if (d.error) return <ErrorBox error={d.error} />;
  if (!d.data) return null;
  const after = planOfVersion(d.data.value);
  const before = planOfVersion(d.data.previous);
  if (!after) return <p className="text-[13px] text-fg-muted">This version holds no DNS plan to compare.</p>;
  const za = after.zones.find((z) => z.name === zone);
  const zb = before?.zones.find((z) => z.name === zone);
  const delta = zoneDelta(zb, za);
  const head = (
    <p className="mb-2 text-[12.5px] text-fg-muted">
      Version #{id}, {fmtTime(d.data.version.created)}
      {d.data.version.summary ? `: ${d.data.version.summary}` : ""}
    </p>
  );
  if (!za && !zb) {
    return (
      <>
        {head}
        <p className="text-[13px]">The zone is not in this version.</p>
      </>
    );
  }
  if (!before && za) {
    return (
      <>
        {head}
        <p className="text-[13px]">
          {first ? "The first version recorded" : "No earlier version to compare"}: the zone as it was then, a {za.type} zone with {(za.records ?? []).length} record sets.
        </p>
      </>
    );
  }
  if (deltaEmpty(delta)) {
    return (
      <>
        {head}
        <p className="text-[13px]">{first ? "The first version recorded: the zone as it was then." : "Nothing changed in this zone in this version."}</p>
      </>
    );
  }
  return (
    <div className="space-y-3 text-[13px]">
      {head}
      {delta.created && <Badge tone="ok">zone added</Badge>}
      {delta.deleted && <Badge tone="err">zone removed</Badge>}
      {delta.settings.length > 0 && (
        <div>
          <p className="mb-1 text-xs font-medium text-fg-muted">Settings changed</p>
          <div className="flex flex-wrap gap-1">
            {delta.settings.map((k) => (
              <Badge key={k} title={ZONE_FIELD_TERMS[k]?.help}>
                {ZONE_FIELD_TERMS[k]?.label ?? k}
              </Badge>
            ))}
          </div>
        </div>
      )}
      {delta.sets.length > 0 && (
        <div>
          <p className="mb-1 text-xs font-medium text-fg-muted">Record sets</p>
          <ul className="space-y-1.5">
            {delta.sets.map((s, i) => (
              <SetLine key={i} d={s} zone={zone} />
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

const kindTone = { added: "ok", removed: "err", changed: "warn" } as const;

function SetLine({ d, zone }: { d: SetDelta; zone: string }) {
  const show = (data: string[]) => data.map((x) => displayRData(d.set.type, x, zone)).join(", ");
  return (
    <li className="flex flex-wrap items-baseline gap-1.5">
      <Badge tone={kindTone[d.kind]}>{d.kind}</Badge>
      <span className="mono text-[12.5px]">{d.set.owner}</span>
      <RecordTypeBadge type={d.set.type} />
      <span className="mono min-w-0 text-[12px] break-all text-fg-muted">
        {d.before && show(d.before.data) !== show(d.set.data) ? (
          <>
            <s>{show(d.before.data)}</s> → {show(d.set.data)}
          </>
        ) : (
          show(d.set.data)
        )}
        {d.before && d.before.ttl !== d.set.ttl ? ` (TTL ${d.before.ttl ?? "default"} → ${d.set.ttl ?? "default"})` : ""}
      </span>
    </li>
  );
}
