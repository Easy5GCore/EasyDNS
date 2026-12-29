import { useState } from "react";
import { useLiveQuery } from "@/lib/live";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeftRight, DatabaseBackup, ListChecks, LogOut, Replace, Unlink, Wrench } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { fmtBytes, fmtTime } from "@/lib/utils";
import { switchoverBlock, switchoverWarning, SWITCHOVER_SECONDS, type HAStatusLike } from "@/lib/ha";
import { DISSOLVE_PHRASE, forceReleasePhrase, pairDeployView, peerSilentNow, typedOK, type PairStateLike } from "@/lib/hapage";
import { Badge, Button, Callout, Card, CardHeader, Confirm, Empty, Field, Input, Spinner, Table, Td, Th, Tip } from "@/components/ui";
import { SystemTabStack } from "@/components/system/SystemTabStack";
import { HAErrorBox as ErrorBox, PERM, PRODUCT, ProgressSteps, useHAWrite, type Progress } from "@/components/ha/shared";
import { useOwnedNote } from "@/components/owner/useOwner";
import { SyncButton } from "@/components/ha/PairDeploy";

/** Code shows a command to run as root. */
export function Code({ children }: { children: string }) {
  return <code className="mono rounded bg-surface-2 px-1.5 py-0.5 text-[12px] break-all">{children}</code>;
}

/**
 * HAActions is the Actions tab: switchover, maintenance with a reason,
 * bringing the standby up to date (the pair deploy), re-seed of the standby
 * and its archives, forced release, replacing a failed node and dissolving
 * the pair. Each asks for a confirmation that says what it does to the
 * service; the dangerous ones need a typed phrase.
 */
