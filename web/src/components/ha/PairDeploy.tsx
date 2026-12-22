import { RefreshCw } from "lucide-react";
import { useCan } from "@/lib/auth";
import { fmtTime } from "@/lib/utils";
import { ageText } from "@/lib/ha";
import { ZONE_COMPARE, pairDeployView, reasonCode, renderState, syncNeeded, zoneCompare, type PairStateLike } from "@/lib/hapage";
import { Badge, Button, Callout, Card, CardHeader, Empty, Table, Td, Th, Tip } from "@/components/ui";
import { HelpLabel, Rows, useNow, type Row } from "@/components/ha/HAStatus";
import { HAErrorBox, PERM, useStandbySync } from "@/components/ha/shared";

/**
 * SyncButton is Bring the standby up to date (POST /ha/standby/sync): the
 * active node asks the standby to render the DNS version in force now. It is
 * offered on the active node to users with ha.write.
 */
export function SyncButton({ active, primary }: { active: boolean; primary?: boolean }) {
  const can = useCan();
  const sync = useStandbySync();
  if (!can(PERM.write)) return null;
  return (
    <span className="inline-flex flex-col items-end gap-1">
      <Tip content={active ? "Ask the standby to render the DNS version in force now" : "Ask from the active node"}>
        <span>
          <Button variant={primary ? "primary" : "outline"} disabled={!active} loading={sync.isPending} onClick={() => sync.mutate()}>
            <RefreshCw className="size-3.5" /> Bring the standby up to date
          </Button>
        </span>
      </Tip>
      <HAErrorBox error={sync.error} className="max-w-md text-left" />
    </span>
  );
}

/** DegradedBanner is the Overview's banner while the standby does not serve the version in force. */
export function DegradedBanner({ pair }: { pair: PairStateLike }) {
  const now = useNow();
  const v = pairDeployView(pair);
  return (
    <Callout tone="err" title={`The pair is degraded${pair.since ? ` since ${fmtTime(pair.since)} (${ageText(pair.since, now)})` : ""}`}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <p>{v.text}</p>
          {pair.reason_code && (
            <p className="mt-1 text-[12px]">
              <span className="mono">{pair.reason_code}</span> ({reasonCode(pair.reason_code).word}): {reasonCode(pair.reason_code).help}
            </p>
          )}
          <p className="mt-1 text-[12px] text-fg-muted">
            The active node serves on and is never rolled back for it; a failover now would serve the standby's older version. Fix the cause, then bring the
            standby up to date.
          </p>
        </div>
        <SyncButton active primary />
      </div>
    </Callout>
  );
}

/**
 * PairDeployCard is the pair deploy as the active node sees it (GET
 * /ha/status, pair): the DNS version in force, whether the standby serves it
 * (and why not, as a code), the standby's last render report (its state,
 * version, request, what it did and the error) and the zones with the active
 * node's and the standby's serials side by side.
 */
