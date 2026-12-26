import { Link } from "@tanstack/react-router";
import { useLiveQuery } from "@/lib/live";
import { useQuery } from "@tanstack/react-query";
import { CircleAlert, FileCog, Gauge, ListChecks, Server } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { actorLabel } from "@/lib/labels";
import { serviceCounts } from "@/lib/servicegroups";
import { fmtRelative } from "@/lib/utils";
import { Page } from "@/components/layout/AppShell";
import { Badge, Card, CardHeader, Empty, PageHeader } from "@/components/ui";
import { jobStatusLabel, jobTone } from "@/components/config/JobProgress";
import { OSUpdatesBanner } from "@/components/system/OSUpdates";
import { HostCard } from "@/components/overview/HostCard";
import { Cell, N, Split, SplitCard, drill } from "@/components/overview/parts";
import { useServices } from "@/routes/services";
import { useDnsStatus } from "@/components/dns/useDnsDraft";
import { DnsServerCard } from "@/components/dns/review/DnsServerCard";
import { SetupHero } from "@/components/dns/wizard/SetupHero";
import { ManagedHero } from "@/components/owner/Managed";
import { useOwner } from "@/components/owner/useOwner";
import { onManagedPath } from "@/lib/owner";

export function OverviewPage() {
  const can = useCan();
  const dnsRead = can("dns.read");
  const dns = useDnsStatus(dnsRead);
  // On the managed path the core sets the server up: no DNS setup hero.
  const managed = onManagedPath(useOwner().data);
  return (
    <Page>
      <PageHeader
        icon={<Gauge className="size-4.5" />}
        title="Overview"
        description="This appliance at a glance: the DNS server, the host, the services EasyDNS manages, and the latest jobs and configuration changes."
      />
      <OSUpdatesBanner />
      {dnsRead && dns.data && !dns.data.deployed && (managed ? <ManagedHero /> : <SetupHero canOpen={dnsRead} />)}
      {dnsRead && <DnsServerCard status={dns.data} error={dns.error} />}
      <HostCard />
      {can("services.read") && <ServicesCard />}
      <Recent />
    </Page>
  );
}

/** ServicesCard counts the managed units by state (GET /services). */
function ServicesCard() {
  const q = useServices();
  const c = q.data ? serviceCounts(q.data) : undefined;
  return (
    <SplitCard
      className="mb-4"
      icon={<Server />}
      title="Services"
      link={
        <Link to="/health" className={drill}>
          Health
        </Link>
      }
    >
      <Split className="grid-cols-2 xl:grid-cols-4">
        <Cell
          label="Running"
          value={
            c ? (
              <span>
                {c.running}
                <span className="text-fg-subtle">/{c.expected}</span>
              </span>
            ) : (
              "—"
            )
          }
          muted={!c}
          tone={c && c.running === c.expected ? "ok" : "neutral"}
          sub={c ? (c.running === c.expected ? "every expected unit runs" : "see Health") : undefined}
          tip="Units EasyDNS manages that run, out of those that should: units not started at boot and on-demand units are not counted."
        />
        <Cell
          label="Failed"
          value={c ? c.failed.length : "—"}
          muted={!c}
          tone={c ? (c.failed.length > 0 ? "err" : "ok") : "neutral"}
          icon={<CircleAlert />}
          sub={c ? (c.failed.length ? c.failed.join(", ") : "none") : undefined}
          tip="Units systemd reports as failed: they stopped with an error or kept crashing. Their logs say why."
        />
        <Cell
          label="Stopped"
          value={c ? c.stopped.length : "—"}
          muted={!c}
          tone={c && c.stopped.length > 0 ? "warn" : "neutral"}
          sub={c ? (c.stopped.length ? c.stopped.join(", ") : "none") : undefined}
          tip="Units that start at boot but are not running now: stopped by hand, or not started yet."
        />
        <Cell
          label="Restarts"
          value={c ? c.restarts : "—"}
          muted={!c}
          tone={c && c.restarts > 0 ? "warn" : "neutral"}
          sub={
            c ? (
              <>
                by systemd, over <N>{c.units}</N> units
              </>
            ) : undefined
          }
          tip="How many times systemd restarted the units by itself after they exited, counted since each unit was last started: a growing number is a unit that keeps crashing."
        />
      </Split>
    </SplitCard>
  );
}

/** Recent is the latest jobs and configuration changes. */
function Recent() {
  const can = useCan();
  const jobsAll = useLiveQuery({
    topic: "status:jobs",
    queryKey: ["jobs"],
    queryFn: () => unwrap(api.GET("/jobs", { params: { query: { limit: 200 } } })),
    enabled: can("jobs.read"),
  });
  const jobs = { ...jobsAll, data: jobsAll.data?.slice(0, 8) };
  const changes = useQuery({
    queryKey: ["changes", "recent"],
    queryFn: () => unwrap(api.GET("/config/changes", { params: { query: { limit: 8 } } })),
    enabled: can("config.read"),
  });
  return (
    <div className="grid items-start gap-4 xl:grid-cols-2">
      {can("jobs.read") && (
        <Card>
          <CardHeader
            title="Recent jobs"
            actions={
              <Link to="/jobs" className="text-[12.5px] text-accent hover:underline">
                All jobs
              </Link>
            }
          />
          <ul className="divide-y divide-line/70">
            {(jobs.data ?? []).map((j) => (
              <li key={j.id}>
                <Link
                  to="/jobs/$id"
                  params={{ id: String(j.id) }}
                  className="flex items-center gap-3 px-4 py-2 hover:bg-surface-2/60"
                >
                  <ListChecks className="size-3.5 shrink-0 text-fg-subtle" />
                  <span className="min-w-0 flex-1 truncate text-[13px]">{j.title}</span>
                  <Badge tone={jobTone(j.status)}>{jobStatusLabel[j.status] ?? j.status}</Badge>
                  <span className="w-16 shrink-0 text-right text-[11.5px] text-fg-subtle">{fmtRelative(j.created_at)}</span>
                </Link>
              </li>
            ))}
            {jobs.data?.length === 0 && <Empty title="No jobs yet" />}
          </ul>
        </Card>
      )}
      {can("config.read") && (
        <Card>
          <CardHeader title="Configuration changes" />
          <ul className="divide-y divide-line/70">
            {(changes.data ?? []).map((ch) => (
              <li key={ch.id} className="flex items-center gap-3 px-4 py-2">
                <FileCog className="size-3.5 shrink-0 text-fg-subtle" />
                <Link
                  to="/config/$component"
                  params={{ component: ch.component }}
                  className="shrink-0 text-[13px] hover:text-accent"
                >
                  {ch.component}
                </Link>
                <span className="min-w-0 flex-1 truncate text-[12px] text-fg-muted">
                  {[actorLabel(ch.author_name), ch.reason].filter(Boolean).join(" · ")}
                </span>
                <Badge tone={ch.status === "applied" || ch.status === "deployed" ? "ok" : "err"}>
                  {ch.status.replace("_", " ")}
                </Badge>
                <span className="w-16 shrink-0 text-right text-[11.5px] text-fg-subtle">{fmtRelative(ch.created_at)}</span>
              </li>
            ))}
            {changes.data?.length === 0 && <Empty title="No changes applied yet" />}
          </ul>
        </Card>
      )}
    </div>
  );
}
