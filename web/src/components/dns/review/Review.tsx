// The review of a deployment, shared by Deployments (Review tab) and the
// setup wizard (Review step): POST /dns/plan/preview of the saved draft,
// then its problems, BIND's checks, how named takes it, the listener,
// record and serial changes and every file, then Deploy (POST
// /dns/plan/deploy with the preview's expect and the same overwrite list).
// A 409 dns.stale previews again by itself; dns.plan_errors and dns.busy
// are explained. Nothing BIND refuses is ever deployed: the server checks
// again and refuses.
import { useEffect, useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Play, RefreshCw } from "lucide-react";
import { api, errorMessage, unwrap } from "@/lib/api";
import type { PlanProblem } from "@/lib/dnsplan";
import { LISTENER_NODE_TERMS, LISTENER_ROLE_TERMS } from "@/lib/dnsterms";
import {
  CHECK_RESULT_TERMS,
  LISTENER_CHANGE_TERMS,
  RELOAD_TERMS,
  STATE_TERMS,
  deployBlockReason,
  deployErrorView,
  previewView,
  toggleOverwrite,
  type DeployErrorView,
} from "@/lib/dnsreview";
import { Button, Callout, Card, CardHeader, Confirm, ErrorBox, Spinner, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { ProblemList } from "@/components/dns/DnsActionBar";
import { dnsPlanKey, dnsStatusKey, useDnsAccess, useDnsPlan, useDnsStatus } from "@/components/dns/useDnsDraft";
import { CheckCommand, TermBadge } from "./parts";
import { ReviewFiles } from "./ReviewFiles";
import { ReviewZones } from "./ReviewZones";

/** DeployRefused is a refused POST /dns/plan/deploy, in words. */
class DeployRefused extends Error {
  view: DeployErrorView;
  constructor(view: DeployErrorView) {
    super(view.text);
    this.view = view;
  }
}

export function Review({
  onDeployed,
  onFollow,
  renderProblems,
}: {
  /** The deployment started: follow job. */
  onDeployed: (job: number) => void;
  /** Follow a deployment that is already running (409 dns.busy). */
  onFollow?: (job: number) => void;
  /** Lists problems with links to where each is fixed (default: the DNS
   * pages). */
  renderProblems?: (problems: readonly PlanProblem[]) => ReactNode;
}) {
  const access = useDnsAccess();
  const qc = useQueryClient();
  const st = useDnsPlan(access.read);
  const status = useDnsStatus(10_000, access.read);
  const state = st.data?.state;
  const [overwrite, setOverwrite] = useState<string[]>([]);
  const [refused, setRefused] = useState<DeployErrorView>();
  const [confirm, setConfirm] = useState(false);

  const preview = useMutation({
    mutationFn: (ow: string[]) => unwrap(api.POST("/dns/plan/preview", { body: ow.length ? { overwrite: ow } : {} })),
  });
  useEffect(() => {
    preview.mutate(overwrite);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [overwrite]);

  const deploy = useMutation({
    mutationFn: async (body: { expect: string; overwrite: string[] }) => {
      const r = await api.POST("/dns/plan/deploy", { body: body.overwrite.length ? body : { expect: body.expect } });
      if (!r.response.ok) {
        if (r.response.status === 401) window.dispatchEvent(new CustomEvent("easydns:unauthorized"));
        throw new DeployRefused(deployErrorView(r.response.status, r.error));
      }
      return r.data!;
    },
    onMutate: () => setRefused(undefined),
    onSuccess: (r) => {
      void qc.invalidateQueries({ queryKey: dnsStatusKey });
      void qc.invalidateQueries({ queryKey: dnsPlanKey });
      onDeployed(r.job_id);
    },
    onError: (e) => {
      const v = e instanceof DeployRefused ? e.view : deployErrorView(0, { detail: errorMessage(e) });
      setRefused(v);
      void qc.invalidateQueries({ queryKey: dnsStatusKey });
      if (v.repreview) preview.mutate(overwrite);
    },
  });

  const list = (ps: readonly PlanProblem[]) => (renderProblems ? renderProblems(ps) : <ProblemList plan={state?.plan} problems={ps} />);
  const pv = preview.data;
  const view = pv ? previewView(pv, state?.pending ?? true) : undefined;
  const blocked = view
    ? deployBlockReason({
        access,
        problems: pv!.problems ?? [],
        nothing: view.nothing,
        saved: !!state?.saved,
        deployed: !!state?.deployed,
        running: status.data?.running,
      })
    : "";
  const reload = pv ? RELOAD_TERMS[pv.reload] : undefined;

  return (
    <div className="space-y-4">
      <ErrorBox error={preview.error} />
      {refused && (
        <Callout tone={refused.code === "dns.stale" || refused.code === "dns.busy" ? "warn" : "err"} title={refused.title}>
          <p>{refused.text}</p>
          {refused.problems.length > 0 && <div className="mt-1.5">{list(refused.problems)}</div>}
          {refused.code === "dns.busy" && (refused.job || status.data?.running) && onFollow && (
            <Button size="sm" variant="outline" className="mt-2" onClick={() => onFollow(refused.job || status.data!.running)}>
              Follow the running deployment
            </Button>
          )}
        </Callout>
      )}
      {preview.isPending && (
        <Card className="flex items-center gap-3 px-4 py-6 text-[13px] text-fg-muted">
          <Spinner /> Rendering the configuration, reading the files on the host and running BIND's checks on a staged copy…
        </Card>
      )}
      {pv && view && !preview.isPending && (
        <>
          {view.errors.length > 0 && (
            <Callout tone="err" title={`${view.errors.length === 1 ? "A problem stops" : `${view.errors.length} problems stop`} the deployment`}>
              {list(view.errors)}
            </Callout>
          )}
          {view.warnings.length > 0 && (
            <Callout tone="warn" title="Worth checking">
              {list(view.warnings)}
              <p className="mt-1.5 text-xs text-fg-muted">Warnings don't stop a deployment.</p>
            </Callout>
          )}
          {view.errors.length === 0 && view.warnings.length === 0 && (
            <Callout tone="ok" title="BIND accepts the draft">
              The checks pass on a staged copy of the whole configuration.
              {view.nothing ? " It also matches what named runs now: there is nothing to deploy." : " Read what changes below, then deploy."}
            </Callout>
          )}

          <Card>
            <CardHeader
              title="BIND's checks"
              description="BIND's own tools on a staged copy of the configuration: a deployment that fails them is refused and nothing is written."
              actions={
                <Button size="sm" variant="ghost" onClick={() => preview.mutate(overwrite)}>
                  <RefreshCw className="size-3.5" /> Re-check
                </Button>
              }
            />
            {(pv.checks ?? []).length > 0 ? (
              <Table>
                <thead>
                  <tr>
                    <Th>Command</Th>
                    <Th>Result</Th>
                    <Th className="text-right">Took</Th>
                  </tr>
                </thead>
                <tbody>
                  {pv.checks.map((c, i) => (
                    <tr key={i}>
                      <Td>
                        <CheckCommand command={c.command} />
                      </Td>
                      <Td>
                        <TermBadge t={c.ok ? CHECK_RESULT_TERMS.ok : CHECK_RESULT_TERMS.failed} />
                      </Td>
                      <Td className="text-right text-[12px] text-fg-muted tabular-nums">{c.duration_ms} ms</Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            ) : (
              <p className="px-4 py-3 text-[12.5px] text-fg-muted">
                {view.errors.length
                  ? "BIND's checks didn't run: the draft's own errors above come first."
                  : "No check ran: nothing was staged."}
              </p>
            )}
            {view.checksFailed > 0 && (
              <p className="border-t border-line px-4 py-2 text-[12.5px] text-err">
                {view.checksFailed === 1 ? "A check failed" : `${view.checksFailed} checks failed`}: BIND's findings are in the problems above.
              </p>
            )}
          </Card>

          <Card>
            <CardHeader title="How named takes it" />
            <div className="flex flex-wrap items-start gap-x-6 gap-y-2 px-4 py-3 text-[13px]">
              <div className="flex items-center gap-2">
                <TermBadge t={pv.named_active ? STATE_TERMS.namedUp : STATE_TERMS.namedDown} />
              </div>
              {reload && (
                <div className="min-w-0 flex-1 space-y-0.5">
                  <TermBadge t={reload} />
                  <p className="text-[12.5px] text-fg-muted">{reload.help}</p>
                </div>
              )}
            </div>
          </Card>

          <Card>
            <CardHeader title="Listeners" description="The addresses named answers on: what this deployment starts, stops or changes." />
            {(pv.listeners ?? []).length > 0 ? (
              <Table>
                <thead>
                  <tr>
                    <Th>Address</Th>
                    <Th>Port</Th>
                    <Th>Change</Th>
                    <Th>Role</Th>
                    <Th>Service address</Th>
                  </tr>
                </thead>
                <tbody>
                  {pv.listeners.map((l) => (
                    <tr key={`${l.address}#${l.port}`}>
                      <Td className="mono text-[12.5px]">
                        {l.address || <Explained term={LISTENER_NODE_TERMS.loopback} raw="loopback" badge={false} />}
                      </Td>
                      <Td className="mono text-[12.5px] text-fg-muted">{l.port}</Td>
                      <Td>
                        <TermBadge t={LISTENER_CHANGE_TERMS[l.status]} />
                      </Td>
                      <Td>
                        <span className="inline-flex items-center gap-1">
                          {l.status === "changed" && l.role_before && (
                            <>
                              <Explained term={LISTENER_ROLE_TERMS[l.role_before]} raw={l.role_before} /> →
                            </>
                          )}
                          <Explained term={LISTENER_ROLE_TERMS[l.role]} raw={l.role} tone="accent" />
                        </span>
                      </Td>
                      <Td className="mono text-[12.5px] text-fg-muted">{l.service || "—"}</Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            ) : (
              <p className="px-4 py-3 text-[12.5px] text-fg-muted">No listener changes: named keeps answering on the same addresses.</p>
            )}
          </Card>

          <ReviewZones changed={view.changedZones} unchanged={view.unchangedZones} serials={pv.serials ?? []} />

          <ReviewFiles
            view={view}
            overwrite={overwrite}
            busy={preview.isPending || deploy.isPending}
            onToggleOverwrite={(p) => setOverwrite((o) => toggleOverwrite(o, p))}
          />

          <div className="flex flex-wrap items-center justify-end gap-3">
            {overwrite.length > 0 && (
              <span className="text-[12.5px] text-warn">
                Replaces your edits in {overwrite.length === 1 ? "1 file" : `${overwrite.length} files`}.
              </span>
            )}
            {blocked && <span className="text-[12.5px] text-fg-muted">{blocked}</span>}
            <Button variant="primary" disabled={!!blocked} loading={deploy.isPending} onClick={() => setConfirm(true)}>
              <Play className="size-4" /> {view.nothing ? "Nothing to deploy" : "Deploy"}
            </Button>
          </div>
          <Confirm
            open={confirm}
            onOpenChange={setConfirm}
            title={state?.deployed ? "Deploy the changed DNS configuration?" : "Deploy the DNS configuration?"}
            confirmLabel="Deploy"
            onConfirm={() => {
              setConfirm(false);
              deploy.mutate({ expect: pv.expect, overwrite });
            }}
          >
            <p>
              Writes {view.changedFiles.length === 1 ? "1 file" : `${view.changedFiles.length} files`}
              {reload ? `, then ${reload.label}: ${reload.help.charAt(0).toLowerCase()}${reload.help.slice(1)}` : "."}
            </p>
            <p className="mt-2 text-fg-muted">
              BIND checks the set again first. Then named is verified serving every changed zone's new serial on each listener; if it
              doesn't, the previous files are put back and named reloads them.
            </p>
          </Confirm>
        </>
      )}
    </div>
  );
}
