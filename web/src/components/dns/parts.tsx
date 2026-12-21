// Small parts the DNS pages share: Segmented tab labels, explained words
// (a badge whose tooltip says what it means), list boxes for address match
// lists and name lists, and the remote-server table (primaries, forwarders,
// notify targets) with an optional TSIG key per server.
import { useState, type ReactNode } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Badge, Button, Input, Select, Textarea, Tip } from "@/components/ui";
import { cn } from "@/lib/utils";
import { listText, parseList } from "@/lib/listfield";
import { aclElementHelp, type Term } from "@/lib/dnsterms";
import type { Remote } from "@/lib/dnsplan";

export function TabLabel({ icon, text }: { icon: ReactNode; text: string }) {
  return (
    <span className="inline-flex items-center gap-1.5 [&>svg]:size-3.5">
      {icon}
      {text}
    </span>
  );
}

type Tone = "neutral" | "ok" | "warn" | "err" | "info" | "accent" | "violet";

/** Explained is a word whose tooltip explains it (from an explain
 * database); without a term it shows the raw word. */
export function Explained({
  term,
  raw,
  tone = "neutral",
  badge = true,
  className,
}: {
  term?: Term;
  raw: string;
  tone?: Tone;
  badge?: boolean;
  className?: string;
}) {
  const label = term?.label ?? raw;
  const inner = badge ? (
    <Badge tone={tone} className={className}>
      {label}
    </Badge>
  ) : (
    <span className={cn("cursor-help underline decoration-dotted underline-offset-2", className)}>{label}</span>
  );
  if (!term) return inner;
  return (
    <Tip content={term.help}>
      <span className="inline-flex">{inner}</span>
    </Tip>
  );
}

/** FieldError shows a field's problems (the saved draft's or the form's). */
export function FieldError({ text, className }: { text?: string; className?: string }) {
  if (!text) return null;
  return <p className={cn("text-xs text-err", className)}>{text}</p>;
}

/** ListBox edits a list of strings, one per line (or comma). */
export function ListBox({
  value,
  onChange,
  placeholder,
  rows = 3,
  disabled,
  className,
  invalid,
}: {
  value: readonly string[] | undefined;
  onChange: (v: string[]) => void;
  placeholder?: string;
  rows?: number;
  disabled?: boolean;
  className?: string;
  invalid?: boolean;
}) {
  const list = value ?? [];
  const [typed, setTyped] = useState(list.join("\n"));
  return (
    <Textarea
      className={cn("mono min-h-0 text-[12.5px]", invalid && "border-err", className)}
      rows={rows}
      value={listText(typed, list)}
      placeholder={placeholder}
      disabled={disabled}
      onChange={(e) => {
        setTyped(e.target.value);
        onChange(parseList(e.target.value));
      }}
    />
  );
}

/** AddressList edits an address match list and explains each element
 * under the box. */
export function AddressList({
  value,
  onChange,
  placeholder = "192.0.2.0/24\nlocalnets\n!198.51.100.7\nkey xfr",
  disabled,
  invalid,
}: {
  value: readonly string[] | undefined;
  onChange: (v: string[]) => void;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
}) {
  const list = value ?? [];
  return (
    <div className="space-y-1">
      <ListBox value={list} onChange={onChange} placeholder={placeholder} disabled={disabled} invalid={invalid} />
      {list.length > 0 && (
        <ul className="space-y-0.5 text-[11.5px] text-fg-subtle">
          {list.map((el, i) => (
            <li key={i}>
              <span className="mono text-fg-muted">{el}</span>: {aclElementHelp(el)}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Remotes edits a list of servers: address, port (empty = 53) and, when
 * keys are given, the TSIG key that signs the exchange. */
export function Remotes({
  value,
  onChange,
  keys,
  disabled,
  addLabel = "Add server",
  problems,
}: {
  value: readonly Remote[] | undefined;
  onChange: (v: Remote[]) => void;
  /** TSIG key names; undefined = no key column (forwarders). */
  keys?: readonly string[];
  disabled?: boolean;
  addLabel?: string;
  /** A problem text per row index. */
  problems?: (i: number) => string;
}) {
  const list = value ?? [];
  const put = (i: number, r: Remote) => onChange(list.map((x, j) => (j === i ? r : x)));
  return (
    <div className="space-y-1.5">
      {list.map((r, i) => (
        <div key={i} className="space-y-0.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <Input
              className="mono w-56 text-[12.5px]"
              value={r.address}
              placeholder="192.0.2.53"
              aria-label="Address"
              disabled={disabled}
              onChange={(e) => put(i, { ...r, address: e.target.value.trim() })}
            />
            <Input
              className="mono w-20 text-[12.5px]"
              value={r.port ? String(r.port) : ""}
              placeholder="53"
              aria-label="Port"
              inputMode="numeric"
              disabled={disabled}
              onChange={(e) => {
                const n = Number(e.target.value);
                const { port: _p, ...rest } = r;
                void _p;
                put(i, e.target.value === "" || !Number.isFinite(n) ? rest : { ...r, port: n });
              }}
            />
            {keys && (
              <Select
                className="w-44 text-[12.5px]"
                value={r.key ?? ""}
                aria-label="TSIG key"
                disabled={disabled}
                onChange={(e) => {
                  const { key: _k, ...rest } = r;
                  void _k;
                  put(i, e.target.value ? { ...r, key: e.target.value } : rest);
                }}
              >
                <option value="">No TSIG key</option>
                {keys.map((k) => (
                  <option key={k} value={k}>
                    key {k}
                  </option>
                ))}
              </Select>
            )}
            <Button
              variant="ghost"
              size="sm"
              aria-label="Remove"
              disabled={disabled}
              onClick={() => onChange(list.filter((_, j) => j !== i))}
            >
              <Trash2 className="size-3.5" />
            </Button>
          </div>
          <FieldError text={problems?.(i)} />
        </div>
      ))}
      <Button variant="outline" size="sm" disabled={disabled} onClick={() => onChange([...list, { address: "" }])}>
        <Plus className="size-3.5" /> {addLabel}
      </Button>
    </div>
  );
}
