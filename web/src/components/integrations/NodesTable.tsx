// An appliance's nodes, one row each (a single core is one row; an HA pair
// two, plus the pair's own address when the link named it): the role
// EasyDNS last saw, which node the link follows now, when it last
// answered, whether its certificate chains to the CA pinned for it (a
// mismatch is refused) and its last error.
import { Table, Td, Th } from "@/components/ui";
import { fmtRelative, fmtTime } from "@/lib/utils";
import { NODE_TERMS, nodeRoleTerm, pinStateTerm, type SourceNode } from "@/lib/telecom";
import { TermBadge } from "@/components/dns/review/parts";

function When({ at }: { at?: string | null }) {
  if (!at) return <span className="text-fg-subtle">never</span>;
  return <span title={fmtTime(at)}>{fmtRelative(at)}</span>;
}

export function NodesTable({ nodes }: { nodes: readonly SourceNode[] }) {
  return (
    <Table>
      <thead>
        <tr>
          <Th>Node</Th>
          <Th>URL</Th>
          <Th>Role</Th>
          <Th>Link</Th>
          <Th>Last answer</Th>
          <Th>Certificate</Th>
          <Th>Last error</Th>
        </tr>
      </thead>
      <tbody>
        {nodes.map((n, i) => {
          const pin = pinStateTerm(n.pin_state);
          return (
            <tr key={`${n.node}/${n.url}/${i}`} className="align-top">
              <Td className="whitespace-nowrap">
                <span className="mono font-medium">{n.node || "—"}</span>
                {n.hostname && <span className="block text-[12px] text-fg-muted">{n.hostname}</span>}
                {n.paired && <TermBadge t={NODE_TERMS.paired} className="mt-0.5" />}
              </Td>
              <Td>
                <span className="mono text-[12px] break-all">{n.url}</span>
                {(n.client_addresses ?? []).length > 0 && (
                  <span className="block text-[11.5px] text-fg-muted">clients: {(n.client_addresses ?? []).join(", ")}</span>
                )}
              </Td>
              <Td className="whitespace-nowrap">
                <TermBadge t={nodeRoleTerm(n.role)} />
                {n.role_seen_at && (
                  <span className="block text-[11.5px] text-fg-muted">
                    seen <When at={n.role_seen_at} />
                  </span>
                )}
              </Td>
              <Td>{n.answering ? <TermBadge t={NODE_TERMS.answering} /> : <span className="text-fg-subtle">—</span>}</Td>
              <Td className="text-[12.5px] whitespace-nowrap">
                <When at={n.last_answer_at} />
              </Td>
              <Td>
                <TermBadge t={pin} />
                {n.pin && (
                  <span className="mono block max-w-44 truncate text-[11px] text-fg-subtle" title={n.pin}>
                    {n.pin}
                  </span>
                )}
              </Td>
              <Td className="text-[12.5px]">
                {n.last_error ? (
                  <span className="text-err">
                    {n.last_error}{" "}
                    <span className="text-fg-muted">
                      (<When at={n.last_error_at} />)
                    </span>
                  </span>
                ) : (
                  <span className="text-fg-subtle">none</span>
                )}
              </Td>
            </tr>
          );
        })}
      </tbody>
    </Table>
  );
}
