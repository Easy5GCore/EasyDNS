// Recursion & forwarders: whether BIND resolves names for its clients, who
// may recurse, the forwarders and how they are used, DNSSEC validation, and
// who may query the server at all.
import { Link, useLocation } from "@tanstack/react-router";
import { Switch } from "@/components/ui";
import { problemText } from "@/lib/dnsplan";
import { VALUE_TERMS } from "@/lib/dnsterms";
import { AddressList, FieldError, Remotes } from "../parts";
import { FieldLabel, Section, ValueChoice, type TabProps } from "./common";

export function RecursionTab({ plan, set, ro, problems }: TabProps) {
  const { pathname } = useLocation();
  const r = plan.server.recursion;
  const pt = (f: string, exact = true) => problemText(problems, f, exact);
  return (
    <>
      <Section
        title="Recursion"
        description="A recursive server looks up any name for its clients (or asks the forwarders) and caches the answers; without recursion BIND only answers for the zones it holds."
      >
        <label className="flex items-center gap-2.5 text-sm text-fg">
          <Switch
            checked={r.enabled}
            disabled={ro}
            label="Recursion"
            onCheckedChange={(v) => set((p) => void (p.server.recursion.enabled = v))}
          />
          {r.enabled ? "Recursion is on" : "Recursion is off: authoritative answers only"}
        </label>
        <FieldError text={[pt("server.recursion"), pt("server.recursion.enabled")].filter(Boolean).join(" ")} />
        <div>
          <FieldLabel
            text="Who may recurse (allow-recursion)"
            help="The clients that may send recursive queries and read the cache. Empty = BIND's default: localhost and localnets."
          />
          <AddressList
            value={r.allow_recursion}
            disabled={ro || !r.enabled}
            invalid={!!pt("server.recursion.allow_recursion", false)}
            onChange={(v) => set((p) => void (p.server.recursion.allow_recursion = v))}
          />
          <FieldError text={pt("server.recursion.allow_recursion", false)} />
        </div>
      </Section>

      <Section
        title="Forwarders"
        description="Servers that receive the recursive queries first, such as an upstream resolver; empty = BIND resolves from the root servers itself."
      >
        <Remotes
          value={r.forwarders}
          disabled={ro}
          addLabel="Add forwarder"
          problems={(i) => pt(`server.recursion.forwarders[${i}]`, false)}
          onChange={(v) =>
            set((p) => {
              p.server.recursion.forwarders = v;
              // forward needs forwarders: drop it with the last one.
              if (!v.length) delete p.server.recursion.forward;
            })
          }
        />
        <div>
          <FieldLabel text="Forward" help="What happens when the forwarders don't answer." />
          <ValueChoice
            name="forward"
            value={r.forward ?? ""}
            terms={VALUE_TERMS.forward}
            order={["", "first", "only"]}
            disabled={ro || !(r.forwarders ?? []).length}
            onChange={(v) =>
              set((p) => {
                if (v) p.server.recursion.forward = v;
                else delete p.server.recursion.forward;
              })
            }
          />
          <FieldError text={pt("server.recursion.forward")} />
        </div>
      </Section>

      <Section title="DNSSEC validation" description="Whether BIND checks the DNSSEC signatures of the answers it resolves.">
        <ValueChoice
          name="dnssec-validation"
          value={r.dnssec_validation}
          terms={VALUE_TERMS.dnssec_validation}
          order={["auto", "yes", "no"]}
          disabled={ro}
          onChange={(v) => set((p) => void (p.server.recursion.dnssec_validation = v))}
        />
        <FieldError text={pt("server.recursion.dnssec_validation")} />
        <p className="text-xs text-fg-subtle">
          Trust anchors for Yes are the trust-anchors statement under{" "}
          <Link to="/server" search={{ tab: "options" }} ignoreBlocker={pathname === "/server"} className="text-accent hover:underline">
            All options
          </Link>
          .
        </p>
      </Section>

      <Section
        title="Who may query (allow-query)"
        description="The clients that may query this server at all, for its own zones and for recursion. Empty = BIND's default: any. Zones can set their own list."
      >
        <AddressList
          value={plan.server.allow_query}
          disabled={ro}
          invalid={!!pt("server.allow_query", false)}
          onChange={(v) => set((p) => void (p.server.allow_query = v))}
        />
        <FieldError text={pt("server.allow_query", false)} />
      </Section>
    </>
  );
}
