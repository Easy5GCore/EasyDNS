// The wizard's Appliances step (Integrated mode): paste the pairing links
// made on the EasyOpen5GS cores, and see each paired appliance and what it
// brings, zone by zone. Pairing merges the appliance's zones into the
// draft at once (the wizard saves its own edits first and reads the draft
// again after); when a plan is in force, auto deploys them as well.
// Skipping is fine: pair later in Integrations → Appliances.
import { Link } from "@tanstack/react-router";
import { Cable } from "lucide-react";
import { SOURCE_POLICY_TERMS, SOURCE_STATE_TERMS, TELECOM_TERMS, purposeTerm, revisionLine, type SourceView } from "@/lib/telecom";
import { Callout, Card, CardHeader, Empty, ErrorBox, Spinner } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { useSources, useSourcesAccess, useTelecom } from "@/components/integrations/common";
import { PairForm } from "@/components/integrations/PairForm";

export function AppliancesStep({
  deployed,
  before,
  onPaired,
}: {
  /** A plan is in force (auto then deploys what an appliance brings). */
  deployed: boolean;
  /** Saves the wizard's edits before pairing; false stops it. */
  before: () => Promise<boolean>;
  onPaired: (s: SourceView) => void;
}) {
  const access = useSourcesAccess();
  const list = useSources(access.read);
  const tv = useTelecom(access.read);
  const sources = list.data?.sources ?? [];
  const brings = (id: string) => tv.data?.sources.find((s) => s.id === id)?.zones ?? [];

  if (!access.read) {
    return (
      <Callout tone="warn" title="Needs the sources.read permission">
        Your account can't see or pair appliances. Go on with the next steps; an administrator can pair them later in Integrations → Appliances.
      </Callout>
    );
  }
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Pair your appliances"
          description="Paste the pairing link made on each EasyOpen5GS core. You can skip this step and pair later in Integrations → Appliances."
        />
        <div className="p-4">
          <PairForm before={before} onPaired={onPaired} />
        </div>
        <p className="border-t border-line px-4 py-2.5 text-[12.5px] text-fg-muted">
          {deployed
            ? "A DNS plan is in force: an appliance's zones join the draft at once, and under Auto-deploy they are deployed too (a telecom deployment, in Deployments and History); Hold keeps them for your approval."
            : "Nothing is deployed yet: an appliance's zones join the draft at once and go live with this setup's deployment, after the review."}{" "}
          The core's name server glue points at this server's{" "}
          <Explained term={TELECOM_TERMS.authAddress} raw="authoritative address" badge={false} /> (Listeners step); the core keeps its own BIND,{" "}
          <Explained term={TELECOM_TERMS.parallel} raw="served in parallel" badge={false} />.
        </p>
      </Card>
      <Card>
        <CardHeader title="Paired appliances" description="Each appliance and the zones it brings to the draft." />
        <ErrorBox error={list.error ?? tv.error} className="m-4" />
        {list.isPending ? (
          <div className="p-4">
            <Spinner />
          </div>
        ) : sources.length === 0 ? (
          <Empty icon={<Cable className="size-6" />} title="None paired yet">
            On the core, open IMS & voice → Pair → EasyDNS, make a link and paste it above.
          </Empty>
        ) : (
          <ul className="divide-y divide-line">
            {sources.map((s) => {
              const zones = brings(s.id);
              return (
                <li key={s.id} className="space-y-1.5 px-4 py-3 text-[13px]">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{s.name}</span>
                    <TermBadge t={SOURCE_STATE_TERMS[s.state]} />
                    <TermBadge t={SOURCE_POLICY_TERMS[s.policy]} />
                    <span className="text-[12.5px] text-fg-muted">
                      {s.product} {s.version} · {revisionLine(s)} · {s.zones} {s.zones === 1 ? "zone" : "zones"}, {s.records}{" "}
                      {s.records === 1 ? "record" : "records"}
                    </span>
                  </div>
                  {s.last_error && <p className="text-[12.5px] text-err">{s.last_error}</p>}
                  {zones.length > 0 && (
                    <ul className="flex flex-wrap gap-x-4 gap-y-1">
                      {zones.map((z) => (
                        <li key={z.zone} className="inline-flex items-center gap-1.5 text-[12.5px]">
                          <span className="mono">{z.zone}</span>
                          <Explained term={purposeTerm(z.purpose)} raw={z.purpose} tone="violet" />
                          <span className="text-fg-muted">{z.rules.reduce((n, r) => n + (r.sets ?? []).length, 0)} sets</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </li>
              );
            })}
          </ul>
        )}
        {sources.length > 0 && (
          <p className="border-t border-line px-4 py-2.5 text-[12.5px] text-fg-muted">
            Every record, its reason and status is in{" "}
            <Link to="/telecom" className="text-accent hover:underline">
              Telecom DNS
            </Link>
            ; the review step shows what the draft changes.
          </p>
        )}
      </Card>
    </div>
  );
}
