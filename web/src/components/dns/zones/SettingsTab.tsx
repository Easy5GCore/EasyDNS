// The Settings tab: the zone's type and views, SOA and default TTL, where
// it comes from (primaries, forwarders, static-stub servers), notify, the
// address match lists, then every other zone option through the
// catalog-driven editor. Only the settings the zone's type takes are shown.
import { useState } from "react";
import { Callout, Card, CardHeader, Confirm, Input, Select } from "@/components/ui";
import { VALUE_TERMS, ZONE_TYPE_TERMS } from "@/lib/dnsterms";
import { DEFAULT_TTL, fqdnProblem, zoneFields, problemText, qualify, shortName, type Plan, type PlanProblem, type SOA, type Zone, type ZoneType } from "@/lib/dnsplan";
import {
  FORWARD_VALUES,
  NOTIFY_VALUES,
  SOA_TERMS,
  SOA_TIMERS,
  ZONE_FIELD_TERMS,
  aclNames,
  mailboxProblem,
  mailboxRname,
  rnameMailbox,
  typeChange,
  typesFor,
} from "@/lib/dnszones";
import { isHostname } from "@/lib/dnsrecords";
import { AddressList, ListBox, Remotes } from "../parts";
import { OptionsEditor } from "../OptionsEditor";
import { FieldBox, SecondsInput, TypedInput, ViewPicker } from "./common";

