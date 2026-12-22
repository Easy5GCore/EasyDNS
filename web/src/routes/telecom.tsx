// Telecom DNS (/telecom): what the paired appliances bring (GET /telecom).
// At the top, where their glue points, what waits to go live and the last
// telecom deployment; then Records (by appliance, zone and rule, each set
// with its reason, scope and status), Conflicts (resolve each), Held
// changes (approve each) and Overrides & notes. Actions start deployments,
// followed here and in Deployments; History (top right) is the DNS
// history, where telecom deployments carry their reason.
import { useState } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { Hourglass, ListTree, Pin, Play, RadioTower, Split } from "lucide-react";
import type { TelecomTab } from "@/lib/routesearch";
import { STATE_TERMS } from "@/lib/dnsreview";
import { CONFLICT_TERMS, TELECOM_TERMS, telecomCounts } from "@/lib/telecom";
import { Page } from "@/components/layout/AppShell";
import { Button, Callout, ErrorBox, PageActionBar, PageHeader, Segmented, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { Explained, TabLabel } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { useDnsAccess } from "@/components/dns/useDnsDraft";
import { JobLine, useSourcesAccess, useTelecom } from "@/components/integrations/common";
import { StatusCard } from "@/components/telecom/StatusCard";
import { RecordsPanel } from "@/components/telecom/RecordsPanel";
import { ConflictsPanel } from "@/components/telecom/ConflictsPanel";
import { HeldPanel } from "@/components/telecom/HeldPanel";
import { OverridesPanel } from "@/components/telecom/OverridesPanel";
import { ManagedCallout } from "@/components/owner/Managed";

function Count({ n, tone }: { n: number; tone: "err" | "warn" | "neutral" }) {
  if (!n) return null;
  const c = tone === "err" ? "bg-err text-white" : tone === "warn" ? "bg-warn text-white" : "bg-surface-3 text-fg-muted";
  return <span className={`ml-0.5 rounded-full px-1.5 text-[10.5px] leading-4 font-semibold ${c}`}>{n}</span>;
}

export function TelecomPage() {
  const search = useSearch({ strict: false }) as { tab?: TelecomTab };
  const navigate = useNavigate();
  const access = useSourcesAccess();
  const dns = useDnsAccess();
  const q = useTelecom(access.read);
  const [job, setJob] = useState<{ id: number; what: string }>();
  const tab = search.tab ?? "records";
  const setTab = (t: TelecomTab) => void navigate({ to: "/telecom", search: t === "records" ? {} : { tab: t }, replace: true });
  const v = q.data;
  const n = telecomCounts(v);
  const onJob = (id: number, what: string) => setJob({ id, what });

  return (
    <Page>
      <PageHeader
        icon={<RadioTower className="size-4.5" />}
        title="Telecom DNS"
        description={
          <>
            The records the paired appliances bring, made from their DNS manifests and kept up to date by sync; their conflicts, held changes and
            overrides. Generated records are <Explained term={TELECOM_TERMS.generatedReadOnly} raw="read-only" badge={false} />; the cores keep
            their own BIND, <Explained term={TELECOM_TERMS.parallel} raw="served in parallel" badge={false} />.
          </>
        }
        actions={dns.read && <HistoryButton kind="dns" />}
      />
      {!access.read && (
        <Callout tone="warn" title="Needs the sources.read permission">
          Your account can't see the paired appliances and their records.
        </Callout>
      )}
      <ManagedCallout area="sources" className="mb-4" />
      <ErrorBox error={q.error} className="mb-4" />
      {job && <JobLine jobId={job.id} what={job.what} onDismiss={() => setJob(undefined)} className="mb-4" />}
      {access.read && !v && !q.error && <Spinner />}
      {v && (
        <>
          <StatusCard v={v} />
          <div className="mb-4 flex justify-center">
            <Segmented<TelecomTab>
              value={tab}
              onChange={setTab}
              options={[
                { value: "records", label: <TabLabel icon={<ListTree />} text="Records" /> },
                {
                  value: "conflicts",
                  label: (
                    <>
                      <TabLabel icon={<Split />} text="Conflicts" />
                      <Count n={v.conflicts.length} tone={n.blocking ? "err" : "warn"} />
                    </>
                  ),
                },
                {
                  value: "held",
                  label: (
                    <>
                      <TabLabel icon={<Hourglass />} text="Held changes" />
                      <Count n={n.held} tone="warn" />
                    </>
                  ),
                },
                {
                  value: "overrides",
                  label: (
                    <>
                      <TabLabel icon={<Pin />} text="Overrides & notes" />
                      <Count n={n.overrides + v.notes.length} tone="neutral" />
                    </>
                  ),
                },
              ]}
            />
          </div>
          {tab === "records" && <RecordsPanel v={v} />}
          {tab === "conflicts" && <ConflictsPanel v={v} onJob={onJob} />}
          {tab === "held" && <HeldPanel v={v} onJob={onJob} />}
          {tab === "overrides" && <OverridesPanel v={v} />}
        </>
      )}
      <PageActionBar>
        {v && <TermBadge t={v.deployed ? STATE_TERMS.deployed : STATE_TERMS.notDeployed} />}
        {n.blocking > 0 && <TermBadge t={{ ...CONFLICT_TERMS.holding, label: `${n.blocking} ${n.blocking === 1 ? "conflict holds" : "conflicts hold"} deployment` }} />}
        {dns.read && (
          <Button variant="primary" size="sm" onClick={() => void navigate({ to: "/deployments", search: { tab: "review" } })}>
            <Play className="size-3.5" /> Review & deploy
          </Button>
        )}
      </PageActionBar>
    </Page>
  );
}
