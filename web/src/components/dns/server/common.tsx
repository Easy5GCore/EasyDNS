// What the DNS server page's tabs share: their props, a card section, a
// choice among explained values (every value with its meaning), a legend
// of explained words, and a name box that commits on Enter or leaving it
// (renames carry their references along, so half-typed names must not).
import { useEffect, useState, type ReactNode } from "react";
import { Card, CardHeader, Input } from "@/components/ui";
import { cn } from "@/lib/utils";
import type { Plan, PlanProblem } from "@/lib/dnsplan";
import type { Term } from "@/lib/dnsterms";

export interface TabProps {
  plan: Plan;
  /** Changes the working copy through a function on a copy of it. */
  set: (fn: (p: Plan) => void) => void;
  /** Read-only: the user lacks dns.write. */
  ro: boolean;
  /** The saved draft's problems. */
  problems: readonly PlanProblem[];
}

export function Section({
  title,
  description,
  actions,
  children,
  flush,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  /** No padding: the content lays out its own rows. */
  flush?: boolean;
}) {
  return (
    <Card>
      <CardHeader title={title} description={description} actions={actions} />
      <div className={cn(!flush && "space-y-4 p-4")}>{children}</div>
    </Card>
  );
}

/** ValueChoice picks one of a setting's values, each shown with what it
 * means. */
export function ValueChoice({
  name,
  value,
  terms,
  order,
  onChange,
  disabled,
}: {
  name: string;
  value: string;
  terms: Record<string, Term>;
  order: readonly string[];
  onChange: (v: string) => void;
  disabled?: boolean;
}) {
  return (
    <div role="radiogroup" aria-label={name} className="grid gap-1.5 sm:grid-cols-2 xl:grid-cols-3">
      {order.map((v) => {
        const t = terms[v];
        const on = value === v;
        return (
          <label
            key={v || "default"}
            className={cn(
              "flex gap-2 rounded-md border px-3 py-2",
              on ? "border-accent bg-accent-soft/40" : "border-line",
              disabled ? "cursor-not-allowed opacity-75" : "cursor-pointer hover:bg-surface-2",
            )}
          >
            <input
              type="radio"
              name={name}
              checked={on}
              disabled={disabled}
              onChange={() => onChange(v)}
              className="mt-0.5 accent-accent"
            />
            <span className="min-w-0">
              <span className="block text-[12.5px] font-medium text-fg">
                {t?.label ?? v}
                {v && t && t.label.toLowerCase() !== v && <span className="mono ml-1.5 text-[11px] text-fg-subtle">{v}</span>}
              </span>
              {t && <span className="block text-[11.5px] leading-snug text-fg-muted">{t.help}</span>}
            </span>
          </label>
        );
      })}
    </div>
  );
}

/** TermList explains a list of words (a legend). */
export function TermList({ terms, words, className }: { terms: Record<string, Term>; words: readonly string[]; className?: string }) {
  return (
    <dl className={cn("grid gap-x-3 gap-y-1 text-[12px] sm:grid-cols-[max-content_1fr]", className)}>
      {words.map((w) => (
        <div key={w} className="contents">
          <dt className="mono text-fg">{terms[w]?.label ?? w}</dt>
          <dd className="text-fg-muted">{terms[w]?.help}</dd>
        </div>
      ))}
    </dl>
  );
}

/** NameInput edits a name and commits it on Enter or blur; check says
 * what is wrong with a name ("" = fine), and a wrong one is not
 * committed. */
export function NameInput({
  value,
  onCommit,
  check,
  disabled,
  placeholder,
  label,
  className,
}: {
  value: string;
  onCommit: (v: string) => void;
  check: (v: string) => string;
  disabled?: boolean;
  placeholder?: string;
  label: string;
  className?: string;
}) {
  const [typed, setTyped] = useState(value);
  useEffect(() => setTyped(value), [value]);
  const problem = typed !== value ? check(typed) : "";
  const commit = () => {
    if (typed === value) return;
    if (check(typed)) return;
    onCommit(typed);
  };
  return (
    <div className="space-y-0.5">
      <Input
        value={typed}
        disabled={disabled}
        placeholder={placeholder}
        aria-label={label}
        aria-invalid={!!problem || undefined}
        onChange={(e) => setTyped(e.target.value.trim())}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === "Enter") commit();
          if (e.key === "Escape") setTyped(value);
        }}
        className={cn("mono text-[12.5px]", problem && "border-err", className)}
        spellCheck={false}
      />
      {problem && <p className="text-xs text-err">{problem} Not applied yet: fix it, or Esc to undo.</p>}
    </div>
  );
}

/** Label of a field with its explanation beside. */
export function FieldLabel({ text, help }: { text: string; help?: string }) {
  return (
    <div className="mb-1">
      <div className="text-xs font-medium text-fg-muted">{text}</div>
      {help && <div className="text-[11.5px] text-fg-subtle">{help}</div>}
    </div>
  );
}
