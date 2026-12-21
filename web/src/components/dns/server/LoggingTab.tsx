// Logging: channels (where messages go: a file, syslog, standard error or
// nowhere, from which severity) and categories (which messages go to which
// channels); and the statistics channel the Prometheus bind exporter reads.
import { Plus, Trash2 } from "lucide-react";
import { Button, Callout, Input, Select, Switch } from "@/components/ui";
import { cn } from "@/lib/utils";
import { problemText, type LogCategory, type LogChannel, type Plan } from "@/lib/dnsplan";
import {
  BUILTIN_CHANNELS,
  BUILTIN_CHANNEL_TERMS,
  LOG_CATEGORIES,
  LOG_CATEGORY_TERMS,
  LOG_DESTINATIONS,
  LOG_DESTINATION_TERMS,
  LOG_FIELD_TERMS,
  LOG_SEVERITIES,
  LOG_SEVERITY_TERMS,
  STATISTICS_TERMS,
  SYSLOG_FACILITIES,
  SYSLOG_FACILITY_TERMS,
  channelNameProblem,
  severityParts,
  severityText,
  type LogDestination,
} from "@/lib/dnsserver";
import { AddressList, FieldError } from "../parts";
import { FieldLabel, NameInput, Section, TermList, type TabProps } from "./common";

function freeChannel(p: Plan): string {
  const names = new Set((p.server.logging.channels ?? []).map((c) => c.name));
  for (let i = 1; ; i++) {
    const n = i === 1 ? "main_log" : `main_log_${i}`;
    if (!names.has(n)) return n;
  }
}

/** withDestination keeps only the fields a destination takes. */
function withDestination(c: LogChannel, d: string): LogChannel {
  const { file: _f, versions: _v, size: _s, facility: _fa, ...rest } = c;
  void _f, void _v, void _s, void _fa;
  if (d === "file") return { ...rest, destination: d, file: c.file || "/var/log/named/named.log" };
  return { ...rest, destination: d };
}