export function SettingsTab({
  zone,
  plan,
  si,
  problems,
  writable,
  setZone,
}: {
  zone: Zone;
  plan: Plan;
  /** The zone's index in the saved draft (the problems' paths). */
  si: number;
  problems: readonly PlanProblem[];
  writable: boolean;
  setZone: (fn: (z: Zone) => void) => void;
}) {
  const [toType, setToType] = useState<{ type: ZoneType; cleared: string[] }>();
  const f = zoneFields(zone);
  const at = `zones[${si}]`;
  const pt = (field: string, exact = false) => (si >= 0 ? problemText(problems, `${at}.${field}`, exact) : "");
  const keys = (plan.server?.keys ?? []).map((k) => k.name);
  const { acls, keys: keyNames } = aclNames(plan);
  const hasViews = (plan.views ?? []).length > 0;
  const forward = zone.type === "forward";
  const staticStub = zone.type === "static-stub";
  const showAccess = f.allowQuery || f.allowTransfer || f.allowUpdate;
  const listHint = `Elements are addresses and prefixes, any, none, localhost, localnets, "!" in front to refuse, and "key name" for requests signed with a TSIG key${acls.length ? `; this plan's ACLs: ${acls.join(", ")}` : ""}${keyNames.length ? `; its TSIG keys: ${keyNames.join(", ")}` : ""}.`;

  const applyType = (t: ZoneType) =>
    setZone((z) => {
      const next = typeChange(z, t).zone;
      for (const k of Object.keys(z) as (keyof Zone)[]) delete z[k];
      Object.assign(z, next);
    });
  const pickType = (t: ZoneType) => {
    const r = typeChange(zone, t);
    if (r.cleared.length) setToType({ type: t, cleared: r.cleared });
    else applyType(t);
  };

  return (
    <fieldset disabled={!writable} className="min-w-0 space-y-4">
      <Card>
        <CardHeader title="Zone" description={ZONE_TYPE_TERMS[zone.type as ZoneType]?.help} />
        <div className="grid gap-4 p-4 sm:grid-cols-3">
          <FieldBox label={ZONE_FIELD_TERMS.type.label} help={ZONE_FIELD_TERMS.type.help} error={pt("type", true)}>
            <Select className="text-[13px]" value={zone.type} aria-label="Type" onChange={(e) => pickType(e.target.value as ZoneType)}>
              {typesFor(zone).map((t) => (
                <option key={t} value={t}>
                  {ZONE_TYPE_TERMS[t].label}
                </option>
              ))}
            </Select>
          </FieldBox>
          {f.data && (
            <FieldBox label={ZONE_FIELD_TERMS.default_ttl.label} help={ZONE_FIELD_TERMS.default_ttl.help}>
              <SecondsInput
                label="Default TTL"
                value={zone.default_ttl || undefined}
                optional
                placeholder={String(DEFAULT_TTL)}
                error={pt("default_ttl")}
                onChange={(v) => setZone((z) => (v === undefined ? delete z.default_ttl : (z.default_ttl = v)))}
              />
            </FieldBox>
          )}
          {hasViews && (
            <FieldBox label={ZONE_FIELD_TERMS.views.label} help={ZONE_FIELD_TERMS.views.help} error={pt("views")} className="sm:col-span-3">
              <ViewPicker plan={plan} value={zone.views} disabled={!writable} onChange={(v) => setZone((z) => (z.views = v))} />
            </FieldBox>
          )}
        </div>
      </Card>

      {f.data && <SoaCard zone={zone} pt={pt} setZone={setZone} />}

      {f.primaries && (
        <Card>
          <CardHeader
            title={ZONE_FIELD_TERMS.primaries.label}
            description={`${ZONE_FIELD_TERMS.primaries.help}${f.needsPrimaries ? "" : zone.type === "mirror" ? " A root mirror may leave it empty: BIND then uses the root servers' built-in list." : zone.type === "redirect" ? " Empty: the redirect zone's records are held here (Records)." : ""}`}
          />
          <div className="p-4">
            <Remotes
              value={zone.primaries}
              keys={keys}
              disabled={!writable}
              addLabel="Add primary"
              problems={(i) => pt(`primaries[${i}]`)}
              onChange={(v) => setZone((z) => (v.length ? (z.primaries = v) : delete z.primaries))}
            />
            <FieldErrorLine text={pt("primaries", true)} />
          </div>
        </Card>
      )}

      {forward && (
        <Card>
          <CardHeader title={ZONE_FIELD_TERMS.forwarders.label} description={ZONE_FIELD_TERMS.forwarders.help} />
          <div className="grid gap-4 p-4 lg:grid-cols-3">
            <div className="lg:col-span-2">
              <Remotes
                value={zone.forwarders}
                disabled={!writable}
                addLabel="Add forwarder"
                problems={(i) => pt(`forwarders[${i}]`)}
                onChange={(v) => setZone((z) => (z.forwarders = v))}
              />
            </div>
            <FieldBox label={ZONE_FIELD_TERMS.forward.label} help={ZONE_FIELD_TERMS.forward.help} hint={VALUE_TERMS.forward[zone.forward ?? ""]?.help} error={pt("forward", true)}>
              <Select className="text-[13px]" value={zone.forward ?? ""} aria-label="Forward" onChange={(e) => setZone((z) => (e.target.value ? (z.forward = e.target.value) : delete z.forward))}>
                {FORWARD_VALUES.map((v) => (
                  <option key={v} value={v}>
                    {VALUE_TERMS.forward[v].label}
                  </option>
                ))}
              </Select>
            </FieldBox>
          </div>
        </Card>
      )}

      {staticStub && (
        <Card>
          <CardHeader title="Static-stub servers" description="The zone's authoritative servers, by address or by name; recursion asks them directly." />
          <div className="grid gap-4 p-4 sm:grid-cols-2">
            <FieldBox label={ZONE_FIELD_TERMS.server_addresses.label} help={ZONE_FIELD_TERMS.server_addresses.help} error={pt("server_addresses")} hint="One per line.">
              <ListBox value={zone.server_addresses} placeholder={"192.0.2.53\n2001:db8::53"} onChange={(v) => setZone((z) => (v.length ? (z.server_addresses = v) : delete z.server_addresses))} />
            </FieldBox>
            <FieldBox
              label={ZONE_FIELD_TERMS.server_names.label}
              help={ZONE_FIELD_TERMS.server_names.help}
              error={pt("server_names") || (zone.server_names ?? []).map((n) => (fqdnProblem(n) || n === "." ? `${n}: fully qualified, ending with a dot.` : "")).find(Boolean)}
              hint="One per line, ending with a dot."
            >
              <ListBox value={zone.server_names} placeholder="ns1.example.net." onChange={(v) => setZone((z) => (v.length ? (z.server_names = v) : delete z.server_names))} />
            </FieldBox>
          </div>
        </Card>
      )}

      {f.notify && (
        <Card>
          <CardHeader title="Notify" description={ZONE_FIELD_TERMS.notify.help} />
          <div className="grid gap-4 p-4 lg:grid-cols-3">
            <FieldBox label={ZONE_FIELD_TERMS.notify.label} help={ZONE_FIELD_TERMS.notify.help} hint={VALUE_TERMS.notify[zone.notify ?? ""]?.help} error={pt("notify", true)}>
              <Select className="text-[13px]" value={zone.notify ?? ""} aria-label="Notify" onChange={(e) => setZone((z) => (e.target.value ? (z.notify = e.target.value) : delete z.notify))}>
                {NOTIFY_VALUES.map((v) => (
                  <option key={v} value={v}>
                    {VALUE_TERMS.notify[v].label}
                  </option>
                ))}
              </Select>
            </FieldBox>
            <FieldBox label={ZONE_FIELD_TERMS.also_notify.label} help={ZONE_FIELD_TERMS.also_notify.help} className="lg:col-span-2" error={pt("also_notify", true)}>
              <Remotes
                value={zone.also_notify}
                keys={keys}
                disabled={!writable}
                addLabel="Add notify target"
                problems={(i) => pt(`also_notify[${i}]`)}
                onChange={(v) => setZone((z) => (v.length ? (z.also_notify = v) : delete z.also_notify))}
              />
            </FieldBox>
          </div>
        </Card>
      )}

      {showAccess && (
        <Card>
          <CardHeader title="Access" description={<>Address match lists: the first element that matches decides. {listHint}</>} />
          <div className="grid gap-4 p-4 lg:grid-cols-3">
            {(
              [
                ["allow_query", f.allowQuery],
                ["allow_transfer", f.allowTransfer],
                ["allow_update", f.allowUpdate],
              ] as const
            )
              .filter(([, on]) => on)
              .map(([k]) => (
                <FieldBox key={k} label={ZONE_FIELD_TERMS[k].label} help={ZONE_FIELD_TERMS[k].help} error={pt(k)}>
                  <AddressList
                    value={zone[k]}
                    disabled={!writable}
                    invalid={!!pt(k)}
                    placeholder={k === "allow_update" ? "key ddns-example" : k === "allow_transfer" ? "198.51.100.53\nkey xfr" : "any"}
                    onChange={(v) => setZone((z) => (v.length ? (z[k] = v) : delete z[k]))}
                  />
                </FieldBox>
              ))}
          </div>
        </Card>
      )}

      <Card>
        <CardHeader title="Every other zone option" description={`${ZONE_FIELD_TERMS.extra.help} Options the fields above already set are not repeated here.`} />
        <div className="p-4">
          <OptionsEditor
            scope="zone"
            value={zone.extra}
            onChange={(v) => setZone((z) => (v.length ? (z.extra = v) : delete z.extra))}
            path={`${at}.extra`}
            problems={problems}
            disabled={!writable}
            zoneType={zone.type}
          />
        </div>
      </Card>

      <Confirm
        open={!!toType}
        onOpenChange={(v) => !v && setToType(undefined)}
        title={`Make ${zone.name} a ${toType ? ZONE_TYPE_TERMS[toType.type].label.toLowerCase() : ""} zone?`}
        confirmLabel="Change the type"
        danger
        onConfirm={() => {
          applyType(toType!.type);
          setToType(undefined);
        }}
      >
        <p>{toType && ZONE_TYPE_TERMS[toType.type].help}</p>
        <p className="mt-2">
          A {toType?.type} zone takes no {toType?.cleared.join(", ").toLowerCase()}: {toType && toType.cleared.length > 1 ? "they are" : "it is"} cleared from the
          working copy (Discard brings {toType && toType.cleared.length > 1 ? "them" : "it"} back until you save).
        </p>
      </Confirm>
    </fieldset>
  );
}

