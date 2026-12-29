// The Deployments page's Pending changes tab: the saved draft against the
// configuration in force (zones, server settings, TSIG keys, views and
// DNSSEC policies), its problems, and the last deployment and last
// known-good one.
import type { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { FileDiff } from "lucide-react";
import { Button, Callout, Card, CardHeader } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { DraftProblems } from "@/components/dns/DnsActionBar";
import { fmtRelative, fmtTime } from "@/lib/utils";
import type { DnsState, DnsStatus } from "@/lib/dnsplan";
import { ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import type { ServerTab } from "@/lib/routesearch";
import { DEPLOY_STATUS_TERMS, PENDING_TERMS, pendingDiff, type PendingItem } from "@/lib/dnsreview";
import { TermBadge } from "./parts";

function Section({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader title={title} description={description} />
      <ul className="divide-y divide-line/70">{children}</ul>
    </Card>
  );
}

function Row({ item, children }: { item: PendingItem; children: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center gap-2 px-4 py-2 text-[13px]">
      <TermBadge t={PENDING_TERMS[item.status]} />
      {children}
      {item.detail && <span className="ml-auto text-[12px] text-fg-muted">{item.detail}</span>}
    </li>
  );
}

export function PendingPanel({ state, status, onReview }: { state: DnsState; status?: DnsStatus; onReview: () => void }) {
  const d = pendingDiff(state.plan, state.applied ?? null);
  const last = status?.last_deploy;
  const good = status?.last_known_good;
  return (
    <div className="space-y-4">
      {!d.deployed ? (
        <Callout tone="info" title="Nothing is deployed yet">
          {state.saved
            ? "The whole saved draft is new: review it, then deploy it to start named."
            : "No draft has been saved yet. The setup wizard walks you through the first one."}
          {!state.saved && (
            <div className="mt-2">
              <Link to="/dns-setup">
                <Button size="sm" variant="outline">
                  Open the DNS setup
                </Button>
              </Link>
            </div>
          )}
        </Callout>
      ) : d.total === 0 ? (
        <Callout tone="ok" title="The saved draft is in force">
          Everything in the saved draft is deployed{state.deployed_at ? ` (since ${fmtRelative(state.deployed_at)})` : ""}. Change zones or server
          settings on their pages, then review and deploy here.
        </Callout>
      ) : (
        <Callout tone="info" title={`The saved draft differs from what is deployed in ${d.total === 1 ? "1 place" : `${d.total} places`}`}>
          Review shows exactly what deploying it writes and reloads, with BIND's checks.
        </Callout>
      )}
      <DraftProblems plan={state.plan} problems={state.problems ?? []} />

      {d.zones.length > 0 && (
        <Section title="Zones" description="Zones the saved draft adds, removes or changes.">
          {d.zones.map((z) => (
            <Row key={z.name} item={z}>
              {z.status === "removed" ? (
                <span className="mono">{z.name}</span>
              ) : (
                <Link to="/zones/$zone" params={{ zone: z.name }} search={{ tab: "records" }} className="mono hover:text-accent">
                  {z.name}
                </Link>
              )}
              <Explained term={ZONE_TYPE_TERMS[z.type as keyof typeof ZONE_TYPE_TERMS]} raw={z.type} />
            </Row>
          ))}
        </Section>
      )}
      {d.server.length > 0 && (
        <Section title="Server settings" description="Settings of the DNS server that change.">
          {d.server.map((s) => (
            <li key={s.field} className="flex flex-wrap items-center gap-2 px-4 py-2 text-[13px]">
              <TermBadge t={PENDING_TERMS.changed} />
              <Link to="/server" search={{ tab: s.tab as ServerTab }} className="hover:text-accent">
                {s.label}
              </Link>
              <span className="mono ml-auto text-[11.5px] text-fg-subtle">{s.field}</span>
            </li>
          ))}
        </Section>
      )}
      {d.keys.length > 0 && (
        <Section title="TSIG keys" description="Keys added, removed or changed (their secrets stay in the secret store and are never shown).">
          {d.keys.map((k) => (
            <Row key={k.name} item={k}>
              <Link to="/server" search={{ tab: "tsig" }} className="mono hover:text-accent">
                {k.name}
              </Link>
            </Row>
          ))}
        </Section>
      )}
      {d.views.length > 0 && (
        <Section title="Views">
          {d.views.map((v) => (
            <Row key={v.name} item={v}>
              <Link to="/server" search={{ tab: "views" }} className="mono hover:text-accent">
                {v.name}
              </Link>
            </Row>
          ))}
        </Section>
      )}
      {d.policies.length > 0 && (
        <Section title="DNSSEC policies">
          {d.policies.map((p) => (
            <Row key={p.name} item={p}>
              <Link to="/dnssec" className="mono hover:text-accent">
                {p.name}
              </Link>
            </Row>
          ))}
        </Section>
      )}

      <Card>
        <CardHeader title="Deployments" description="The latest attempt and the last verified one; the Status section has the details and History rolls back." />
        <ul className="divide-y divide-line/70 text-[13px]">
          {[
            { label: "Last deployment", rec: last },
            { label: "Last known-good", rec: good },
          ].map(({ label, rec }) => (
            <li key={label} className="flex flex-wrap items-center gap-2 px-4 py-2">
              <span className="w-32 shrink-0 text-fg-muted">{label}</span>
              {rec ? (
                <>
                  <TermBadge t={DEPLOY_STATUS_TERMS[rec.status]} />
                  <span className="text-fg-muted" title={fmtTime(rec.started_at)}>
                    {fmtRelative(rec.started_at)}
                    {rec.actor_name ? ` by ${rec.actor_name}` : ""}
                  </span>
                  <Link to="/jobs/$id" params={{ id: String(rec.job_id) }} className="ml-auto text-[12.5px] text-accent hover:underline">
                    Job {rec.job_id}
                  </Link>
                </>
              ) : (
                <span className="text-fg-subtle">none yet</span>
              )}
            </li>
          ))}
        </ul>
      </Card>

      <div className="flex justify-end">
        <Button variant="primary" onClick={onReview}>
          <FileDiff className="size-4" /> Review
        </Button>
      </div>
    </div>
  );
}
