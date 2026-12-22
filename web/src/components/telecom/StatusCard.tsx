// Telecom DNS, the status at the top: where the appliances' NS glue points
// (EasyDNS's authoritative address), what of their accepted records is not
// live yet and why (the waiting block, with its changes), and the last
// deployment the telecom sync made.
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { fmtRelative, fmtTime } from "@/lib/utils";
import { TELECOM_DEPLOY_TERMS, TELECOM_TERMS, WAITING_TERMS, changeSummary, type TelecomView } from "@/lib/telecom";
import { Card, CardHeader } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { ZoneChanges } from "@/components/dns/review/ReviewZones";
import { Facts } from "@/components/integrations/common";

export function StatusCard({ v }: { v: TelecomView }) {
  const [open, setOpen] = useState(false);
  // Optional in practice: null while nothing waits or nothing was deployed.
  const w = v.waiting ?? undefined;
  const last = v.last_deploy ?? undefined;
  const waits = (w?.changes ?? []).filter((z) => z.status !== "unchanged");
  return (
    <Card className="mb-4">
      <CardHeader
        title="Telecom deployment"
        description="Where the appliances' zones point, what of their records waits to go live and why, and the last deployment the telecom sync made."
      />
      <Facts
        items={[
          [
            <Explained key="aa" term={TELECOM_TERMS.authAddress} raw="Authoritative address" badge={false} />,
            v.auth_address ? (
              <span className="mono">{v.auth_address}</span>
            ) : (
              <span className="text-warn">
                None: no listener answers authoritatively. Add one in{" "}
                <Link to="/server" className="text-accent hover:underline">
                  DNS server
                </Link>
                .
              </span>
            ),
          ],
          [
            "Waiting",
            w ? (
              <span key="w" className="space-y-1">
                <span className="flex flex-wrap items-center gap-1.5">
                  <TermBadge t={WAITING_TERMS[w.reason]} />
                  <span>{w.detail}</span>
                </span>
                {waits.length > 0 && (
                  <button type="button" className="block text-[12.5px] text-accent hover:underline" onClick={() => setOpen((o) => !o)}>
                    {open ? "Hide what waits" : `Show what waits: ${changeSummary(waits)}`}
                  </button>
                )}
                {w.reason === "not_deployed" && (
                  <Link to="/deployments" search={{ tab: "review" }} className="block text-[12.5px] text-accent hover:underline">
                    Review & deploy the draft
                  </Link>
                )}
              </span>
            ) : (
              <span key="w" className="text-fg-muted">
                Nothing: every accepted record is served{v.held.length ? " (held changes wait for approval below)" : ""}.
              </span>
            ),
          ],
          [
            "Last telecom deployment",
            last ? (
              <span key="l" className="space-y-0.5">
                <span className="flex flex-wrap items-center gap-1.5">
                  <TermBadge t={TELECOM_DEPLOY_TERMS[last.status]} />
                  <span title={fmtTime(last.at)}>{fmtRelative(last.at)}</span>
                  {last.job_id > 0 && (
                    <Link to="/deployments" search={{ tab: "deploy", job: last.job_id }} className="text-accent hover:underline">
                      Job {last.job_id}
                    </Link>
                  )}
                </span>
                {last.reason && <span className="block text-fg-muted">{last.reason}</span>}
                {last.error && <span className="block text-err">{last.error}</span>}
              </span>
            ) : (
              <span key="l" className="text-fg-muted">
                None since EasyDNS started.
              </span>
            ),
          ],
          [
            <Explained key="p" term={TELECOM_TERMS.parallel} raw="The cores' own DNS" badge={false} />,
            <span key="pv" className="text-fg-muted">
              Kept running: EasyDNS serves the same names in parallel.
            </span>,
          ],
        ]}
      />
      {open && waits.length > 0 && (
        <div className="border-t border-line">
          <ZoneChanges zones={waits} />
        </div>
      )}
    </Card>
  );
}