function FieldErrorLine({ text }: { text?: string }) {
  return text ? <p className="mt-1.5 text-xs text-err">{text}</p> : null;
}

/** SoaCard: the SOA's primary server, mailbox and timers. */
function SoaCard({ zone, pt, setZone }: { zone: Zone; pt: (f: string, exact?: boolean) => string; setZone: (fn: (z: Zone) => void) => void }) {
  const soa = zone.soa;
  const put = (fn: (s: SOA) => void) =>
    setZone((z) => {
      if (z.soa) fn(z.soa);
    });
  if (!soa) {
    return (
      <Callout tone="warn" title="The zone has no SOA">
        {pt("soa", true) || "A zone with records needs an SOA."}
      </Callout>
    );
  }
  const mnameProblem = fqdnProblem(soa.mname) || (soa.mname === "." ? "Needed." : "") || (!isHostname(soa.mname, false) ? "Not a host name." : "");
  return (
    <Card>
      <CardHeader title="SOA" description={`${ZONE_FIELD_TERMS.soa.help} ${SOA_TERMS.serial.help}`} />
      <div className="grid gap-4 p-4 sm:grid-cols-2">
        <FieldBox
          label={SOA_TERMS.mname.label}
          help={SOA_TERMS.mname.help}
          error={(soa.mname ? mnameProblem : "Needed.") || pt("soa.mname")}
          hint={soa.mname ? `= ${soa.mname}` : undefined}
        >
          <TypedInput
            value={soa.mname}
            toValue={(t) => qualify(t, zone.name)}
            fromValue={(v) => shortName(v, zone.name)}
            placeholder="ns1"
            aria-label="Primary server"
            onChange={(v) => put((s) => (s.mname = v))}
          />
        </FieldBox>
        <MailboxField zone={zone} soa={soa} error={pt("soa.rname")} onChange={(v) => put((s) => (s.rname = v))} />
      </div>
      <div className="grid gap-4 border-t border-line p-4 sm:grid-cols-2 lg:grid-cols-4">
        {SOA_TIMERS.map((k) => (
          <FieldBox key={k} label={`${SOA_TERMS[k].label} (seconds)`} help={SOA_TERMS[k].help}>
            <SecondsInput label={SOA_TERMS[k].label} value={soa[k]} min={1} error={pt(`soa.${k}`)} onChange={(v) => v !== undefined && put((s) => (s[k] = v))} />
          </FieldBox>
        ))}
      </div>
    </Card>
  );
}

function MailboxField({ zone, soa, error, onChange }: { zone: Zone; soa: SOA; error: string; onChange: (v: string) => void }) {
  const [typed, setTyped] = useState(() => rnameMailbox(soa.rname) || soa.rname);
  const shown = mailboxRname(typed, zone.name) === soa.rname ? typed : rnameMailbox(soa.rname) || soa.rname;
  const problem = mailboxProblem(shown, zone.name);
  return (
    <FieldBox label={SOA_TERMS.rname.label} help={SOA_TERMS.rname.help} error={problem || error} hint={soa.rname ? `Written in the zone as ${soa.rname}` : undefined}>
      <Input
        className="mono text-[12.5px]"
        value={shown}
        placeholder="hostmaster@example.net"
        aria-label="Administrator mailbox"
        aria-invalid={!!(problem || error) || undefined}
        onChange={(e) => {
          setTyped(e.target.value);
          onChange(mailboxRname(e.target.value, zone.name));
        }}
      />
    </FieldBox>
  );
}
