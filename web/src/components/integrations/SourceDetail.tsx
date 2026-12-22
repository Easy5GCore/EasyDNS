// One paired appliance in full: its state and last error, the link as the
// appliance reports it now (GET /sources/{id}/status), where it is and what
// pins it, revisions and the last full resync, its nodes (one for a single
// core, the active and standby of an HA pair), its host-local view, the
// overrides standing where it generates a set, and the sync's notes; with
// Sync now, Rotate token and Unpair (confirmed: the appliance is told, its
// records leave the plan).
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { KeyRound, RefreshCw, Unplug } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { fmtRelative, fmtTime } from "@/lib/utils";
import { MISC_TERMS, RECORD_TYPE_TERMS } from "@/lib/dnsterms";
import { zoneParam } from "@/lib/dnszones";
import {
  CONFLICT_TERMS,
  HELD_REASON_TERMS,
  NODE_TERMS,
  SOURCE_KIND_TERMS,
  SOURCE_POLICY_TERMS,
  SOURCE_STATE_TERMS,
  TELECOM_TERMS,
  linkStateTerm,
  revisionLine,
  scopeTerm,
  type SourceView,
} from "@/lib/telecom";
import { Badge, Button, Card, CardHeader, Confirm, Spinner, Table, Td, Th, Tip } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { Facts, problemOf, useRefreshTelecom, useSourcesAccess } from "./common";
import { NodesTable } from "./NodesTable";

function When({ at }: { at?: string | null }) {
  if (!at) return <span className="text-fg-subtle">never</span>;
  return <span title={fmtTime(at)}>{fmtRelative(at)}</span>;
}

/** LiveLink asks the appliance for the link's status now. */
function LiveLink({ id }: { id: string }) {
  const q = useQuery({
    queryKey: ["source-status", id],
    queryFn: async () => {
      const r = await api.GET("/sources/{id}/status", { params: { path: { id } } });
      if (!r.response.ok || !r.data) throw new Error(problemOf(r.error, r.response.status));
      return r.data;
    },
    refetchInterval: 30_000,
    retry: false,
  });
  if (q.isPending) return <Spinner className="size-3.5" />;
  if (q.error) return <span className="text-warn">The appliance doesn't answer now: {q.error.message}</span>;
  const s = q.data;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <TermBadge t={linkStateTerm(s.link_state)} />
      <span className="text-fg-muted">
        DNS revision {s.dns_revision ?? "none"} · its clock <span title={fmtTime(s.server_time)}>{fmtTime(s.server_time)}</span>
      </span>
    </span>
  );
}

