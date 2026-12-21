// One record of a set, edited through its type's fields (MX preference and
// exchange, SRV priority, weight, port and target, ...) or as zone file
// text. Every field and every value offered is explained; names may be
// typed relative to the zone and are shown qualified.
import { useId } from "react";
import { Plus, Rows3, TextCursorInput, Trash2 } from "lucide-react";
import { Button, Input, Select, Textarea, Tip } from "@/components/ui";
import { cn } from "@/lib/utils";
import { qualify } from "@/lib/dnsplan";
import {
  RECORD_FIELDS,
  byteLength,
  emptyFields,
  flist,
  formatRData,
  isEditableType,
  naptrServiceHelp,
  parseRData,
  splitText,
  validateFields,
  type EditableType,
  type Fields,
  type RecordField,
} from "@/lib/dnsrecords";
import { FieldError } from "../parts";
import { FieldBox } from "./common";

/** A record as the dialog holds it: its fields, or zone file text. */
export interface RecordDraft {
  mode: "fields" | "text";
  fields: Fields;
  text: string;
}

/** draftOf reads canonical rdata for editing (text when it doesn't read
 * as fields). */
export function draftOf(type: string, data: string, zone: string): RecordDraft {
  const f = isEditableType(type) ? parseRData(type, data, zone) : null;
  if (f) return { mode: "fields", fields: f, text: data };
  return { mode: "text", fields: isEditableType(type) ? emptyFields(type) : {}, text: data };
}

export function newDraft(type: EditableType): RecordDraft {
  return { mode: "fields", fields: emptyFields(type), text: "" };
}

/** dataOf is a record's canonical rdata. */
export function dataOf(type: string, r: RecordDraft, zone: string): string {
  if (r.mode === "text" || !isEditableType(type)) return r.text.trim();
  return formatRData(type, r.fields, zone);
}

/** blank: nothing typed yet (its problems wait for an attempt to save). */
function blank(v: string | string[]): boolean {
  return Array.isArray(v) ? v.every((x) => x === "") : v.trim() === "";
}

export function RecordEditor({
  type,
  zone,
  value,
  onChange,
  problem,
  tried,
  disabled,
  onRemove,
  index,
}: {
  type: EditableType;
  zone: string;
  value: RecordDraft;
  onChange: (r: RecordDraft) => void;
  /** The record's problem from the set's checks or the saved draft. */
  problem?: string;
  /** Show the problems of fields not typed in yet. */
  tried: boolean;
  disabled?: boolean;
  onRemove?: () => void;
  index: number;
}) {
  const fieldProblems = value.mode === "fields" ? validateFields(type, value.fields, zone) : {};
  const toText = () => onChange({ ...value, mode: "text", text: formatRData(type, value.fields, zone) });
  const parsed = value.mode === "text" ? parseRData(type, value.text.trim(), zone) : null;
  const toFields = () => parsed && onChange({ ...value, mode: "fields", fields: parsed });
  return (
    <div className="rounded-md border border-line bg-surface-2/40 p-3">
      <div className="mb-2 flex items-center gap-2">
        <span className="text-[12px] font-medium text-fg-muted">Record {index + 1}</span>
        <span className="ml-auto flex items-center gap-1">
          {value.mode === "fields" ? (
            <Tip content="Type the record as a zone file line's data (names fully qualified, with the trailing dot).">
              <Button variant="ghost" size="sm" disabled={disabled} onClick={toText}>
                <TextCursorInput className="size-3.5" /> Edit as text
              </Button>
            </Tip>
          ) : (
            <Tip content={parsed ? "Edit the record through its fields." : "The text doesn't read as this type's fields yet."}>
              <span>
                <Button variant="ghost" size="sm" disabled={disabled || !parsed} onClick={toFields}>
                  <Rows3 className="size-3.5" /> Edit fields
                </Button>
              </span>
            </Tip>
          )}
          {onRemove && (
            <Button variant="ghost" size="sm" aria-label={`Remove record ${index + 1}`} disabled={disabled} onClick={onRemove}>
              <Trash2 className="size-3.5" />
            </Button>
          )}
        </span>
      </div>
      {value.mode === "text" ? (
        <FieldBox
          label="Record data"
          help="The record's data as a zone file writes it after the type: names fully qualified with the trailing dot, strings in double quotes."
        >
          <Input
            className="mono text-[12.5px]"
            value={value.text}
            disabled={disabled}
            aria-invalid={!!problem || undefined}
            onChange={(e) => onChange({ ...value, text: e.target.value })}
          />
        </FieldBox>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {RECORD_FIELDS[type].map((fd) => (
            <FieldInput
              key={fd.key}
              fd={fd}
              zone={zone}
              value={value.fields[fd.key] ?? (fd.kind === "strings" ? [""] : "")}
              onChange={(v) => onChange({ ...value, fields: { ...value.fields, [fd.key]: v } })}
              error={tried || !blank(value.fields[fd.key] ?? "") ? fieldProblems[fd.key] : undefined}
              disabled={disabled}
            />
          ))}
        </div>
      )}
      {problem && (value.mode === "text" || !Object.keys(fieldProblems).length) && (tried || value.mode === "text" || !blank(Object.values(value.fields).flat())) && (
        <FieldError text={problem} className="mt-2" />
      )}
    </div>
  );
}

