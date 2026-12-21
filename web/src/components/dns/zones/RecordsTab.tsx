// The Records tab: the zone's record sets, filtered by type, origin and
// text, with records shown relative to the zone; add, edit and delete sets;
// override (pin) generated and imported sets and hand them back to sync.
import { useMemo, useState } from "react";
import { Eye, Pencil, Pin, PinOff, Plus, Search, Settings2, Trash2, TriangleAlert } from "lucide-react";
import { Button, Card, CardHeader, Confirm, Empty, Input, Select, Table, Td, Th, Tip } from "@/components/ui";
import { MISC_TERMS, ORIGIN_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import {
  DEFAULT_TTL,
  ORIGIN_KINDS,
  isLocked,
  originKind,
  pinSet,
  problemsAt,
  shortName,
  unpinSet,
  zoneFields,
  type Plan,
  type PlanProblem,
  type RRSet,
  type Zone,
} from "@/lib/dnsplan";
import { KNOWN_TYPES, displayRData, isEditableType } from "@/lib/dnsrecords";
import { SOA_TERMS, humanDuration, savedSetIndex } from "@/lib/dnszones";
import { Explained } from "../parts";
import { OriginBadge, RecordTypeBadge, ScopeBadge } from "./common";
import { RecordSetDialog, type SetTarget } from "./RecordSetDialog";

const typeOrder = (t: string) => {
  const i = (KNOWN_TYPES as readonly string[]).indexOf(t);
  return i < 0 ? 99 : i;
};

export function RecordsTab({
  zone,
  plan,
  savedZone,
  si,
  problems,
  writable,
  setZone,
  goSettings,
}: {
  zone: Zone;
  plan: Plan;
  /** The zone as saved, and its index in the saved draft (problems). */
  savedZone?: Zone;
  si: number;
  problems: readonly PlanProblem[];
  writable: boolean;
  setZone: (fn: (z: Zone) => void) => void;
  goSettings: () => void;
}) {
  const [type, setType] = useState("");
  const [origin, setOrigin] = useState("");
  const [q, setQ] = useState("");
  const [edit, setEdit] = useState<SetTarget>();
  const [ask, setAsk] = useState<{ kind: "override" | "unpin" | "delete"; j: number }>();
  const fields = zoneFields(zone);
  const records = zone.records ?? [];
  const hasViews = (plan.views ?? []).length > 0;

  const rows = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return records
      .map((s, j) => ({ s, j }))
      .filter(({ s }) => (!type || s.type === type) && (!origin || originKind(s) === origin))
      .filter(({ s }) => !needle || s.owner.toLowerCase().includes(needle) || s.data.some((d) => d.toLowerCase().includes(needle)))
      .sort((a, b) => {
        const ao = a.s.owner === "@" ? "" : a.s.owner.toLowerCase();
        const bo = b.s.owner === "@" ? "" : b.s.owner.toLowerCase();
        return ao < bo ? -1 : ao > bo ? 1 : typeOrder(a.s.type) - typeOrder(b.s.type);
      });
  }, [records, type, origin, q]);

  if (!fields.data) {
    const why =
      zone.type === "redirect"
        ? "This redirect zone is copied from its primaries, so it holds no records of its own here."
        : zone.type === "forward"
          ? "Queries for names in a forward zone go to its forwarders; it holds no records."
          : zone.type === "static-stub"
            ? "A static-stub zone lists the zone's servers; it holds no records."
            : `A ${zone.type} zone is copied from its primaries; its records are the primary's.`;
    return (
      <Card>
        <Empty icon={<Settings2 className="size-6" />} title={`${ZONE_TYPE_TERMS[zone.type as keyof typeof ZONE_TYPE_TERMS]?.label ?? zone.type} zones hold no records here`}>
          {why}
          <div className="mt-3">
            <Button variant="outline" size="sm" onClick={goSettings}>
              <Settings2 className="size-3.5" /> Settings
            </Button>
          </div>
        </Empty>
      </Card>
    );
  }

  const path = (s: RRSet) => {
    const sj = savedSetIndex(savedZone, s);
    return sj >= 0 && si >= 0 ? `zones[${si}].records[${sj}]` : undefined;
  };
  const types = [...new Set(records.map((s) => s.type))].sort((a, b) => typeOrder(a) - typeOrder(b));
  const zoneLevel = si >= 0 ? problemsAt(problems, `zones[${si}].records`, true) : [];
  const ttl = (s: RRSet) =>
    s.ttl !== undefined ? (
      <Tip content={humanDuration(s.ttl)}>
        <span className="mono cursor-help tabular-nums">{s.ttl}</span>
      </Tip>
    ) : (
      <span className="text-fg-subtle">
        <Explained term={{ label: "zone default", help: `${MISC_TERMS.ttl.help} The zone's default is ${zone.default_ttl || DEFAULT_TTL} seconds.` }} raw="zone default" badge={false} />
      </span>
    );
  const current = ask ? records[ask.j] : undefined;

  return (
    <div className="space-y-4">
      {zoneLevel.map((p, i) => (
        <p key={i} className="flex items-center gap-1.5 text-[13px] text-warn">
          <TriangleAlert className="size-3.5" /> {p.message}
        </p>
      ))}
      <Card>
        <CardHeader
          title="Record sets"
          description={`${records.length + (zone.soa ? 1 : 0)} sets. A set is every record of one type at one name; names inside the zone show relative to it ("@" is ${zone.name === "." ? "the root" : zone.name}).`}
          actions={
            <Button variant="primary" size="sm" disabled={!writable} onClick={() => setEdit({})}>
              <Plus className="size-3.5" /> Add record set
            </Button>
          }
        />
        <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
          <div className="relative w-64 max-w-full">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-subtle" />
            <Input className="h-7.5 pl-8 text-[12.5px]" value={q} placeholder="Search names and data" aria-label="Search" onChange={(e) => setQ(e.target.value)} />
          </div>
          <Select className="h-7.5 text-[12.5px]" value={type} aria-label="Type" onChange={(e) => setType(e.target.value)}>
            <option value="">All types</option>
            {types.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </Select>
          <Select className="h-7.5 text-[12.5px]" value={origin} aria-label="Origin" onChange={(e) => setOrigin(e.target.value)}>
            <option value="">All origins</option>
            {ORIGIN_KINDS.map((k) => (
              <option key={k} value={k}>
                {ORIGIN_TERMS[k].label}
              </option>
            ))}
          </Select>
          {(type || origin || q) && (
            <span className="text-[12px] text-fg-muted">
              {rows.length} of {records.length}
            </span>
          )}
        </div>
        <Table>
          <thead>
            <tr>
              <Th>Owner</Th>
              <Th>Type</Th>
              <Th>TTL</Th>
              <Th>Data</Th>
              <Th>Origin</Th>
              {hasViews && <Th>Scope</Th>}
              <Th className="w-0" />
            </tr>
          </thead>
          <tbody>
            {zone.soa && !type && !origin && !q && (
              <tr>
                <Td className="mono">
                  <Explained term={MISC_TERMS.apex} raw="@" badge={false} />
                </Td>
                <Td>
                  <RecordTypeBadge type="SOA" />
                </Td>
                <Td>{ttl({ owner: "@", type: "SOA", data: [] })}</Td>
                <Td className="text-[12.5px]">
                  <span className="mono">
                    {shortName(zone.soa.mname, zone.name)} {shortName(zone.soa.rname, zone.name)}
                  </span>
                  <p className="text-[11.5px] text-fg-subtle">
                    {(["refresh", "retry", "expire", "minimum"] as const).map((k) => `${SOA_TERMS[k].label.toLowerCase()} ${humanDuration(zone.soa![k])}`).join(" · ")}
                  </p>
                </Td>
                <Td className="text-[12px] text-fg-muted">zone settings</Td>
                {hasViews && <Td />}
                <Td>
                  <Button variant="ghost" size="sm" onClick={goSettings} title="The SOA is edited in Settings">
                    <Settings2 className="size-3.5" /> Settings
                  </Button>
                </Td>
              </tr>
            )}
            {rows.map(({ s, j }) => {
              const p = path(s);
              const ps = p ? problemsAt(problems, p) : [];
              const locked = isLocked(s);
              const editable = isEditableType(s.type);
              return (
                <tr key={j} className={locked ? "bg-surface-2/40" : undefined}>
                  <Td className="mono text-[12.5px]">
                    <span className="inline-flex items-center gap-1.5">
                      {s.owner === "@" ? <Explained term={MISC_TERMS.apex} raw="@" badge={false} /> : s.owner}
                      {ps.length > 0 && (
                        <Tip content={[...new Set(ps.map((x) => x.message))].join(" ")}>
                          <TriangleAlert className={ps.some((x) => x.severity === "error") ? "size-3.5 text-err" : "size-3.5 text-warn"} aria-label="Problems" />
                        </Tip>
                      )}
                    </span>
                  </Td>
                  <Td>
                    <RecordTypeBadge type={s.type} />
                  </Td>
                  <Td className="text-[12.5px]">{ttl(s)}</Td>
                  <Td className="max-w-[28rem] text-[12.5px]">
                    {s.data.map((d, k) => {
                      const short = displayRData(s.type, d, zone.name);
                      return short === d ? (
                        <div key={k} className="mono break-all">
                          {d}
                        </div>
                      ) : (
                        <Tip key={k} content={<span className="mono break-all">{d}</span>}>
                          <div className="mono cursor-help break-all">{short}</div>
                        </Tip>
                      );
                    })}
                  </Td>
                  <Td className="text-[12px]">
                    <OriginBadge set={s} />
                    {(s.origin?.source || s.origin?.rule) && (
                      <p className="mt-0.5 text-fg-subtle">{[s.origin?.source && `from ${s.origin.source}`, s.origin?.rule && `rule ${s.origin.rule}`].filter(Boolean).join(" · ")}</p>
                    )}
                    {s.origin?.reason && <p className="mt-0.5 max-w-64 text-fg-muted">{s.origin.reason}</p>}
                  </Td>
                  {hasViews && (
                    <Td>
                      <ScopeBadge set={s} plan={plan} />
                    </Td>
                  )}
                  <Td className="whitespace-nowrap">
                    <span className="flex items-center justify-end gap-0.5">
                      {locked || !editable || !writable ? (
                        <Button variant="ghost" size="sm" aria-label="View" title="View the set" onClick={() => setEdit({ index: j, saved: p ? savedZone?.records?.[savedSetIndex(savedZone, s)] : undefined, savedPath: p })}>
                          <Eye className="size-3.5" />
                        </Button>
                      ) : (
                        <Button variant="ghost" size="sm" aria-label="Edit" title="Edit the set" onClick={() => setEdit({ index: j, saved: p ? savedZone?.records?.[savedSetIndex(savedZone, s)] : undefined, savedPath: p })}>
                          <Pencil className="size-3.5" />
                        </Button>
                      )}
                      {locked && (
                        <Button variant="ghost" size="sm" disabled={!writable} title="Override: pin the set to edit it; sync stops changing it" onClick={() => setAsk({ kind: "override", j })}>
                          <Pin className="size-3.5" /> Override
                        </Button>
                      )}
                      {s.pinned && originKind(s) !== "admin" && (
                        <Button variant="ghost" size="sm" disabled={!writable} title="Hand the set back to sync" onClick={() => setAsk({ kind: "unpin", j })}>
                          <PinOff className="size-3.5" /> Unpin
                        </Button>
                      )}
                      {!locked && (
                        <Button variant="ghost" size="sm" aria-label="Delete" title="Delete the set" disabled={!writable} onClick={() => setAsk({ kind: "delete", j })}>
                          <Trash2 className="size-3.5" />
                        </Button>
                      )}
                    </span>
                  </Td>
                </tr>
              );
            })}
            {!rows.length && (
              <tr>
                <Td colSpan={hasViews ? 7 : 6}>
                  <Empty title={records.length ? "No set matches the filter" : "No record sets yet"}>
                    {records.length ? "Clear the search or pick another type or origin." : "Add the zone's records: name servers (NS) with their addresses, then hosts, mail, services."}
                  </Empty>
                </Td>
              </tr>
            )}
          </tbody>
        </Table>
        <p className="border-t border-line px-4 py-2 text-[12px] text-fg-muted">
          The SOA is edited in Settings; DNSKEY records come from signing (DNSSEC tab), not typed in. Generated and imported sets are kept up to date by sync; Override pins one to edit it.
        </p>
      </Card>

      {edit && (
        <RecordSetDialog
          target={edit}
          zone={zone}
          plan={plan}
          problems={problems}
          writable={writable}
          onClose={() => setEdit(undefined)}
          onOverride={() => edit.index !== undefined && setAsk({ kind: "override", j: edit.index })}
          onSave={(rr) => {
            setZone((z) => {
              z.records ??= [];
              if (edit.index === undefined) z.records.push(rr);
              else z.records[edit.index] = rr;
            });
            setEdit(undefined);
          }}
        />
      )}
      <Confirm
        open={!!ask && !!current}
        onOpenChange={(v) => !v && setAsk(undefined)}
        title={
          ask?.kind === "override"
            ? `Override the ${current?.type} set of ${current?.owner}?`
            : ask?.kind === "unpin"
              ? `Hand the ${current?.type} set of ${current?.owner} back to sync?`
              : `Delete the ${current?.type} set of ${current?.owner}?`
        }
        confirmLabel={ask?.kind === "override" ? "Override" : ask?.kind === "unpin" ? "Unpin" : "Delete"}
        danger={ask?.kind === "delete"}
        onConfirm={() => {
          const a = ask!;
          setZone((z) => {
            const rs = z.records ?? [];
            if (a.kind === "override") rs[a.j] = pinSet(rs[a.j]);
            else if (a.kind === "unpin") rs[a.j] = unpinSet(rs[a.j]);
            else rs.splice(a.j, 1);
          });
          if (a.kind === "delete") setEdit(undefined);
          setAsk(undefined);
        }}
      >
        {ask?.kind === "override" && current && (
          <>
            The set is {ORIGIN_TERMS[originKind(current)].label.toLowerCase()}
            {current.origin?.source ? ` from ${current.origin.source}` : ""}. Overriding pins it: you can edit it, and sync never changes or removes it again
            until you unpin it. Its origin stays to say where it came from.
          </>
        )}
        {ask?.kind === "unpin" && <>Sync takes the set back: at its next run it replaces the set with what it generates or imports, and your edits to it are lost.</>}
        {ask?.kind === "delete" && current && (
          <>
            Its {current.data.length === 1 ? "record is" : `${current.data.length} records are`} removed from the working copy.
            {originKind(current) !== "admin" ? " Sync may add it again unless the source stops producing it." : ""}
          </>
        )}
      </Confirm>
    </div>
  );
}
