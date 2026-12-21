// Access (ACLs): named address match lists, usable in every list of the
// plan (renamed with their references; removal warns about them), the
// server's zone-transfer list, NOTIFY and also-notify.
import { useState } from "react";
import { toast } from "sonner";
import { Plus, Trash2 } from "lucide-react";
import { Button, Confirm } from "@/components/ui";
import { problemText, type Plan } from "@/lib/dnsplan";
import { ACL_TERMS, VALUE_TERMS } from "@/lib/dnsterms";
import { aclNameProblem, aclReferences, renameAcl, type References } from "@/lib/dnsserver";
import { AddressList, FieldError, Remotes } from "../parts";
import { FieldLabel, NameInput, Section, TermList, ValueChoice, type TabProps } from "./common";

function freeName(p: Plan, base: string): string {
  const names = new Set((p.server.acls ?? []).map((a) => a.name));
  if (!names.has(base)) return base;
  for (let i = 2; ; i++) if (!names.has(`${base}-${i}`)) return `${base}-${i}`;
}

export function AccessTab({ plan, set, ro, problems }: TabProps) {
  const [removing, setRemoving] = useState<{ index: number; name: string; refs: References }>();
  const acls = plan.server.acls ?? [];
  const keys = (plan.server.keys ?? []).map((k) => k.name);
  const pt = (f: string, exact = true) => problemText(problems, f, exact);

  const remove = (i: number) => set((p) => void p.server.acls!.splice(i, 1));
  return (
    <>
      <Section
        title="ACLs"
        description="Named address match lists. Use an ACL's name in any list of the plan (allow-query, allow-recursion, allow-transfer, match-clients, a zone's allow-update)."
        actions={
          !ro && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => set((p) => void (p.server.acls = [...(p.server.acls ?? []), { name: freeName(p, "clients"), elements: [] }]))}
            >
              <Plus className="size-3.5" /> Add ACL
            </Button>
          )
        }
      >
        {acls.length === 0 && <p className="text-sm text-fg-muted">No ACLs. The built-in lists below work without defining any.</p>}
        {acls.map((a, i) => {
          const others = acls.filter((_, j) => j !== i).map((x) => x.name);
          const refs = aclReferences(plan, a.name);
          const used = refs.lists.length + refs.extra.length;
          return (
            <div key={i} className="grid gap-3 rounded-md border border-line p-3 md:grid-cols-[220px_1fr_auto]">
              <div>
                <FieldLabel text="Name" help={used ? `Used in ${used} place${used === 1 ? "" : "s"}; renaming updates the lists.` : "Not used yet."} />
                <NameInput
                  value={a.name}
                  label="ACL name"
                  disabled={ro}
                  check={(n) => aclNameProblem(n, others)}
                  onCommit={(n) => {
                    set((p) => void renameAcl(p, a.name, n));
                    const changed = refs.lists.length;
                    if (changed) toast.success(`Renamed in ${changed} list entr${changed === 1 ? "y" : "ies"}.`);
                    if (refs.extra.length) toast.warning(`Check the options that mention ${a.name}: ${refs.extra.join(", ")}.`);
                  }}
                />
                <FieldError text={pt(`server.acls[${i}].name`)} />
              </div>
              <div>
                <FieldLabel text="Elements" help="One per line, first match decides." />
                <AddressList
                  value={a.elements}
                  disabled={ro}
                  invalid={!!pt(`server.acls[${i}].elements`, false)}
                  onChange={(v) => set((p) => void (p.server.acls![i].elements = v))}
                />
                <FieldError text={pt(`server.acls[${i}].elements`, false)} />
              </div>
              <div>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Remove ACL ${a.name}`}
                  disabled={ro}
                  onClick={() => (used ? setRemoving({ index: i, name: a.name, refs }) : remove(i))}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            </div>
          );
        })}
        <div className="border-t border-line pt-3">
          <div className="mb-1.5 text-xs font-medium text-fg-muted">What a list element can be</div>
          <TermList terms={ACL_TERMS} words={Object.keys(ACL_TERMS)} />
        </div>
      </Section>

      <Section
        title="Zone transfers (allow-transfer)"
        description="Who may copy this server's zones (secondaries). Empty = BIND's default: none. Zones can set their own list; name a TSIG key (key xfr) to require signed transfers."
      >
        <AddressList
          value={plan.server.allow_transfer}
          disabled={ro}
          invalid={!!pt("server.allow_transfer", false)}
          onChange={(v) => set((p) => void (p.server.allow_transfer = v))}
        />
        <FieldError text={pt("server.allow_transfer", false)} />
      </Section>

      <Section title="NOTIFY" description="How secondaries learn that a zone changed, without waiting for their refresh time. Zones can override it.">
        <ValueChoice
          name="notify"
          value={plan.server.notify ?? ""}
          terms={VALUE_TERMS.notify}
          order={["", "yes", "explicit", "primary-only", "no"]}
          disabled={ro}
          onChange={(v) =>
            set((p) => {
              if (v) p.server.notify = v;
              else delete p.server.notify;
            })
          }
        />
        <FieldError text={pt("server.notify")} />
        <div>
          <FieldLabel
            text="Also notify (also-notify)"
            help="Servers that get NOTIFY besides the zones' name servers, optionally signed with a TSIG key."
          />
          <Remotes
            value={plan.server.also_notify}
            keys={keys}
            disabled={ro}
            addLabel="Add server"
            problems={(i) => pt(`server.also_notify[${i}]`, false)}
            onChange={(v) => set((p) => void (p.server.also_notify = v))}
          />
        </div>
      </Section>

      <Confirm
        open={!!removing}
        onOpenChange={(v) => !v && setRemoving(undefined)}
        title={`Remove ACL ${removing?.name ?? ""}?`}
        danger
        confirmLabel="Remove"
        onConfirm={() => {
          if (removing) remove(removing.index);
          setRemoving(undefined);
        }}
      >
        <p>The plan still uses it; the draft has errors until these entries are removed or changed:</p>
        <ul className="mono mt-2 list-disc pl-5 text-[12px]">
          {removing?.refs.lists.map((r) => <li key={r}>{r}</li>)}
          {removing?.refs.extra.map((r) => (
            <li key={r}>{r} (an option's value)</li>
          ))}
        </ul>
      </Confirm>
    </>
  );
}