export function SourceDetail({ s, onJob, onGone }: { s: SourceView; onJob: (job: number, what: string) => void; onGone: () => void }) {
  const access = useSourcesAccess();
  const refresh = useRefreshTelecom();
  const [unpairing, setUnpairing] = useState(false);
  const blocked = access.write ? undefined : "Needs the sources.write permission.";

  const sync = useMutation({
    mutationFn: () => unwrap(api.POST("/sources/{id}/sync", { params: { path: { id: s.id } } })),
    onSuccess: (r) => toast.success(`${r.name}: ${revisionLine(r)}.`),
    onError: (e) => toast.error(`Sync failed: ${e.message}`),
    onSettled: refresh,
  });
  const rotate = useMutation({
    mutationFn: () => unwrap(api.POST("/sources/{id}/rotate", { params: { path: { id: s.id } } })),
    onSuccess: () => toast.success(`New link token for ${s.name}, in the secret store. The old one works 10 more minutes on the appliance.`),
    onError: (e) => toast.error(`Rotating the token failed: ${e.message}`),
    onSettled: refresh,
  });
  const unpair = useMutation({
    mutationFn: () => unwrap(api.DELETE("/sources/{id}", { params: { path: { id: s.id } } })),
    onSuccess: (r) => {
      setUnpairing(false);
      toast.success(`${s.name} unpaired.${r.note ? ` ${r.note}` : ""}`);
      if (r.job_id) onJob(r.job_id, `${s.name}'s records leave the plan`);
      onGone();
    },
    onSettled: refresh,
  });

  const kind = SOURCE_KIND_TERMS[s.kind];
  return (
    <Card>
      <CardHeader
        title={
          <span className="inline-flex flex-wrap items-center gap-2">
            {s.name}
            <TermBadge t={SOURCE_STATE_TERMS[s.state]} />
            <TermBadge t={SOURCE_POLICY_TERMS[s.policy]} />
          </span>
        }
        description={
          <>
            <Explained term={kind} raw={s.kind} badge={false} /> {s.version} · paired <When at={s.paired_at} />
            {s.paired_by ? ` by ${s.paired_by}` : ""}
          </>
        }
        actions={
          <>
            <Button size="sm" variant="outline" loading={sync.isPending} disabled={!access.write} title={blocked ?? "Fetch the appliance's DNS manifest now and merge it; also retries an unlinked or failing appliance"} onClick={() => sync.mutate()}>
              <RefreshCw className="size-3.5" /> Sync now
            </Button>
            <Button size="sm" variant="outline" loading={rotate.isPending} disabled={!access.write || !!access.managed} title={blocked ?? (access.managed || "The appliance issues a new link token; it goes to the secret store and is never shown")} onClick={() => rotate.mutate()}>
              <KeyRound className="size-3.5" /> Rotate token
            </Button>
            <Button size="sm" variant="danger" disabled={!access.write || !!access.managed} title={blocked ?? (access.managed || undefined)} onClick={() => setUnpairing(true)}>
              <Unplug className="size-3.5" /> Unpair
            </Button>
          </>
        }
      />
      <Facts
        items={[
          [
            "State",
            <span className="space-y-0.5" key="st">
              <span className="block">{SOURCE_STATE_TERMS[s.state].help}</span>
              {s.last_error && (
                <span className="block text-err">
                  {s.last_error} <span className="text-fg-muted">(<When at={s.last_error_at} />)</span>
                </span>
              )}
            </span>,
          ],
          ["Link now", <LiveLink key="ll" id={s.id} />],
          [
            "Last reported",
            <span key="lr" className="inline-flex flex-wrap items-center gap-1.5">
              {s.peer_link_state ? <TermBadge t={linkStateTerm(s.peer_link_state)} /> : <span className="text-fg-subtle">nothing yet</span>}
              <span className="text-fg-muted">
                heartbeat <When at={s.last_heartbeat_at} />, manifest <When at={s.last_sync_at} />
              </span>
            </span>,
          ],
          [
            "Revision",
            <span key="rev" className="inline-flex flex-wrap items-center gap-1.5">
              {revisionLine(s)}
              {s.held && s.held_reason && <TermBadge t={HELD_REASON_TERMS[s.held_reason]} />}
              {s.held && (
                <Link to="/telecom" search={{ tab: "held" }} className="text-accent hover:underline">
                  Review the held change
                </Link>
              )}
              {s.accepted_at && (
                <span className="text-fg-muted">
                  accepted <When at={s.accepted_at} />
                </span>
              )}
            </span>,
          ],
          [
            "Last full resync",
            s.resync ? (
              <span key="rs" className="inline-flex flex-wrap items-center gap-1.5">
                <TermBadge t={NODE_TERMS.resync} />
                <When at={s.resync.at} />
                {s.resync.reason && <span className="text-fg-muted">{s.resync.reason}</span>}
              </span>
            ) : (
              <span key="rs" className="text-fg-subtle">
                none
              </span>
            ),
          ],
          [
            "Brings",
            <span key="br">
              {s.zones} {s.zones === 1 ? "zone" : "zones"}, {s.records} {s.records === 1 ? "record" : "records"}{" "}
              <Link to="/telecom" className="text-accent hover:underline">
                Telecom DNS
              </Link>
            </span>,
          ],
          [
            <Explained key="vw" term={TELECOM_TERMS.view} raw="view" badge={false} />,
            s.view ? <span className="mono">{s.view}</span> : <span className="text-fg-subtle">none: it has no host-local records</span>,
          ],
          ["Address", <span key="ad" className="mono">{s.base_url}</span>],
          [
            "CA pin",
            <Tip key="pin" content="The SHA-256 of the appliance's CA certificate, from the pairing link: its certificate must verify against this CA.">
              <span className="mono cursor-help text-[12px] break-all">{s.pin}</span>
            </Tip>,
          ],
          ["Link ID", <span key="li" className="mono">{s.link_id || "—"}</span>],
          [
            "Scopes",
            <span key="sc" className="inline-flex flex-wrap gap-1">
              {s.scopes.length ? s.scopes.map((x) => <Explained key={x} term={scopeTerm(x)} raw={x} className="mono" />) : <span className="text-fg-subtle">none</span>}
            </span>,
          ],
          ["Instance", <span key="in" className="mono text-[12px]">{s.instance_id}</span>],
        ]}
      />
      <div className="border-t border-line">
        <p className="px-4 pt-2.5 text-[12px] font-medium text-fg-muted">
          {s.ha ? (
            <>
              The nodes of the <Explained term={NODE_TERMS.ha} raw="HA pair" badge={false} />: the link follows the one that answers.
            </>
          ) : (
            "The node: a single core."
          )}
        </p>
        <NodesTable nodes={s.nodes ?? []} />
      </div>
      {s.overrides.length > 0 && (
        <div className="border-t border-line">
          <p className="px-4 pt-2.5 text-[12px] font-medium text-fg-muted">
            Overrides: pinned sets standing where the appliance generates one. Unpin one in the zone's Records to serve the appliance's version again.
          </p>
          <Table>
            <thead>
              <tr>
                <Th>Zone</Th>
                <Th>Owner</Th>
                <Th>Type</Th>
                <Th>Pinned</Th>
                <Th>Generated</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {s.overrides.map((o) => (
                <tr key={`${o.zone}/${o.owner}/${o.type}`} className="align-top">
                  <Td className="mono text-[12.5px]">{o.zone}</Td>
                  <Td className="mono text-[12.5px]">{o.owner}</Td>
                  <Td>
                    <Explained term={RECORD_TYPE_TERMS[o.type]} raw={o.type} />
                  </Td>
                  <Td className="mono text-[12px]">{(o.pinned ?? []).join(", ") || "—"}</Td>
                  <Td className="mono text-[12px]">
                    {(o.generated ?? []).join(", ") || "—"} {o.differs ? <TermBadge t={CONFLICT_TERMS.differs} /> : <TermBadge t={CONFLICT_TERMS.same} />}
                  </Td>
                  <Td className="w-0 whitespace-nowrap">
                    <Link to="/zones/$zone" params={{ zone: zoneParam(o.zone) }} className="text-[12.5px] text-accent hover:underline">
                      Records
                    </Link>
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </div>
      )}
      {s.notes.length > 0 && (
        <div className="border-t border-line px-4 py-2.5">
          <p className="text-[12px] font-medium text-fg-muted">What the sync changed or left out</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5 text-[12.5px]">
            {s.notes.map((n, i) => (
              <li key={i}>{n}</li>
            ))}
          </ul>
        </div>
      )}
      {s.conflicts > 0 && (
        <div className="border-t border-line px-4 py-2.5 text-[12.5px]">
          <Badge tone="err">{s.conflicts === 1 ? "1 conflict" : `${s.conflicts} conflicts`}</Badge>{" "}
          The appliance's sets conflict with sets of another origin.{" "}
          <Link to="/telecom" search={{ tab: "conflicts" }} className="text-accent hover:underline">
            Resolve them in Telecom DNS
          </Link>
          .
        </div>
      )}
      <Confirm
        open={unpairing}
        onOpenChange={(v) => {
          setUnpairing(v);
          if (!v) unpair.reset();
        }}
        title={`Unpair ${s.name}?`}
        confirmLabel="Unpair"
        danger
        loading={unpair.isPending}
        onConfirm={() => unpair.mutate()}
      >
        <p>
          The appliance is told first: it revokes EasyDNS's link token there. Then the token is deleted here, and the records the appliance
          generated leave the DNS plan: the draft at once, and the plan in force through a deployment. Pinned sets (overrides) stay, as{" "}
          <Explained term={MISC_TERMS.pinned} raw="pinned" badge={false} /> administrator sets.
        </p>
        <p className="mt-2 text-fg-muted">To pair it again, make a new pairing link on the appliance.</p>
        {unpair.error && <p className="mt-2 text-err">{unpair.error.message}</p>}
      </Confirm>
    </Card>
  );
}
