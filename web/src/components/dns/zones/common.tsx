// Small parts of the Zones pages: explained badges for zone types, record
// types, origins and scopes; a labelled field with a help tooltip; inputs
// that keep what is being typed while the draft holds the parsed value
// (names qualified with the zone, numbers); and the view picker.
import { useState, type InputHTMLAttributes, type ReactNode } from "react";
import { CircleHelp } from "lucide-react";
import { Badge, Input, Label, Tip } from "@/components/ui";
import { cn } from "@/lib/utils";
import { MISC_TERMS, ORIGIN_TERMS, RECORD_TYPE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { MAX_TTL, originKind, type Plan, type RRSet } from "@/lib/dnsplan";
import { humanDuration, viewHelp } from "@/lib/dnszones";
import { Explained, FieldError } from "../parts";

type Tone = "neutral" | "ok" | "warn" | "err" | "info" | "accent" | "violet";

const zoneTone: Record<string, Tone> = { primary: "accent", secondary: "info", forward: "violet" };

export function ZoneTypeBadge({ type }: { type: string }) {
  return <Explained term={ZONE_TYPE_TERMS[type as keyof typeof ZONE_TYPE_TERMS]} raw={type} tone={zoneTone[type] ?? "neutral"} />;
}

export function RecordTypeBadge({ type }: { type: string }) {
  return <Explained term={RECORD_TYPE_TERMS[type]} raw={type} tone="accent" className="mono" />;
}

const originTone: Record<string, Tone> = { admin: "neutral", generated: "violet", imported: "info" };

/** OriginBadge: where a set comes from, pinned when overridden. */
export function OriginBadge({ set }: { set: Pick<RRSet, "origin" | "pinned"> }) {
  const k = originKind(set);
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      <Explained term={ORIGIN_TERMS[k]} raw={k} tone={originTone[k]} />
      {set.pinned && <Explained term={MISC_TERMS.pinned} raw="pinned" tone="warn" />}
    </span>
  );
}

/** ScopeBadge: global, or host-local with its views. */
export function ScopeBadge({ set, plan }: { set: Pick<RRSet, "scope" | "views">; plan?: Plan }) {
  if (set.scope !== "host-local") return <Explained term={MISC_TERMS.global} raw="global" />;
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      <Explained term={MISC_TERMS["host-local"]} raw="host-local" tone="info" />
      {(set.views ?? []).map((v) => (
        <ViewName key={v} name={v} plan={plan} />
      ))}
    </span>
  );
}

export function ViewName({ name, plan }: { name: string; plan?: Plan }) {
  return (
    <Tip content={viewHelp(plan, name)}>
      <span className="mono cursor-help text-[12px] text-fg-muted underline decoration-dotted underline-offset-2">{name}</span>
    </Tip>
  );
}

/** HelpTip is the "?" beside a label. */
export function HelpTip({ text }: { text: ReactNode }) {
  return (
    <Tip content={text}>
      <span className="inline-flex cursor-help text-fg-subtle hover:text-fg-muted" aria-label="Help">
        <CircleHelp className="size-3.5" aria-hidden />
      </span>
    </Tip>
  );
}

/** FieldBox: a label with its help, the control, then the field's problem
 * or a hint. */
export function FieldBox({
  label,
  help,
  hint,
  error,
  className,
  children,
}: {
  label: string;
  help?: ReactNode;
  hint?: ReactNode;
  error?: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={cn("flex min-w-0 flex-col gap-1", className)}>
      <span className="flex items-center gap-1">
        <Label className="mb-0">{label}</Label>
        {help && <HelpTip text={help} />}
      </span>
      {children}
      {error ? <FieldError text={error} /> : hint ? <div className="text-[11.5px] text-fg-subtle">{hint}</div> : null}
    </div>
  );
}

/** TypedInput edits a value through text: what is typed stays as typed
 * while it still reads as the value (the draft holds the parsed form, such
 * as a name qualified with the zone). */
