// The DNSSEC page: the draft's signing policies (dnssec-policy blocks),
// BIND's built-in ones, and which zones each signs. Zones pick their
// policy on their own DNSSEC section; this page defines the policies.
import { useState } from "react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { BookLock, LockKeyhole, Plus } from "lucide-react";
import { Page } from "@/components/layout/AppShell";
import { Button, Callout, Card, CardHeader, Dialog, Empty, ErrorBox, Field, Input, PageHeader, Spinner, Table, Td, Th } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { SystemTabStack } from "@/components/system/SystemTabStack";
import { useDnsDraft } from "@/components/dns/useDnsDraft";
import { DnsActionBar, DraftProblems, SaveError } from "@/components/dns/DnsActionBar";
import { Explained } from "@/components/dns/parts";
import { SectionLayout } from "@/components/layout/SectionLayout";
import { pickSection } from "@/lib/sectionnav";
import { withSections } from "@/lib/pagesections";
import { PolicyCard } from "@/components/dns/dnssec/PolicyCard";
import { BuiltinPolicies } from "@/components/dns/dnssec/BuiltinPolicies";
import { ValueChoice } from "@/components/dns/server/common";
import type { Plan } from "@/lib/dnsplan";
import { POLICY_TERMS, VALUE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import type { DnssecTab } from "@/lib/routesearch";
import { PRESET_TERMS, newPolicy, policyNameProblem, renamePolicy, zonesUsing, type PolicyPreset } from "@/lib/dnsdnssec";

type Tab = DnssecTab;

export function DnssecPage() {
  const d = useDnsDraft();
  const search = useSearch({ strict: false }) as { tab?: Tab };
  const navigate = useNavigate();
  const policyCount = d.work?.dnssec_policies?.length ?? 0;
  const sections = withSections<Tab>("/dnssec", { policies: { badge: d.work ? policyCount : undefined } });
  const tab: Tab = pickSection(sections, search.tab, "policies") ?? "policies";
  const setTab = (t: Tab) => void navigate({ to: "/dnssec", search: t === "policies" ? {} : { tab: t }, replace: true, ignoreBlocker: true });
  const [adding, setAdding] = useState(false);

  const header = (
    <PageHeader
      icon={<LockKeyhole className="size-4.5" />}
      title="DNSSEC"
      description="Signing policies: which keys BIND makes and rolls for a zone, how it proves names don't exist, and how long signatures last. A zone is signed by choosing a policy on its DNSSEC section; BIND keeps the keys (never shown) in its key directory. Changes go to the DNS draft; nothing is live until you deploy."
      actions={<HistoryButton kind="dns" />}
    />
  );
  if (!d.access.read) {
    return (
      <SectionLayout id="dnssec" title="DNSSEC" sections={sections} current={tab} onSelect={setTab}>
        <Page>
          {header}
          <Callout tone="warn" title="No access">
            DNSSEC needs the dns.read permission.
          </Callout>
        </Page>
      </SectionLayout>
    );
  }
  if (!d.work || !d.state) {
    return (
      <SectionLayout id="dnssec" title="DNSSEC" sections={sections} current={tab} onSelect={setTab}>
        <Page>
          {header}
          <ErrorBox error={d.st.error} />
          {!d.st.error && <Spinner />}
        </Page>
      </SectionLayout>
    );
  }

  const plan = d.work;
  const ro = !d.writable;
  const problems = d.state.problems ?? [];
  const mine = problems.filter((p) => p.field.startsWith("dnssec_policies") || /^zones\[\d+\]\.dnssec/.test(p.field));
  const policies = plan.dnssec_policies ?? [];

  return (
    <SectionLayout id="dnssec" title="DNSSEC" sections={sections} current={tab} onSelect={setTab}>
    <Page>
      {header}
      <SaveError d={d} className="mb-4" />
      <DraftProblems plan={plan} problems={mine} dirty={d.dirty} className="mb-4" />
      <SystemTabStack>
        {tab === "policies" && (
          <>
            {!ro && (
              <div className="flex justify-end">
                <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
                  <Plus className="size-3.5" /> Add policy
                </Button>
              </div>
            )}
            {policies.length === 0 && (
              <Card>
                <Empty icon={<BookLock className="size-6" />} title="No policies of your own">
                  Zones can use BIND's built-in policy <span className="mono">default</span> (one ECDSA key, NSEC) as it
                  is. Add a policy to choose the algorithm, key rolls, NSEC3 or the signature timing.
                </Empty>
              </Card>
            )}
            {policies.map((pol, i) => (
              <PolicyCard
                key={i}
                policy={pol}
                index={i}
                others={policies.filter((_, j) => j !== i).map((x) => x.name)}
                zones={zonesUsing(plan, pol.name)}
                ro={ro}
                problems={problems}
                onChange={(n) => d.set((p) => void (p.dnssec_policies![i] = n))}
                onRename={(to) => d.set((p) => void renamePolicy(p, pol.name, to))}
                onRemove={() =>
                  d.set((p) => {
                    p.dnssec_policies!.splice(i, 1);
                    if (!p.dnssec_policies!.length) delete p.dnssec_policies;
                  })
                }
              />
            ))}
          </>
        )}
        {tab === "builtin" && <BuiltinPolicies plan={plan} />}
        {tab === "zones" && <SignedZones plan={plan} />}
      </SystemTabStack>
      {adding && (
        <AddPolicy
          plan={plan}
          onClose={() => setAdding(false)}
          onAdd={(name, preset) => {
            d.set((p) => void (p.dnssec_policies = [...(p.dnssec_policies ?? []), newPolicy(name, preset)]));
            setAdding(false);
          }}
        />
      )}
      <DnsActionBar d={d} what="DNSSEC" />
    </Page>
    </SectionLayout>
  );
}

function SignedZones({ plan }: { plan: Plan }) {
  const zones = plan.zones ?? [];
  const own = new Set((plan.dnssec_policies ?? []).map((p) => p.name));
  return (
    <Card>
      <CardHeader
        title="Zones and their policies"
        description="Primary and secondary zones can be signed; choose or change a zone's policy on its DNSSEC section."
      />
      <Table>
        <thead>
          <tr>
            <Th>Zone</Th>
            <Th>Type</Th>
            <Th>Policy</Th>
            <Th>Inline signing</Th>
            <Th />
          </tr>
        </thead>
        <tbody>
          {zones.map((z) => {
            const pol = z.dnssec?.policy ?? "";
            const builtin = POLICY_TERMS[pol];
            return (
              <tr key={z.name}>
                <Td className="mono text-[12.5px]">{z.name}</Td>
                <Td>
                  <Explained term={ZONE_TYPE_TERMS[z.type as keyof typeof ZONE_TYPE_TERMS]} raw={z.type} />
                </Td>
                <Td>
                  {!pol ? (
                    <span className="text-fg-subtle">not signed</span>
                  ) : builtin ? (
                    <Explained term={builtin} raw={pol} tone="info" />
                  ) : (
                    <span className="mono text-[12.5px]">
                      {pol}
                      {!own.has(pol) && <span className="ml-1.5 text-err">(no such policy)</span>}
                    </span>
                  )}
                </Td>
                <Td>{pol ? <Explained term={VALUE_TERMS.inline_signing[z.dnssec?.inline_signing ?? ""]} raw={z.dnssec?.inline_signing ?? ""} /> : null}</Td>
                <Td className="text-right">
                  <Link to="/zones/$zone" params={{ zone: z.name }} search={{ tab: "dnssec" }} className="text-[12px] text-accent hover:underline">
                    DNSSEC section
                  </Link>
                </Td>
              </tr>
            );
          })}
          {zones.length === 0 && (
            <tr>
              <Td colSpan={5} className="text-center text-fg-muted">
                No zones yet.
              </Td>
            </tr>
          )}
        </tbody>
      </Table>
    </Card>
  );
}

function AddPolicy({ plan, onClose, onAdd }: { plan: Plan; onClose: () => void; onAdd: (name: string, preset: PolicyPreset) => void }) {
  const [name, setName] = useState("");
  const [preset, setPreset] = useState<PolicyPreset>("csk");
  const [touched, setTouched] = useState(false);
  const problem = policyNameProblem(name, (plan.dnssec_policies ?? []).map((p) => p.name));
  return (
    <Dialog
      open
      onOpenChange={(v) => !v && onClose()}
      title="Add DNSSEC policy"
      wide
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            onClick={() => {
              setTouched(true);
              if (!problem) onAdd(name, preset);
            }}
          >
            Add policy
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <Field label="Name" error={touched ? problem : ""} hint="Zones name it on their DNSSEC section, e.g. ecdsa-csk.">
          <Input className="mono" value={name} autoFocus onChange={(e) => setName(e.target.value.trim())} placeholder="ecdsa-csk" />
        </Field>
        <div>
          <div className="mb-1 text-xs font-medium text-fg-muted">Start from</div>
          <ValueChoice name="preset" value={preset} terms={PRESET_TERMS} order={["csk", "ksk-zsk"]} onChange={(v) => setPreset(v as PolicyPreset)} />
          <p className="mt-1.5 text-xs text-fg-subtle">Every other setting starts at BIND's default; change any of it after adding.</p>
        </div>
      </div>
    </Dialog>
  );
}