export function HAActions({ status, pair, maintenanceReason, onReplace }: { status: HAStatusLike; pair: PairStateLike | null; maintenanceReason: string; onReplace: () => void }) {
  const qc = useQueryClient();
  const write = useHAWrite();
  const managed = useOwnedNote("ha");
  const dep = pairDeployView(pair);
  const s = status;
  const active = s.role === "active";
  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ["ha-status"] });
    void qc.invalidateQueries({ queryKey: ["ha-events"] });
  };

  // Switchover.
  const [swOpen, setSwOpen] = useState(false);
  const switchover = useMutation({ mutationFn: () => unwrap(api.POST("/ha/switchover")), onSuccess: invalidate });
  const block = switchoverBlock(s);

  // Maintenance.
  const [reason, setReason] = useState("");
  const [mOpen, setMOpen] = useState(false);
  const maintenance = useMutation({
    mutationFn: (on: boolean) => unwrap(api.POST("/ha/maintenance", { body: { on, reason: on ? reason.trim() : "" } })),
    onSuccess: () => {
      setMOpen(false);
      setReason("");
      invalidate();
    },
  });

  // Re-seed.
  const [rsOpen, setRsOpen] = useState(false);
  const reseed = useMutation({ mutationFn: () => unwrap(api.POST("/ha/reseed")), onSuccess: invalidate });
  const archives = useQuery({ queryKey: ["ha-archives"], queryFn: () => unwrap(api.GET("/ha/archives")), refetchInterval: 30_000 });

  // Forced release.
  const [frOpen, setFrOpen] = useState(false);
  const [frTyped, setFrTyped] = useState("");
  const phrase = forceReleasePhrase(s.node);
  const release = useMutation({
    mutationFn: () => unwrap(api.POST("/ha/force", { body: { action: "release", confirm: frTyped } })),
    onSuccess: invalidate,
  });

  // Dissolve.
  const [dPlan, setDPlan] = useState<Progress | null>(null);
  const [dOpen, setDOpen] = useState(false);
  const [dTyped, setDTyped] = useState("");
  const [dRunning, setDRunning] = useState(false);
  const dissolvePlan = useMutation({ mutationFn: () => unwrap(api.POST("/ha/dissolve", { body: { dry_run: true } })), onSuccess: setDPlan });
  const dissolve = useMutation({
    mutationFn: () => unwrap(api.POST("/ha/dissolve", { body: { dry_run: false, confirm: dTyped } })),
    onSuccess: () => {
      setDOpen(false);
      setDRunning(true);
    },
  });
  const op = useLiveQuery({
    topic: "status:ha-operation",
    queryKey: ["ha-operation"],
    queryFn: () => unwrap(api.GET("/ha/operation")),
    enabled: dRunning,
    retry: true,
  });
  const peerSilent = peerSilentNow(s, Date.now());

  return (
    <SystemTabStack>
      {!write && !managed && <Callout tone="info">The actions need the {PERM.write} permission (admin role). This list shows what each does.</Callout>}

      <Card>
        <CardHeader
          title="Switch over"
          description="Hand the active role to the other node: the floating service addresses, the API, deploys and the appliance sync move once its data is current. named keeps answering on both nodes' own addresses throughout. Planned work on the active node starts here."
          actions={
            write && (
              <Tip content={block ?? "Hand the active role over to the standby node"}>
                <span>
                  <Button variant="primary" disabled={!!block} onClick={() => setSwOpen(true)}>
                    <ArrowLeftRight className="size-3.5" /> Switch over
                  </Button>
                </span>
              </Tip>
            )
          }
        />
        <div className="space-y-2 px-4 py-3 text-[13px]">
          <p className="text-fg-muted">{block ? `Not possible now: ${block}` : switchoverWarning(SWITCHOVER_SECONDS)}</p>
          <ErrorBox error={switchover.error} />
          {switchover.data && !switchover.data.accepted && <Callout tone="warn">The switchover was refused: {switchover.data.reason}</Callout>}
          {switchover.data?.accepted && <Callout tone="info">Switchover started. {switchover.data.reason} This page moves to the standby page when this node steps down.</Callout>}
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Maintenance mode"
          description="No automatic failover and no promotion while the pair is worked on (upgrades, router changes). A planned switchover still works."
          actions={<Badge tone={s.maintenance ? "warn" : "neutral"}>{s.maintenance ? "On" : "Off"}</Badge>}
        />
        <div className="space-y-3 px-4 py-3 text-[13px]">
          {s.maintenance && maintenanceReason && <p>Reason: {maintenanceReason}</p>}
          {write && !s.maintenance && (
            <Field label="Reason" hint="Kept in the audit log and shown on this page while maintenance is on.">
              <Input value={reason} maxLength={200} placeholder="e.g. upgrading node b" onChange={(e) => setReason(e.target.value)} />
            </Field>
          )}
          {write && (
            <Button onClick={() => setMOpen(true)}>
              <Wrench className="size-3.5" /> {s.maintenance ? "Turn maintenance off" : "Turn maintenance on"}
            </Button>
          )}
          <ErrorBox error={maintenance.error} />
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Bring the standby up to date"
          description="Ask the standby to render the DNS version in force now: after a failed or missed render, or to clear a degraded pair once its cause is fixed. The active node keeps serving."
          actions={<Badge tone={dep.tone}>{dep.word}</Badge>}
        />
        <div className="flex flex-wrap items-start justify-between gap-3 px-4 py-3 text-[13px]">
          <p className={dep.tone === "err" ? "text-err" : "text-fg-muted"}>{dep.text}</p>
          {pair && <SyncButton active={active} />}
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Re-seed the standby"
          description="Rebuild the standby's databases from the active node: when replication broke or the standby's data cannot be trusted."
          actions={
            write && (
              <Tip content={active ? "Ask the standby to re-seed" : "Ask from the active node"}>
                <span>
                  <Button disabled={!active} onClick={() => setRsOpen(true)}>
                    <DatabaseBackup className="size-3.5" /> Re-seed
                  </Button>
                </span>
              </Tip>
            )
          }
        />
        <div className="space-y-2 px-4 py-3 text-[13px]">
          <p className="text-fg-muted">
            The standby first archives its own data (a MariaDB dump, the newest three kept), then the active node seeds it. The active node keeps serving;
            the standby cannot take over until the seed is done, and renders DNS again once it is.
          </p>
          <ErrorBox error={reseed.error} />
          {reseed.data && <Callout tone={reseed.data.accepted ? "info" : "warn"}>{reseed.data.accepted ? `Asked. ${reseed.data.reason}` : `Refused: ${reseed.data.reason}`}</Callout>}
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Archives on this node"
          description="Newest first. Data: taken before each re-seed of this node, the newest three kept under /var/lib/easydns/ha/archive. Dissolve and leave: the identity and keys taken off the node, kept."
        />
        {archives.isLoading ? (
          <div className="p-4">
            <Spinner />
          </div>
        ) : archives.error ? (
          <div className="p-4">
            <ErrorBox error={archives.error} />
          </div>
        ) : (archives.data?.archives ?? []).length === 0 ? (
          <Empty title="No archive">This node has not been re-seeded. Archives are taken on the node that is re-seeded (the standby).</Empty>
        ) : (
          <div className="overflow-x-auto">
            {/* Wide enough to read on a phone: it scrolls sideways instead of squeezing the reason into a tall column. */}
            <Table className="min-w-[46rem]">
              <thead>
                <tr>
                  <Th>Taken</Th>
                  <Th>Kind</Th>
                  <Th>Reason</Th>
                  <Th>Size</Th>
                  <Th>Path</Th>
                </tr>
              </thead>
              <tbody>
                {archives.data!.archives.map((a) => (
                  <tr key={a.name}>
                    <Td>{fmtTime(a.at)}</Td>
                    <Td>
                      {a.kind || "data"}
                      {a.unfinished && (
                        <Badge tone="warn" className="ml-1.5">
                          unfinished
                        </Badge>
                      )}
                    </Td>
                    <Td>{a.reason || "—"}</Td>
                    <Td>{fmtBytes(a.bytes)}</Td>
                    <Td className="mono text-[12px]">{a.path}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </Card>

      <Card className="border-err/40">
        <CardHeader title="Forced release" description="Make this active node give the active role up now, with no standby needed to take over. For when a switchover is refused and this node must stop holding the floating addresses." />
        <div className="space-y-3 px-4 py-3 text-[13px]">
          <Callout tone="warn">
            This node stops announcing the floating service addresses at once. If the standby cannot take over (not caught up, not attached, not eligible), the
            floating addresses go unanswered until a node is promoted; each node's own address (ns1, ns2) keeps answering. The controller logs the release with
            your name.
          </Callout>
          <p className="text-fg-muted">
            A forced promotion is not offered here: the node to promote has no web UI while it is not active. On that node, as root: <Code>{`${PRODUCT.agent} ha promote --force`}</Code>. It
            never promotes past another holder of the service addresses unless <Code>--override-routing</Code> is given with its confirmation; read the guide first.
          </p>
          {write && (
            <Button variant="danger" disabled={!active} onClick={() => setFrOpen(true)}>
              <LogOut className="size-3.5" /> Force release
            </Button>
          )}
          {release.data && <Callout tone={release.data.accepted ? "info" : "warn"}>{release.data.accepted ? `Released. ${release.data.reason}` : `Refused: ${release.data.reason}`}</Callout>}
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Replace a failed node"
          description="The peer is gone for good (a dead disk, a lost VM): install a fresh node and pair it with this active node. It takes the failed node's place, addresses and name server (ns1 or ns2)."
          actions={
            write && (
              <Button onClick={onReplace} disabled={!active}>
                <Replace className="size-3.5" /> Replace the peer
              </Button>
            )
          }
        />
        <div className="px-4 py-3 text-[13px] text-fg-muted">
          Power the failed node off first. On the fresh node, open its Pairing section and make a join code; then continue on this node's Pairing section. This node keeps
          serving throughout; the failed node's own address goes unanswered until the replacement serves it.
        </div>
      </Card>

      <Card className="border-err/40">
        <CardHeader
          title="Dissolve the pair"
          description="Turn this active node back into a single node that keeps serving. Only while the peer is powered off and silent: the controller stops, the pair's keys move aside and the DNS version in force is redeployed for one node."
          actions={
            write && (
              <>
                <Button onClick={() => dissolvePlan.mutate()} loading={dissolvePlan.isPending}>
                  <ListChecks className="size-3.5" /> Show the steps
                </Button>
                <Button variant="danger" disabled={!active || !dPlan || dPlan.state === "failed"} onClick={() => setDOpen(true)}>
                  <Unlink className="size-3.5" /> Dissolve
                </Button>
              </>
            )
          }
        />
        <div className="space-y-3 px-4 py-3 text-[13px]">
          {!peerSilent && !dRunning && <p className="text-fg-muted">The peer is still heard: power it off before dissolving (the steps refuse otherwise).</p>}
          <ErrorBox error={dissolvePlan.error ?? dissolve.error} />
          {dPlan && !dRunning && <ProgressSteps progress={dPlan} title="Dry run" />}
          {dRunning && (op.data ? <ProgressSteps progress={op.data} title="Dissolving" /> : <Spinner />)}
          {dRunning && <p className="text-fg-muted">The web UI restarts during the redeploy; this page reconnects by itself.</p>}
        </div>
      </Card>

      <Confirm
        open={swOpen}
        onOpenChange={(v) => {
          setSwOpen(v);
          if (!v) switchover.reset();
        }}
        title="Switch over to the other node?"
        confirmLabel="Switch over"
        danger
        loading={switchover.isPending}
        onConfirm={() => switchover.mutate(undefined, { onSuccess: () => setSwOpen(false) })}
      >
        <p>{switchoverWarning(SWITCHOVER_SECONDS)}</p>
        <p className="mt-2 text-fg-muted">
          Node {(s.peer.node || "?").toUpperCase()} becomes active; this node becomes its standby and keeps answering as {s.node === "a" ? "ns1" : "ns2"}. This page then shows the
          standby page with a link to the new active node.
        </p>
        <ErrorBox error={switchover.error} className="mt-3" />
      </Confirm>
      <Confirm
        open={mOpen}
        onOpenChange={setMOpen}
        title={s.maintenance ? "Turn maintenance mode off?" : "Turn maintenance mode on?"}
        confirmLabel={s.maintenance ? "Turn off" : "Turn on"}
        loading={maintenance.isPending}
        onConfirm={() => maintenance.mutate(!s.maintenance)}
      >
        {s.maintenance ? (
          <p>Automatic failover resumes at once on both nodes: if the active node fails from now on, the standby takes over.</p>
        ) : (
          <p>
            Neither node fails over or promotes by itself until it is turned off: if the active node fails meanwhile, the floating service addresses stay
            unanswered until you act (each node's own address still answers). A planned switchover still works. Both nodes take the change.
          </p>
        )}
        <ErrorBox error={maintenance.error} className="mt-3" />
      </Confirm>
      <Confirm
        open={rsOpen}
        onOpenChange={(v) => {
          setRsOpen(v);
          if (!v) reseed.reset();
        }}
        title="Re-seed the standby?"
        confirmLabel="Re-seed"
        loading={reseed.isPending}
        onConfirm={() => reseed.mutate(undefined, { onSuccess: () => setRsOpen(false) })}
      >
        <p>
          Node {(s.peer.node || "?").toUpperCase()} archives its data and rebuilds it from this node: no failover is possible until it is done (minutes, with the size of the
          data). This node keeps serving; no client notices.
        </p>
      </Confirm>
      <Confirm
        open={frOpen}
        onOpenChange={(v) => {
          setFrOpen(v);
          if (!v) {
            setFrTyped("");
            release.reset();
          }
        }}
        title="Force this node to release the active role?"
        confirmLabel="Force release"
        danger
        confirmDisabled={!typedOK(frTyped, phrase)}
        loading={release.isPending}
        onConfirm={() => release.mutate(undefined, { onSuccess: () => setFrOpen(false) })}
      >
        <p>
          Node {(s.node || "?").toUpperCase()} stops announcing the floating service addresses now. Node {(s.peer.node || "?").toUpperCase()} takes over only if it can; otherwise they stay unanswered
          until a node is promoted. Both nodes keep answering on their own addresses.
        </p>
        <Field label={`Type "${phrase}" to confirm`}>
          <Input value={frTyped} onChange={(e) => setFrTyped(e.target.value)} autoComplete="off" />
        </Field>
        <ErrorBox error={release.error} className="mt-3" />
      </Confirm>
      <Confirm
        open={dOpen}
        onOpenChange={(v) => {
          setDOpen(v);
          if (!v) setDTyped("");
        }}
        title="Dissolve the pair?"
        confirmLabel="Dissolve"
        danger
        confirmDisabled={!typedOK(dTyped, DISSOLVE_PHRASE)}
        loading={dissolve.isPending}
        onConfirm={() => dissolve.mutate()}
      >
        <p>
          Node {(s.node || "?").toUpperCase()} becomes a single node and keeps serving; the web UI restarts during the redeploy. Node {(s.peer.node || "?").toUpperCase()} must stay off until it
          leaves the pair (Leave the pair on its standby page, or {PRODUCT.agent} ha leave there): it still holds a copy of the DNS configuration and would
          answer on its own address. To have a pair again, make it anew from the Pairing section.
        </p>
        <Field label={`Type "${DISSOLVE_PHRASE}" to confirm`}>
          <Input value={dTyped} onChange={(e) => setDTyped(e.target.value)} autoComplete="off" />
        </Field>
        <ErrorBox error={dissolve.error} className="mt-3" />
      </Confirm>
    </SystemTabStack>
  );
}
