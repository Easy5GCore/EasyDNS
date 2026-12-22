// Listeners: the addresses BIND answers on (listen-on, listen-on-v6), each
// with a port, a role (authoritative, recursive or both), its node in an
// HA pair (both nodes, node a or b, floating, or the node's own loopback,
// which holds no address) and the service /32 it lives on. New ones come
// from the host's addresses (GET /network, with network.read) or are
// typed.
import { useId } from "react";
import { useQuery } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { Button, Callout, Input, Menu, MenuItem, MenuSeparator, Select, Table, Td, Th, Tip } from "@/components/ui";
import { NODE_LOOPBACK, NODE_LOOPBACK_TEXT, isNodeLoopback, problemText, type Listener } from "@/lib/dnsplan";
import { LISTENER_NODES, LISTENER_NODE_TERMS, LISTENER_ROLE_TERMS, type Term } from "@/lib/dnsterms";
import { LISTENER_FIELD_TERMS, hostAddresses, setListenerNode } from "@/lib/dnsserver";
import { FieldError } from "../parts";
import { Section, TermList, type TabProps } from "./common";
import { NameServersCard } from "./NameServersCard";

const ROLES = ["both", "auth", "recursive"] as const;

export function ListenersTab({ plan, set, ro, problems }: TabProps) {
  const can = useCan();
  const netRead = can("network.read");
  const net = useQuery({
    queryKey: ["network"],
    queryFn: () => unwrap(api.GET("/network")),
    enabled: netRead,
    staleTime: 60_000,
  });
  const listId = useId();
  const listeners = plan.server.listeners ?? [];
  const recursion = plan.server.recursion.enabled;
  const host = hostAddresses(net.data?.links);
  const free = host.filter((a) => !listeners.some((l) => l.address === a.address));
  const put = (i: number, l: Listener) => set((p) => void (p.server.listeners[i] = l));
  const add = (address: string, node?: string) =>
    set(
      (p) =>
        void (p.server.listeners = [
          ...(p.server.listeners ?? []),
          { address, role: p.server.recursion.enabled ? "both" : "auth", ...(node ? { node } : {}) },
        ]),
    );
  const authOnly = listeners.some((l) => l.role === "auth") && recursion;

  return (
    <>
      <Section
        title="Listeners"
        description="The addresses BIND answers on. listen-on and listen-on-v6 list exactly these; a family without any listener gets none."
        actions={
          !ro && (
            <Menu
              trigger={
                <Button size="sm" variant="outline">
                  <Plus className="size-3.5" /> Add listener
                </Button>
              }
            >
              {free.map((a) => (
                <MenuItem key={a.address} onSelect={() => add(a.address)}>
                  <span className="mono">{a.address}</span>
                  <span className="text-xs text-fg-subtle">{a.link}</span>
                </MenuItem>
              ))}
              {free.length > 0 && <MenuSeparator />}
              <MenuItem onSelect={() => add("")}>Type an address</MenuItem>
              <MenuItem onSelect={() => add("", NODE_LOOPBACK)}>The node's own loopback (HA pair)</MenuItem>
            </Menu>
          )
        }
        flush
      >
        <datalist id={listId}>
          {host.map((a) => (
            <option key={a.address} value={a.address}>
              {a.link}
            </option>
          ))}
        </datalist>
        <Table>
          <thead>
            <tr>
              <Th>
                <Tip content={LISTENER_FIELD_TERMS.address.help}>
                  <span className="cursor-help">Address</span>
                </Tip>
              </Th>
              <Th>
                <Tip content={LISTENER_FIELD_TERMS.node.help}>
                  <span className="cursor-help">Node</span>
                </Tip>
              </Th>
              <Th>
                <Tip content={LISTENER_FIELD_TERMS.port.help}>
                  <span className="cursor-help">Port</span>
                </Tip>
              </Th>
              <Th>
                <Tip content={LISTENER_FIELD_TERMS.role.help}>
                  <span className="cursor-help">Role</span>
                </Tip>
              </Th>
              <Th>
                <Tip content={LISTENER_FIELD_TERMS.service.help}>
                  <span className="cursor-help">Service</span>
                </Tip>
              </Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {listeners.map((l, i) => {
              const err = problemText(problems, `server.listeners[${i}]`, false);
              const term = LISTENER_ROLE_TERMS[l.role];
              const node = l.node ?? "";
              const nodeTerm = (LISTENER_NODE_TERMS as Record<string, Term | undefined>)[node];
              const loop = isNodeLoopback(l);
              return (
                <tr key={i} className="align-top">
                  <Td>
                    <Input
                      className="mono w-56 text-[12.5px]"
                      value={loop ? "" : l.address}
                      list={listId}
                      placeholder={loop ? NODE_LOOPBACK_TEXT : "192.0.2.53"}
                      title={loop ? LISTENER_NODE_TERMS.loopback.help : undefined}
                      aria-label="Address"
                      disabled={ro || loop}
                      onChange={(e) => put(i, { ...l, address: e.target.value.trim() })}
                    />
                    <FieldError text={err} className="mt-1 max-w-md" />
                  </Td>
                  <Td>
                    <Select
                      className="w-36"
                      value={node}
                      aria-label="Node"
                      title={nodeTerm?.help}
                      disabled={ro}
                      onChange={(e) => put(i, setListenerNode(l, e.target.value))}
                    >
                      {!nodeTerm && <option value={node}>{node}</option>}
                      {LISTENER_NODES.map((n) => (
                        <option key={n || "both"} value={n}>
                          {LISTENER_NODE_TERMS[n].label}
                        </option>
                      ))}
                    </Select>
                  </Td>
                  <Td>
                    <Input
                      className="mono w-20 text-[12.5px]"
                      value={l.port ? String(l.port) : ""}
                      placeholder="53"
                      aria-label="Port"
                      inputMode="numeric"
                      disabled={ro}
                      onChange={(e) => {
                        const n = Number(e.target.value);
                        const { port: _p, ...rest } = l;
                        void _p;
                        put(i, e.target.value === "" || !Number.isFinite(n) ? rest : { ...l, port: n });
                      }}
                    />
                  </Td>
                  <Td>
                    <Select
                      className="w-40"
                      value={l.role}
                      aria-label="Role"
                      title={term?.help}
                      disabled={ro}
                      onChange={(e) => put(i, { ...l, role: e.target.value })}
                    >
                      {!term && <option value={l.role}>{l.role || "choose a role"}</option>}
                      {ROLES.map((r) => (
                        <option key={r} value={r}>
                          {LISTENER_ROLE_TERMS[r].label}
                        </option>
                      ))}
                    </Select>
                    {l.role === "recursive" && !recursion && (
                      <p className="mt-1 max-w-56 text-xs text-warn">Recursion is off: a recursive listener needs it on.</p>
                    )}
                  </Td>
                  <Td>
                    <Input
                      className="mono w-36 text-[12.5px]"
                      value={l.service ?? ""}
                      placeholder={loop ? "none" : "host address"}
                      aria-label="Service"
                      disabled={ro || loop}
                      onChange={(e) => {
                        const v = e.target.value.trim();
                        const { service: _s, ...rest } = l;
                        void _s;
                        put(i, v ? { ...l, service: v } : rest);
                      }}
                    />
                  </Td>
                  <Td>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label="Remove listener"
                      disabled={ro}
                      onClick={() => set((p) => void p.server.listeners.splice(i, 1))}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  </Td>
                </tr>
              );
            })}
            {listeners.length === 0 && (
              <tr>
                <Td colSpan={6} className="text-center text-fg-muted">
                  No listener: BIND would answer on every address. Add the addresses it should answer on.
                </Td>
              </tr>
            )}
          </tbody>
        </Table>
        <div className="space-y-3 border-t border-line p-4">
          <FieldError text={problemText(problems, "server.listeners")} />
          {!netRead && (
            <p className="text-xs text-fg-subtle">
              The host's addresses are offered with the network.read permission; type the address otherwise.
            </p>
          )}
          <div>
            <p className="mb-1 text-xs font-medium text-fg-muted">{LISTENER_FIELD_TERMS.role.label}</p>
            <TermList terms={LISTENER_ROLE_TERMS} words={ROLES} />
          </div>
          <div>
            <p className="mb-1 text-xs font-medium text-fg-muted">{LISTENER_FIELD_TERMS.node.label} (HA pair)</p>
            <TermList terms={LISTENER_NODE_TERMS} words={LISTENER_NODES} />
          </div>
        </div>
      </Section>
      <Callout tone="info" title="Authoritative-only listeners refuse recursion">
        With recursion on and any listener whose role is Authoritative, EasyDNS writes allow-recursion-on and
        allow-query-cache-on with the other listeners only: recursive queries and cached answers are refused on the
        authoritative addresses, which answer only for the zones this server holds.
        {authOnly ? " This draft has such listeners." : ""}
      </Callout>
      <NameServersCard plan={plan} set={set} ro={ro} problems={problems} />
    </>
  );
}
