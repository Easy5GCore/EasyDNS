// Telecom DNS, Overrides & notes: the pinned sets standing where an
// appliance generates one (an administrator's override, or a resolved
// conflict), against what the appliance generates now, each with a link to
// its zone's Records to unpin it; and what the merge changed or left out.
import { Link } from "@tanstack/react-router";
import { Pin, StickyNote } from "lucide-react";
import { MISC_TERMS, ORIGIN_TERMS, RECORD_TYPE_TERMS } from "@/lib/dnsterms";
import { zoneParam } from "@/lib/dnszones";
import { CONFLICT_TERMS, type TelecomView } from "@/lib/telecom";
import { Card, CardHeader, Empty, Table, Td, Th } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";

function DataList({ list }: { list: string[] }) {
  if (!list.length) return <span className="text-fg-subtle">none</span>;
  return (
    <ul className="space-y-0.5">
      {list.map((d, i) => (
        <li key={i} className="mono text-[12px] break-all">
          {d}
        </li>
      ))}
    </ul>
  );
}

export function OverridesPanel({ v }: { v: TelecomView }) {
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Overrides"
          description={
            <>
              <Explained term={MISC_TERMS.pinned} raw="Pinned" badge={false} /> sets standing where an appliance generates one: sync never changes
              them. Unpin one in its zone's Records to serve the appliance's version again.
            </>
          }
        />
        {v.overrides.length ? (
          <Table>
            <thead>
              <tr>
                <Th>Zone</Th>
                <Th>Owner</Th>
                <Th>Type</Th>
                <Th>Appliance</Th>
                <Th>Pinned</Th>
                <Th>The appliance generates</Th>
                <Th className="w-0" />
              </tr>
            </thead>
            <tbody>
              {v.overrides.map((o) => {
                const kind = o.origin.kind === "generated" || o.origin.kind === "imported" ? o.origin.kind : "admin";
                return (
                  <tr key={`${o.zone}/${o.owner}/${o.type}/${o.source}`} className="align-top">
                    <Td className="mono text-[12.5px]">{o.zone}</Td>
                    <Td className="mono text-[12.5px]">{o.owner}</Td>
                    <Td>
                      <Explained term={RECORD_TYPE_TERMS[o.type]} raw={o.type} tone="accent" className="mono" />
                    </Td>
                    <Td className="text-[12.5px]">{o.source_name || o.source}</Td>
                    <Td>
                      <span className="mb-1 inline-flex gap-1">
                        <Explained term={ORIGIN_TERMS[kind]} raw={kind} tone={kind === "admin" ? "neutral" : "violet"} />
                      </span>
                      <DataList list={o.pinned ?? []} />
                    </Td>
                    <Td>
                      <span className="mb-1 inline-flex">
                        <TermBadge t={o.differs ? CONFLICT_TERMS.differs : CONFLICT_TERMS.same} />
                      </span>
                      <DataList list={o.generated ?? []} />
                    </Td>
                    <Td className="w-0 whitespace-nowrap">
                      <Link to="/zones/$zone" params={{ zone: zoneParam(o.zone) }} className="text-[12.5px] text-accent hover:underline">
                        Records (unpin)
                      </Link>
                    </Td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        ) : (
          <Empty icon={<Pin className="size-6" />} title="No overrides">
            Override in a zone's Records pins a generated set to edit it; resolving a conflict can pin one too. They are listed here.
          </Empty>
        )}
      </Card>
      <Card>
        <CardHeader title="Notes" description="What merging the appliances' records into the DNS plan changed or left out, in words." />
        {v.notes.length ? (
          <ul className="divide-y divide-line">
            {v.notes.map((n, i) => (
              <li key={i} className="px-4 py-2 text-[12.5px]">
                <span className="font-medium">{n.source_name || n.source}</span>
                {n.zone && <span className="mono text-fg-muted"> · {n.zone}</span>}: {n.message}
              </li>
            ))}
          </ul>
        ) : (
          <Empty icon={<StickyNote className="size-6" />} title="No notes" />
        )}
      </Card>
    </div>
  );
}
