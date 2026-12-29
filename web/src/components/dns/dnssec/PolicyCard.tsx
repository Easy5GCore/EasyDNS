// One dnssec-policy of the draft: its name (renamed with the zones using
// it), keys, NSEC or NSEC3, every timing, and what it publishes for the
// parent. Every field says what it does, BIND's default and examples.
import { Link } from "@tanstack/react-router";
import { Plus, Trash2 } from "lucide-react";
import { Badge, Button, Card, CardHeader, Input, Select, Switch, Table, Td, Th, Tip } from "@/components/ui";
import { cn } from "@/lib/utils";
import { problemText, type DNSSECPolicy, type NSEC3, type PlanProblem, type PolicyKey } from "@/lib/dnsplan";
import {
  ALGORITHM_TERMS,
  CDS_DIGEST_TERMS,
  DENIAL_TERMS,
  DURATION_FIELDS,
  DURATION_GROUPS,
  KEY_FIELD_TERMS,
  KEY_ROLES,
  KEY_ROLE_TERMS,
  OFFERED_ALGORITHMS,
  POLICY_FIELD_TERMS,
  YESNO_TERMS,
  bitsProblem,
  durationProblem,
  durationText,
  isRSA,
  keysProblem,
  lifetimeProblem,
  policyNameProblem,
  type DnssecAlgorithm,
  type DurationField,
} from "@/lib/dnsdnssec";
import { FieldError } from "../parts";
import { FieldLabel, NameInput, TermList, ValueChoice } from "../server/common";

