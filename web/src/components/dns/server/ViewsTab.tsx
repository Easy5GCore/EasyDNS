// Views: BIND answers differently by client or destination address. Each
// view has its match lists, recursion and every other view option
// (catalog-driven). Views are tried in order; once any exists every zone
// names its views, so adding the first one can put every zone in it.
import { useState } from "react";
import { toast } from "sonner";
import { ArrowDown, ArrowUp, ChevronRight, Plus, Trash2 } from "lucide-react";
import { Button, Callout, Confirm, Dialog, Field, Input } from "@/components/ui";
import { cn } from "@/lib/utils";
import { problemText, type Plan } from "@/lib/dnsplan";
import { VALUE_TERMS } from "@/lib/dnsterms";
import {
  VIEW_TERMS,
  removeView,
  renameView,
  serveEverywhere,
  viewNameProblem,
  viewReferences,
  zonesWithoutViews,
} from "@/lib/dnsserver";
import { OptionsEditor } from "../OptionsEditor";
import { AddressList, FieldError } from "../parts";
import { FieldLabel, NameInput, Section, ValueChoice, type TabProps } from "./common";

export function ViewsTab({ plan, set, ro, problems }: TabProps) {
  const views = plan.views ?? [];
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<string>();
  const [openExtra, setOpenExtra] = useState<Record<number, boolean>>({});
  const pt = (f: string, exact = true) => problemText(problems, f, exact);
  const orphans = zonesWithoutViews(plan);

  const move = (i: number, j: number) =>
    set((p) => {
      const v = p.views!;
      [v[i], v[j]] = [v[j], v[i]];
    });

  return (
    <>
      <Callout tone="info" title="How views work">
        {VIEW_TERMS.order.help} {VIEW_TERMS.zones.help} Without views BIND serves every zone to every client.
      </Callout>
      {orphans.length > 0 && (
        <Callout tone="warn" title={`${orphans.length} zone${orphans.length === 1 ? " is" : "s are"} in no view`}>
          {orphans.join(", ")}: once the plan has views, every zone names the views that serve it (zone Settings).
          {!ro && views.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1.5">
              {views.map((v) => (
                <Button
                  key={v.name}
                  size="sm"
                  variant="outline"
                  onClick={() =>
                    set((p) => {
                      for (const z of p.zones ?? []) if (!(z.views ?? []).length) z.views = [v.name];
                    })
                  }
                >
                  Serve them in {v.name}
                </Button>
              ))}
            </div>
          )}
        </Callout>
      )}
      <Section
        title="Views"
        description={`${views.length} view${views.length === 1 ? "" : "s"}, tried in this order.`}
        actions={
          !ro && (
            <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
              <Plus className="size-3.5" /> Add view
            </Button>
          )
        }
      >
        {views.length === 0 && <p className="text-sm text-fg-muted">No views: every client sees the same zones and answers.</p>}
        {views.map((v, i) => {
          const others = views.filter((_, j) => j !== i).map((x) => x.name);
          const extraSet = (v.extra ?? []).length;
          const open = openExtra[i] ?? false;
          return (
            <div key={i} className="rounded-md border border-line">
              <div className="flex flex-wrap items-start gap-3 border-b border-line bg-surface-2/50 px-3 py-2.5">
                <span className="mt-1.5 w-6 text-right text-xs text-fg-subtle">{i + 1}.</span>
                <div className="w-64">
                  <NameInput
                    value={v.name}
                    label="View name"
                    disabled={ro}
                    check={(n) => viewNameProblem(n, others)}
                    onCommit={(n) => {
                      const refs = viewReferences(plan, v.name).length;
                      set((p) => void renameView(p, v.name, n));
                      if (refs) toast.success(`Renamed in ${refs} zone and record set reference${refs === 1 ? "" : "s"}.`);
                    }}
                  />
                  <FieldError text={pt(`views[${i}].name`)} />
                </div>
                <div className="ml-auto flex gap-1">
                  <Button size="sm" variant="ghost" aria-label="Move up" disabled={ro || i === 0} onClick={() => move(i, i - 1)}>
                    <ArrowUp className="size-3.5" />
                  </Button>
                  <Button size="sm" variant="ghost" aria-label="Move down" disabled={ro || i === views.length - 1} onClick={() => move(i, i + 1)}>
                    <ArrowDown className="size-3.5" />
                  </Button>
                  <Button size="sm" variant="ghost" aria-label={`Remove view ${v.name}`} disabled={ro} onClick={() => setRemoving(v.name)}>
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              </div>
              <div className="grid gap-4 p-3 lg:grid-cols-2">
                <div>
                  <FieldLabel text="match-clients" help={VIEW_TERMS.match_clients.help} />
                  <AddressList
                    value={v.match_clients}
                    disabled={ro}
                    invalid={!!pt(`views[${i}].match_clients`, false)}
                    onChange={(x) => set((p) => void (p.views![i].match_clients = x))}
                  />
                  <FieldError text={pt(`views[${i}].match_clients`, false)} />
                </div>
                <div>
                  <FieldLabel text="match-destinations" help={VIEW_TERMS.match_destinations.help} />
                  <AddressList
                    value={v.match_destinations}
                    placeholder={"192.0.2.53\n2001:db8::53"}
                    disabled={ro}
                    invalid={!!pt(`views[${i}].match_destinations`, false)}
                    onChange={(x) => set((p) => void (p.views![i].match_destinations = x))}
                  />
                  <FieldError text={pt(`views[${i}].match_destinations`, false)} />
                </div>
                <div className="lg:col-span-2">
                  <FieldLabel text="Recursion" />
                  <ValueChoice
                    name={`view-${i}-recursion`}
                    value={v.recursion ?? ""}
                    terms={VALUE_TERMS.recursion}
                    order={["", "yes", "no"]}
                    disabled={ro}
                    onChange={(x) =>
                      set((p) => {
                        if (x) p.views![i].recursion = x;
                        else delete p.views![i].recursion;
                      })
                    }
                  />
                  <FieldError text={pt(`views[${i}].recursion`)} />
                </div>
              </div>
              <div className="border-t border-line">
                <button
                  type="button"
                  className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-surface-2/60"
                  aria-expanded={open}
                  onClick={() => setOpenExtra((o) => ({ ...o, [i]: !open }))}
                >
                  <ChevronRight className={cn("size-3.5 text-fg-subtle transition-transform", open && "rotate-90")} />
                  <span className="text-[12.5px] font-semibold text-fg">Other options of {v.name || "this view"}</span>
                  <span className="text-[12px] text-fg-subtle">
                    {extraSet ? `${extraSet} set` : "none set"} · {VIEW_TERMS.extra.help}
                  </span>
                  {pt(`views[${i}].extra`, false) && <span className="text-xs text-err">has problems</span>}
                </button>
                {open && (
                  <div className="border-t border-line">
                    <OptionsEditor
                      scope="view"
                      value={v.extra}
                      path={`views[${i}].extra`}
                      problems={problems}
                      disabled={ro}
                      onChange={(x) =>
                        set((p) => {
                          if (x.length) p.views![i].extra = x;
                          else delete p.views![i].extra;
                        })
                      }
                    />
                  </div>
                )}
              </div>
            </div>
          );
        })}
      </Section>

      {adding && <AddView plan={plan} onClose={() => setAdding(false)} onAdd={(name, all) => {
        set((p) => {
          p.views = [...(p.views ?? []), { name, match_clients: ["any"] }];
          if (all) serveEverywhere(p, name);
        });
        setAdding(false);
      }} />}

      <RemoveView plan={plan} name={removing} onClose={() => setRemoving(undefined)} onRemove={(name) => {
        set((p) => void removeView(p, name));
        setRemoving(undefined);
      }} />
    </>
  );
}