export function LoggingTab({ plan, set, ro, problems }: TabProps) {
  const lg = plan.server.logging;
  const channels = lg.channels ?? [];
  const categories = lg.categories ?? [];
  const st = plan.server.statistics;
  const pt = (f: string, exact = true) => problemText(problems, f, exact);
  const putChannel = (i: number, c: LogChannel) => set((p) => void (p.server.logging.channels![i] = c));
  const putCategory = (i: number, c: LogCategory) => set((p) => void (p.server.logging.categories![i] = c));
  const channelNames = [...channels.map((c) => c.name), ...BUILTIN_CHANNELS];
  const usedCats = new Set(categories.map((c) => c.name));

  return (
    <>
      {channels.length === 0 && categories.length === 0 && (
        <p className="rounded-md border border-line bg-surface-2/50 px-3 py-2 text-[12.5px] text-fg-muted">
          <span className="font-medium text-fg">{LOG_FIELD_TERMS.none.label}:</span> {LOG_FIELD_TERMS.none.help}
        </p>
      )}
      <Section
        title="Channels"
        description="Where messages go and from which severity. A channel takes messages only through the categories sent to it."
        actions={
          !ro && (
            <Button
              size="sm"
              variant="outline"
              onClick={() =>
                set(
                  (p) =>
                    void (p.server.logging.channels = [
                      ...(p.server.logging.channels ?? []),
                      { name: freeChannel(p), destination: "file", file: "/var/log/named/named.log", versions: 3, size: "20m", print_time: true },
                    ]),
                )
              }
            >
              <Plus className="size-3.5" /> Add channel
            </Button>
          )
        }
      >
        {channels.map((c, i) => {
          const f = `server.logging.channels[${i}]`;
          const others = channels.filter((_, j) => j !== i).map((x) => x.name);
          const sev = severityParts(c.severity);
          const dest = (LOG_DESTINATIONS as readonly string[]).includes(c.destination) ? (c.destination as LogDestination) : undefined;
          return (
            <div key={i} className="space-y-3 rounded-md border border-line p-3">
              <div className="grid gap-3 md:grid-cols-[220px_200px_1fr_auto]">
                <div>
                  <FieldLabel text="Name" />
                  <NameInput
                    value={c.name}
                    label="Channel name"
                    disabled={ro}
                    check={(n) => channelNameProblem(n, others)}
                    onCommit={(n) =>
                      set((p) => {
                        p.server.logging.channels![i].name = n;
                        for (const ct of p.server.logging.categories ?? []) ct.channels = (ct.channels ?? []).map((x) => (x === c.name ? n : x));
                      })
                    }
                  />
                  <FieldError text={pt(`${f}.name`)} />
                </div>
                <div>
                  <FieldLabel text="Destination" />
                  <Select value={c.destination} disabled={ro} aria-label="Destination" onChange={(e) => putChannel(i, withDestination(c, e.target.value))}>
                    {!dest && <option value={c.destination}>{c.destination || "choose"}</option>}
                    {LOG_DESTINATIONS.map((d) => (
                      <option key={d} value={d}>
                        {LOG_DESTINATION_TERMS[d].label}
                      </option>
                    ))}
                  </Select>
                  <FieldError text={pt(`${f}.destination`)} />
                </div>
                <div className="self-end pb-1 text-[11.5px] text-fg-muted">{dest && LOG_DESTINATION_TERMS[dest].help}</div>
                <div className="self-start">
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label={`Remove channel ${c.name}`}
                    disabled={ro}
                    onClick={() =>
                      set((p) => {
                        p.server.logging.channels!.splice(i, 1);
                        for (const ct of p.server.logging.categories ?? []) ct.channels = (ct.channels ?? []).filter((x) => x !== c.name);
                      })
                    }
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              </div>
              {c.destination === "file" && (
                <div className="grid gap-3 md:grid-cols-[1fr_140px_140px]">
                  <div>
                    <FieldLabel text={LOG_FIELD_TERMS.file.label} help={LOG_FIELD_TERMS.file.help} />
                    <Input
                      className="mono text-[12.5px]"
                      value={c.file ?? ""}
                      placeholder="/var/log/named/query.log"
                      disabled={ro}
                      onChange={(e) => putChannel(i, { ...c, file: e.target.value.trim() })}
                    />
                    <FieldError text={pt(`${f}.file`)} />
                  </div>
                  <div>
                    <FieldLabel text={LOG_FIELD_TERMS.versions.label} />
                    <Input
                      className="mono text-[12.5px]"
                      inputMode="numeric"
                      value={c.versions ? String(c.versions) : ""}
                      placeholder="none"
                      disabled={ro}
                      onChange={(e) => {
                        const n = Number(e.target.value);
                        const { versions: _v, ...rest } = c;
                        void _v;
                        putChannel(i, e.target.value === "" || !Number.isInteger(n) ? rest : { ...c, versions: n });
                      }}
                    />
                    <FieldError text={pt(`${f}.versions`)} />
                  </div>
                  <div>
                    <FieldLabel text={LOG_FIELD_TERMS.size.label} />
                    <Input
                      className="mono text-[12.5px]"
                      value={c.size ?? ""}
                      placeholder="20m"
                      disabled={ro}
                      onChange={(e) => {
                        const v = e.target.value.trim();
                        const { size: _s, ...rest } = c;
                        void _s;
                        putChannel(i, v ? { ...c, size: v } : rest);
                      }}
                    />
                    <FieldError text={pt(`${f}.size`)} />
                  </div>
                  <p className="text-[11.5px] text-fg-subtle md:col-span-3">
                    {LOG_FIELD_TERMS.versions.help} {LOG_FIELD_TERMS.size.help}
                  </p>
                </div>
              )}
              {c.destination === "syslog" && (
                <div className="grid gap-3 md:grid-cols-[220px_1fr]">
                  <div>
                    <FieldLabel text="Facility" />
                    <Select
                      value={c.facility ?? ""}
                      disabled={ro}
                      aria-label="Facility"
                      onChange={(e) => {
                        const { facility: _fa, ...rest } = c;
                        void _fa;
                        putChannel(i, e.target.value ? { ...c, facility: e.target.value } : rest);
                      }}
                    >
                      <option value="">{SYSLOG_FACILITY_TERMS[""].label}</option>
                      {SYSLOG_FACILITIES.map((x) => (
                        <option key={x} value={x}>
                          {x}
                        </option>
                      ))}
                    </Select>
                    <FieldError text={pt(`${f}.facility`)} />
                  </div>
                  <div className="self-end pb-1 text-[11.5px] text-fg-muted">
                    {SYSLOG_FACILITY_TERMS[(c.facility ?? "") as keyof typeof SYSLOG_FACILITY_TERMS]?.help}
                  </div>
                </div>
              )}
              <div className="grid gap-3 md:grid-cols-[220px_100px_1fr]">
                <div>
                  <FieldLabel text="Severity" />
                  <Select
                    value={sev.word}
                    disabled={ro}
                    aria-label="Severity"
                    onChange={(e) => {
                      const v = severityText(e.target.value as typeof sev.word, sev.level);
                      const { severity: _s, ...rest } = c;
                      void _s;
                      putChannel(i, v ? { ...c, severity: v } : rest);
                    }}
                  >
                    <option value="">{LOG_SEVERITY_TERMS[""].label}</option>
                    {LOG_SEVERITIES.map((s) => (
                      <option key={s} value={s}>
                        {LOG_SEVERITY_TERMS[s].label}
                      </option>
                    ))}
                  </Select>
                  <FieldError text={pt(`${f}.severity`)} />
                </div>
                <div>
                  {sev.word === "debug" && (
                    <>
                      <FieldLabel text="Level" />
                      <Input
                        className="mono text-[12.5px]"
                        inputMode="numeric"
                        value={sev.level}
                        placeholder="1"
                        disabled={ro}
                        aria-label="Debug level"
                        onChange={(e) => putChannel(i, { ...c, severity: severityText("debug", e.target.value) })}
                      />
                    </>
                  )}
                </div>
                <div className="self-end pb-1 text-[11.5px] text-fg-muted">{LOG_SEVERITY_TERMS[sev.word].help}</div>
              </div>
              <div className="flex flex-wrap gap-x-5 gap-y-2">
                {(["print_time", "print_category", "print_severity"] as const).map((k) => (
                  <label key={k} className="flex items-center gap-2 text-[12.5px]" title={LOG_FIELD_TERMS[k].help}>
                    <Switch
                      checked={!!c[k]}
                      disabled={ro}
                      label={LOG_FIELD_TERMS[k].label}
                      onCheckedChange={(v) => {
                        const n = { ...c };
                        if (v) n[k] = true;
                        else delete n[k];
                        putChannel(i, n);
                      }}
                    />
                    <span className="mono">{LOG_FIELD_TERMS[k].label}</span>
                    <span className="text-[11.5px] text-fg-subtle">{LOG_FIELD_TERMS[k].help}</span>
                  </label>
                ))}
              </div>
            </div>
          );
        })}
        {channels.length === 0 && <p className="text-sm text-fg-muted">No channels of your own; the built-in ones below are always there.</p>}
        <div className="border-t border-line pt-3">
          <div className="mb-1.5 text-xs font-medium text-fg-muted">BIND's built-in channels</div>
          <TermList terms={BUILTIN_CHANNEL_TERMS} words={BUILTIN_CHANNELS} />
        </div>
      </Section>

      <Section
        title="Categories"
        description={LOG_FIELD_TERMS.categories.help}
        actions={
          !ro && (
            <Button
              size="sm"
              variant="outline"
              disabled={usedCats.size >= LOG_CATEGORIES.length}
              onClick={() =>
                set((p) => {
                  const used = new Set((p.server.logging.categories ?? []).map((c) => c.name));
                  const name = LOG_CATEGORIES.find((c) => !used.has(c))!;
                  p.server.logging.categories = [...(p.server.logging.categories ?? []), { name, channels: [] }];
                })
              }
            >
              <Plus className="size-3.5" /> Add category
            </Button>
          )
        }
      >
        {categories.length === 0 && <p className="text-sm text-fg-muted">No categories routed: everything goes where category default goes.</p>}
        {categories.map((raw, i) => {
          const ct = { ...raw, channels: raw.channels ?? [] };
          const f = `server.logging.categories[${i}]`;
          const term = LOG_CATEGORY_TERMS[ct.name as keyof typeof LOG_CATEGORY_TERMS];
          return (
            <div key={i} className="grid gap-3 rounded-md border border-line p-3 md:grid-cols-[240px_1fr_auto]">
              <div>
                <Select
                  value={ct.name}
                  disabled={ro}
                  aria-label="Category"
                  onChange={(e) => putCategory(i, { ...ct, name: e.target.value })}
                >
                  {!term && <option value={ct.name}>{ct.name}</option>}
                  {LOG_CATEGORIES.filter((c) => c === ct.name || !usedCats.has(c)).map((c) => (
                    <option key={c} value={c}>
                      {c}
                    </option>
                  ))}
                </Select>
                <p className="mt-1 text-[11.5px] text-fg-muted">{term?.help}</p>
                <FieldError text={pt(`${f}.name`)} />
              </div>
              <div>
                <div className="mb-1 text-xs font-medium text-fg-muted">Channels</div>
                <div className="flex flex-wrap gap-1.5">
                  {channelNames.map((n) => {
                    const on = ct.channels.includes(n);
                    return (
                      <button
                        key={n}
                        type="button"
                        disabled={ro}
                        aria-pressed={on}
                        title={BUILTIN_CHANNEL_TERMS[n as keyof typeof BUILTIN_CHANNEL_TERMS]?.help ?? `Your channel ${n}`}
                        onClick={() => putCategory(i, { ...ct, channels: on ? ct.channels.filter((x) => x !== n) : [...ct.channels, n] })}
                        className={cn(
                          "mono rounded-full border px-2 py-0.5 text-[11.5px] disabled:cursor-not-allowed",
                          on ? "border-accent bg-accent-soft text-accent" : "border-line text-fg-muted hover:bg-surface-2",
                        )}
                      >
                        {n}
                      </button>
                    );
                  })}
                  {ct.channels
                    .filter((n) => !channelNames.includes(n))
                    .map((n) => (
                      <span key={n} className="mono rounded-full border border-err px-2 py-0.5 text-[11.5px] text-err" title="No channel of this name">
                        {n}
                      </span>
                    ))}
                </div>
                <FieldError text={pt(`${f}.channels`, false)} className="mt-1" />
              </div>
              <div>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Remove category ${ct.name}`}
                  disabled={ro}
                  onClick={() => set((p) => void p.server.logging.categories!.splice(i, 1))}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            </div>
          );
        })}
      </Section>

      <Section title="Statistics channel" description={`${STATISTICS_TERMS.enabled.help} ${STATISTICS_TERMS.exporter.help}`}>
        <label className="flex items-center gap-2.5 text-sm text-fg">
          <Switch
            checked={st.enabled}
            disabled={ro}
            label="Statistics channel"
            onCheckedChange={(v) =>
              set((p) => {
                const s = p.server.statistics;
                s.enabled = v;
                if (v && !s.address) Object.assign(s, { address: "127.0.0.1", port: 8053, allow: s.allow?.length ? s.allow : ["127.0.0.1"] });
              })
            }
          />
          {st.enabled ? "On" : "Off"}
        </label>
        <FieldError text={pt("server.statistics")} />
        {st.enabled && exporterCut(st) && (
          <Callout tone="warn" title="The BIND dashboards won't get these statistics">
            The Prometheus bind exporter reads http://127.0.0.1:8053/. With another address or port, or an allow list
            without 127.0.0.1, it can't, and the BIND dashboards go blank.
          </Callout>
        )}
        <div className="grid gap-3 md:grid-cols-[240px_120px_1fr]">
          <div>
            <FieldLabel text={STATISTICS_TERMS.address.label} help={STATISTICS_TERMS.address.help} />
            <Input
              className="mono text-[12.5px]"
              value={st.address ?? ""}
              placeholder="127.0.0.1"
              disabled={ro || !st.enabled}
              onChange={(e) => set((p) => void (p.server.statistics.address = e.target.value.trim()))}
            />
            <FieldError text={pt("server.statistics.address")} />
          </div>
          <div>
            <FieldLabel text={STATISTICS_TERMS.port.label} help={STATISTICS_TERMS.port.help} />
            <Input
              className="mono text-[12.5px]"
              inputMode="numeric"
              value={st.port ? String(st.port) : ""}
              placeholder="8053"
              disabled={ro || !st.enabled}
              onChange={(e) =>
                set((p) => {
                  const n = Number(e.target.value);
                  if (e.target.value === "" || !Number.isInteger(n)) delete p.server.statistics.port;
                  else p.server.statistics.port = n;
                })
              }
            />
            <FieldError text={pt("server.statistics.port")} />
          </div>
          <div>
            <FieldLabel text={STATISTICS_TERMS.allow.label} help={STATISTICS_TERMS.allow.help} />
            <AddressList
              value={st.allow}
              placeholder={"127.0.0.1\n::1"}
              disabled={ro || !st.enabled}
              invalid={!!pt("server.statistics.allow", false)}
              onChange={(v) => set((p) => void (p.server.statistics.allow = v))}
            />
            <FieldError text={pt("server.statistics.allow", false)} />
          </div>
        </div>
      </Section>
    </>
  );
}

/** exporterCut: the statistics channel is on but not where the bind
 * exporter reads it (127.0.0.1:8053, allowing 127.0.0.1). */
function exporterCut(st: Plan["server"]["statistics"]): boolean {
  const allow = st.allow ?? [];
  const allowed = allow.length === 0 || allow.some((a) => ["127.0.0.1", "127.0.0.1/32", "localhost", "any"].includes(a.trim()));
  const addr = st.address ?? "127.0.0.1";
  return !["127.0.0.1", "0.0.0.0", "*"].includes(addr) || (st.port ?? 8053) !== 8053 || !allowed;
}
