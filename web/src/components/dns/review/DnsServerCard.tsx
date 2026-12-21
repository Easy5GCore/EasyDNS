// named at a glance for the Overview and Health pages (GET /dns/status):
// its state and since when, the zones it serves as deployed, the last
// deployment and whether the saved draft waits for one.
import { Link } from "@tanstack/react-router";
import { Globe, History, Rocket, Server } from "lucide-react";
import type { DnsStatus } from "@/lib/dnsplan";
import { DEPLOY_STATUS_TERMS, STATE_TERMS, namedActiveTerm, zoneServe } from "@/lib/dnsreview";
import { fmtRelative } from "@/lib/utils";
import { ErrorBox } from "@/components/ui";
import { Cell, Split, SplitCard, drill } from "@/components/overview/parts";

type CellTone = "neutral" | "ok" | "warn" | "err" | "info";
const cellTone = (t: string): CellTone => (t === "ok" || t === "warn" || t === "err" || t === "info" ? t : "neutral");

export function DnsServerCard({ status, error, className = "mb-4" }: { status?: DnsStatus; error?: unknown; className?: string }) {
  const named = status ? namedActiveTerm(status.named.active_state) : undefined;
  const zones = status?.zones ?? [];
  const good = status ? zones.filter((z) => zoneServe(z, status.named.active) === "insync" || zoneServe(z, status.named.active) === "ahead").length : 0;
  const last = status?.last_deploy;
  const lastTerm = last ? DEPLOY_STATUS_TERMS[last.status] : undefined;
  const draft = status ? (status.pending ? STATE_TERMS.pending : status.deployed ? STATE_TERMS.inForce : STATE_TERMS.notDeployed) : undefined;
  return (
    <SplitCard
      className={className}
      icon={<Globe />}
      title="DNS server"
      link={
        <Link to="/deployments" search={{ tab: "status" }} className={drill}>
          Deployments
        </Link>
      }
    >
      {error ? <ErrorBox error={error} className="m-3" /> : null}
      <Split className="grid-cols-2 xl:grid-cols-4">
        <Cell
          label="named"
          value={named?.label ?? "—"}
          muted={!status}
          tone={named ? cellTone(named.tone) : "neutral"}
          icon={<Server />}
          sub={status?.named.active && status.named.active_since ? `since ${fmtRelative(status.named.active_since)}` : status ? named?.help : undefined}
          tip={named ? `BIND's server, as systemd reports it. ${named.label}: ${named.help}` : "BIND's server, as systemd reports it."}
        />
        <Cell
          label="Zones served"
          value={
            status ? (
              <span>
                {good}
                <span className="text-fg-subtle">/{zones.length}</span>
              </span>
            ) : (
              "—"
            )
          }
          muted={!status}
          tone={!status || !zones.length ? "neutral" : good === zones.length ? "ok" : "warn"}
          icon={<Globe />}
          sub={status ? (zones.length ? (good === zones.length ? "every zone as deployed" : "see Status on Deployments") : "no zone file in force") : undefined}
          tip="Zones of the last known-good deployment that named serves with the deployed serial (or a newer one, from DNSSEC signing or dynamic updates), out of all of them."
        />
        <Cell
          label="Last deployment"
          value={lastTerm?.label ?? (status ? "none" : "—")}
          muted={!last}
          tone={lastTerm ? cellTone(lastTerm.tone) : "neutral"}
          icon={<Rocket />}
          sub={last ? `${fmtRelative(last.started_at)}${last.actor_name ? ` by ${last.actor_name}` : ""}` : status ? "nothing deployed yet" : undefined}
          tip={lastTerm ? `The latest deployment attempt. ${lastTerm.label}: ${lastTerm.help}` : "The latest deployment attempt."}
        />
        <Cell
          label="Draft"
          value={draft?.label ?? "—"}
          muted={!status}
          tone={draft ? cellTone(draft.tone) : "neutral"}
          icon={<History />}
          sub={status?.running ? `deployment running (job ${status.running})` : status?.pending ? "review and deploy it" : undefined}
          tip={draft ? `${draft.label}: ${draft.help}` : "Whether the saved draft is the configuration in force."}
        />
      </Split>
    </SplitCard>
  );
}