export function PolicyCard({
  policy,
  index,
  others,
  zones,
  ro,
  problems,
  onChange,
  onRename,
  onRemove,
}: {
  policy: DNSSECPolicy;
  index: number;
  /** The other policies' names. */
  others: readonly string[];
  /** The zones signed with it. */
  zones: readonly string[];
  ro: boolean;
  problems: readonly PlanProblem[];
  onChange: (p: DNSSECPolicy) => void;
  onRename: (to: string) => void;
  onRemove: () => void;
}) {
  const f = `dnssec_policies[${index}]`;
  const pt = (x: string, exact = true) => problemText(problems, `${f}${x}`, exact);
  const keys = policy.keys ?? [];
  const putKey = (i: number, k: PolicyKey) => onChange({ ...policy, keys: keys.map((x, j) => (j === i ? k : x)) });
  const setField = <K extends keyof DNSSECPolicy>(k: K, v: DNSSECPolicy[K] | undefined) => {
    const n = { ...policy };
    if (v === undefined || v === "" || (Array.isArray(v) && !v.length)) delete n[k];
    else n[k] = v;
    onChange(n);
  };
  const keysLocal = keysProblem(keys);
  const usedAlgs = keys.map((k) => k.algorithm).filter((a): a is DnssecAlgorithm => a in ALGORITHM_TERMS);
  const algLegend = [...new Set([...OFFERED_ALGORITHMS, ...usedAlgs])];

  return (
    <Card>
      <CardHeader
        title={<span className="mono">{policy.name || "(unnamed policy)"}</span>}
        description={
          zones.length ? (
            <span>
              Signs {zones.length} zone{zones.length === 1 ? "" : "s"}:{" "}
              {zones.map((z, i) => (
                <span key={z}>
                  {i > 0 && ", "}
                  <Link to="/zones/$zone" params={{ zone: z }} search={{ tab: "dnssec" }} className="mono text-accent hover:underline">
                    {z}
                  </Link>
                </span>
              ))}
            </span>
          ) : (
            "No zone uses it yet: choose it on a zone's DNSSEC section."
          )
        }
        actions={
          <Tip
            content={
              zones.length
                ? `Signs ${zones.join(", ")}: give ${zones.length === 1 ? "that zone" : "those zones"} another policy first (zone DNSSEC section). A zone can't point at a policy that no longer exists.`
                : "Remove the policy from the draft"
            }
          >
            <span className="inline-flex">
              <Button size="sm" variant="ghost" disabled={ro || zones.length > 0} onClick={onRemove} aria-label={`Remove policy ${policy.name}`}>
                <Trash2 className="size-3.5" /> Remove
              </Button>
            </span>
          </Tip>
        }
      />
      <div className="space-y-5 p-4">
        <div className="max-w-sm">
          <FieldLabel text={POLICY_FIELD_TERMS.name.label} help={`${POLICY_FIELD_TERMS.name.help} Renaming updates the zones using it.`} />
          <NameInput value={policy.name} label="Policy name" disabled={ro} check={(n) => policyNameProblem(n, others)} onCommit={onRename} />
          <FieldError text={pt(".name")} />
        </div>

        <div>
          <FieldLabel text={POLICY_FIELD_TERMS.keys.label} help={POLICY_FIELD_TERMS.keys.help} />
          <div className="rounded-md border border-line">
            <Table>
              <thead>
                <tr>
                  {(["role", "algorithm", "bits", "lifetime"] as const).map((k) => (
                    <Th key={k}>
                      <Tip content={KEY_FIELD_TERMS[k].help}>
                        <span className="cursor-help">{KEY_FIELD_TERMS[k].label}</span>
                      </Tip>
                    </Th>
                  ))}
                  <Th />
                </tr>
              </thead>
              <tbody>
                {keys.map((k, i) => {
                  const rsa = isRSA(k.algorithm);
                  const bitsErr = bitsProblem(k);
                  const lifeErr = lifetimeProblem(k.lifetime);
                  const saved = pt(`.keys[${i}]`, false);
                  const alg = ALGORITHM_TERMS[k.algorithm as DnssecAlgorithm];
                  return (
                    <tr key={i} className="align-top">
                      <Td>
                        <Select
                          className="w-28"
                          value={k.role}
                          disabled={ro}
                          aria-label="Role"
                          title={KEY_ROLE_TERMS[k.role as keyof typeof KEY_ROLE_TERMS]?.help}
                          onChange={(e) => putKey(i, { ...k, role: e.target.value })}
                        >
                          {!(KEY_ROLES as readonly string[]).includes(k.role) && <option value={k.role}>{k.role || "choose"}</option>}
                          {KEY_ROLES.map((r) => (
                            <option key={r} value={r}>
                              {KEY_ROLE_TERMS[r].label}
                            </option>
                          ))}
                        </Select>
                      </Td>
                      <Td>
                        <Select
                          className="w-64"
                          value={k.algorithm}
                          disabled={ro}
                          aria-label="Algorithm"
                          onChange={(e) => {
                            const a = e.target.value;
                            const { bits: _b, ...rest } = k;
                            void _b;
                            putKey(i, isRSA(a) ? { ...k, algorithm: a } : { ...rest, algorithm: a });
                          }}
                        >
                          {!algLegend.includes(k.algorithm as DnssecAlgorithm) && <option value={k.algorithm}>{k.algorithm || "choose"}</option>}
                          {algLegend.map((a) => (
                            <option key={a} value={a}>
                              {ALGORITHM_TERMS[a].label}
                            </option>
                          ))}
                        </Select>
                        {alg && <p className="mt-1 max-w-64 text-[11.5px] text-fg-muted">{alg.help}</p>}
                      </Td>
                      <Td>
                        <Input
                          className={cn("mono w-24 text-[12.5px]", bitsErr && "border-err")}
                          inputMode="numeric"
                          value={k.bits ? String(k.bits) : ""}
                          placeholder={rsa ? "2048" : "fixed"}
                          disabled={ro || (!rsa && !k.bits)}
                          aria-label="Bits"
                          onChange={(e) => {
                            const n = Number(e.target.value);
                            const { bits: _b, ...rest } = k;
                            void _b;
                            putKey(i, e.target.value === "" || !Number.isInteger(n) ? rest : { ...k, bits: n });
                          }}
                        />
                        <FieldError text={bitsErr} className="mt-1 max-w-40" />
                      </Td>
                      <Td>
                        <Input
                          className={cn("mono w-36 text-[12.5px]", lifeErr && "border-err")}
                          value={k.lifetime ?? ""}
                          placeholder="unlimited"
                          disabled={ro}
                          aria-label="Lifetime"
                          onChange={(e) => {
                            const v = e.target.value.trim();
                            const { lifetime: _l, ...rest } = k;
                            void _l;
                            putKey(i, v ? { ...k, lifetime: v } : rest);
                          }}
                        />
                        {lifeErr ? (
                          <FieldError text={lifeErr} className="mt-1 max-w-48" />
                        ) : (
                          k.lifetime &&
                          k.lifetime !== "unlimited" && <p className="mt-1 text-[11.5px] text-fg-subtle">{durationText(k.lifetime)}</p>
                        )}
                      </Td>
                      <Td>
                        <Button
                          variant="ghost"
                          size="sm"
                          aria-label="Remove key"
                          disabled={ro}
                          onClick={() => onChange({ ...policy, keys: keys.filter((_, j) => j !== i) })}
                        >
                          <Trash2 className="size-3.5" />
                        </Button>
                        <FieldError text={saved && !bitsErr && !lifeErr ? saved : ""} className="mt-1 max-w-48" />
                      </Td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          </div>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={ro}
              onClick={() =>
                onChange({
                  ...policy,
                  keys: [...keys, { role: keys.length ? "zsk" : "csk", algorithm: keys[0]?.algorithm ?? "ecdsap256sha256", lifetime: keys.length ? "P90D" : "unlimited" }],
                })
              }
            >
              <Plus className="size-3.5" /> Add key
            </Button>
            <FieldError text={keysLocal || pt(".keys")} />
          </div>
          <div className="mt-3 grid gap-3 lg:grid-cols-2">
            <TermList terms={KEY_ROLE_TERMS} words={KEY_ROLES} />
            <TermList terms={ALGORITHM_TERMS} words={algLegend} />
          </div>
        </div>

        <Denial name={`${f}-denial`} nsec3={policy.nsec3} ro={ro} problem={(x) => pt(`.nsec3${x}`)} onChange={(n) => setField("nsec3", n)} />

        {DURATION_GROUPS.map((g) => (
          <div key={g.title}>
            <FieldLabel text={g.title} help={g.help} />
            <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              {g.fields.map((k) => (
                <DurationInput
                  key={k}
                  field={k}
                  value={policy[k]}
                  ro={ro}
                  saved={pt(`.${k}`)}
                  onChange={(v) => setField(k, v.trim() || undefined)}
                />
              ))}
            </div>
          </div>
        ))}

        <div className="grid gap-5 xl:grid-cols-2">
          <div>
            <FieldLabel text={POLICY_FIELD_TERMS.cdnskey.label} help={POLICY_FIELD_TERMS.cdnskey.help} />
            <ValueChoice
              name={`${f}-cdnskey`}
              value={policy.cdnskey ?? ""}
              terms={YESNO_TERMS.cdnskey}
              order={["", "yes", "no"]}
              disabled={ro}
              onChange={(v) => setField("cdnskey", v || undefined)}
            />
            <FieldError text={pt(".cdnskey")} />
          </div>
          <div>
            <FieldLabel text={POLICY_FIELD_TERMS.cds_digest_types.label} help={POLICY_FIELD_TERMS.cds_digest_types.help} />
            <CdsTypes value={policy.cds_digest_types ?? []} ro={ro} onChange={(v) => setField("cds_digest_types", v)} />
            <FieldError text={pt(".cds_digest_types", false)} />
          </div>
          <div>
            <FieldLabel text={POLICY_FIELD_TERMS.inline_signing.label} help={POLICY_FIELD_TERMS.inline_signing.help} />
            <ValueChoice
              name={`${f}-inline`}
              value={policy.inline_signing ?? ""}
              terms={YESNO_TERMS.inline_signing}
              order={["", "yes", "no"]}
              disabled={ro}
              onChange={(v) => setField("inline_signing", v || undefined)}
            />
            <FieldError text={pt(".inline_signing")} />
          </div>
          <div>
            <FieldLabel text={POLICY_FIELD_TERMS.offline_ksk.label} help={POLICY_FIELD_TERMS.offline_ksk.help} />
            <ValueChoice
              name={`${f}-offline`}
              value={policy.offline_ksk ?? ""}
              terms={YESNO_TERMS.offline_ksk}
              order={["", "no", "yes"]}
              disabled={ro}
              onChange={(v) => setField("offline_ksk", v || undefined)}
            />
            <FieldError text={pt(".offline_ksk")} />
          </div>
        </div>
      </div>
    </Card>
  );
}

function DurationInput({
  field,
  value,
  ro,
  saved,
  onChange,
}: {
  field: DurationField;
  value: string | undefined;
  ro: boolean;
  saved: string;
  onChange: (v: string) => void;
}) {
  const h = DURATION_FIELDS[field];
  const local = durationProblem(value);
  const err = local || saved;
  const human = value ? durationText(value) : "";
  return (
    <div>
      <div className="mb-1 flex items-baseline gap-2">
        <span className="mono text-xs font-medium text-fg-muted">{h.label}</span>
        <span className="text-[11px] text-fg-subtle">default {h.def} ({durationText(h.def)})</span>
      </div>
      <Input
        className={cn("mono text-[12.5px]", err && "border-err")}
        value={value ?? ""}
        placeholder={`${h.def} (BIND's default)`}
        disabled={ro}
        aria-label={h.label}
        onChange={(e) => onChange(e.target.value)}
        spellCheck={false}
      />
      {err ? (
        <FieldError text={err} className="mt-1" />
      ) : (
        <p className="mt-1 text-[11.5px] text-fg-subtle">
          {human && <span className="text-fg-muted">{human}. </span>}
          {h.help} E.g. {h.examples.join(", ")}.
        </p>
      )}
    </div>
  );
}

function Denial({
  name,
  nsec3,
  ro,
  problem,
  onChange,
}: {
  name: string;
  nsec3: NSEC3 | undefined;
  ro: boolean;
  problem: (sub: string) => string;
  onChange: (n: NSEC3 | undefined) => void;
}) {
  return (
    <div>
      <FieldLabel text={POLICY_FIELD_TERMS.nsec3.label} help={POLICY_FIELD_TERMS.nsec3.help} />
      <ValueChoice
        name={name}
        value={nsec3 ? "nsec3" : "nsec"}
        terms={DENIAL_TERMS}
        order={["nsec", "nsec3"]}
        disabled={ro}
        onChange={(v) => onChange(v === "nsec3" ? { iterations: 0 } : undefined)}
      />
      {nsec3 && (
        <div className="mt-3 grid gap-3 md:grid-cols-3">
          <div>
            <FieldLabel text={DENIAL_TERMS.iterations.label} help={DENIAL_TERMS.iterations.help} />
            <Input
              className="mono w-24 text-[12.5px]"
              inputMode="numeric"
              value={String(nsec3.iterations ?? 0)}
              disabled={ro || nsec3.iterations === 0}
              aria-label="Iterations"
              onChange={(e) => onChange({ ...nsec3, iterations: Number(e.target.value) || 0 })}
            />
            <FieldError text={problem(".iterations")} />
          </div>
          <div>
            <FieldLabel text={DENIAL_TERMS.optout.label} help={DENIAL_TERMS.optout.help} />
            <Switch
              checked={!!nsec3.optout}
              disabled={ro}
              label="Opt-out"
              onCheckedChange={(v) => {
                const n = { ...nsec3 };
                if (v) n.optout = true;
                else delete n.optout;
                onChange(n);
              }}
            />
          </div>
          <div>
            <FieldLabel text={DENIAL_TERMS.salt_length.label} help={DENIAL_TERMS.salt_length.help} />
            <Input
              className="mono w-24 text-[12.5px]"
              inputMode="numeric"
              value={nsec3.salt_length ? String(nsec3.salt_length) : ""}
              placeholder="0"
              disabled={ro}
              aria-label="Salt length"
              onChange={(e) => {
                const n = Number(e.target.value);
                const { salt_length: _s, ...rest } = nsec3;
                void _s;
                onChange(e.target.value === "" || !Number.isInteger(n) || n === 0 ? rest : { ...nsec3, salt_length: n });
              }}
            />
            <FieldError text={problem(".salt_length")} />
          </div>
        </div>
      )}
    </div>
  );
}

const CDS_SHOWN = ["sha-256", "sha-384"] as const;

function CdsTypes({ value, ro, onChange }: { value: readonly string[]; ro: boolean; onChange: (v: string[]) => void }) {
  const extra = value.filter((v) => !(CDS_SHOWN as readonly string[]).includes(v));
  return (
    <div className="space-y-1.5">
      {CDS_SHOWN.map((t) => (
        <label key={t} className="flex items-start gap-2 text-[12.5px]">
          <input
            type="checkbox"
            className="mt-0.5 accent-accent"
            checked={value.includes(t)}
            disabled={ro}
            onChange={(e) => onChange(e.target.checked ? [...value, t] : value.filter((x) => x !== t))}
          />
          <span>
            <span className="font-medium text-fg">{CDS_DIGEST_TERMS[t].label}</span>{" "}
            <span className="text-fg-muted">{CDS_DIGEST_TERMS[t].help}</span>
          </span>
        </label>
      ))}
      {extra.map((t) => (
        <div key={t} className="flex items-center gap-2 text-[12.5px]">
          <Badge>{t}</Badge>
          <span className="text-fg-muted">{CDS_DIGEST_TERMS[t as keyof typeof CDS_DIGEST_TERMS]?.help ?? "Not a digest type BIND takes."}</span>
          <Button size="sm" variant="ghost" disabled={ro} onClick={() => onChange(value.filter((x) => x !== t))} aria-label={`Remove ${t}`}>
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      ))}
      {!value.length && <p className="text-[11.5px] text-fg-subtle">None ticked: BIND publishes SHA-256 (its default).</p>}
    </div>
  );
}
