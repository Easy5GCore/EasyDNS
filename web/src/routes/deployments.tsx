// Deployments: the saved DNS draft against what runs (Pending changes), its
// review with BIND's checks and Deploy (Review), the deployment as it runs
// (Deploy, ?job=), and what named serves now (Status). History, top right,
// lists every deployed version and rolls back to one. Every DNS page's
// Review & deploy saves its draft and lands on the Review tab. Held
// telecom changes and the conflicts that hold deployment wait here too
// (TelecomWaitingCard), with Approve.
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Activity, FileDiff, ListChecks, Play, Rocket } from "lucide-react";
import type { DeploymentTab } from "@/lib/routesearch";
import { STATE_TERMS } from "@/lib/dnsreview";
import { Page } from "@/components/layout/AppShell";
import { Button, Callout, ErrorBox, PageActionBar, PageHeader, Segmented, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { TabLabel } from "@/components/dns/parts";
import { useDnsAccess, useDnsPlan, useDnsStatus } from "@/components/dns/useDnsDraft";
import { Review } from "@/components/dns/review/Review";
import { DeployStep } from "@/components/dns/review/DeployStep";
import { PendingPanel } from "@/components/dns/review/Pending";
import { StatusPanel } from "@/components/dns/review/Status";
import { TermBadge } from "@/components/dns/review/parts";
import { TelecomWaitingCard } from "@/components/telecom/DeploymentsCard";

const tabs: { value: DeploymentTab; label: React.ReactNode }[] = [
  { value: "pending", label: <TabLabel icon={<ListChecks />} text="Pending changes" /> },
  { value: "review", label: <TabLabel icon={<FileDiff />} text="Review" /> },
  { value: "deploy", label: <TabLabel icon={<Play />} text="Deploy" /> },
  { value: "status", label: <TabLabel icon={<Activity />} text="Status" /> },
];

export function DeploymentsPage() {
  const search = useSearch({ strict: false }) as { tab?: DeploymentTab; job?: number };
  const navigate = useNavigate();
  const access = useDnsAccess();
  const st = useDnsPlan(access.read);
  const status = useDnsStatus(10_000, access.read);
  const tab = search.tab ?? "pending";
  const state = st.data?.state;
  const running = status.data?.running || undefined;
  const go = (t: DeploymentTab, job?: number) =>
    void navigate({ to: "/deployments", search: job ? { tab: t, job } : { tab: t }, replace: t === tab && !job });
  // The deployment the Deploy tab follows: the one in the URL, else the
  // one running, else the last one.
  const follow = search.job ?? running ?? status.data?.last_deploy?.job_id;

  return (
    <Page>
      <PageHeader
        icon={<Rocket className="size-4.5" />}
        title="Deployments"
        description="What the saved draft changes, BIND's checks and the deployment itself, then what named serves now. History rolls back to any deployed version."
        actions={access.read && <HistoryButton kind="dns" />}
      />
      {!access.read && <Callout tone="warn" title="Needs the dns.read permission">Your account can't read the DNS configuration.</Callout>}
      <ErrorBox error={st.error ?? status.error} className="mb-4" />
      {running && tab !== "deploy" && (
        <Callout tone="info" title={`A deployment is running (job ${running})`} className="mb-4">
          <button type="button" className="text-accent hover:underline" onClick={() => go("deploy", running)}>
            Follow it
          </button>
        </Callout>
      )}

      {access.read && <TelecomWaitingCard onJob={(j) => go("deploy", j)} />}

      <div className="mb-4 flex justify-center">
        <Segmented<DeploymentTab> value={tab} onChange={(t) => go(t, t === "deploy" ? search.job : undefined)} options={tabs} />
      </div>

      {access.read && (
        <>
          {tab === "pending" &&
            (state ? <PendingPanel state={state} status={status.data} onReview={() => go("review")} /> : !st.error && <Spinner />)}
          {tab === "review" && <Review onDeployed={(j) => go("deploy", j)} onFollow={(j) => go("deploy", j)} />}
          {tab === "deploy" && (
            <DeployStep
              jobId={follow}
              onBack={() => go("review")}
              success={
                <>
                  <Button size="sm" variant="secondary" onClick={() => go("status")}>
                    Status
                  </Button>
                  <Link to="/zones">
                    <Button size="sm" variant="primary">
                      Zones
                    </Button>
                  </Link>
                </>
              }
              empty={
                <Button size="sm" variant="outline" className="mt-2" onClick={() => go("review")}>
                  Review the draft
                </Button>
              }
            />
          )}
          {tab === "status" && (status.data ? <StatusPanel status={status.data} onFollow={(j) => go("deploy", j)} /> : !status.error && <Spinner />)}
        </>
      )}

      <PageActionBar>
        {state && <TermBadge t={state.deployed ? STATE_TERMS.deployed : STATE_TERMS.notDeployed} />}
        {state?.pending && state.saved && <TermBadge t={STATE_TERMS.pending} />}
        {!access.write && <TermBadge t={STATE_TERMS.readOnly} />}
        {access.read && (
          <Button variant="primary" size="sm" disabled={tab === "review"} onClick={() => go("review")}>
            <Play className="size-3.5" /> Review & deploy
          </Button>
        )}
      </PageActionBar>
    </Page>
  );
}
