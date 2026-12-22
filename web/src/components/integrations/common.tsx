// What the integration pages share: the paired appliances (GET /sources)
// and the telecom view (GET /telecom) as queries, the user's access, the
// refresh after an action, and the line that follows a deployment job an
// action started (approve, resolve, unpair), as the Deployments page
// follows one (useJob: polling and the job's WebSocket topic).
import { useEffect } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { sourcesAccess } from "@/lib/permissions";
import { jobStatusTerm } from "@/lib/dnsreview";
import { Callout, ErrorBox, Spinner } from "@/components/ui";
import { useJob } from "@/components/config/JobProgress";
import { dnsPlanKey, dnsStatusKey } from "@/components/dns/useDnsDraft";
import { TermBadge } from "@/components/dns/review/parts";
import { useOwnedNote } from "@/components/owner/useOwner";

export const sourcesKey = ["sources"] as const;
export const telecomKey = ["telecom"] as const;

/** useSourcesAccess is what the signed-in user may do with appliances;
 * managed is why pairing, unpairing, tokens and policies are off while an
 * EasyOpen5GS core owns the node ("" otherwise). */
export function useSourcesAccess() {
  const { data } = useMe();
  return { ...sourcesAccess(data?.permissions), managed: useOwnedNote("sources") };
}

/** useSources is GET /sources: the paired appliances. */
export function useSources(enabled = true, refetchInterval: number | false = 10_000) {
  return useQuery({ queryKey: sourcesKey, queryFn: () => unwrap(api.GET("/sources")), enabled, refetchInterval });
}

/** useTelecom is GET /telecom: the records, conflicts, held and waiting changes. */
export function useTelecom(enabled = true, refetchInterval: number | false = 10_000) {
  return useQuery({ queryKey: telecomKey, queryFn: () => unwrap(api.GET("/telecom")), enabled, refetchInterval });
}

/** useRefreshTelecom reads the appliances, the telecom view and the DNS
 * draft and status again (after a pairing, a sync, an approval...). */
export function useRefreshTelecom() {
  const qc = useQueryClient();
  return () => {
    for (const k of [sourcesKey, telecomKey, dnsPlanKey, dnsStatusKey]) void qc.invalidateQueries({ queryKey: k });
  };
}

/** problemOf is an API error's detail (the problem's own words, once). */
export function problemOf(error: unknown, status: number): string {
  const e = error as { detail?: string; title?: string } | undefined;
  if (status === 401) window.dispatchEvent(new CustomEvent("easydns:unauthorized"));
  return e?.detail || e?.title || `HTTP ${status}`;
}

/** JobLine follows the deployment an action started, until it ends; the
 * Deployments page shows its steps and log. */
export function JobLine({ jobId, what, onDismiss, className }: { jobId: number; what: string; onDismiss?: () => void; className?: string }) {
  const { data: job, error } = useJob(jobId);
  const refresh = useRefreshTelecom();
  const done = !!job?.finished_at;
  useEffect(() => {
    if (done) refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [done]);
  const ok = job?.status === "succeeded";
  return (
    <Callout tone={!done ? "info" : ok ? "ok" : "err"} title={`${what}: deployment job ${jobId}`} className={className}>
      <div className="flex flex-wrap items-center gap-2 text-[12.5px]">
        {job ? <TermBadge t={jobStatusTerm(job.status)} /> : <Spinner className="size-3.5" />}
        {job && !done && <span className="text-fg-muted">{job.progress}%</span>}
        {done && <span className={ok ? "text-ok" : "text-err"}>{ok ? "named serves the change." : job?.error || "The deployment failed; the configuration in force before it stays served."}</span>}
        <Link to="/deployments" search={{ tab: "deploy", job: jobId }} className="text-accent hover:underline">
          {done ? "Its steps and log in Deployments" : "Follow it in Deployments"}
        </Link>
        {done && onDismiss && (
          <button type="button" onClick={onDismiss} className="ml-auto rounded p-0.5 text-fg-muted hover:text-fg" aria-label="Dismiss">
            <X className="size-3.5" />
          </button>
        )}
      </div>
      <ErrorBox error={error} className="mt-2" />
    </Callout>
  );
}

/** Facts is a definition list of an item's facts, two columns wide. */
export function Facts({ items }: { items: [React.ReactNode, React.ReactNode][] }) {
  return (
    <dl className="grid gap-x-6 gap-y-2 px-4 py-3 text-[13px] sm:grid-cols-[max-content_1fr] lg:grid-cols-[max-content_1fr_max-content_1fr]">
      {items.map(([k, v], i) => (
        <div key={i} className="contents">
          <dt className="text-fg-muted">{k}</dt>
          <dd className="min-w-0 break-words">{v}</dd>
        </div>
      ))}
    </dl>
  );
}
