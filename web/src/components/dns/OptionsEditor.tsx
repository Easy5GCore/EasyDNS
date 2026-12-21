// The catalog-driven BIND options editor: every option of a block (the
// options block, a view, a zone, the top-level statements) from the BIND
// settings catalog, set or unset, in the settings list's grammar (a switch
// that sets or unsets, the name with its help, the value, the default).
// Options the plan's structured fields own say where they are set; secret
// ones are never kept. The model is lib/dnsoptions.ts.
import { useMemo, useState, type ReactNode } from "react";
import { Link, useLocation } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { BookOpen, ChevronRight, ExternalLink, Info, Lock, Search } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { cn } from "@/lib/utils";
import { Badge, Callout, ErrorBox, Input, Select, Spinner, Switch, Tip } from "@/components/ui";
import { problemText, type PlanOption, type PlanProblem } from "@/lib/dnsplan";
import {
  OPTION_TERMS,
  SCOPE_WORDS,
  addOption,
  catalogIndex,
  controlOf,
  defaultText,
  filterRows,
  groupRows,
  isDefault,
  optionRows,
  ownedText,
  placeholderOf,
  removeAt,
  setValue,
  valueProblem,
  zoneTypeNote,
  type CatalogEntry,
  type OptionRow,
  type OptionScope,
  type OwnedPlace,
  type RowFilter,
} from "@/lib/dnsoptions";
import { Explained } from "./parts";

export type { OptionScope };

export interface OptionsEditorProps {
  /** Which BIND block the options belong to (catalog scope). */
  scope: OptionScope;
  /** The plan's Extra options of that block (server.extra, views[i].extra,
   * zones[i].extra, server.statements). */
  value: readonly PlanOption[] | undefined;
  onChange: (v: PlanOption[]) => void;
  /** Field path of the list in the plan, e.g. "zones[2].extra", for the
   * saved draft's problems. */
  path: string;
  problems?: readonly PlanProblem[];
  disabled?: boolean;
  /** For zones: the zone type, to say which options apply. */
  zoneType?: string;
}

/** useBindCatalog is BIND's settings catalog (static per build; the same
 * cache entry as the dns component's settings view). */
export function useBindCatalog() {
  return useQuery({
    queryKey: ["catalog-docs", "bind", "dns"],
    queryFn: () => unwrap(api.GET("/config/catalog/{project}", { params: { path: { project: "bind" }, query: { component: "dns" } } })),
    staleTime: Infinity,
    gcTime: Infinity,
    retry: false,
  });
}

const rowGrid = "grid grid-cols-[34px_minmax(140px,min(300px,32%))_minmax(0,1fr)_auto] items-center gap-3 px-4 py-1.5";

function summary(desc?: string) {
  if (!desc) return "";
  const first = desc.split("\n")[0];
  const m = first.match(/^(.{20,220}?[.!?])(\s|$)/);
  const s = m ? m[1] : first;
  return s.length > 220 ? s.slice(0, 217) + "…" : s;
}

