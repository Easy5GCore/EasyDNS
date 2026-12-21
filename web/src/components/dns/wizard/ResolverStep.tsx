// The wizard's Resolver step: recursion on or off, the forwarders (first
// or only), who may query and who may recurse, and DNSSEC validation.
import { Link } from "@tanstack/react-router";
import { Button, Card, CardHeader, Field, Select, Switch } from "@/components/ui";
import { AddressList, FieldError, Remotes } from "@/components/dns/parts";
import { problemText, type Plan, type PlanProblem } from "@/lib/dnsplan";
import { VALUE_TERMS } from "@/lib/dnsterms";
import { SUGGESTED_CLIENTS, applyResolver, resolverAnswers, type ResolverAnswers, type Validation } from "@/lib/dnswizard";

const FORWARD = ["", "first", "only"] as const;
const VALIDATION: Validation[] = ["auto", "yes", "no"];

export function ResolverStep({ plan, onChange, problems }: { plan: Plan; onChange: (p: Plan) => void; problems: readonly PlanProblem[] }) {
  const a = resolverAnswers(plan);
  const put = (x: Partial<ResolverAnswers>) => onChange(applyResolver(plan, { ...a, ...x }));
  const err = (path: string) => problemText(problems, path, false);
  const fwd = VALUE_TERMS.forward[a.forward];
  const val = VALUE_TERMS.dnssec_validation[a.dnssecValidation];
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Recursion"
          description="A resolver looks up any name for its clients (from the root servers, or through forwarders). Without recursion, this server only answers for its own zones."
          actions={<Switch checked={a.recursion} onCheckedChange={(v) => put({ recursion: v })} label="Recursion" />}
        />
        <div className="grid gap-4 p-4 lg:grid-cols-2">
          <Field
            label="Who may recurse"
            hint={
              a.allowRecursion.length
                ? "The clients allowed to send any question; the first element that matches decides."
                : "Empty: BIND's default, the host itself and the networks it has an address in (localhost, localnets)."
            }
          >
            <AddressList value={a.allowRecursion} onChange={(v) => put({ allowRecursion: v })} disabled={!a.recursion} invalid={!!err("server.recursion.allow_recursion")} />
            <div>
              <Button
                size="sm"
                variant="ghost"
                disabled={!a.recursion}
                onClick={() => put({ allowRecursion: [...SUGGESTED_CLIENTS] })}
              >
                Use localhost and localnets
              </Button>
            </div>
            <FieldError text={err("server.recursion.allow_recursion")} />
          </Field>
          <Field label="DNSSEC validation" hint={val?.help}>
            <Select
              value={a.dnssecValidation}
              disabled={!a.recursion}
              onChange={(e) => put({ dnssecValidation: e.target.value as Validation })}
              aria-label="DNSSEC validation"
            >
              {VALIDATION.map((v) => (
                <option key={v} value={v}>
                  {VALUE_TERMS.dnssec_validation[v].label}
                </option>
              ))}
            </Select>
            <FieldError text={err("server.recursion.dnssec_validation")} />
          </Field>
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Forwarders"
          description="Resolvers to ask instead of the root servers, such as your provider's. None: this server resolves from the root itself."
        />
        <div className="grid gap-4 p-4 lg:grid-cols-2">
          <div className="space-y-1">
            <Remotes value={a.forwarders} onChange={(v) => put({ forwarders: v })} disabled={!a.recursion} addLabel="Add forwarder" problems={(i) => err(`server.recursion.forwarders[${i}]`)} />
          </div>
          <Field label="Forward" hint={fwd?.help}>
            <Select
              value={a.forward}
              disabled={!a.recursion || !a.forwarders.length}
              onChange={(e) => put({ forward: e.target.value as ResolverAnswers["forward"] })}
              aria-label="Forward"
            >
              {FORWARD.map((f) => (
                <option key={f} value={f}>
                  {VALUE_TERMS.forward[f].label}
                </option>
              ))}
            </Select>
            <FieldError text={err("server.recursion.forward")} />
          </Field>
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Who may query"
          description="The clients allowed to ask this server anything at all, its own zones included."
        />
        <div className="space-y-1 p-4">
          <AddressList value={a.allowQuery} onChange={(v) => put({ allowQuery: v })} invalid={!!err("server.allow_query")} />
          <p className="text-xs text-fg-subtle">
            {a.allowQuery.length
              ? "Only these clients get answers; everyone else is refused."
              : "Empty: BIND's default, anyone. Right for an authoritative server on the Internet; limit it for a private resolver."}
          </p>
          <Button size="sm" variant="ghost" onClick={() => put({ allowQuery: [...SUGGESTED_CLIENTS] })}>
            Only localhost and localnets
          </Button>
          <FieldError text={err("server.allow_query")} />
        </div>
        <p className="border-t border-line px-4 py-2.5 text-[12px] text-fg-muted">
          ACLs, zone transfers and every other option are on{" "}
          <Link to="/server" search={{ tab: "recursion" }} className="text-accent hover:underline">
            DNS server
          </Link>
          .
        </p>
      </Card>
    </div>
  );
}
