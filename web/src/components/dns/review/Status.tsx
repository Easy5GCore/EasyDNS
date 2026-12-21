// What runs now (GET /dns/status): named's state, each zone's deployed
// serial against the one named serves, and the last deployment and the
// last known-good one with their files and zones. The Deployments page's
// Status tab, and the outcome of a deployment.
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { Card, CardHeader, Empty, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { fmtRelative, fmtTime } from "@/lib/utils";
import type { DeployRecord, DnsStatus } from "@/lib/dnsplan";
import {
  DEPLOY_STATUS_TERMS,
  STATE_TERMS,
  ZONE_SERVE_TERMS,
  deploySourceTerm,
  namedActiveTerm,
  namedSubTerm,
  shortHash,
  unitFileTerm,
  zoneServe,
} from "@/lib/dnsreview";
import { Serial, ShowMore, TermBadge } from "./parts";

/** NamedLine is named's state: active state, process, boot and since. */
export function NamedLine({ named }: { named: DnsStatus["named"] }) {
  const sub = namedSubTerm(named.sub_state);
  const file = unitFileTerm(named.unit_file_state);
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-[13px]">
      <span className="font-medium">named</span>
      <TermBadge t={namedActiveTerm(named.active_state)} />
      {sub && (
        <span className="text-fg-muted">
          process <Explained term={sub} raw={named.sub_state} badge={false} />
        </span>
      )}
      {file && (
        <span className="text-fg-muted">
          at boot <Explained term={file} raw={named.unit_file_state} badge={false} />
        </span>
      )}
      {named.active && named.active_since && (
        <span className="text-fg-muted" title={fmtTime(named.active_since)}>
          since {fmtRelative(named.active_since)}
        </span>
      )}
    </div>
  );
}

/** ZonesTable is each zone in force: deployed serial, served serial,
 * loaded, last loaded and named's error. */
export function ZonesTable({ status }: { status: DnsStatus }) {
  const zones = status.zones ?? [];
  if (!zones.length) {
    return (
      <p className="px-4 py-3 text-[12.5px] text-fg-muted">
        {status.deployed ? "No zone file is in force (the deployed plan has no primary zones)." : "Nothing is deployed yet."}
      </p>
    );
  }
  return (
    <Table>
      <thead>
        <tr>
          <Th>Zone</Th>
          <Th>View</Th>
          <Th>Deployed serial</Th>
          <Th>Served serial</Th>
          <Th>State</Th>
          <Th>Last loaded</Th>
        </tr>
      </thead>
      <tbody>
        {zones.map((z) => {
          const s = zoneServe(z, status.named.active);
          return (
            <tr key={z.path} className="align-top">
              <Td>
                <Link to="/zones/$zone" params={{ zone: z.zone }} className="mono text-[12.5px] hover:text-accent">
                  {z.zone}
                </Link>
                {z.error && <p className="mono mt-0.5 text-[11.5px] break-all text-err">{z.error}</p>}
              </Td>
              <Td className="text-[12.5px] text-fg-muted">{z.view || "—"}</Td>
              <Td className="text-[12.5px]">
                <Serial n={z.serial} />
              </Td>
              <Td className="text-[12.5px]">
                <Serial n={z.live_serial} none="—" />
              </Td>
              <Td>
                <TermBadge t={ZONE_SERVE_TERMS[s]} />
              </Td>
              <Td className="text-[12px] text-fg-muted">{z.last_loaded ? <span title={z.last_loaded}>{fmtRelative(z.last_loaded)}</span> : "—"}</Td>
            </tr>
          );
        })}
      </tbody>
    </Table>
  );
}

/** DeployCard is one deployment record: who, when, outcome, files and
 * zones with their hashes. */
