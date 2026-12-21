// A deployment as it runs: the job's steps (useJob), the live event log
// (useJobEvents, JobTimeline), then its outcome (the deployment record:
// verified, failed, failed and restored) and what named serves now, from
// a fresh GET /dns/status.
import { useEffect, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap } from "@/lib/api";
import { DEPLOY_STATUS_TERMS, deployOfJob, jobStatusTerm } from "@/lib/dnsreview";
import { Button, Card, CardHeader, Empty, ErrorBox, Spinner } from "@/components/ui";
import { JobSteps, useJob } from "@/components/config/JobProgress";
import { JobTimeline, useJobEvents } from "@/components/jobs/JobLog";
import { dnsPlanKey, dnsStatusKey, useDnsAccess } from "@/components/dns/useDnsDraft";
import { NamedLine, ZonesTable } from "./Status";
import { TermBadge } from "./parts";

export function DeployStep({
  jobId,
  onBack,
  success,
  empty,
}: {
  jobId?: number;
  /** Back to the review (after a failure). */
  onBack?: () => void;
  /** What to offer once the deployment is verified (links). */
  success?: ReactNode;
  /** Shown when there is no deployment to follow. */
  empty?: ReactNode;
}) {
  if (!jobId) {
    return (
      <Card>
        <Empty title="No deployment to follow">{empty}</Empty>
      </Card>
    );
  }
  return <Follow key={jobId} jobId={jobId} onBack={onBack} success={success} />;
}

function Follow({ jobId, onBack, success }: { jobId: number; onBack?: () => void; success?: ReactNode }) {
  const qc = useQueryClient();
  const access = useDnsAccess();
  const { data: job, error } = useJob(jobId);
  const done = !!job?.finished_at;
  const ev = useJobEvents(jobId, !!job && !done);
  // The deployment's record is finished just after its job: read the
  // status quickly until it is.
  const status = useQuery({
    queryKey: dnsStatusKey,
    queryFn: () => unwrap(api.GET("/dns/status")),
    enabled: access.read,
    refetchInterval: (q) => {
      const rec = deployOfJob(q.state.data, jobId);
      return !done || !rec || rec.status === "running" ? 2000 : 10_000;
    },
  });
  useEffect(() => {
    if (!done) return;
    void qc.invalidateQueries({ queryKey: dnsStatusKey });
    void qc.invalidateQueries({ queryKey: dnsPlanKey });
  }, [done, qc]);

  if (error) return <ErrorBox error={error} />;
  if (!job) return <Spinner />;
  const rec = deployOfJob(status.data, jobId);
  const outcome = rec && rec.status !== "running" ? DEPLOY_STATUS_TERMS[rec.status] : undefined;
  const ok = job.status === "succeeded";

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title={job.title}
          actions={
            <>
              <TermBadge t={jobStatusTerm(job.status)} />
              <span className="text-[12px] text-fg-muted">{job.progress}%</span>
              <Link to="/jobs/$id" params={{ id: String(job.id) }} className="text-[12.5px] text-accent hover:underline">
                Job {job.id}: full log
              </Link>
            </>
          }
        />
        <div className="p-3">
          <JobSteps job={job} />
        </div>
        {done && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                {outcome ? <TermBadge t={outcome} /> : <Spinner className="size-3.5" />}
                <span className={ok ? "text-ok" : "text-err"}>
                  {ok
                    ? "named serves the new configuration."
                    : job.error || "The deployment failed; the previous configuration is in force."}
                </span>
              </div>
              {outcome && <p className="text-[12.5px] text-fg-muted">{outcome.help}</p>}
            </div>
            <div className="flex gap-2">
              {!ok && onBack && (
                <Button variant="outline" size="sm" onClick={onBack}>
                  Back to review
                </Button>
              )}
              {ok && success}
            </div>
          </div>
        )}
      </Card>
      {done && status.data && (
        <Card>
          <CardHeader title="What runs now" description="named and every zone in force, read again after the deployment." />
          <div className="px-4 py-3">
            <NamedLine named={status.data.named} />
          </div>
          <div className="border-t border-line">
            <ZonesTable status={status.data} />
          </div>
        </Card>
      )}
      <Card>
        <CardHeader title="Live log" description={done ? "Everything the deployment did, step by step." : "Follows the deployment as it runs."} />
        <div className="p-3">
          <JobTimeline job={job} events={ev.events} loading={ev.loading} error={ev.error} />
        </div>
      </Card>
    </div>
  );
}