export function PairDeployCard({ pair, active }: { pair: PairStateLike | null; active: boolean }) {
  const now = useNow();
  const v = pairDeployView(pair);
  const sb = pair?.standby ?? null;
  const st = sb ? renderState(sb.state) : null;
  const zones = zoneCompare(pair);
  const differ = zones.filter((z) => z.state !== "same").length;
  const rows: Row[] = [];
  if (pair) {
    rows.push(["Version in force", pair.version ? <span className="mono">{pair.version}</span> : "nothing deployed yet", "pair.version"]);
    rows.push(["Pair deploy", <Badge tone={v.tone}>{v.word}</Badge>, pair.degraded ? "pair.degraded" : undefined]);
    if (pair.degraded) {
      if (pair.reason_code) {
        const rc = reasonCode(pair.reason_code);
        rows.push([
          "Reason code",
          <span className="inline-flex flex-wrap items-center gap-2">
            <Badge tone="err">
              <span className="mono">{pair.reason_code}</span>
            </Badge>
            <span className="text-[12px] text-fg-muted">
              {rc.word}: {rc.help}
            </span>
          </span>,
          "pair.reason_code",
        ]);
      }
      rows.push(["Reason", pair.reason || "—", "pair.reason"]);
      if (pair.since) rows.push(["Degraded since", `${fmtTime(pair.since)} (${ageText(pair.since, now)})`, "pair.since"]);
    }
  }
  if (sb && st) {
    rows.push(
      [
        "Standby render",
        <span className="inline-flex flex-wrap items-center gap-2">
          <Badge tone={st.tone}>{st.word}</Badge>
          <span className="text-[12px] text-fg-muted">{st.help}</span>
        </span>,
        "pair.standby.state",
      ],
      ["Version rendered", <span className="mono">{sb.version}</span>, "pair.standby.version"],
      ["Started", `${fmtTime(sb.started)} (${ageText(sb.started, now)})`, "pair.standby.started"],
      ["Finished", sb.finished ? `${fmtTime(sb.finished)} (${ageText(sb.finished, now)})` : "—", "pair.standby.finished"],
      ["Request", sb.id ? <span className="mono">{sb.id}</span> : "the standby's timer", "pair.standby.id"],
    );
    if (sb.gtid) rows.push(["Replication position", <span className="mono break-all">{sb.gtid}</span>, "pair.standby.gtid"]);
    if (sb.error) rows.push(["Error", <span className="text-err">{sb.error}</span>, "pair.standby.error"]);
  }
  return (
    <Card>
      <CardHeader
        title={<HelpLabel label="Pair deploy" help="pair.standby" />}
        description="Every deploy runs on the active node first; then the standby renders the same DNS version from its replicated copy and reports the zones it serves. Whether the standby serves the version in force."
        actions={pair ? <Badge tone={v.tone}>{v.word}</Badge> : undefined}
      />
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-line px-4 py-3 text-[13px]">
        <p className={v.tone === "err" ? "text-err" : v.tone === "ok" ? "" : "text-fg-muted"}>{v.text}</p>
        {pair && (syncNeeded(pair) || v.kind === "in_step") && <SyncButton active={active} primary={syncNeeded(pair)} />}
      </div>
      {rows.length > 0 && <Rows rows={rows} />}
      {pair && (
        <>
          <div className="border-t border-line px-4 pt-3 text-[13px] font-medium">
            <HelpLabel
              label={`Zones: the active node's and the standby's serials (${zones.length}${sb && differ ? `, ${differ} not the same` : ""})`}
              help="pair.zones"
            />
          </div>
          {zones.length === 0 ? (
            <Empty title="No zone">Neither the version in force nor the standby's last render serves a zone.</Empty>
          ) : (
            <div className="max-h-80 overflow-auto">
              <Table>
                <thead>
                  <tr>
                    <Th>Zone</Th>
                    <Th>Active node</Th>
                    <Th>Standby</Th>
                    <Th>
                      <HelpLabel label="Compared" help="pair.standby.zones" />
                    </Th>
                  </tr>
                </thead>
                <tbody>
                  {zones.map((z) => {
                    const c = ZONE_COMPARE[z.state];
                    return (
                      <tr key={z.key}>
                        <Td className="mono text-[12px]">{z.label}</Td>
                        <Td className="mono text-[12px]">{z.active ?? "—"}</Td>
                        <Td className="mono text-[12px]">{z.standby ?? "—"}</Td>
                        <Td>
                          <Tip content={c.help}>
                            <span>
                              <Badge tone={c.tone}>{c.word}</Badge>
                            </span>
                          </Tip>
                        </Td>
                      </tr>
                    );
                  })}
                </tbody>
              </Table>
            </div>
          )}
        </>
      )}
      {sb && (
        <>
          {sb.lines.length > 0 && (
            <div className="border-t border-line px-4 py-3">
              <div className="mb-1 text-[13px] font-medium">
                <HelpLabel label="What the render did" help="pair.standby.lines" />
              </div>
              <ol className="mono space-y-0.5 text-[12px] break-words text-fg-muted">
                {sb.lines.map((l, i) => (
                  <li key={i}>{l}</li>
                ))}
              </ol>
            </div>
          )}
        </>
      )}
    </Card>
  );
}