export function DeployCard({ title, description, rec }: { title: string; description: string; rec?: DeployRecord }) {
  const [files, setFiles] = useState(false);
  const [zones, setZones] = useState(false);
  if (!rec) {
    return (
      <Card>
        <CardHeader title={title} description={description} />
        <Empty title="None yet" />
      </Card>
    );
  }
  const src = deploySourceTerm(rec.source);
  return (
    <Card>
      <CardHeader
        title={title}
        description={description}
        actions={
          <Link to="/jobs/$id" params={{ id: String(rec.job_id) }} className="text-[12.5px] text-accent hover:underline">
            Job {rec.job_id}
          </Link>
        }
      />
      <div className="space-y-1.5 px-4 py-3 text-[13px]">
        <div className="flex flex-wrap items-center gap-2">
          <TermBadge t={DEPLOY_STATUS_TERMS[rec.status]} />
          <Explained term={src} raw={rec.source} />
          {rec.version_id ? <span className="text-fg-muted">version {rec.version_id}</span> : null}
        </div>
        <p className="text-fg-muted">
          {rec.actor_name ? `By ${rec.actor_name}, started` : "Started"} <span title={fmtTime(rec.started_at)}>{fmtRelative(rec.started_at)}</span>
          {rec.finished_at && (
            <>
              , finished <span title={fmtTime(rec.finished_at)}>{fmtRelative(rec.finished_at)}</span>
            </>
          )}
          .
        </p>
        {rec.error && <p className="mono text-[12px] whitespace-pre-wrap text-err">{rec.error}</p>}
      </div>
      <div className="border-t border-line px-4 py-2 text-[12px] text-fg-muted">
        {rec.files.length} {rec.files.length === 1 ? "file" : "files"} · {rec.zones.length} {rec.zones.length === 1 ? "zone" : "zones"}
        <span className="text-fg-subtle"> (keys.conf is recorded without its hash: it holds the TSIG secrets)</span>
      </div>
      {files && (
        <Table>
          <thead>
            <tr>
              <Th>File</Th>
              <Th>SHA-256</Th>
            </tr>
          </thead>
          <tbody>
            {rec.files.map((f) => (
              <tr key={f.path}>
                <Td className="mono text-[12px] break-all">{f.path}</Td>
                <Td className="mono text-[12px] text-fg-muted" title={f.sha256}>
                  {shortHash(f.sha256)}…
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      <ShowMore open={files} onToggle={() => setFiles((v) => !v)} more="Show the files" less="Hide the files" hidden={!rec.files.length} />
      {zones && (
        <Table>
          <thead>
            <tr>
              <Th>Zone</Th>
              <Th>View</Th>
              <Th>Serial</Th>
              <Th>Hash</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {rec.zones.map((z) => (
              <tr key={z.path}>
                <Td className="mono text-[12px]">{z.zone}</Td>
                <Td className="text-[12px] text-fg-muted">{z.view || "—"}</Td>
                <Td className="text-[12px]">
                  <Serial n={z.serial} />
                </Td>
                <Td className="mono text-[12px] text-fg-muted" title={z.hash}>
                  {shortHash(z.hash)}…
                </Td>
                <Td>{z.changed && <TermBadge t={STATE_TERMS.zoneChanged} />}</Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      <ShowMore open={zones} onToggle={() => setZones((v) => !v)} more="Show the zones" less="Hide the zones" hidden={!rec.zones.length} />
    </Card>
  );
}

/** StatusPanel is the Deployments page's Status tab. */
export function StatusPanel({ status, onFollow }: { status: DnsStatus; onFollow: (job: number) => void }) {
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="named"
          description="BIND's server, as systemd reports it. Read every 10 seconds."
          actions={<TermBadge t={status.deployed ? STATE_TERMS.deployed : STATE_TERMS.notDeployed} />}
        />
        <div className="space-y-2 px-4 py-3">
          <NamedLine named={status.named} />
          {status.deployed && status.deployed_at && (
            <p className="text-[12.5px] text-fg-muted">
              The configuration in force was deployed <span title={fmtTime(status.deployed_at)}>{fmtRelative(status.deployed_at)}</span>.
              {status.pending && " The saved draft differs from it."}
            </p>
          )}
          {status.running > 0 && (
            <p className="text-[12.5px]">
              A deployment is running (job {status.running}).{" "}
              <button type="button" className="text-accent hover:underline" onClick={() => onFollow(status.running)}>
                Follow it
              </button>
            </p>
          )}
        </div>
      </Card>
      <Card>
        <CardHeader
          title="Zones served"
          description="Each zone of the last known-good deployment: the serial deployed, and the serial named answers with now."
        />
        <ZonesTable status={status} />
      </Card>
      <div className="grid items-start gap-4 xl:grid-cols-2">
        <DeployCard title="Last deployment" description="The latest attempt, whatever its outcome." rec={status.last_deploy} />
        <DeployCard
          title="Last known-good"
          description="The latest verified deployment: what a failed deployment returns to."
          rec={status.last_known_good}
        />
      </div>
    </div>
  );
}
