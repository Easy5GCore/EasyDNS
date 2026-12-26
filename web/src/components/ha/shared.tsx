// Shared pieces of the High availability page: its queries, the step list
// of a pairing or an operation (adopt, join, dissolve...), the pair deploy's
// Bring the standby up to date, and an error box that explains HA codes.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLiveQuery } from "@/lib/live";
import { CheckCircle2, Circle, CircleX, Loader2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, unwrap, type Schemas } from "@/lib/api";
import { haErrorHelp, pairDeployView, progressView, stepTone, type PairStateLike, type ProgressLike } from "@/lib/hapage";
import { HA_READ, HA_WRITE } from "@/lib/permissions";
import { useCan } from "@/lib/auth";
import { useOwnedNote } from "@/components/owner/useOwner";
import { Badge, ErrorBox } from "@/components/ui";
import { cn } from "@/lib/utils";

export type HASettings = Schemas["HASettingsBody"];
export type HAPairing = Schemas["HAPairingBody"];
export type HAEvent = Schemas["HAEvent"];
export type Progress = Schemas["Progress"];

export type HAPairState = Schemas["HAPairState"];

/** The product's words (the components are ported from EasyOpen5GS's). */
export const PRODUCT = { name: "EasyDNS", agent: "easydns-agent", what: "DNS" };

/** The permissions the page checks (the server enforces them). */
export const PERM = { read: HA_READ, write: HA_WRITE };

/** useHAWrite: the HA page's controls are on (ha.write, and no EasyOpen5GS owns the node: then only its owner token changes HA). */
export function useHAWrite(): boolean {
  const can = useCan();
  const managed = useOwnedNote("ha");
  return can(PERM.write) && !managed;
}

export function useHAStatus(poll = 2_000) {
  return useLiveQuery({ topic: "status:ha", queryKey: ["ha-status"], queryFn: () => unwrap(api.GET("/ha/status")), fallbackInterval: poll });
}

/** The pair's settings; a standby does not serve them (enabled false there). */
export function useHASettings(enabled = true) {
  return useLiveQuery({ topic: "status:ha-settings", queryKey: ["ha-settings"], queryFn: () => unwrap(api.GET("/ha/settings")), enabled });
}

/** What a single node still needs before it can pair (GET /ha/prerequisites). */
export function useHAPrerequisites(enabled = true) {
  return useLiveQuery({ topic: "status:ha-prerequisites", queryKey: ["ha-prerequisites"], queryFn: () => unwrap(api.GET("/ha/prerequisites")), enabled });
}

/**
 * useStandbySync is Bring the standby up to date (POST /ha/standby/sync): the
 * active node asks the standby to render the DNS version in force now and
 * answers the pair deploy's state with the standby's report.
 */
export function useStandbySync() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => unwrap(api.POST("/ha/standby/sync")),
    onSuccess: (p) => {
      const v = pairDeployView(p as PairStateLike);
      if (v.tone === "ok") toast.success(v.text);
      else toast.warning(v.text);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["ha-status"] });
      void qc.invalidateQueries({ queryKey: ["ha-events"] });
    },
  });
}

/** HAErrorBox is the error box with the explanation of an HA error code. */
export function HAErrorBox({ error, className }: { error: unknown; className?: string }) {
  if (!error) return null;
  const help = error instanceof ApiError ? haErrorHelp(error.code) : "";
  return (
    <div className={className}>
      <ErrorBox error={error} />
      {help && <p className="mt-1 text-[12px] text-fg-muted">{help}</p>}
    </div>
  );
}

export function useHAPairing(poll: number | false = 3_000) {
  return useLiveQuery({ topic: "status:ha-pairing", queryKey: ["ha-pairing"], queryFn: () => unwrap(api.GET("/ha/pairing")), fallbackInterval: poll || undefined });
}

export function useHAEvents(kind: "all" | "role" | "alert" | "action" = "all", days = 14) {
  return useQuery({
    queryKey: ["ha-events", kind, days],
    queryFn: () => unwrap(api.GET("/ha/events", { params: { query: { kind, days, limit: 500 } } })),
    refetchInterval: 5_000,
  });
}

const icon = (state: string) => {
  switch (state) {
    case "done":
      return <CheckCircle2 className="size-4 text-ok" />;
    case "running":
      return <Loader2 className="size-4 animate-spin text-info" />;
    case "failed":
      return <CircleX className="size-4 text-err" />;
    default:
      return <Circle className="size-4 text-fg-subtle" />;
  }
};

/**
 * ProgressSteps lists a command's steps with their state, what each disrupts
 * and its notes (the same lines the CLI prints; never a secret).
 */
export function ProgressSteps({ progress, title, compact }: { progress?: ProgressLike | null; title?: string; compact?: boolean }) {
  if (!progress || progress.steps.length === 0) return null;
  const v = progressView(progress);
  return (
    <div className="min-w-0">
      <div className="mb-2 flex flex-wrap items-center gap-2 text-[13px]">
        {title && <span className="font-medium">{title}</span>}
        <Badge tone={progress.state === "failed" ? "err" : progress.state === "done" ? "ok" : progress.state === "running" ? "info" : "neutral"}>
          {progress.dry_run ? "dry run" : progress.state}
        </Badge>
        {!progress.dry_run && (
          <span className="text-fg-muted">
            {v.done} of {v.total} steps
          </span>
        )}
      </div>
      {!progress.dry_run && progress.state === "running" && (
        <div className="mb-2 h-1.5 overflow-hidden rounded-full bg-surface-2" role="progressbar" aria-valuenow={v.pct} aria-valuemin={0} aria-valuemax={100}>
          <div className="h-full bg-accent transition-all" style={{ width: `${v.pct}%` }} />
        </div>
      )}
      <ol className="space-y-1.5">
        {progress.steps.map((s, i) => (
          <li key={`${i}-${s.name}`} className={cn("flex gap-2 text-[13px]", stepTone(s.state) === "neutral" && !progress.dry_run && "text-fg-muted")}>
            <span className="mt-0.5 shrink-0">{progress.dry_run ? <span className="mono text-[11px] text-fg-subtle">{i + 1}.</span> : icon(s.state)}</span>
            <div className="min-w-0">
              <div>{s.name}</div>
              {s.disrupts && <div className="text-[12px] text-warn">Disrupts: {s.disrupts}</div>}
              {!compact &&
                (s.notes ?? []).map((n, j) => (
                  <div key={j} className="text-[12px] break-words text-fg-muted">
                    {n}
                  </div>
                ))}
            </div>
          </li>
        ))}
      </ol>
      {progress.error && <div className="mt-2 text-[13px] break-words text-err">{progress.error}</div>}
    </div>
  );
}