export function OptionsEditor({ scope, value, onChange, path, problems, disabled, zoneType }: OptionsEditorProps) {
  const cat = useBindCatalog();
  const ready = !!cat.data;
  const idx = useMemo(() => catalogIndex(cat.data?.entries ?? []), [cat.data]);
  const rows = useMemo(() => optionRows(scope, value, cat.data?.entries ?? [], idx), [scope, value, cat.data, idx]);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<RowFilter>("all");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [help, setHelp] = useState<Record<string, boolean>>({});

  const groups = useMemo(() => groupRows(filterRows(rows, q, filter)), [rows, q, filter]);
  const counts = useMemo(
    () => ({
      set: rows.filter((r) => r.kind === "set").length,
      unset: rows.filter((r) => r.kind !== "set").length,
      changed: rows.filter((r) => r.kind === "set" && !isDefault(r)).length,
    }),
    [rows],
  );
  const searching = !!q.trim() || filter !== "all";
  const listProblem = problemText(problems, path);

  if (cat.isLoading) {
    return (
      <div className="flex items-center gap-2 px-4 py-6 text-sm text-fg-muted">
        <Spinner /> Loading BIND's settings catalog…
      </div>
    );
  }

  const put = (v: PlanOption[]) => onChange(v);
  return (
    <div>
      {cat.error && (
        <div className="space-y-2 px-4 pt-3">
          <Callout tone="warn" title="BIND's settings catalog can't be read">
            The options set in the draft are listed and editable as BIND syntax; listing the others, with their defaults
            and help, needs the catalog (permission dns.read or config.read).
          </Callout>
          <ErrorBox error={cat.error} />
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-subtle" />
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={`Search ${rows.length} ${SCOPE_WORDS[scope]} option${rows.length === 1 ? "" : "s"} and their docs…`}
            className="h-7.5 w-80 pl-8"
            aria-label="Search options"
          />
        </div>
        <Select value={filter} onChange={(e) => setFilter(e.target.value as RowFilter)} className="h-7.5" aria-label="Show">
          <option value="all">All options</option>
          <option value="set">Set in the draft ({counts.set})</option>
          {ready && <option value="unset">Not set ({counts.unset})</option>}
          {ready && <option value="changed">Not BIND's default ({counts.changed})</option>}
        </Select>
        {cat.data && (
          <Tip
            content={
              <div className="max-w-sm space-y-1">
                <div>Every option comes from BIND's settings catalog, generated from:</div>
                {cat.data.sources.map((s) => (
                  <div key={s} className="mono text-[11px] break-all">
                    {s}
                  </div>
                ))}
              </div>
            }
          >
            <span className="ml-auto inline-flex items-center gap-1 text-[12px] text-fg-subtle">
              <BookOpen className="size-3.5" /> {cat.data.title}{cat.data.title.includes(cat.data.version) ? "" : ` ${cat.data.version}`}
            </span>
          </Tip>
        )}
      </div>
      {listProblem && <p className="px-4 pt-2 text-xs text-err">{listProblem}</p>}
      {groups.length === 0 && (
        <p className="px-4 py-6 text-center text-sm text-fg-muted">
          {searching ? "No option matches." : `No ${SCOPE_WORDS[scope]} options set.`}
        </p>
      )}
      {groups.map((g) => {
        const startCollapsed = !searching && g.set === 0;
        const isCollapsed = collapsed[g.title] ?? startCollapsed;
        const unset = g.rows.length - g.set;
        return (
          <section key={g.title} className="border-b border-line/70 last:border-b-0">
            <button
              type="button"
              onClick={() => setCollapsed((c) => ({ ...c, [g.title]: !isCollapsed }))}
              className="flex w-full items-center gap-2 px-4 py-2 text-left hover:bg-surface-2/60"
              aria-expanded={!isCollapsed}
            >
              <ChevronRight className={cn("size-3.5 text-fg-subtle transition-transform", !isCollapsed && "rotate-90")} />
              <span className="text-[12.5px] font-semibold text-fg">{g.title}</span>
              <span className="text-[12px] text-fg-subtle">
                {[g.set > 0 && `${g.set} set`, unset > 0 && `${unset} not set`].filter(Boolean).join(" · ")}
              </span>
            </button>
            {!isCollapsed && (
              <div className="pb-1">
                {g.rows.map((r) => (
                  <Row
                    key={r.id}
                    row={r}
                    ready={ready}
                    disabled={!!disabled}
                    zoneType={scope === "zone" ? zoneType : undefined}
                    problem={r.kind === "set" ? problemText(problems, `${path}[${r.index}]`, false) : ""}
                    open={!!help[r.id]}
                    onHelp={() => setHelp((h) => ({ ...h, [r.id]: !h[r.id] }))}
                    onValue={(v) => put(setValue(value, r.index!, v))}
                    onRemove={() => put(removeAt(value, r.index!))}
                    onAdd={(v) => put(addOption(value, r.name, v))}
                  />
                ))}
              </div>
            )}
          </section>
        );
      })}
    </div>
  );
}

function Row({
  row,
  ready,
  disabled,
  zoneType,
  problem,
  open,
  onHelp,
  onValue,
  onRemove,
  onAdd,
}: {
  row: OptionRow;
  ready: boolean;
  disabled: boolean;
  zoneType?: string;
  problem: string;
  open: boolean;
  onHelp: () => void;
  onValue: (v: string) => void;
  onRemove: () => void;
  onAdd: (v: string) => void;
}) {
  const [typed, setTyped] = useState("");
  const e = row.entry;
  const ctl = controlOf(e);
  const def = defaultText(e);
  const note = zoneTypeNote(row.name, zoneType);

  let toggle: ReactNode;
  let value: ReactNode;
  let marker: ReactNode = null;
  let local = "";

  if (row.kind === "set") {
    local = row.unknown && !ready ? "" : valueProblem(row.value ?? "", e);
    const blocked = row.owned ? ownedText(row.name, row.owned) : row.secret ? OPTION_TERMS.secret.help : "";
    toggle = <RowSwitch checked disabled={disabled} label={`Unset ${row.name}`} onChange={(on) => !on && onRemove()} />;
    value = (
      <ValueInput
        value={row.value ?? ""}
        entry={e}
        disabled={disabled}
        invalid={!!local || !!problem}
        onChange={onValue}
      />
    );
    marker = (
      <span className="flex shrink-0 items-center gap-1">
        {blocked && (
          <Tip content={blocked}>
            <Badge tone="err">{row.owned ? OPTION_TERMS.owned.label : OPTION_TERMS.secret.label}</Badge>
          </Tip>
        )}
        {row.unknown && ready && <Explained term={OPTION_TERMS.unknown} raw="unknown" tone="err" />}
        {def && (isDefault(row) ? <Explained term={OPTION_TERMS.default} raw="default" tone="ok" /> : <DefaultMark text={def} />)}
      </span>
    );
  } else if (row.kind === "unset") {
    const addValue = typed.trim() !== "" ? typed : def || (ctl.kind === "enum" ? ctl.values![0] : "");
    const reason = !addValue ? "Type a value to set it" : undefined;
    const add = (v: string) => {
      if (disabled || v.trim() === "" || valueProblem(v, e)) return;
      onAdd(v);
      setTyped("");
    };
    toggle = (
      <RowSwitch
        checked={false}
        disabled={disabled || !addValue}
        reason={reason}
        label={row.another ? `Add another ${row.name}` : `Set ${row.name}`}
        onChange={(on) => on && add(addValue)}
      />
    );
    local = typed.trim() ? valueProblem(typed, e) : "";
    value =
      ctl.kind === "enum" ? (
        <Select
          value=""
          disabled={disabled}
          onChange={(ev) => ev.target.value && add(ev.target.value)}
          className="h-7.5 w-auto max-w-full min-w-48 text-fg-subtle"
          aria-label={row.name}
        >
          <option value="">{def ? `${def} (default)` : "not set"}</option>
          {ctl.values!.map((x) => (
            <option key={x} value={x}>
              {x}
            </option>
          ))}
        </Select>
      ) : (
        <Input
          value={typed}
          disabled={disabled}
          placeholder={placeholderOf(e)}
          onChange={(ev) => setTyped(ev.target.value)}
          onKeyDown={(ev) => {
            if (ev.key === "Enter") add(typed);
            if (ev.key === "Escape") setTyped("");
          }}
          inputMode={ctl.kind === "int" ? "numeric" : undefined}
          aria-label={row.name}
          aria-invalid={!!local || undefined}
          className={cn("mono h-7.5 w-full text-[12.5px] placeholder:text-fg-subtle/70", local && "border-err")}
          spellCheck={false}
        />
      );
    marker = row.another ? (
      <Explained term={OPTION_TERMS.another} raw="add another" tone="accent" />
    ) : (
      <Tip content={OPTION_TERMS.unset.help}>
        <span className="shrink-0 text-[11px] text-fg-subtle">not set</span>
      </Tip>
    );
  } else if (row.kind === "owned") {
    const place = row.owned!;
    toggle = <RowSwitch checked={false} disabled reason={ownedText(row.name, place)} label={row.name} onChange={() => {}} />;
    value = <OwnedWhere place={place} />;
    marker = <Explained term={place.fixed ? OPTION_TERMS.fixed : OPTION_TERMS.owned} raw="owned" />;
  } else {
    toggle = <RowSwitch checked={false} disabled reason={OPTION_TERMS.secret.help} label={row.name} onChange={() => {}} />;
    value = (
      <span className="inline-flex items-center gap-1.5 text-[12px] text-fg-subtle">
        <Lock className="size-3.5" /> never kept in the plan
      </span>
    );
    marker = <Explained term={OPTION_TERMS.secret} raw="secret" />;
  }

  const err = [problem, local && problem !== local ? local : ""].filter(Boolean).join(" ");
  return (
    <div className={cn(open && "bg-surface-2/60")}>
      <div className={cn(rowGrid, "min-h-[46px] hover:bg-surface-2/60")}>
        {toggle}
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={onHelp}
              className={cn("mono truncate text-left text-[12.5px] hover:text-accent", row.kind === "set" ? "text-fg" : "text-fg-muted")}
              title={summary(e?.description) || row.name}
            >
              {row.name}
            </button>
            {e?.multi && <Explained term={OPTION_TERMS.multi} raw="repeatable" className="px-1.5 py-0 text-[10.5px]" />}
          </div>
          <div className="mt-0.5 flex min-h-4 min-w-0 items-center gap-1">
            {note ? (
              <span className="truncate text-[11.5px] text-warn">{note}</span>
            ) : (
              e?.description && <span className="truncate text-[11.5px] text-fg-subtle">{summary(e.description)}</span>
            )}
          </div>
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          <div className="min-w-[9.5rem] flex-1">{value}</div>
          {marker}
        </div>
        <div className="flex items-center gap-0.5">
          <button
            type="button"
            onClick={onHelp}
            className={cn("rounded p-1 text-fg-subtle hover:bg-surface-3 hover:text-fg", open && "bg-surface-3 text-fg")}
            title={open ? "Hide help" : "Show help"}
            aria-expanded={open}
          >
            <Info className="size-3.5" />
          </button>
          {e?.url ? (
            <a
              href={e.url}
              target="_blank"
              rel="noreferrer"
              className="rounded p-1 text-fg-subtle hover:bg-surface-3 hover:text-accent"
              title="BIND's reference manual"
            >
              <ExternalLink className="size-3.5" />
            </a>
          ) : (
            <span className="w-[22px]" />
          )}
        </div>
      </div>
      {err && <p className="-mt-1 pb-1.5 pl-[62px] pr-4 text-xs text-err">{err}</p>}
      {open && (
        <div className="border-t border-line/60 px-4 py-3 pl-[62px]">
          <HelpPanel row={row} />
        </div>
      )}
    </div>
  );
}

function RowSwitch({
  checked,
  disabled,
  reason,
  label,
  onChange,
}: {
  checked: boolean;
  disabled: boolean;
  reason?: string;
  label: string;
  onChange: (v: boolean) => void;
}) {
  const sw = <Switch checked={checked} disabled={disabled} label={label} onCheckedChange={onChange} />;
  return (
    <div className="flex justify-center">
      {reason ? (
        <Tip content={reason}>
          <span className="inline-flex">{sw}</span>
        </Tip>
      ) : (
        sw
      )}
    </div>
  );
}

function DefaultMark({ text }: { text: string }) {
  return (
    <span className="max-w-48 min-w-0 truncate text-[11px] text-fg-subtle" title={`BIND's default: ${text}`}>
      default {text}
    </span>
  );
}

/** ValueInput edits a set option's value: a select for an enum, a number
 * box with the range for an int, else BIND syntax. */
function ValueInput({
  value,
  entry,
  disabled,
  invalid,
  onChange,
}: {
  value: string;
  entry?: CatalogEntry;
  disabled: boolean;
  invalid: boolean;
  onChange: (v: string) => void;
}) {
  const ctl = controlOf(entry);
  if (ctl.kind === "enum") {
    const known = ctl.values!.includes(value);
    return (
      <Select
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        className={cn("h-7.5 w-auto max-w-full min-w-48", invalid && "border-err")}
        aria-label={entry?.name}
      >
        {!known && <option value={value}>{value || "(empty)"}</option>}
        {ctl.values!.map((x) => (
          <option key={x} value={x}>
            {x}
          </option>
        ))}
      </Select>
    );
  }
  const range = ctl.kind === "int" && ctl.min !== undefined ? `${ctl.min} to ${ctl.max}` : "";
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      <Input
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        inputMode={ctl.kind === "int" ? "numeric" : undefined}
        placeholder={placeholderOf(entry)}
        aria-label={entry?.name}
        aria-invalid={invalid || undefined}
        className={cn("mono h-7.5 text-[12.5px]", ctl.kind === "int" ? "w-40" : "w-full", invalid && "border-err")}
        spellCheck={false}
      />
      {range && <span className="shrink-0 text-[11px] text-fg-subtle">{range}</span>}
    </div>
  );
}

/** OwnedWhere links an owned option to where it is set. */
function OwnedWhere({ place }: { place: OwnedPlace }) {
  const { pathname } = useLocation();
  const cls = "text-accent hover:underline";
  let where: ReactNode = place.label;
  if (place.to === "/server") {
    where = (
      <Link to="/server" search={{ tab: place.tab }} ignoreBlocker={pathname === "/server"} className={cls}>
        {place.label}
      </Link>
    );
  } else if (place.to) {
    where = (
      <Link to={place.to} className={cls}>
        {place.label}
      </Link>
    );
  }
  return (
    <span className="text-[12px] text-fg-subtle">
      {place.fixed ? "set by " : "set through "}
      {where}
    </span>
  );
}

function DocText({ text }: { text: string }) {
  return (
    <div className="space-y-2">
      {text.split("\n\n").map((b, i) => {
        const lines = b.split("\n");
        if (lines.every((l) => l.startsWith("    ") || !l.trim())) {
          return (
            <pre key={i} className="mono overflow-x-auto rounded-md bg-surface-3 px-2.5 py-1.5 text-[11.5px] text-fg">
              {lines.map((l) => l.slice(4)).join("\n")}
            </pre>
          );
        }
        return (
          <p key={i} className="whitespace-pre-wrap">
            {b}
          </p>
        );
      })}
    </div>
  );
}

function HelpPanel({ row }: { row: OptionRow }) {
  const e = row.entry;
  if (!e) {
    return <p className="text-[12.5px] text-fg-muted">{OPTION_TERMS.unknown.help}</p>;
  }
  const def = defaultText(e);
  const ctl = controlOf(e);
  return (
    <div className="grid gap-3 text-[12.5px] leading-relaxed text-fg-muted md:grid-cols-[1fr_260px]">
      <div className="min-w-0">
        {row.owned && <p className="mb-2 text-fg">{ownedText(row.name, row.owned)}</p>}
        <DocText text={e.description || "BIND's manual has no description."} />
        {e.example && (
          <div className="mt-2">
            <div className="mb-1 text-[11px] font-medium tracking-wide text-fg-subtle uppercase">Example or syntax</div>
            <pre className="mono overflow-x-auto rounded-md bg-surface-3 px-2.5 py-1.5 text-[11.5px] text-fg">{e.example}</pre>
          </div>
        )}
        <p className="mt-2 text-[12px] text-fg-subtle">
          The value is written in BIND's syntax after the option's name; EasyDNS adds the closing ";" and refuses a value
          that would leave its statement.
        </p>
      </div>
      <dl className="grid h-fit grid-cols-[88px_minmax(0,1fr)] gap-x-2 gap-y-1 text-[12px]">
        <dt className="text-fg-subtle">Type</dt>
        <dd className="mono text-fg">
          {e.type}
          {e.multi ? " (repeatable)" : ""}
          {e.secret ? " (secret)" : ""}
        </dd>
        <dt className="text-fg-subtle">Default</dt>
        <dd className="mono break-words text-fg">{def || "none"}</dd>
        {ctl.kind === "enum" && (
          <>
            <dt className="text-fg-subtle">Values</dt>
            <dd className="mono break-words text-fg">{ctl.values!.join(", ")}</dd>
          </>
        )}
        {e.range && (
          <>
            <dt className="text-fg-subtle">Range</dt>
            <dd className="mono text-fg">{e.range}</dd>
          </>
        )}
        <dt className="text-fg-subtle">On deploy</dt>
        <dd className="text-fg">{e.impact === "restart" ? "named restarts" : "named reloads"}</dd>
        <dt className="text-fg-subtle">Source</dt>
        <dd className="break-words text-fg">
          {e.url ? (
            <a href={e.url} target="_blank" rel="noreferrer" className="text-accent hover:underline">
              {e.source || "BIND's reference manual"} <ExternalLink className="inline size-3 align-[-1px]" />
            </a>
          ) : (
            e.source || "BIND's settings catalog"
          )}
        </dd>
      </dl>
    </div>
  );
}
