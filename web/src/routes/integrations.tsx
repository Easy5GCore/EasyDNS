// Integrations → Appliances (/integrations): the EasyOpen5GS cores paired
// with this server (GET /sources): state, HA nodes, heartbeat and sync, revision
// received against served (held, and why), errors, the deploy policy
// (changed here), what each brings and its overrides. A row opens the
// appliance's details (?source=) with Sync now, Rotate token and Unpair.
// Pair appliance takes the pairing links made on the cores. History (top
// right) is the audit log of pairings and telecom actions.
import { useState } from "react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { Cable, ChevronRight, Plus } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { cn, fmtRelative, fmtTime } from "@/lib/utils";
import {
  HELD_REASON_TERMS,
  INTEGRATIONS_HISTORY_GROUPS,
  NODE_TERMS,
  SOURCE_KIND_TERMS,
  SOURCE_POLICY_TERMS,
  SOURCE_STATE_TERMS,
  TELECOM_TERMS,
  describeIntegrationChange,
  nodeRoleTerm,
  pinStateTerm,
  policyChangeNote,
  revisionLine,
  type SourcePolicy,
  type SourceView,
} from "@/lib/telecom";
import { Page } from "@/components/layout/AppShell";
import { Button, Callout, Card, CardHeader, Confirm, Dialog, Empty, ErrorBox, PageHeader, Select, Spinner, Table, Td, Th, Tip } from "@/components/ui";
import { AuditHistoryButton } from "@/components/history/AuditHistory";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { JobLine, useRefreshTelecom, useSources, useSourcesAccess } from "@/components/integrations/common";
import { PairForm } from "@/components/integrations/PairForm";
import { SourceDetail } from "@/components/integrations/SourceDetail";
import { OwnerCard } from "@/components/owner/OwnerCard";
import { OWNER_HISTORY_GROUP, describeOwnerChange } from "@/lib/owner";

function When({ at }: { at?: string | null }) {
  if (!at) return <span className="text-fg-subtle">never</span>;
  return <span title={fmtTime(at)}>{fmtRelative(at)}</span>;
}

/** PolicySelect changes an appliance's policy, asking first when the
 * change lets a held change through. */
function PolicySelect({ s, disabled }: { s: SourceView; disabled: boolean }) {
  const refresh = useRefreshTelecom();
  const [ask, setAsk] = useState<SourcePolicy>();
  const set = useMutation({
    mutationFn: (policy: SourcePolicy) => unwrap(api.PUT("/sources/{id}/policy", { params: { path: { id: s.id } }, body: { policy } })),
    onSuccess: (r) => {
      setAsk(undefined);
      toast.success(`${r.name}: ${SOURCE_POLICY_TERMS[r.policy].label}. ${policyChangeNote(s, r.policy)}`);
    },
    onError: (e) => toast.error(`Changing the policy failed: ${e.message}`),
    onSettled: refresh,
  });
  const pick = (p: SourcePolicy) => {
    if (p === s.policy) return;
    if (p === "auto" && s.held) setAsk(p);
    else set.mutate(p);
  };
  return (
    <span onClick={(e) => e.stopPropagation()} className="inline-flex">
      <Tip content={SOURCE_POLICY_TERMS[s.policy].help}>
        <span className="inline-flex">
          <Select
            value={s.policy}
            disabled={disabled || set.isPending}
            onChange={(e) => pick(e.target.value as SourcePolicy)}
            className="h-7 w-auto pr-7 pl-2 text-[12.5px]"
            aria-label={`Deploy policy of ${s.name}`}
          >
            {(Object.keys(SOURCE_POLICY_TERMS) as SourcePolicy[]).map((k) => (
              <option key={k} value={k}>
                {SOURCE_POLICY_TERMS[k].label}
              </option>
            ))}
          </Select>
        </span>
      </Tip>
      <Confirm
        open={!!ask}
        onOpenChange={(v) => !v && setAsk(undefined)}
        title={`Auto-deploy ${s.name}'s changes?`}
        confirmLabel="Auto-deploy"
        loading={set.isPending}
        onConfirm={() => ask && set.mutate(ask)}
      >
        {policyChangeNote(s, "auto")} {SOURCE_POLICY_TERMS.auto.help}
      </Confirm>
    </span>
  );
}

