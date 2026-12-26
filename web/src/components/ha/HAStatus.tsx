import { type CSSProperties, type ReactNode, useEffect, useState } from "react";
import { useLiveQuery } from "@/lib/live";
import { Info } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { HA_WRITE } from "@/lib/permissions";
import { fmtTime } from "@/lib/utils";
import { Badge, Callout, Card, CardHeader, Tip } from "@/components/ui";
import { SystemTabStack } from "@/components/system/SystemTabStack";
import { useHASettings } from "@/components/ha/shared";
import { ClusterDiagram } from "@/components/ha/ClusterDiagram";
import type { ClusterActions, ClusterHAStatusLike, ClusterHere, ClusterModel, ClusterSwitchBody, ClusterSwitchResult } from "@/lib/cluster";
import { dnsSwitchCall, dnsSwitchCaps } from "@/lib/clusteractions";
import { DegradedBanner, PairDeployCard } from "@/components/ha/PairDeploy";
import {
  ageText,
  ageTitle,
  alertTone,
  cap,
  floatingCostText,
  healthText,
  heartbeatTone,
  holdersText,
  positionText,
  replicationText,
  roleView,
  routingText,
  transitionText,
  watchdogText,
  type HAStatusLike,
  type Tone,
} from "@/lib/ha";
import { alertHelp, fieldHelp, nameServerOf, ruleHelp, takeoverView, type DiagramIdentity, type PairStateLike } from "@/lib/hapage";

export type HAStatusBody = Schemas["HAStatusBody"];

/** useNow re-renders every second so the ages stay current. */
export function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  return now;
}

/** HelpLabel is a field's label with its explanation on hover or focus. */
export function HelpLabel({ label, help }: { label: ReactNode; help?: string }) {
  const text = help ? fieldHelp(help) || help : "";
  if (!text) return <>{label}</>;
  return (
    <span className="inline-flex items-center gap-1">
      {label}
      <Tip content={<span className="block max-w-xs">{text}</span>}>
        <button type="button" className="text-fg-subtle hover:text-fg" aria-label={`About ${typeof label === "string" ? label : "this field"}`}>
          <Info className="size-3" />
        </button>
      </Tip>
    </span>
  );
}

/** A row: label, value, and the key of its explanation. */
export type Row = [string, ReactNode, string?];