function AddView({ plan, onClose, onAdd }: { plan: Plan; onClose: () => void; onAdd: (name: string, all: boolean) => void }) {
  const views = plan.views ?? [];
  const first = views.length === 0;
  const zones = (plan.zones ?? []).length;
  const [name, setName] = useState(first ? "internal" : "");
  const [all, setAll] = useState(first && zones > 0);
  const [touched, setTouched] = useState(false);
  const problem = viewNameProblem(name, views.map((v) => v.name));
  return (
    <Dialog
      open
      onOpenChange={(v) => !v && onClose()}
      title="Add view"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            onClick={() => {
              setTouched(true);
              if (!problem) onAdd(name, all);
            }}
          >
            Add view
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <Field label="Name" error={touched ? problem : ""} hint="Lower-case letters, digits and hyphens; also part of zone file names.">
          <Input className="mono" value={name} autoFocus onChange={(e) => setName(e.target.value.trim())} placeholder="internal" />
        </Field>
        <p className="text-xs text-fg-muted">It starts matching every client (match-clients any); narrow it after adding.</p>
        {zones > 0 && (
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} className="mt-1 accent-accent" />
            <span>
              Serve every zone ({zones}) in this view too
              <span className="block text-xs text-fg-muted">
                {first
                  ? "Needed with the first view: once the plan has views, every zone names the views that serve it."
                  : "Leave it off to choose per zone (zone Settings)."}
              </span>
            </span>
          </label>
        )}
      </div>
    </Dialog>
  );
}

function RemoveView({
  plan,
  name,
  onClose,
  onRemove,
}: {
  plan: Plan;
  name?: string;
  onClose: () => void;
  onRemove: (name: string) => void;
}) {
  const refs = name ? viewReferences(plan, name) : [];
  // What removing leaves behind, worked out on a copy.
  const after = name ? removeView(structuredClone(plan), name) : { zones: [], sets: [] };
  const last = (plan.views ?? []).length === 1;
  return (
    <Confirm
      open={!!name}
      onOpenChange={(v) => !v && onClose()}
      title={`Remove view ${name ?? ""}?`}
      danger
      confirmLabel="Remove view"
      onConfirm={() => name && onRemove(name)}
    >
      <p>
        {refs.length
          ? `Its ${refs.length} reference${refs.length === 1 ? "" : "s"} in zones and record sets go with it.`
          : "No zone names it."}
        {last && " It is the last view: zones go back to being served to every client."}
      </p>
      {after.zones.length > 0 && (
        <p className="mt-2 text-warn">Left in no view (put them in another): {after.zones.join(", ")}.</p>
      )}
      {after.sets.length > 0 && (
        <p className="mt-2 text-warn">Host-local sets left without a view: {after.sets.join("; ")}.</p>
      )}
    </Confirm>
  );
}
