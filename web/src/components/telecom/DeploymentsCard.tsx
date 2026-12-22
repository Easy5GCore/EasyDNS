// The Deployments page's card of telecom changes that wait: each held
// appliance change with Approve, and the conflicts that hold every
// deployment, with links to Telecom DNS. Shown only when something waits
// (and the user may see the appliances: sources.read).
import { Link } from "@tanstack/react-router";
import { Hourglass } from "lucide-react";
import { CONFLICT_TERMS, changeSummary, telecomCounts } from "@/lib/telecom";
import { Card, CardHeader, ErrorBox } from "@/components/ui";
import { TermBadge } from "@/components/dns/review/parts";
import { useSourcesAccess, useTelecom } from "@/components/integrations/common";
import { ApproveButton, HeldTitle } from "./HeldPanel";

export function TelecomWaitingCard({ onJob }: { onJob: (job: number) => void }) {
  const access = useSourcesAccess();
  const q = useTelecom(access.read, 15_000);
  const v = q.data;
  const n = telecomCounts(v);
  if (q.error) return <ErrorBox error={q.error} className="mb-4" />;
  if (!v || (n.held === 0 && n.blocking === 0)) return null;
  return (
    <Card className="mb-4">
      <CardHeader
        title={
          <span className="inline-flex items-center gap-2">
            <Hourglass className="size-4 text-warn" /> Telecom changes wait
          </span>
        }
        description="Changes the paired appliances sent that wait for an administrator: approve them here, or review them in Telecom DNS."
        actions={
          <Link to="/telecom" search={{ tab: n.blocking ? "conflicts" : "held" }} className="text-[12.5px] text-accent hover:underline">
            Telecom DNS
          </Link>
        }
      />
      {n.blocking > 0 && (
        <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5 text-[12.5px]">
          <TermBadge t={{ ...CONFLICT_TERMS.holding, label: `${n.blocking} ${n.blocking === 1 ? "conflict holds" : "conflicts hold"} deployment` }} />
          <span className="text-fg-muted">Every deployment waits until they are resolved.</span>
          <Link to="/telecom" search={{ tab: "conflicts" }} className="text-accent hover:underline">
            Resolve them
          </Link>
        </div>
      )}
      <ul className="divide-y divide-line">
        {v.held.map((h) => (
          <li key={h.source_id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-[13px]">
            <div className="min-w-0 space-y-0.5">
              <HeldTitle h={h} />
              <p className="text-[12.5px] text-fg-muted">
                Revision {h.revision} waits (revision {h.accepted_revision || "none"} is served). {changeSummary(h.changes)}{" "}
                <Link to="/telecom" search={{ tab: "held" }} className="text-accent hover:underline">
                  See the changes
                </Link>
              </p>
            </div>
            <ApproveButton h={h} onJob={(job) => onJob(job)} />
          </li>
        ))}
      </ul>
    </Card>
  );
}
