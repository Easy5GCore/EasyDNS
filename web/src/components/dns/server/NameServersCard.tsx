// The HA pair's name servers (server.name_servers): each a fully qualified
// host name on node a or b. In a pair every primary zone's apex NS set
// lists them besides its own NS records, each name inside a zone of the
// plan gets an address record at its node's loopback, and every SOA names
// the first node a name server as the primary (MNAME). A standalone server
// refuses them. When the list is empty, the recommended ns1 (node a) and
// ns2 (node b) of the plan's first primary zone are one click away.
import { Plus, Trash2 } from "lucide-react";
import { Button, Input, Select, Table, Td, Th, Tip } from "@/components/ui";
import { problemText, type NameServer } from "@/lib/dnsplan";
import { NAME_SERVER_NODES, NAME_SERVER_NODE_TERMS, NAME_SERVER_TERMS, newNameServer, suggestNameServers } from "@/lib/dnsserver";
import type { Term } from "@/lib/dnsterms";
import { FieldError } from "../parts";
import { Section, TermList, type TabProps } from "./common";

export function NameServersCard({ plan, set, ro, problems }: TabProps) {
  const list = plan.server.name_servers ?? [];
  const suggested = suggestNameServers(plan);
  const save = (next: NameServer[]) =>
    set((p) => {
      if (next.length) p.server.name_servers = next;
      else delete p.server.name_servers;
    });
  const put = (i: number, ns: NameServer) => save(list.map((x, j) => (j === i ? ns : x)));

  return (
    <Section
      title="Name servers (HA pair)"
      description="For an HA pair only: a standalone server refuses them. In a pair every primary zone's apex NS set lists them besides the zone's own NS records, each name inside a zone of the plan gets an address record at its node's loopback (in place of that zone's own A and AAAA sets at the name), and every zone's SOA names the first node a name server as the primary (MNAME)."
      actions={
        !ro && (
          <Button size="sm" variant="outline" onClick={() => save([...list, newNameServer(list)])}>
            <Plus className="size-3.5" /> Add name server
          </Button>
        )
      }
      flush
    >
      <Table>
        <thead>
          <tr>
            <Th>
              <Tip content={NAME_SERVER_TERMS.name.help}>
                <span className="cursor-help">{NAME_SERVER_TERMS.name.label}</span>
              </Tip>
            </Th>
            <Th>
              <Tip content={NAME_SERVER_TERMS.node.help}>
                <span className="cursor-help">{NAME_SERVER_TERMS.node.label}</span>
              </Tip>
            </Th>
            <Th />
          </tr>
        </thead>
        <tbody>
          {list.map((ns, i) => {
            const nodeTerm = (NAME_SERVER_NODE_TERMS as Record<string, Term | undefined>)[ns.node];
            return (
              <tr key={i} className="align-top">
                <Td>
                  <Input
                    className="mono w-72 text-[12.5px]"
                    value={ns.name}
                    placeholder="ns1.example.net."
                    aria-label="Name server"
                    spellCheck={false}
                    disabled={ro}
                    onChange={(e) => put(i, { ...ns, name: e.target.value.trim() })}
                  />
                  <FieldError text={problemText(problems, `server.name_servers[${i}]`, false)} className="mt-1 max-w-md" />
                </Td>
                <Td>
                  <Select
                    className="w-32"
                    value={ns.node}
                    aria-label="Node"
                    title={nodeTerm?.help}
                    disabled={ro}
                    onChange={(e) => put(i, { ...ns, node: e.target.value })}
                  >
                    {!nodeTerm && <option value={ns.node}>{ns.node || "choose a node"}</option>}
                    {NAME_SERVER_NODES.map((n) => (
                      <option key={n} value={n}>
                        {NAME_SERVER_NODE_TERMS[n].label}
                      </option>
                    ))}
                  </Select>
                </Td>
                <Td>
                  <Button variant="ghost" size="sm" aria-label="Remove name server" disabled={ro} onClick={() => save(list.filter((_, j) => j !== i))}>
                    <Trash2 className="size-3.5" />
                  </Button>
                </Td>
              </tr>
            );
          })}
          {list.length === 0 && (
            <tr>
              <Td colSpan={3} className="text-center text-fg-muted">
                <p>No name servers: right for a standalone server. An HA pair lists ns1 on node a and ns2 on node b.</p>
                {!ro && suggested.length > 0 && (
                  <Button size="sm" variant="outline" className="mt-2" onClick={() => save(suggested)}>
                    Use {suggested.map((s) => s.name).join(" and ")}
                  </Button>
                )}
                {!ro && suggested.length === 0 && (
                  <p className="mt-1 text-xs">Without a primary zone there is nothing to suggest: add the names by hand.</p>
                )}
              </Td>
            </tr>
          )}
        </tbody>
      </Table>
      <div className="space-y-3 border-t border-line p-4">
        <FieldError text={problemText(problems, "server.name_servers")} />
        <TermList terms={NAME_SERVER_NODE_TERMS} words={NAME_SERVER_NODES} />
      </div>
    </Section>
  );
}