export function IntegrationsPage() {
  const search = useSearch({ strict: false }) as { source?: string };
  const navigate = useNavigate();
  const access = useSourcesAccess();
  const list = useSources(access.read);
  const [pairing, setPairing] = useState(false);
  const [job, setJob] = useState<{ id: number; what: string }>();
  const sources = list.data?.sources ?? [];
  const selected = sources.find((s) => s.id === search.source);
  const select = (id?: string) => void navigate({ to: "/integrations", search: id ? { source: id } : {}, replace: true });

  return (
    <Page>
      <PageHeader
        icon={<Cable className="size-4.5" />}
        title="Appliances"
        description={
          <>
            The EasyOpen5GS cores paired with this server. Each sends its DNS manifest; EasyDNS turns it into the records in Telecom DNS, keeps them up
            to date and deploys them as each appliance's policy says. EasyDNS serves the cores' names{" "}
            <Explained term={TELECOM_TERMS.parallel} raw="in parallel" badge={false} /> with their own BIND.
          </>
        }
        actions={
          <AuditHistoryButton
            title="Appliances history"
            description="Every pairing, unpairing, token rotation and policy change, every telecom approval, conflict resolution and failed telecom deployment, and every owner code, claim and release, newest first, from the audit log. Deployments themselves are in the DNS history (Deployments, History)."
            groups={[...INTEGRATIONS_HISTORY_GROUPS, OWNER_HISTORY_GROUP]}
            describe={(r) => (r.action.startsWith("owner.") ? describeOwnerChange(r) : describeIntegrationChange(r))}
          />
        }
      />
      <OwnerCard />
      {!access.read && (
        <Callout tone="warn" title="Needs the sources.read permission">
          Your account can't see the paired appliances.
        </Callout>
      )}
      <ErrorBox error={list.error} className="mb-4" />
      {job && <JobLine jobId={job.id} what={job.what} onDismiss={() => setJob(undefined)} className="mb-4" />}
      {access.read && (
        <Card>
          <CardHeader
            title="Paired appliances"
            description={
              sources.length
                ? `${sources.length} ${sources.length === 1 ? "appliance" : "appliances"}. Open one for its link, overrides and notes, Sync now, Rotate token and Unpair.`
                : "Appliances you pair appear here."
            }
            actions={
              <Button
                variant="primary"
                size="sm"
                disabled={!access.write || !!access.managed}
                title={access.managed || (access.write ? undefined : "Pairing needs the sources.write permission.")}
                onClick={() => setPairing(true)}
              >
                <Plus className="size-3.5" /> Pair appliance
              </Button>
            }
          />
          {list.isPending ? (
            <div className="p-4">
              <Spinner />
            </div>
          ) : sources.length === 0 ? (
            !list.error && (
              <Empty icon={<Cable className="size-6" />} title="No appliance paired yet">
                On the EasyOpen5GS core, open IMS & voice → Pair → EasyDNS and make a pairing link (it works once, for 15 minutes). Then Pair appliance
                here and paste it. The core's zones and records appear in Telecom DNS and are served beside its own BIND.
              </Empty>
            )
          ) : (
            <Table>
              <thead>
                <tr>
                  <Th>Appliance</Th>
                  <Th>State</Th>
                  <Th>Heartbeat</Th>
                  <Th>Manifest</Th>
                  <Th>Revision</Th>
                  <Th>Policy</Th>
                  <Th className="text-right">Zones</Th>
                  <Th className="text-right">Records</Th>
                  <Th className="text-right">Overrides</Th>
                  <Th className="w-0" />
                </tr>
              </thead>
              <tbody>
                {sources.map((s) => {
                  const on = s.id === selected?.id;
                  return (
                    <tr
                      key={s.id}
                      onClick={() => select(on ? undefined : s.id)}
                      className={cn("cursor-pointer align-top hover:bg-surface-2/60", on && "bg-accent-soft/30")}
                    >
                      <Td>
                        <span className="block font-medium">{s.name}</span>
                        <span className="block text-[12px] text-fg-muted">
                          <Explained term={SOURCE_KIND_TERMS[s.kind]} raw={s.kind} badge={false} /> {s.version}
                        </span>
                        {s.ha && (
                          <span className="mt-0.5 flex flex-wrap items-center gap-1">
                            <TermBadge t={NODE_TERMS.ha} />
                            {(s.nodes ?? [])
                              .filter((n) => n.node)
                              .map((n) => (
                                <span key={n.node} className="inline-flex items-center gap-0.5 text-[11.5px]">
                                  <span className="mono">{n.node}</span>
                                  <TermBadge t={nodeRoleTerm(n.role)} />
                                  {n.answering && <TermBadge t={NODE_TERMS.answering} />}
                                </span>
                              ))}
                          </span>
                        )}
                        {(s.nodes ?? []).some((n) => n.pin_state === "mismatch") && <TermBadge t={pinStateTerm("mismatch")} className="mt-0.5" />}
                      </Td>
                      <Td>
                        <TermBadge t={SOURCE_STATE_TERMS[s.state]} />
                        {s.last_error && <p className="mt-0.5 max-w-64 truncate text-[11.5px] text-err" title={s.last_error}>{s.last_error}</p>}
                      </Td>
                      <Td className="text-[12.5px] whitespace-nowrap">
                        <When at={s.last_heartbeat_at} />
                      </Td>
                      <Td className="text-[12.5px] whitespace-nowrap">
                        <When at={s.last_sync_at} />
                      </Td>
                      <Td className="text-[12.5px]">
                        <span className="block">{revisionLine(s)}</span>
                        {s.held && s.held_reason && <TermBadge t={HELD_REASON_TERMS[s.held_reason]} className="mt-0.5" />}
                      </Td>
                      <Td>
                        <PolicySelect s={s} disabled={!access.write || !!access.managed} />
                      </Td>
                      <Td className="text-right tabular-nums">{s.zones}</Td>
                      <Td className="text-right tabular-nums">{s.records}</Td>
                      <Td className="text-right tabular-nums">{s.overrides.length || <span className="text-fg-subtle">0</span>}</Td>
                      <Td className="w-0">
                        <ChevronRight className={cn("size-4 text-fg-subtle transition-transform", on && "rotate-90")} />
                      </Td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          )}
        </Card>
      )}
      {selected && (
        <div className="mt-4">
          <SourceDetail key={selected.id} s={selected} onJob={(id, what) => setJob({ id, what })} onGone={() => select(undefined)} />
        </div>
      )}
      {search.source && !selected && list.data && (
        <Callout tone="warn" title="This appliance is not paired" className="mt-4">
          It may have been unpaired.{" "}
          <Link to="/integrations" className="text-accent hover:underline">
            All appliances
          </Link>
        </Callout>
      )}
      <Dialog
        open={pairing}
        onOpenChange={setPairing}
        title="Pair appliance"
        description="EasyDNS checks the CA the link pins before it sends anything, pairs with the appliance, keeps the link token in the secret store and fetches the appliance's DNS manifest at once."
        wide
        footer={<Button onClick={() => setPairing(false)}>Close</Button>}
      >
        <PairForm onPaired={(s) => select(s.id)} />
      </Dialog>
    </Page>
  );
}
