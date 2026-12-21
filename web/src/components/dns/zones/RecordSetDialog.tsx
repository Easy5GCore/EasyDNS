// Add or edit one record set (an owner and a type, with one or more
// records). Each record is edited through its type's fields; the set is
// checked as the server checks it before it goes into the working copy.
// Generated and imported sets open read-only until overridden (pinned).
import { useState } from "react";
import { Pin, Plus } from "lucide-react";
import { Button, Callout, Dialog, Input, Select } from "@/components/ui";
import { MISC_TERMS, ORIGIN_TERMS, RECORD_TYPE_TERMS } from "@/lib/dnsterms";
import { DEFAULT_TTL, absName, isLocked, originKind, problemText, problemsAt, type Plan, type PlanProblem, type RRSet, type Zone } from "@/lib/dnsplan";
import { EDITABLE_TYPES, hasSetProblems, isEditableType, ttlProblem, toRRSet, validateSet, type EditableType } from "@/lib/dnsrecords";
import { humanDuration } from "@/lib/dnszones";
import { FieldError } from "../parts";
import { FieldBox, OriginBadge, ViewPicker } from "./common";
import { RecordEditor, dataOf, draftOf, newDraft, type RecordDraft } from "./RecordEditor";

export interface SetTarget {
  /** Index of the set in the working copy's zone; undefined = a new set. */
  index?: number;
  /** The saved draft's set and its field path ("zones[2].records[5]"),
   * for the saved draft's problems. */
  saved?: RRSet;
  savedPath?: string;
}