export function Rows({ rows, labelWidth = "9.5rem" }: { rows: Row[]; labelWidth?: string }) {
  return (
    <dl className="divide-y divide-line/70">
      {rows.map(([k, v, help]) => (
        <div key={k} className="grid gap-x-3 gap-y-0.5 px-4 py-2 text-[13px] sm:grid-cols-[var(--lw)_1fr]" style={{ "--lw": labelWidth } as CSSProperties}>
          <dt className="text-fg-muted">
            <HelpLabel label={k} help={help} />
          </dt>
          <dd className="min-w-0 break-words">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

const yesNo = (ok: boolean, yes: string, no: string) => <Badge tone={ok ? "ok" : "err"}>{ok ? yes : no}</Badge>;
const toned = (v: { text: string; tone: Tone }) => <Badge tone={v.tone}>{v.text}</Badge>;
const mono = (v: ReactNode) => <span className="mono text-[12px]">{v}</span>;

/** NodePanel is one node's column in the Nodes card. */
function NodePanel({ title, role, rows, self }: { title: string; role: string; rows: Row[]; self?: boolean }) {
  const v = roleView(role);
  return (
    <div className="min-w-0 rounded-lg border border-line">
      <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-2">
        <div className="text-[13px] font-semibold">
          {title} <span className="ml-1 font-normal text-fg-muted">{self ? "This Node" : "Peer, as Last Heard"}</span>
        </div>
        <Badge tone={v.tone}>{v.word}</Badge>
      </div>
      <Rows rows={rows} labelWidth="8.5rem" />
    </div>
  );
}

/** ReasonText is a reason with the explanation of the rule it names (D1-D5). */
function ReasonText({ text }: { text: string }) {
  const rule = ruleHelp(text);
  return (
    <>
      {text}
      {rule && <span className="block text-[12px] text-fg-muted">{rule}</span>}
    </>
  );
}

/**
 * useCluster polls the whole cluster (GET /ha/cluster, every 3 s): the
 * packet core's cluster view with this pair's own of now, the same model
 * every product's HA page draws.
 */
export function useCluster() {
  return useLiveQuery({ topic: "status:ha-cluster", queryKey: ["ha-cluster"], queryFn: () => unwrap(api.GET("/ha/cluster")), retry: false });
}

/**
 * postClusterSwitch is POST /ha/cluster/switchover through the API client
 * (its CSRF token, and unwrap's problem message on an error). The path is
 * not in the generated client yet: the call is typed here until it is.
 */
const postClusterSwitch = (path: string, body: ClusterSwitchBody): Promise<ClusterSwitchResult> =>
  unwrap((api.POST as unknown as (p: string, init: { body: ClusterSwitchBody }) => Promise<{ data?: ClusterSwitchResult; error?: unknown; response: Response }>)(path, { body }));

/**
 * useClusterActions is EasyDNS's Make Active wiring for the diagram: every
 * pair through this node's POST /ha/cluster/switchover (lib/clusteractions.ts
 * says what stands against it); after a call the cluster view and the HA status are read again.
 */
function useClusterActions(status: ClusterHAStatusLike | null): ClusterActions {
  const can = useCan();
  const qc = useQueryClient();
  const call = dnsSwitchCall(postClusterSwitch);
  return {
    caps: dnsSwitchCaps(status, can(HA_WRITE)),
    onMakeActive: async (kind, node) => {
      try {
        return await call(kind, node);
      } finally {
        for (const k of ["ha-cluster", "ha-status"]) void qc.invalidateQueries({ queryKey: [k] });
      }
    },
  };
}

/**
 * ClusterCard is the EasyCore cluster at a glance: the same diagram on the
 * HA page of every product (the core, EasyIMS, EasyDNS), drawn live for the
 * node this page is served from (here gets the This Host pill), with each
 * card's Make Active button wired to switch any pair (status: this node's
 * HA status; none on a single node).
 */
export function ClusterCard({ here, status = null }: { here: ClusterHere; status?: ClusterHAStatusLike | null }) {
  const cluster = useCluster();
  const now = useNow();
  const actions = useClusterActions(status);
  return (
    <Card>
      <CardHeader
        title="The Cluster at a Glance"
        description="Every pair of the stack: the packet core, EasyIMS, the ePDG and EasyDNS. Each node with its role and addresses, the floating addresses on the node that holds them, each pair's link, heartbeat and replication, and the pairs' links to the core, as the core reads them (this pair as it reads itself now); this node is marked This Host."
      />
      <div className="p-4">
        <ClusterDiagram model={cluster.data as ClusterModel | undefined} now={now} here={here} actions={actions} />
        {cluster.error && <p className="mt-2 text-[12px] text-fg-muted">The cluster view could not be read: {String((cluster.error as Error).message ?? cluster.error)}</p>}
      </div>
    </Card>
  );
}

/**
 * HAStatusView is the pair's state as this node reads it: a picture of who
 * holds the floating service addresses, the pair deploy (on the active
 * node), the two nodes side by side with their own name server addresses,
 * the OSPF reading, the heartbeats, the replication, whether the standby can
 * take over, and the alerts with what they mean. Read-only apart from Bring
 * the standby up to date: the High availability page's Overview and the
 * standby page (standby: no settings, no pair deploy) both use it. Its cards
 * stack in one column.
 */
export function HAStatusView({
  body,
  maintenanceReason,
  standby,
  identities,
}: {
  body: HAStatusBody;
  maintenanceReason?: string;
  standby?: boolean;
  /** The nodes' addresses when the settings are not served (the standby page: from GET /ha/role). */
  identities?: DiagramIdentity[];
}) {
  const now = useNow();
  const settings = useHASettings(!standby);
  const idents: DiagramIdentity[] | undefined = settings.data ? [settings.data.node.self, settings.data.node.peer] : identities;
  const s = body.status as unknown as HAStatusLike;
  const pair = (body.pair ?? null) as PairStateLike | null;
  const peerName = s.peer.node || (s.node === "a" ? "b" : "a");
  const r = s.routing ?? { known: false, attached: false, upstream: "", exclusive: false, peer_routed: false, peer_holds: false };
  const take = takeoverView(s, now);
  const own = (id: string) => idents?.find((i) => i.id === id)?.loopback ?? "";
  // The name server and its own address: "ns1: 192.0.2.53".
  const nsRow = (id: string): Row => ["Name Server", mono(`${nameServerOf(id) || "?"}${own(id) ? `: ${own(id)}` : ""}`), "node.name_server"];
  // A cost is a number (monospaced); "Not Announcing" and "Unknown" are words.
  const costCell = (t: string) => (/^\d+$/.test(t) ? mono(t) : t);
  const selfRows: Row[] = [
    nsRow(s.node),
    ["Term", s.term, "status.term"],
    ["Floating Cost", costCell(floatingCostText(s.cost)), "status.cost"],
    ["Data Term", s.data_term === s.term || s.role !== "active" ? s.data_term : <Badge tone="warn">{s.data_term} (Behind Its Term)</Badge>, "status.data_term"],
    ["Health", <span className={s.health.ok ? "" : "text-err"}>{healthText(s.health)}</span>, "status.health"],
    ["Watchdog", s.watchdog ? toned(watchdogText(s.watchdog)) : "—", "status.watchdog"],
    ["Maintenance", s.maintenance ? <Badge tone="warn">{maintenanceReason ? `On: ${maintenanceReason}` : "On"}</Badge> : "Off", "status.maintenance"],
    ["Doing", s.action ? <ReasonText text={`${cap(s.action.kind)}: ${cap(s.action.reason)} (Deadline ${fmtTime(s.action.deadline)})`} /> : s.detail ? cap(s.detail) : "Nothing in Progress", "status.action"],
  ];
  if (s.isolated) selfRows.push(["Isolated", <Badge tone="err">Not Attached: This Node's API Refuses Writes</Badge>]);
  if (s.max_stall_s !== undefined) selfRows.push(["Longest Stall", `${s.max_stall_s.toFixed(2)} s Since the Controller Started`]);
  const peerRows: Row[] = [
    nsRow(peerName),
    ["Term", s.peer.term, "status.term"],
    ["Floating Cost", costCell(r.known ? floatingCostText(r.peer_holds ? r.peer_cost : 0) : "Unknown"), "status.cost"],
    ["Data Term", s.peer.data_term, "status.data_term"],
    ["Health", <span className={s.peer.health.ok ? "" : "text-err"}>{healthText(s.peer.health)}</span>, "status.health"],
    ["Attached (Its View)", yesNo(s.peer.attached, "Attached", "Not Attached"), "status.routing.attached"],
    ["Same Pair Settings", yesNo(s.peer.identity_ok, "Yes", "No: The Identities Differ"), "identity.id"],
    ["Management", mono(s.peer.management || "—"), "identity.management"],
  ];
  const self = <NodePanel key="self" title={`Node ${(s.node || "?").toUpperCase()}`} role={s.role} rows={selfRows} self />;
  const peer = <NodePanel key="peer" title={`Node ${peerName.toUpperCase()}`} role={s.peer.role} rows={peerRows} />;
  return (
    <SystemTabStack>
      <ClusterCard here={{ kind: "dns", node: s.node || "a" }} status={s} />
      {body.stale && (
        <Callout tone="warn">
          {body.detail || "The HA controller is not answering; these figures may be old."} Last update {ageText(s.updated, now)}.
        </Callout>
      )}
      {(s.alerts ?? []).map((a) => (
        <Callout key={a.key} tone={alertTone(a.level)}>
          <div className="font-medium">
            {a.text} <span className="font-normal text-fg-muted">(since {ageText(a.since, now)})</span>
          </div>
          {alertHelp(a.key) && <div className="mt-1 text-[12px] text-fg-muted">{alertHelp(a.key)}</div>}
        </Callout>
      ))}
      {pair?.degraded && <DegradedBanner pair={pair} />}
      {!standby && <PairDeployCard pair={pair} active={s.role === "active"} />}
      <Card>
        <CardHeader title="Nodes" description="Both nodes side by side: this node's own figures, the peer's from its last heartbeat." />
        <div className="border-b border-line px-4 py-3 text-[13px] text-fg-muted">
          <p>
            <HelpLabel label="named runs on both nodes" help="node.name_server" />: each answers on its own address (ns1 on node a, ns2 on node b) whatever
            the roles. <HelpLabel label="The floating service addresses" help="node.floating" /> are on the active node only, with the control plane (API,
            deploys, appliance sync).
          </p>
          <p className="mt-1">
            <HelpLabel label="Signed and dynamic zones" help="node.secondaries" />: the standby serves them as secondaries of the active node over the pair link;
            the DNSSEC key directory is copied to it, so a promoted node signs with the same keys.
          </p>
        </div>
        <div className="grid items-start gap-4 p-4 lg:grid-cols-2">{s.node === "b" ? [peer, self] : [self, peer]}</div>
      </Card>
      <Card>
        <CardHeader
          title="Can the standby take over?"
          description="All of it must hold for a failover or a switchover; the controller checks again before it acts."
          actions={<Badge tone={take.ok ? "ok" : s.maintenance ? "warn" : "err"}>{take.ok ? "Yes" : "No"}</Badge>}
        />
        <div className="px-4 py-3 text-[13px]">
          <p>{take.text}</p>
          {take.reasons.length > 0 && (
            <ul className="mt-1.5 list-disc space-y-0.5 pl-5 text-fg-muted">
              {take.reasons.map((x) => (
                <li key={x}>{x}</li>
              ))}
            </ul>
          )}
        </div>
      </Card>
      <Card>
        <CardHeader title="Routing (OSPF)" description="This node's reading of the routers' link-state database: the walk from the upstream router." />
        <Rows
          rows={[
            ["Attached", toned(routingText(r)), "status.routing.attached"],
            ["Upstream Router", mono(r.upstream || "—"), "upstream_rid"],
            ["Designated Router", r.dr ? mono(r.dr) : "—", "status.routing.dr"],
            ["Service Addresses", toned(holdersText(s)), "status.routing.holders"],
            ["This Node's Cost", r.own_cost ? mono(r.own_cost) : "Not Announcing", "status.cost"],
            ["Peer's Cost", r.peer_holds ? mono(r.peer_cost ?? "?") : r.known ? (r.peer_routed ? "Routed, Not Announcing" : "Not Routed") : "Unknown", "status.cost"],
            ["Exclusive", r.exclusive ? "Yes: No Other Holder" : "No", "status.routing.exclusive"],
            ...(r.foreign && r.foreign.length > 0 ? ([["Outside the Pair", <Badge tone="err">{r.foreign.join(", ")}</Badge>]] as Row[]) : []),
          ]}
        />
      </Card>
      <Card>
        <CardHeader title="Heartbeats" description="The last valid heartbeat from the peer on each path." />
        <Rows
          rows={[
            ["Pair Link (ha0)", <Badge tone={heartbeatTone(s.peer.seen_link, now)}>{ageTitle(s.peer.seen_link, now)}</Badge>, "heartbeat.link"],
            ["Management", <Badge tone={heartbeatTone(s.peer.seen_mgmt, now)}>{ageTitle(s.peer.seen_mgmt, now)}</Badge>, "heartbeat.management"],
            ["Authentication", s.peer.bad_mac ? <Badge tone="err">Heartbeats Arrive but Fail Authentication</Badge> : "Accepted", "heartbeat.port"],
          ]}
        />
      </Card>
      <Card>
        <CardHeader title="Replication" description="Where each node's MariaDB is; the standby follows the active node and renders DNS from its copy." />
        <Rows
          rows={[
            [`Node ${(s.node || "?").toUpperCase()} (This Node)`, mono(positionText(s.position)), "status.replication"],
            [`Node ${peerName.toUpperCase()}`, mono(positionText(s.peer.position)), "status.replication"],
            ["Lag", replicationText(s.position, s.peer.position), "status.replication"],
            ["Caught Up", s.peer.role === "active" ? "—" : yesNo(s.peer.caught_up, "The Standby Is Caught Up", "The Standby Is Behind")],
            ["Newest Served Term", s.served_term, "status.term"],
          ]}
        />
      </Card>
      <Card>
        <CardHeader title="Last role change" />
        <Rows
          rows={[
            ["Change", <ReasonText text={transitionText(s.last_transition, now)} />, "status.role"],
            ["Status Updated", s.updated ? `${fmtTime(s.updated)} (${ageTitle(s.updated, now)})` : "—"],
          ]}
        />
      </Card>
    </SystemTabStack>
  );
}
