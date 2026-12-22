// The wizard's Listeners step: the host's addresses (GET /network, needs
// network.read; otherwise typed in), each listened on with a role on port
// 53. The loopback listeners stay, for the host itself (and, in an HA
// pair, the node's own loopback).
import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { Plus, Trash2 } from "lucide-react";
import { Button, Callout, Card, CardHeader, ErrorBox, Input, Select, Spinner, Table, Td, Th } from "@/components/ui";
import { Explained, FieldError } from "@/components/dns/parts";
import { isNodeLoopback, listenerAddressText, problemText, type Plan, type PlanProblem } from "@/lib/dnsplan";
import { LISTENER_NODE_TERMS, LISTENER_ROLE_TERMS } from "@/lib/dnsterms";
import { ROLES, addressProblem, isKeptListener, listenerPicks, setListener, type HostAddress, type Role } from "@/lib/dnswizard";

function RoleSelect({ value, onChange, disabled }: { value: Role; onChange: (r: Role) => void; disabled?: boolean }) {
  return (
    <div className="flex items-center gap-2">
      <Select className="w-40 text-[12.5px]" value={value} disabled={disabled} aria-label="Role" onChange={(e) => onChange(e.target.value as Role)}>
        {ROLES.map((r) => (
          <option key={r} value={r}>
            {LISTENER_ROLE_TERMS[r].label}
          </option>
        ))}
      </Select>
    </div>
  );
}

export function ListenersStep({
  plan,
  onChange,
  hosts,
  hostsLoading,
  hostsError,
  canReadNetwork,
  problems,
}: {
  plan: Plan;
  onChange: (p: Plan) => void;
  hosts?: HostAddress[];
  hostsLoading: boolean;
  hostsError?: unknown;
  canReadNetwork: boolean;
  problems: readonly PlanProblem[];
}) {
  const [typed, setTyped] = useState("");
  const picks = listenerPicks(plan);
  const loop = (plan.server.listeners ?? []).filter(isKeptListener);
  const hostSet = new Set((hosts ?? []).map((h) => h.address));
  const others = picks.filter((p) => !hostSet.has(p.address));
  const typedProblem = typed ? addressProblem(typed.trim()) : "";
  const showTyping = !canReadNetwork || !!hostsError || (!hostsLoading && !hosts?.length);
  const problem = problemText(problems, "server.listeners", false);

  return (
    <Card>
      <CardHeader
        title="Listeners"
        description="The addresses named answers on (port 53), and what it answers on each. Clients and other servers reach this DNS server on them."
      />
      {!canReadNetwork && (
        <Callout tone="info" className="m-3" title="The host's addresses need the network.read permission">
          Type the addresses to listen on below; they must be addresses of this host.
        </Callout>
      )}
      <ErrorBox error={hostsError} className="m-3" />
      {hostsLoading && (
        <div className="flex items-center gap-2 px-4 py-3 text-[12.5px] text-fg-muted">
          <Spinner /> Reading the host's addresses…
        </div>
      )}
      <Table>
        <thead>
          <tr>
            <Th>Listen</Th>
            <Th>Address</Th>
            <Th>Interface</Th>
            <Th>Role</Th>
          </tr>
        </thead>
        <tbody>
          {loop.map((l, i) => (
            <tr key={`${l.address}#${l.port || 53}#${i}`}>
              <Td>
                <input type="checkbox" checked disabled aria-label={`Listen on ${listenerAddressText(l.address)}`} />
              </Td>
              <Td className="mono text-[12.5px]">{listenerAddressText(l.address)}</Td>
              <Td className="text-[12.5px] text-fg-muted">
                {isNodeLoopback(l) ? (
                  <>
                    <Explained term={LISTENER_NODE_TERMS.loopback} raw="loopback" badge={false} />: always kept
                  </>
                ) : (
                  "loopback: this host's own lookups, always kept"
                )}
              </Td>
              <Td>
                <Explained term={LISTENER_ROLE_TERMS[l.role]} raw={l.role} />
              </Td>
            </tr>
          ))}
          {(hosts ?? []).map((h) => {
            const pick = picks.find((p) => p.address === h.address);
            return (
              <tr key={h.address}>
                <Td>
                  <input
                    type="checkbox"
                    checked={!!pick}
                    aria-label={`Listen on ${h.address}`}
                    onChange={(e) => onChange(setListener(plan, h.address, e.target.checked ? "both" : null))}
                  />
                </Td>
                <Td className="mono text-[12.5px]">
                  {h.address}
                  <span className="text-fg-subtle">/{h.prefix}</span>
                </Td>
                <Td className="text-[12.5px] text-fg-muted">
                  {h.link}
                  {h.dynamic && <span className="ml-1.5 text-warn">dynamic (DHCP or SLAAC): it can change</span>}
                </Td>
                <Td>
                  <RoleSelect value={pick?.role ?? "both"} disabled={!pick} onChange={(r) => onChange(setListener(plan, h.address, r))} />
                </Td>
              </tr>
            );
          })}
          {others.map((p) => (
            <tr key={p.address}>
              <Td>
                <Button variant="ghost" size="sm" aria-label={`Stop listening on ${p.address}`} onClick={() => onChange(setListener(plan, p.address, null))}>
                  <Trash2 className="size-3.5" />
                </Button>
              </Td>
              <Td className="mono text-[12.5px]">{p.address}</Td>
              <Td className="text-[12.5px] text-fg-muted">{hosts ? "not an address of this host now" : "typed in"}</Td>
              <Td>
                <RoleSelect value={p.role} onChange={(r) => onChange(setListener(plan, p.address, r))} />
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
      {showTyping && (
        <div className="space-y-1 border-t border-line px-4 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              className="mono w-64 text-[12.5px]"
              placeholder="192.0.2.53"
              value={typed}
              aria-label="Address to listen on"
              aria-invalid={!!typedProblem}
              onChange={(e) => setTyped(e.target.value)}
            />
            <Button
              size="sm"
              variant="outline"
              disabled={!typed.trim() || !!typedProblem}
              onClick={() => {
                onChange(setListener(plan, typed.trim(), "both"));
                setTyped("");
              }}
            >
              <Plus className="size-3.5" /> Listen on this address
            </Button>
          </div>
          <FieldError text={typedProblem} />
        </div>
      )}
      <FieldError text={problem} className="px-4 pb-2" />
      <div className="space-y-1 border-t border-line px-4 py-3 text-[12px] text-fg-muted">
        {ROLES.map((r) => (
          <p key={r}>
            <span className="font-medium text-fg">{LISTENER_ROLE_TERMS[r].label}</span>: {LISTENER_ROLE_TERMS[r].help}
          </p>
        ))}
        <p>
          Other ports, service addresses and more listeners are on{" "}
          <Link to="/server" search={{ tab: "listeners" }} className="text-accent hover:underline">
            DNS server: Listeners
          </Link>
          .
        </p>
      </div>
    </Card>
  );
}
