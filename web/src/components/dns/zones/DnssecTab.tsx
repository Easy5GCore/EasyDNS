// The DNSSEC tab: which policy signs the zone (BIND's built-ins or the
// plan's own, defined on the DNSSEC page), inline signing, what signing
// does, and the keys the chosen policy uses. Private keys never leave the
// key directory: nothing here shows them.
import { Link } from "@tanstack/react-router";
import { ShieldCheck } from "lucide-react";
import { Callout, Card, CardHeader, Empty, Select, Table, Td, Th } from "@/components/ui";
import { POLICY_TERMS, VALUE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { problemText, zoneFields, type Plan, type PlanProblem, type Zone, type ZoneType } from "@/lib/dnsplan";
import { ALGORITHM_TERMS, BUILTIN_POLICIES, INLINE_SIGNING_VALUES, KEY_ROLE_TERMS, ZONE_FIELD_TERMS, keyLifetime, policyKeys } from "@/lib/dnszones";
import { Explained } from "../parts";
import { FieldBox } from "./common";

export function DnssecTab({
  zone,
  plan,
  si,
  problems,
  writable,
  setZone,
}: {
  zone: Zone;
  plan: Plan;
  si: number;
  problems: readonly PlanProblem[];
  writable: boolean;
  setZone: (fn: (z: Zone) => void) => void;
}) {
  if (!zoneFields(zone).dnssec) {
    return (
      <Card>
        <Empty icon={<ShieldCheck className="size-6" />} title="DNSSEC signs primary and secondary zones">
          A {ZONE_TYPE_TERMS[zone.type as ZoneType]?.label.toLowerCase() ?? zone.type} zone serves no records of its own to sign. Resolving through it still
          validates DNSSEC when the server's validation is on (DNS server, Recursion).
        </Empty>
      </Card>
    );
  }
  const policy = zone.dnssec?.policy ?? "";
  const custom = (plan.dnssec_policies ?? []).map((p) => p.name);
  const keys = policy ? policyKeys(plan, policy) : undefined;
  const pt = (f: string) => (si >= 0 ? problemText(problems, `zones[${si}].dnssec${f}`, false) : "");
  const signed = policy !== "" && policy !== "none";
  const policyHelp = !policy
    ? "No dnssec-policy: the zone is served unsigned."
    : (POLICY_TERMS[policy]?.help ?? (custom.includes(policy) ? `The plan's policy ${policy}, defined on the DNSSEC page.` : `There is no policy named ${policy}.`));

  return (
    <fieldset disabled={!writable} className="min-w-0 space-y-4">
      <Card>
        <CardHeader title="Signing" description={ZONE_FIELD_TERMS.dnssec.help} />
        <div className="grid gap-4 p-4 sm:grid-cols-2">
          <FieldBox label="DNSSEC policy" help="The key and signing policy (dnssec-policy) BIND applies to the zone." hint={policyHelp} error={pt(".policy")}>
            <Select
              className="text-[13px]"
              value={policy}
              aria-label="DNSSEC policy"
              onChange={(e) =>
                setZone((z) => {
                  const v = e.target.value;
                  if (!v) delete z.dnssec;
                  else z.dnssec = { ...(z.dnssec ?? {}), policy: v };
                })
              }
            >
              <option value="">Not signed (no policy)</option>
              <optgroup label="BIND's built-in policies">
                {BUILTIN_POLICIES.map((p) => (
                  <option key={p} value={p}>
                    {POLICY_TERMS[p].label}
                  </option>
                ))}
              </optgroup>
              {custom.length > 0 && (
                <optgroup label="This plan's policies">
                  {custom.map((p) => (
                    <option key={p} value={p}>
                      {p}
                    </option>
                  ))}
                </optgroup>
              )}
              {policy && !custom.includes(policy) && !(BUILTIN_POLICIES as readonly string[]).includes(policy) && <option value={policy}>{policy} (not defined)</option>}
            </Select>
          </FieldBox>
          {policy && (
            <FieldBox label="Inline signing" help="Whether BIND keeps the zone file unsigned and serves a signed copy beside it." hint={VALUE_TERMS.inline_signing[zone.dnssec?.inline_signing ?? ""]?.help} error={pt(".inline_signing")}>
              <Select
                className="text-[13px]"
                value={zone.dnssec?.inline_signing ?? ""}
                aria-label="Inline signing"
                onChange={(e) =>
                  setZone((z) => {
                    if (!z.dnssec) return;
                    if (e.target.value) z.dnssec.inline_signing = e.target.value;
                    else delete z.dnssec.inline_signing;
                  })
                }
              >
                {INLINE_SIGNING_VALUES.map((v) => (
                  <option key={v} value={v}>
                    {VALUE_TERMS.inline_signing[v].label}
                  </option>
                ))}
              </Select>
            </FieldBox>
          )}
        </div>
        <p className="border-t border-line px-4 py-2 text-[12px] text-fg-muted">
          Policies are defined on the{" "}
          <Link to="/dnssec" className="text-accent hover:underline">
            DNSSEC
          </Link>{" "}
          page: keys, algorithms, lifetimes, NSEC or NSEC3, signature timers.
          {zone.type === "secondary" && signed && " A secondary zone is signed inline: BIND signs its copy of each transfer, leaving the primary's data untouched."}
        </p>
      </Card>

      {signed && (
        <Callout tone="info" title="What signing does">
          BIND creates the policy's keys in its key directory on this appliance, signs every record set of the zone, re-signs before signatures expire and
          rolls the keys on the policy's schedule. Resolvers trust the signatures once the parent zone holds a DS record of the zone's KSK or CSK: give the
          parent's operator (the registrar) that DS when the keys are first published, and again after a KSK roll. Private keys never leave the key
          directory and are never shown here, in the API or in logs.
        </Callout>
      )}
      {policy === "insecure" && (
        <Callout tone="warn" title="Unsigning">
          {POLICY_TERMS.insecure.help} Remove the DS from the parent first; once it has expired from caches, switch the zone to no policy.
        </Callout>
      )}

      {signed && (
        <Card>
          <CardHeader title="Keys the policy uses" description="Read-only here; a policy's keys are changed on the DNSSEC page and apply to every zone using it." />
          {keys === undefined ? (
            <Callout tone="warn" title={`There is no policy named ${policy}`} className="m-4">
              Define it on the DNSSEC page or pick another policy.
            </Callout>
          ) : (
            <Table>
              <thead>
                <tr>
                  <Th>Role</Th>
                  <Th>Algorithm</Th>
                  <Th>Key size</Th>
                  <Th>Lifetime</Th>
                </tr>
              </thead>
              <tbody>
                {keys.map((k, i) => (
                  <tr key={i}>
                    <Td>
                      <Explained term={KEY_ROLE_TERMS[k.role]} raw={k.role} tone="accent" />
                    </Td>
                    <Td>
                      <Explained term={ALGORITHM_TERMS[k.algorithm]} raw={k.algorithm} badge={false} className="mono text-[12.5px]" />
                    </Td>
                    <Td className="text-[12.5px] text-fg-muted">{k.bits ? `${k.bits} bits` : "the algorithm's default"}</Td>
                    <Td className="text-[12.5px] text-fg-muted">{keyLifetime(k.lifetime)}</Td>
                  </tr>
                ))}
                {!keys.length && (
                  <tr>
                    <Td colSpan={4} className="text-[12.5px] text-fg-muted">
                      The policy defines no keys.
                    </Td>
                  </tr>
                )}
              </tbody>
            </Table>
          )}
        </Card>
      )}
    </fieldset>
  );
}
