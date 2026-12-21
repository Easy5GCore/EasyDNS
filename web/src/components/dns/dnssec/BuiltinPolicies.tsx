// BIND's built-in DNSSEC policies (default, insecure, none): read-only,
// with what they do and the zones using them.
import { Link } from "@tanstack/react-router";
import { Card, CardHeader } from "@/components/ui";
import type { Plan } from "@/lib/dnsplan";
import { POLICY_TERMS } from "@/lib/dnsterms";
import { BUILTIN_POLICIES, BUILTIN_POLICY_DETAILS, zonesUsing } from "@/lib/dnsdnssec";

export function ZoneLinks({ zones, none }: { zones: readonly string[]; none: string }) {
  if (!zones.length) return <span className="text-fg-subtle">{none}</span>;
  return (
    <span>
      {zones.map((z, i) => (
        <span key={z}>
          {i > 0 && ", "}
          <Link to="/zones/$zone" params={{ zone: z }} search={{ tab: "dnssec" }} className="mono text-accent hover:underline">
            {z}
          </Link>
        </span>
      ))}
    </span>
  );
}

export function BuiltinPolicies({ plan }: { plan: Plan }) {
  return (
    <>
      {BUILTIN_POLICIES.map((name) => {
        const zones = zonesUsing(plan, name);
        return (
          <Card key={name}>
            <CardHeader title={<span className="mono">{name}</span>} description={POLICY_TERMS[name].help} />
            <div className="space-y-2 p-4 text-[12.5px]">
              <p className="text-fg-muted">{BUILTIN_POLICY_DETAILS[name]}</p>
              <p>
                <span className="text-fg-subtle">Zones using it: </span>
                <ZoneLinks zones={zones} none="none" />
              </p>
              <p className="text-[11.5px] text-fg-subtle">Built into BIND: it can't be edited. Define a policy of your own to change any of it.</p>
            </div>
          </Card>
        );
      })}
    </>
  );
}