export function RecordSetDialog({
  target,
  zone,
  plan,
  problems,
  writable,
  onClose,
  onSave,
  onOverride,
}: {
  target: SetTarget;
  zone: Zone;
  plan: Plan;
  problems: readonly PlanProblem[];
  writable: boolean;
  onClose: () => void;
  onSave: (rr: RRSet) => void;
  onOverride: () => void;
}) {
  const base = target.index !== undefined ? zone.records?.[target.index] : undefined;
  const locked = !!base && isLocked(base);
  const readOnly = !writable || locked || (!!base && !isEditableType(base.type));
  const [owner, setOwner] = useState(base?.owner ?? "");
  const [type, setType] = useState<string>(base?.type ?? "A");
  const [ttl, setTtl] = useState(base?.ttl !== undefined ? String(base.ttl) : "");
  const [scope, setScope] = useState(base?.scope === "host-local" ? "host-local" : "global");
  const [views, setViews] = useState<string[]>(base?.views ?? []);
  const [records, setRecords] = useState<RecordDraft[]>(() =>
    base ? base.data.map((d) => draftOf(base.type, d, zone.name)) : [newDraft("A")],
  );
  const [tried, setTried] = useState(false);

  const planViews = (plan.views ?? []).map((v) => v.name);
  const zoneViews = zone.views?.length ? zone.views : planViews;
  const data = records.map((r) => dataOf(type, r, zone.name));
  const input = { owner, type, ttl, data, scope, views };
  const others = (zone.records ?? []).filter((_, j) => j !== target.index);
  const sp = validateSet(input, others, planViews);

  // The saved draft's problems with this set, on the records they name.
  const at = target.savedPath;
  const saved = (f: string, exact = true) => (at ? problemText(problems, `${at}${f}`, exact) : "");
  const savedRecord = (k: number) => {
    if (!at || !target.saved) return "";
    const text = data[k];
    const j = target.saved.data.findIndex((d) => d === text);
    return j >= 0 ? problemText(problems, `${at}.data[${j}]`) : "";
  };
  const savedSet = at ? [saved(""), saved(".data"), saved(".origin", false), saved(".views", false)].filter(Boolean).join(" ") : "";
  const savedCount = at ? problemsAt(problems, at).length : 0;

  const changeType = (t: string) => {
    setType(t);
    if (isEditableType(t)) setRecords([newDraft(t)]);
  };
  const save = () => {
    setTried(true);
    if (hasSetProblems(sp)) return;
    onSave(toRRSet(input, base));
  };
  const editable = isEditableType(type);
  const k = originKind(base ?? { origin: undefined });
  const title = base ? `${locked ? "" : readOnly ? "" : "Edit "}${base.type} set of ${base.owner}` : "Add a record set";
  const typeTerm = RECORD_TYPE_TERMS[type];

  return (
    <Dialog
      open
      onOpenChange={(v) => !v && onClose()}
      wide
      title={title}
      description={
        readOnly
          ? undefined
          : "A set is every record of one type at one name. The change goes to the working copy: Save draft keeps it, Review & deploy makes it live."
      }
      footer={
        <>
          <Button onClick={onClose}>{readOnly ? "Close" : "Cancel"}</Button>
          {locked && writable && (
            <Button variant="primary" onClick={onOverride}>
              <Pin className="size-3.5" /> Override…
            </Button>
          )}
          {!readOnly && (
            <Button variant="primary" onClick={save} disabled={tried && hasSetProblems(sp)}>
              {base ? "Apply" : "Add set"}
            </Button>
          )}
        </>
      }
    >
      <fieldset disabled={readOnly} className="min-w-0 space-y-4">
        {base && k !== "admin" && (
          <Callout tone={locked ? "info" : "warn"} title={locked ? `${ORIGIN_TERMS[k].label}: sync keeps this set up to date` : "Pinned: an administrator's override"}>
            <div className="space-y-1 text-[13px]">
              <div className="flex flex-wrap items-center gap-1.5">
                <OriginBadge set={base} />
                {base.origin?.source && <span className="text-fg-muted">from {base.origin.source}</span>}
                {base.origin?.rule && <span className="text-fg-muted">· rule {base.origin.rule}</span>}
              </div>
              {base.origin?.reason && <p>{base.origin.reason}</p>}
              <p className="text-fg-muted">{locked ? "Override pins the set so you can edit it; sync then leaves it alone." : MISC_TERMS.pinned.help}</p>
            </div>
          </Callout>
        )}
        {base && !isEditableType(base.type) && (
          <Callout tone="info" title={`${base.type} records are not edited here`}>
            {base.type === "DNSKEY" ? "DNSKEY records come from signing (the zone's DNSSEC policy)." : "The SOA comes from the zone's settings."}
          </Callout>
        )}
        {savedCount > 0 && savedSet && (
          <Callout tone="warn" title="The saved draft has a problem with this set">
            {savedSet}
          </Callout>
        )}
        <div className="grid gap-3 sm:grid-cols-3">
          <FieldBox
            label="Owner"
            help={`The name the records belong to, relative to the zone: "www", "_sip._udp", "*.dev" for a wildcard, "@" (${MISC_TERMS.apex.help.toLowerCase()})`}
            error={tried || owner ? sp.owner || saved(".owner") : undefined}
            hint={owner.trim() && !sp.owner ? `= ${absName(owner.trim(), zone.name)}` : undefined}
          >
            <Input className="mono text-[12.5px]" value={owner} placeholder="www or @" aria-label="Owner" onChange={(e) => setOwner(e.target.value)} />
          </FieldBox>
          <FieldBox label="Type" error={sp.type || saved(".type")} hint={typeTerm?.help}>
            <Select className="text-[12.5px]" value={type} aria-label="Type" disabled={!!base} onChange={(e) => changeType(e.target.value)}>
              {EDITABLE_TYPES.map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
              {!isEditableType(type) && <option value={type}>{type}</option>}
            </Select>
          </FieldBox>
          <FieldBox
            label="TTL (seconds)"
            help={MISC_TERMS.ttl.help}
            error={ttlProblem(ttl) || saved(".ttl")}
            hint={ttl.trim() ? humanDuration(Number(ttl)) : `Zone default: ${zone.default_ttl || DEFAULT_TTL} (${humanDuration(zone.default_ttl || DEFAULT_TTL)})`}
          >
            <Input className="mono text-[12.5px]" value={ttl} inputMode="numeric" placeholder="zone default" aria-label="TTL" onChange={(e) => setTtl(e.target.value)} />
          </FieldBox>
        </div>
        {planViews.length > 0 && (
          <div className="grid gap-3 sm:grid-cols-3">
            <FieldBox label="Scope" help={`${MISC_TERMS.global.label}: ${MISC_TERMS.global.help} ${MISC_TERMS["host-local"].label}: ${MISC_TERMS["host-local"].help}`} error={sp.scope || saved(".scope")}>
              <Select className="text-[12.5px]" value={scope} aria-label="Scope" onChange={(e) => setScope(e.target.value)}>
                <option value="global">{MISC_TERMS.global.label}</option>
                <option value="host-local">{MISC_TERMS["host-local"].label}</option>
              </Select>
            </FieldBox>
            {scope === "host-local" && (
              <FieldBox label="Views serving the set" help="The zone's views that serve these records; the zone's other views don't." className="sm:col-span-2">
                <ViewPicker plan={plan} value={views} onChange={setViews} only={zoneViews} disabled={readOnly} />
              </FieldBox>
            )}
          </div>
        )}
        <div className="space-y-2">
          {editable ? (
            records.map((r, i) => (
              <RecordEditor
                key={i}
                index={i}
                type={type as EditableType}
                zone={zone.name}
                value={r}
                tried={tried}
                disabled={readOnly}
                problem={sp.records[i] || savedRecord(i)}
                onChange={(x) => setRecords(records.map((y, j) => (j === i ? x : y)))}
                onRemove={records.length > 1 ? () => setRecords(records.filter((_, j) => j !== i)) : undefined}
              />
            ))
          ) : (
            <ul className="mono space-y-1 rounded-md border border-line bg-surface-2/40 p-3 text-[12.5px] break-all">
              {data.map((d, i) => (
                <li key={i}>{d}</li>
              ))}
            </ul>
          )}
          <FieldError text={tried ? sp.data : undefined} />
          {editable && !readOnly && !(type === "CNAME" && records.length >= 1) && (
            <Button variant="outline" size="sm" onClick={() => setRecords([...records, newDraft(type as EditableType)])}>
              <Plus className="size-3.5" /> Add record
            </Button>
          )}
        </div>
        {data.some(Boolean) && (
          <div>
            <p className="mb-1 text-xs font-medium text-fg-muted">As the zone file writes it</p>
            <pre className="mono overflow-x-auto rounded-md border border-line bg-surface-2 px-3 py-2 text-[12px] leading-5 text-fg-muted">
              {data
                .filter(Boolean)
                .map((d) => `${absName(owner.trim() || "@", zone.name)} ${ttl.trim() || zone.default_ttl || DEFAULT_TTL} IN ${type} ${d}`)
                .join("\n")}
            </pre>
          </div>
        )}
      </fieldset>
    </Dialog>
  );
}
