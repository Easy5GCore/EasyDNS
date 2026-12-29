// The Add zone dialog: every zone type the plan holds, each asking what it
// needs (a primary: its name server and, inside the zone, that server's
// address; copies: their primaries with an optional TSIG key; forward:
// forwarders and first/only; static stub: server addresses or names), and
// the views with views. Checked before it goes into the working copy.
import { useState } from "react";
import { Plus } from "lucide-react";
import { Button, Dialog, Input, Select } from "@/components/ui";
import { cn } from "@/lib/utils";
import { VALUE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { ZONE_TYPES, newZone, qualify, relName, reverseZone, zoneFields, type Plan, type Remote, type Zone, type ZoneType } from "@/lib/dnsplan";
import { FORWARD_VALUES, ZONE_FIELD_TERMS, firstListenerAddress, newZoneProblems, normZoneName, type NewZoneInput } from "@/lib/dnszones";
import { ListBox, Remotes } from "../parts";
import { FieldBox, ViewPicker } from "./common";

export function AddZoneDialog({ plan, onClose, onAdd }: { plan: Plan; onClose: () => void; onAdd: (z: Zone) => void }) {
  const [typed, setTyped] = useState("");
  const [prefix, setPrefix] = useState("");
  const [type, setType] = useState<ZoneType>("primary");
  const [redirectFrom, setRedirectFrom] = useState<"records" | "primaries">("records");
  const [ns, setNs] = useState("ns1");
  const [nsAddress, setNsAddress] = useState(() => firstListenerAddress(plan));
  const [primaries, setPrimaries] = useState<Remote[]>([{ address: "" }]);
  const [forwarders, setForwarders] = useState<Remote[]>([{ address: "" }]);
  const [forward, setForward] = useState<"" | "first" | "only">("");
  const [serverAddresses, setServerAddresses] = useState<string[]>([]);
  const [serverNames, setServerNames] = useState<string[]>([]);
  const [views, setViews] = useState<string[]>(() => (plan.views?.length === 1 ? [plan.views[0].name] : []));
  const [tried, setTried] = useState(false);

  const name = type === "redirect" ? "." : normZoneName(typed);
  const keys = (plan.server?.keys ?? []).map((k) => k.name);
  const hasViews = (plan.views ?? []).length > 0;
  const usePrimaries = type === "secondary" || type === "stub" || type === "mirror" || (type === "redirect" && redirectFrom === "primaries");
  const filled = (rs: Remote[]) => rs.filter((r) => r.address.trim());
  const input: NewZoneInput = {
    name,
    type,
    ns,
    nsAddress,
    primaries: usePrimaries ? filled(primaries) : undefined,
    forwarders: type === "forward" ? filled(forwarders) : undefined,
    forward: type === "forward" ? forward : undefined,
    serverAddresses: type === "static-stub" ? serverAddresses : undefined,
    serverNames: type === "static-stub" ? serverNames : undefined,
    views: hasViews ? views : undefined,
  };
  const problems = newZoneProblems(input, plan);
  const show = (k: string) => (tried || (k === "name" && typed) ? problems[k] : undefined);
  const f = zoneFields({ type, name, primaries: input.primaries });
  const qns = name && !problems.name ? qualify(ns || "ns1", name) : "";
  const inZone = !!qns && relName(qns, name) !== qns;
  const rev = prefix.trim() ? reverseZone(prefix) : "";

  const add = () => {
    setTried(true);
    if (Object.keys(problems).length) return;
    const z = newZone({ ...input, nsAddress: inZone ? nsAddress.trim() : undefined });
    if (type === "static-stub" && serverNames.length) z.server_names = [...serverNames];
    if (type === "static-stub" && !serverAddresses.length) delete z.server_addresses;
    onAdd(z);
  };

  return (
    <Dialog
      open
      onOpenChange={(v) => !v && onClose()}
      wide
      title="Add a zone"
      description="The zone goes into the working copy: Save draft keeps it, Review & deploy makes BIND serve it."
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={add} disabled={tried && Object.keys(problems).length > 0}>
            <Plus className="size-3.5" /> Add zone
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <div role="radiogroup" aria-label="Zone type" className="grid gap-2 sm:grid-cols-2">
          {ZONE_TYPES.map((t) => (
            <label
              key={t}
              className={cn(
                "flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 text-sm transition-colors",
                type === t ? "border-accent/50 bg-accent-soft" : "border-line bg-surface hover:bg-surface-2",
              )}
            >
              <input type="radio" name="zone-type" className="mt-1 accent-[var(--color-accent)]" checked={type === t} onChange={() => setType(t)} />
              <span className="min-w-0">
                <span className="font-medium text-fg">{ZONE_TYPE_TERMS[t].label}</span>
                <span className="block text-[12px] leading-snug text-fg-muted">{ZONE_TYPE_TERMS[t].help}</span>
              </span>
            </label>
          ))}
        </div>

        {type === "redirect" ? (
          <FieldBox label="Zone name" hint='A redirect zone is always the root zone, ".".'>
            <Input className="mono text-[12.5px]" value="." disabled aria-label="Zone name" />
          </FieldBox>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2">
            <FieldBox
              label="Zone name"
              help='The domain the zone holds, without the trailing dot: "example.net", "ims.mnc001.mcc001.3gppnetwork.org", "." for the root.'
              error={show("name")}
              hint={name && !problems.name ? `${name === "." ? "The root zone" : `Zone ${name}`}` : undefined}
            >
              <Input className="mono text-[12.5px]" value={typed} placeholder="example.net" autoFocus aria-label="Zone name" onChange={(e) => setTyped(e.target.value)} />
            </FieldBox>
            <FieldBox
              label="Or a reverse zone for a prefix"
              help="The in-addr.arpa or ip6.arpa zone that holds the PTR records of an IPv4 /8, /16 or /24, or of an IPv6 prefix on a 4-bit boundary."
              hint={prefix.trim() ? (rev ? `= ${rev}` : "An IPv4 /8, /16 or /24, or an IPv6 prefix whose length is a multiple of 4.") : undefined}
            >
              <div className="flex gap-1.5">
                <Input className="mono text-[12.5px]" value={prefix} placeholder="192.0.2.0/24" aria-label="Prefix" onChange={(e) => setPrefix(e.target.value)} />
                <Button variant="outline" size="sm" className="h-8.5" disabled={!rev} onClick={() => setTyped(rev)}>
                  Use
                </Button>
              </div>
            </FieldBox>
          </div>
        )}

        {hasViews && (
          <FieldBox label={ZONE_FIELD_TERMS.views.label} help={ZONE_FIELD_TERMS.views.help} error={show("views")}>
            <ViewPicker plan={plan} value={views} onChange={setViews} />
          </FieldBox>
        )}

        {type === "redirect" && (
          <FieldBox label="Records from" help="A redirect zone holds its own records here, or is copied from primaries like a secondary zone.">
            <Select className="text-[13px]" value={redirectFrom} aria-label="Records from" onChange={(e) => setRedirectFrom(e.target.value as "records" | "primaries")}>
              <option value="records">Held here (records on the Records section)</option>
              <option value="primaries">Copied from primaries</option>
            </Select>
          </FieldBox>
        )}

        {f.data && (
          <div className="grid gap-3 sm:grid-cols-2">
            <FieldBox
              label="Name server"
              help="The zone's name server: the SOA's primary server and the apex NS record. Relative to the zone (ns1) or fully qualified (ns1.example.org.)."
              error={show("ns")}
              hint={qns ? `= ${qns}${inZone ? ", inside the zone: it needs an address (glue)" : ""}` : undefined}
            >
              <Input className="mono text-[12.5px]" value={ns} placeholder="ns1" aria-label="Name server" onChange={(e) => setNs(e.target.value)} />
            </FieldBox>
            {inZone && (
              <FieldBox
                label="Name server address"
                help="The address of the name server, written as its A or AAAA record in the zone; prefilled with this server's first listener address."
                error={show("nsAddress")}
              >
                <Input className="mono text-[12.5px]" value={nsAddress} placeholder="192.0.2.53" aria-label="Name server address" onChange={(e) => setNsAddress(e.target.value)} />
              </FieldBox>
            )}
          </div>
        )}

        {usePrimaries && (
          <FieldBox
            label={ZONE_FIELD_TERMS.primaries.label}
            help={ZONE_FIELD_TERMS.primaries.help}
            error={show("primaries")}
            hint={type === "mirror" && name === "." ? "A root mirror may leave it empty: BIND then uses the root servers' built-in list." : undefined}
          >
            <Remotes value={primaries} onChange={setPrimaries} keys={keys} addLabel="Add primary" />
          </FieldBox>
        )}

        {type === "forward" && (
          <div className="grid gap-3 lg:grid-cols-3">
            <FieldBox label={ZONE_FIELD_TERMS.forwarders.label} help={ZONE_FIELD_TERMS.forwarders.help} error={show("forwarders")} className="lg:col-span-2">
              <Remotes value={forwarders} onChange={setForwarders} addLabel="Add forwarder" />
            </FieldBox>
            <FieldBox label={ZONE_FIELD_TERMS.forward.label} help={ZONE_FIELD_TERMS.forward.help} hint={VALUE_TERMS.forward[forward].help}>
              <Select className="text-[13px]" value={forward} aria-label="Forward" onChange={(e) => setForward(e.target.value as "" | "first" | "only")}>
                {FORWARD_VALUES.map((v) => (
                  <option key={v} value={v}>
                    {VALUE_TERMS.forward[v].label}
                  </option>
                ))}
              </Select>
            </FieldBox>
          </div>
        )}

        {type === "static-stub" && (
          <div className="grid gap-3 sm:grid-cols-2">
            <FieldBox label={ZONE_FIELD_TERMS.server_addresses.label} help={ZONE_FIELD_TERMS.server_addresses.help} error={show("serverAddresses")} hint="One per line.">
              <ListBox value={serverAddresses} onChange={setServerAddresses} placeholder={"192.0.2.53\n2001:db8::53"} />
            </FieldBox>
            <FieldBox label={ZONE_FIELD_TERMS.server_names.label} help={ZONE_FIELD_TERMS.server_names.help} error={show("serverNames")} hint="One per line, ending with a dot.">
              <ListBox value={serverNames} onChange={setServerNames} placeholder="ns1.example.net." />
            </FieldBox>
          </div>
        )}
      </div>
    </Dialog>
  );
}