function FieldInput({
  fd,
  zone,
  value,
  onChange,
  error,
  disabled,
}: {
  fd: RecordField;
  zone: string;
  value: string | string[];
  onChange: (v: string | string[]) => void;
  error?: string;
  disabled?: boolean;
}) {
  const listId = useId();
  const v = typeof value === "string" ? value : "";
  const span = fd.wide ? "sm:col-span-2 lg:col-span-4" : fd.kind === "target" || fd.kind === "name" ? "sm:col-span-2" : "";
  if (fd.kind === "strings") {
    return (
      <FieldBox label={fd.label} help={fd.help} error={error} className={span}>
        <Strings value={flist({ v: value }, "v")} onChange={onChange} disabled={disabled} />
      </FieldBox>
    );
  }
  if (fd.kind === "choice") {
    const choices = fd.choices ?? [];
    const exact = choices.some((c) => c.value === v);
    // NAPTR flags and CAA tags compare without case ("a" is "A").
    const known = choices.find((c) => c.value === v) ?? choices.find((c) => c.value.toLowerCase() === v.toLowerCase());
    return (
      <FieldBox label={fd.label} help={fd.help} error={error} hint={known?.help ?? (v ? "A value EasyDNS has no description of." : undefined)} className={span}>
        <Select className="text-[12.5px]" value={v} disabled={disabled} aria-label={fd.label} onChange={(e) => onChange(e.target.value)}>
          {choices.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
          {!exact && <option value={v}>{known ? `${known.label} (written "${v}")` : `${v} (other)`}</option>}
        </Select>
      </FieldBox>
    );
  }
  let hint: string | undefined;
  if ((fd.kind === "name" || fd.kind === "target") && v.trim() && v.trim() !== "." && !v.trim().endsWith(".")) {
    hint = `= ${qualify(v, zone)}`;
  } else if (fd.kind === "target" && v.trim() === ".") {
    hint = '"." = none';
  } else if (fd.suggestions && fd.key === "service") {
    hint = naptrServiceHelp(v) || "A service EasyDNS has no description of.";
  } else if (fd.kind === "string" && byteLength(v) > 200) {
    hint = `${byteLength(v)} of 255 bytes`;
  } else if (fd.kind === "hex" && v.replace(/\s+/g, "")) {
    hint = `${Math.floor(v.replace(/\s+/g, "").length / 2)} bytes`;
  }
  return (
    <FieldBox label={fd.label} help={fd.help} error={error} hint={hint} className={span}>
      <Input
        className={cn("text-[12.5px]", fd.kind !== "string" && "mono", fd.key === "regexp" && "mono")}
        value={v}
        placeholder={fd.placeholder}
        inputMode={fd.kind === "number" ? "numeric" : undefined}
        list={fd.suggestions ? listId : undefined}
        disabled={disabled}
        aria-label={fd.label}
        aria-invalid={!!error || undefined}
        onChange={(e) => onChange(e.target.value)}
      />
      {fd.suggestions && (
        <datalist id={listId}>
          {fd.suggestions.map((s) => (
            <option key={s.value} value={s.value}>
              {s.help}
            </option>
          ))}
        </datalist>
      )}
    </FieldBox>
  );
}

/** Strings edits TXT text: one or more strings, each shown with its size;
 * text over 255 bytes is split when saved. */
function Strings({ value, onChange, disabled }: { value: string[]; onChange: (v: string[]) => void; disabled?: boolean }) {
  const list = value.length ? value : [""];
  return (
    <div className="space-y-1.5">
      {list.map((s, i) => {
        const n = byteLength(s);
        const parts = splitText(s).length;
        return (
          <div key={i} className="flex items-start gap-1.5">
            <div className="min-w-0 flex-1">
              <Textarea
                className="mono min-h-0 text-[12.5px]"
                rows={s.length > 90 ? 3 : 1}
                value={s}
                disabled={disabled}
                aria-label={`String ${i + 1}`}
                placeholder="v=spf1 mx -all"
                onChange={(e) => onChange(list.map((x, j) => (j === i ? e.target.value : x)))}
              />
              <span className="text-[11.5px] text-fg-subtle tabular-nums">
                {n} bytes{parts > 1 ? `: saved as ${parts} strings of up to 255 bytes` : ""}
              </span>
            </div>
            {list.length > 1 && (
              <Button variant="ghost" size="sm" aria-label={`Remove string ${i + 1}`} disabled={disabled} onClick={() => onChange(list.filter((_, j) => j !== i))}>
                <Trash2 className="size-3.5" />
              </Button>
            )}
          </div>
        );
      })}
      <Button variant="outline" size="sm" disabled={disabled} onClick={() => onChange([...list, ""])}>
        <Plus className="size-3.5" /> Add string
      </Button>
    </div>
  );
}
