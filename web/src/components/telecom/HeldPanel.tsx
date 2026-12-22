// Held telecom changes: an appliance's newer revision waiting for
// approval (its policy is hold, or the change conflicts). Each shows what
// approving it changes, zone by zone (the review's record changes), and
// Approve (POST /telecom/held/{id}/approve: the revision is accepted and
// deployed; dns.deploy). ApproveButton is shared with the Deployments card.
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useMutation } from "@tanstack/react-query";
import { CheckCheck, Hourglass } from "lucide-react";
import { api } from "@/lib/api";
import { HELD_REASON_TERMS, approveBlocked, changeSummary, type HeldChange, type TelecomView } from "@/lib/telecom";
import { Badge, Button, Card, CardHeader, Confirm, Empty } from "@/components/ui";
import { TermBadge } from "@/components/dns/review/parts";
import { ZoneChanges } from "@/components/dns/review/ReviewZones";
import { useDnsAccess } from "@/components/dns/useDnsDraft";
import { problemOf, useRefreshTelecom } from "@/components/integrations/common";
import { useOwnedNote } from "@/components/owner/useOwner";

export function ApproveButton({ h, onJob }: { h: HeldChange; onJob: (job: number, what: string) => void }) {
  const dns = useDnsAccess();
  const refresh = useRefreshTelecom();
  const [ask, setAsk] = useState(false);
  const blocked = useOwnedNote("sources") || approveBlocked(h, dns.deploy);
  const approve = useMutation({
    mutationFn: async () => {
      const r = await api.POST("/telecom/held/{id}/approve", { params: { path: { id: h.source_id } } });
      if (!r.response.ok || !r.data) throw new Error(problemOf(r.error, r.response.status));
      return r.data;
    },
    onSuccess: (r) => {
      setAsk(false);
      onJob(r.job_id, `${h.name}'s revision ${h.revision} approved`);
    },
    onSettled: refresh,
  });
  return (
    <>
      <Button
        size="sm"
        variant="primary"
        disabled={!!blocked}
        title={blocked || "Accept this revision and deploy it"}
        onClick={() => {
          approve.reset();
          setAsk(true);
        }}
      >
        <CheckCheck className="size-3.5" /> Approve
      </Button>
      <Confirm
        open={ask}
        onOpenChange={setAsk}
        title={`Approve ${h.name}'s revision ${h.revision}?`}
        confirmLabel="Approve and deploy"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>
          EasyDNS accepts the revision and deploys it at once: BIND checks the result before anything is installed, and the deployment is recorded in
          History with its reason. {changeSummary(h.changes)}
        </p>
        {approve.error && <p className="mt-2 text-err">{approve.error.message}</p>}
      </Confirm>
    </>
  );
}

/** HeldTitle is a held change's line: who, which revisions, why it waits. */
export function HeldTitle({ h }: { h: HeldChange }) {
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      {h.name}
      <TermBadge t={HELD_REASON_TERMS[h.reason]} />
      {h.conflicts > 0 && <Badge tone="err">{h.conflicts === 1 ? "1 conflict" : `${h.conflicts} conflicts`}</Badge>}
    </span>
  );
}

export function HeldPanel({ v, onJob }: { v: TelecomView; onJob: (job: number, what: string) => void }) {
  if (!v.held.length) {
    return (
      <Card>
        <Empty icon={<Hourglass className="size-6" />} title="No held changes">
          An appliance's change waits here when its policy is hold (Appliances), or when it conflicts with another origin's set. Under auto, a validated
          change is deployed at once.
        </Empty>
      </Card>
    );
  }
  return (
    <div className="space-y-4">
      {v.held.map((h) => (
        <Card key={h.source_id}>
          <CardHeader
            title={<HeldTitle h={h} />}
            description={
              <>
                Revision {h.accepted_revision || "none"} is served; revision {h.revision} waits. {changeSummary(h.changes)}
                {h.conflicts > 0 && (
                  <>
                    {" "}
                    <Link to="/telecom" search={{ tab: "conflicts" }} className="text-accent hover:underline">
                      Resolve its conflicts
                    </Link>{" "}
                    first.
                  </>
                )}
              </>
            }
            actions={<ApproveButton h={h} onJob={onJob} />}
          />
          <ZoneChanges zones={h.changes} />
        </Card>
      ))}
    </div>
  );
}
