// The DNS pages' bottom bar (state badges, Discard, Save draft, Review &
// deploy, centred) and the saved draft's problems callout, as on the
// siblings' core pages. Review & deploy saves, then opens the review on
// Deployments.
import { Link, useRouterState } from "@tanstack/react-router";
import { toast } from "sonner";
import { Play, RefreshCw, Save, Undo2 } from "lucide-react";
import { Badge, Button, Callout, Confirm, Dot, ErrorBox, PageActionBar } from "@/components/ui";
import { draftProblemsTitle, problemPlace, type Plan, type PlanProblem } from "@/lib/dnsplan";
import type { ServerTab, ZoneTab } from "@/lib/routesearch";
import { zoneParam } from "@/lib/dnszones";
import type { DnsDraft } from "./useDnsDraft";

export function DnsActionBar({ d, what = "DNS" }: { d: DnsDraft; what?: string }) {
  const state = d.state;
  return (
    <>
      <PageActionBar>
        {state?.deployed ? <Badge tone="ok">deployed</Badge> : <Badge>not deployed</Badge>}
        {state?.pending && !d.dirty && (
          <Badge tone="info">
            <Dot tone="info" /> saved, not deployed
          </Badge>
        )}
        {!d.writable && <Badge>read-only</Badge>}
        {d.dirty && (
          <Badge tone="warn">
            <Dot tone="warn" /> unsaved changes
          </Badge>
        )}
        {d.writable && d.dirty && (
          <Button variant="ghost" size="sm" onClick={d.discard} disabled={d.save.isPending}>
            <Undo2 className="size-3.5" /> Discard
          </Button>
        )}
        {d.writable && (
          <Button
            variant="outline"
            size="sm"
            disabled={!d.dirty}
            loading={d.save.isPending && !d.toReview}
            onClick={() => d.save.mutate(d.work!, { onSuccess: () => toast.success("Draft saved. Review & deploy to make it live.") })}
          >
            <Save className="size-3.5" /> Save draft
          </Button>
        )}
        {d.writable && (
          <Button variant="primary" size="sm" loading={d.toReview} disabled={!d.dirty && !state?.pending && state?.deployed} onClick={() => void d.review()}>
            <Play className="size-3.5" /> Review & deploy
          </Button>
        )}
      </PageActionBar>
      <Confirm
        open={d.blocker.status === "blocked"}
        onOpenChange={(v) => !v && d.blocker.reset?.()}
        title="Leave without saving?"
        confirmLabel="Discard changes"
        danger
        onConfirm={() => d.blocker.proceed?.()}
      >
        Your {what} changes are not saved and will be lost.
      </Confirm>
    </>
  );
}

/** SaveError shows a failed save; a 412 offers to read the draft again. */
export function SaveError({ d, className }: { d: DnsDraft; className?: string }) {
  if (!d.save.error) return null;
  if (d.stale) {
    return (
      <Callout tone="warn" title="The draft changed since this page read it" className={className}>
        Someone saved the DNS draft in the meantime (another page, another user or the API). Load it again to see
        their changes; your edits on this page are dropped.
        <div className="mt-2">
          <Button size="sm" variant="outline" onClick={() => void d.reload()}>
            <RefreshCw className="size-3.5" /> Load the draft again
          </Button>
        </div>
      </Callout>
    );
  }
  return <ErrorBox error={d.save.error} className={className} />;
}

/** DraftProblems lists the saved draft's problems, each with a link to
 * where it is fixed; filter keeps the ones a page shows. */
export function DraftProblems({
  plan,
  problems,
  dirty,
  className,
}: {
  plan?: Plan;
  problems: readonly PlanProblem[];
  dirty?: boolean;
  className?: string;
}) {
  if (!problems.length) return null;
  const errors = problems.some((p) => p.severity === "error");
  return (
    <Callout tone={errors ? "warn" : "info"} title={draftProblemsTitle(problems)} className={className}>
      <ProblemList plan={plan} problems={problems} />
      <p className="mt-1.5 text-xs text-fg-muted">
        {errors ? "Deployment refuses a draft with errors." : "Warnings don't stop a deployment."}
        {dirty && " These are the saved settings: save to check your changes."}
      </p>
    </Callout>
  );
}

export function ProblemList({ plan, problems }: { plan?: Plan; problems: readonly PlanProblem[] }) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  // A link to another tab (or zone) of the page that is open keeps the
  // page's working copy: no "Leave without saving?" for it.
  const onZone = path.startsWith("/zones/");
  const onServer = path === "/server";
  const seen = new Set<string>();
  return (
    <ul className="list-disc space-y-0.5 pl-5">
      {problems
        .filter((p) => {
          const k = p.field + "\0" + p.message;
          if (seen.has(k)) return false;
          seen.add(k);
          return true;
        })
        .map((p, i) => {
          const at = problemPlace(plan, p.field);
          return (
            <li key={i}>
              {p.message}{" "}
              <span className="mono text-[11.5px] text-fg-subtle">{p.field}</span>{" "}
              {at.to === "/zones/$zone" && at.zone ? (
                <Link to="/zones/$zone" params={{ zone: zoneParam(at.zone) }} search={{ tab: at.tab as ZoneTab }} ignoreBlocker={onZone} className="text-[12px] text-accent hover:underline">
                  Fix in {at.label}
                </Link>
              ) : at.to === "/server" ? (
                <Link to="/server" search={{ tab: at.tab as ServerTab }} ignoreBlocker={onServer} className="text-[12px] text-accent hover:underline">
                  Fix in {at.label}
                </Link>
              ) : (
                <Link to={at.to} className="text-[12px] text-accent hover:underline">
                  Fix in {at.label}
                </Link>
              )}
            </li>
          );
        })}
    </ul>
  );
}