export function TypedInput({
  value,
  toValue,
  fromValue,
  onChange,
  className,
  invalid,
  ...rest
}: {
  value: string;
  toValue: (typed: string) => string;
  fromValue: (value: string) => string;
  onChange: (value: string) => void;
  className?: string;
  invalid?: boolean;
} & Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange">) {
  const [typed, setTyped] = useState(() => fromValue(value));
  const shown = toValue(typed) === value ? typed : fromValue(value);
  return (
    <Input
      {...rest}
      className={cn("mono text-[12.5px]", className)}
      aria-invalid={invalid || undefined}
      value={shown}
      onChange={(e) => {
        setTyped(e.target.value);
        onChange(toValue(e.target.value));
      }}
    />
  );
}

/** SecondsInput edits a duration in seconds: empty is undefined when
 * optional; a number out of range stays typed and is reported, the draft
 * keeps its last good value. */
export function SecondsInput({
  value,
  onChange,
  min = 0,
  max = MAX_TTL,
  optional,
  placeholder,
  error,
  disabled,
  label,
}: {
  value: number | undefined;
  onChange: (v: number | undefined) => void;
  min?: number;
  max?: number;
  optional?: boolean;
  placeholder?: string;
  error?: string;
  disabled?: boolean;
  label: string;
}) {
  const text = value === undefined ? "" : String(value);
  const [typed, setTyped] = useState(text);
  // The value this input last left in the draft: while the draft still
  // holds it, what is typed stays (even when it doesn't read as a number);
  // a value changed elsewhere (Discard) replaces it.
  const [left, setLeft] = useState(value);
  const shown = value === left ? typed : text;
  const t = shown.trim();
  const bad = t !== "" && (!/^\d+$/.test(t) || Number(t) < min || Number(t) > max);
  const missing = t === "" && !optional;
  const local = bad ? `A number of seconds from ${min} to ${max}.` : missing ? "Needed." : "";
  return (
    <div className="flex flex-col gap-1">
      <Input
        className="mono text-[12.5px]"
        inputMode="numeric"
        aria-label={label}
        aria-invalid={!!(local || error) || undefined}
        value={shown}
        placeholder={placeholder}
        disabled={disabled}
        onChange={(e) => {
          const v = e.target.value;
          setTyped(v);
          const s = v.trim();
          let next = value;
          if (s === "" && optional) next = undefined;
          else if (/^\d+$/.test(s) && Number(s) >= min && Number(s) <= max) next = Number(s);
          setLeft(next);
          if (next !== value) onChange(next);
        }}
      />
      {local || error ? (
        <FieldError text={local || error} />
      ) : t !== "" ? (
        <span className="text-[11.5px] text-fg-subtle">{humanDuration(Number(t))}</span>
      ) : null}
    </div>
  );
}

/** ViewPicker picks views of the plan, each explained by whom it serves. */
export function ViewPicker({
  plan,
  value,
  onChange,
  only,
  disabled,
}: {
  plan?: Plan;
  value: readonly string[] | undefined;
  onChange: (v: string[]) => void;
  /** Offer only these views (a host-local set: the zone's views). */
  only?: readonly string[];
  disabled?: boolean;
}) {
  const all = (plan?.views ?? []).map((v) => v.name).filter((v) => !only || only.includes(v));
  const sel = value ?? [];
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1.5">
      {all.map((v) => (
        <label key={v} className="inline-flex items-center gap-1.5 text-[13px]">
          <input
            type="checkbox"
            className="accent-[var(--color-accent)]"
            checked={sel.includes(v)}
            disabled={disabled}
            onChange={(e) => onChange(e.target.checked ? all.filter((x) => x === v || sel.includes(x)) : sel.filter((x) => x !== v))}
          />
          <ViewName name={v} plan={plan} />
        </label>
      ))}
      {!all.length && <span className="text-[12.5px] text-fg-subtle">No views to pick.</span>}
    </div>
  );
}

/** A count badge. */
export function Count({ n }: { n: number }) {
  return <Badge className="tabular-nums">{n}</Badge>;
}
