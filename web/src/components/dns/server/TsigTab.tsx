// TSIG keys: the draft's, the plan in force's and stored secrets no plan
// uses (GET /dns/tsig-keys). Create (generated or imported), rotate, delete
// go through the API, which changes the saved draft: unsaved edits on the
// page are saved first. Secrets are write-only: typed into a password box,
// sent once, cleared, and never shown anywhere.
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { KeyRound, Lock, MinusCircle, Plus, PlusCircle, RotateCw, Trash2 } from "lucide-react";
import { api, ApiError, unwrap } from "@/lib/api";
import { fmtRelative, fmtTime } from "@/lib/utils";
import { Button, Callout, Confirm, Dialog, ErrorBox, Field, Input, Select, Spinner, Table, Td, Th, Tip } from "@/components/ui";
import { problemText, type PlanProblem, type TSIGKeyInfo } from "@/lib/dnsplan";
import { TSIG_ALGORITHMS, TSIG_TERMS } from "@/lib/dnsterms";
import { editBlocked } from "@/lib/permissions";
import { TSIG_STATUS_TERMS, base64Problem, tsigNameProblem, tsigStatus, type TsigStatus } from "@/lib/dnsserver";
import { dnsPlanKey, tsigKeysKey, type DnsDraft } from "../useDnsDraft";
import { Explained, FieldError } from "../parts";
import { Section, TermList } from "./common";

type Algorithm = (typeof TSIG_ALGORITHMS)[number];

const statusTone: Record<TsigStatus, "ok" | "info" | "warn" | "err" | "neutral"> = {
  in_force: "ok",
  in_draft: "info",
  pending: "warn",
  unused: "neutral",
  no_secret: "err",
  added: "warn",
  removed: "warn",
};

type KeyOp = { kind: "create" } | { kind: "rotate"; key: TSIGKeyInfo };

export function TsigTab({ d, problems }: { d: DnsDraft; problems: readonly PlanProblem[] }) {
  const qc = useQueryClient();
  const ro = !d.writable;
  const blocked = editBlocked(d.access);
  const keysQ = useQuery({ queryKey: tsigKeysKey, queryFn: () => unwrap(api.GET("/dns/tsig-keys")) });
  const [op, setOp] = useState<KeyOp>();
  const [deleting, setDeleting] = useState<TSIGKeyInfo>();
  const [unlisting, setUnlisting] = useState<string>();
  const [saveFirst, setSaveFirst] = useState<{ run: () => void }>();
  const [saving, setSaving] = useState(false);

  const work = d.work?.server.keys ?? [];
  const infos = keysQ.data ?? [];
  const names = [...new Set([...infos.map((k) => k.name), ...work.map((k) => k.name)])].sort();
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: tsigKeysKey });
    void qc.invalidateQueries({ queryKey: dnsPlanKey });
  };
  /** guard runs a key operation, after saving this page's edits. */
  const guard = (run: () => void) => (d.dirty ? setSaveFirst({ run }) : run());

  const del = useMutation({
    mutationFn: (name: string) => unwrap(api.DELETE("/dns/tsig-keys/{name}", { params: { path: { name } } })),
    onSuccess: (_, name) => {
      toast.success(`Key ${name} and its secret are deleted.`);
      setDeleting(undefined);
      refresh();
    },
  });
  const inUse = del.error instanceof ApiError && del.error.status === 409;

  return (
    <>
      <Section
        title="TSIG keys"
        description="Shared-secret keys that sign zone transfers, NOTIFY and dynamic updates between this server and its peers. Name a key in an address match list (key xfr) or on a primary, notify target or update client."
        actions={
          <Tip content={blocked || "Generate a new key, or import an existing secret"}>
            <span className="inline-flex">
              <Button size="sm" variant="outline" disabled={ro} onClick={() => guard(() => setOp({ kind: "create" }))}>
                <Plus className="size-3.5" /> New key
              </Button>
            </span>
          </Tip>
        }
        flush
      >
        {keysQ.error && <ErrorBox error={keysQ.error} className="m-4" />}
        {keysQ.isLoading ? (
          <div className="p-4">
            <Spinner />
          </div>
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>Name</Th>
                <Th>Algorithm</Th>
                <Th>Secret</Th>
                <Th>State</Th>
                <Th>Used by</Th>
                <Th>Secret set</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {names.map((name) => {
                const info = infos.find((k) => k.name === name);
                const wk = work.find((k) => k.name === name);
                const inWork = !!wk;
                const alg = info?.algorithm ?? wk?.algorithm ?? "";
                const states = tsigStatus(info, inWork);
                const wi = work.findIndex((k) => k.name === name);
                const err = wi >= 0 ? problemText(problems, `server.keys[${wi}]`, false) : "";
                const used = info?.used_by ?? [];
                return (
                  <tr key={name} className="align-top">
                    <Td>
                      <span className="mono inline-flex items-center gap-1.5 text-[12.5px]">
                        <KeyRound className="size-3.5 text-fg-subtle" /> {name}
                      </span>
                      <FieldError text={err} className="mt-1 max-w-sm" />
                    </Td>
                    <Td>
                      <Explained term={TSIG_TERMS[alg as Algorithm]} raw={alg} />
                    </Td>
                    <Td className="text-[12.5px] whitespace-nowrap">
                      {info?.secret_set ? (
                        <span className="inline-flex items-center gap-1 text-fg-muted">
                          <Lock className="size-3.5" /> {info.secret_bits ? `${info.secret_bits}-bit secret stored` : "secret stored"}
                        </span>
                      ) : (
                        <span className="text-err">none stored</span>
                      )}
                    </Td>
                    <Td>
                      <div className="flex flex-wrap gap-1">
                        {states.map((s) => (
                          <Explained key={s} term={TSIG_STATUS_TERMS[s]} raw={s} tone={statusTone[s]} />
                        ))}
                      </div>
                    </Td>
                    <Td className="text-[12px]">
                      {used.length ? (
                        <ul className="mono space-y-0.5 text-fg-muted">
                          {used.map((u) => (
                            <li key={u}>{u}</li>
                          ))}
                        </ul>
                      ) : (
                        <span className="text-fg-subtle">nothing</span>
                      )}
                    </Td>
                    <Td className="text-[12px] whitespace-nowrap text-fg-muted">
                      {info?.updated_at ? <span title={fmtTime(info.updated_at)}>{fmtRelative(info.updated_at)}</span> : "—"}
                    </Td>
                    <Td>
                      <div className="flex flex-wrap justify-end gap-1">
                        {info && (
                          <Tip content={blocked || "Give the key a new secret (generated or imported); the next deployment writes it"}>
                            <span className="inline-flex">
                              <Button size="sm" variant="ghost" disabled={ro} onClick={() => guard(() => setOp({ kind: "rotate", key: info }))}>
                                <RotateCw className="size-3.5" /> Rotate
                              </Button>
                            </span>
                          </Tip>
                        )}
                        {inWork ? (
                          <Tip content={blocked || "Take the key out of the draft (its secret stays stored); deploying then stops BIND using it"}>
                            <span className="inline-flex">
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={ro}
                                onClick={() => (used.length ? setUnlisting(name) : d.set((p) => void (p.server.keys = (p.server.keys ?? []).filter((k) => k.name !== name))))}
                              >
                                <MinusCircle className="size-3.5" /> Remove from draft
                              </Button>
                            </span>
                          </Tip>
                        ) : (
                          info?.secret_set && (
                            <Tip content={blocked || "Declare the key in the draft again, with its stored secret"}>
                              <span className="inline-flex">
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={ro}
                                  onClick={() =>
                                    d.set(
                                      (p) =>
                                        void (p.server.keys = [
                                          ...(p.server.keys ?? []),
                                          { name, algorithm: info.algorithm, secret_ref: info.secret_ref },
                                        ]),
                                    )
                                  }
                                >
                                  <PlusCircle className="size-3.5" /> Add to draft
                                </Button>
                              </span>
                            </Tip>
                          )
                        )}
                        {info && (
                          <Tip
                            content={
                              blocked ||
                              (info.in_force
                                ? "The deployed configuration uses this key: remove it from the draft and deploy first."
                                : "Delete the key and its secret")
                            }
                          >
                            <span className="inline-flex">
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={ro || info.in_force}
                                aria-label={`Delete key ${name}`}
                                onClick={() => guard(() => (del.reset(), setDeleting(info)))}
                              >
                                <Trash2 className="size-3.5" />
                              </Button>
                            </span>
                          </Tip>
                        )}
                      </div>
                    </Td>
                  </tr>
                );
              })}
              {names.length === 0 && (
                <tr>
                  <Td colSpan={7} className="text-center text-fg-muted">
                    No TSIG keys. Create one to sign zone transfers or dynamic updates.
                  </Td>
                </tr>
              )}
            </tbody>
          </Table>
        )}
        <div className="space-y-3 border-t border-line p-4">
          <TermList terms={TSIG_STATUS_TERMS} words={Object.keys(TSIG_STATUS_TERMS)} />
        </div>
      </Section>

      <Callout tone="info" title="Where the secrets live">
        A key's secret is write-only. EasyDNS keeps it encrypted in its secret store and writes it only into{" "}
        <span className="mono">/etc/bind/easydns/keys.conf</span> (root:bind, mode 0640), which named reads. No page, API
        response, log or job shows it, not even right after it is created. A peer (a secondary, a primary, an update
        client) needs the same secret: make it where the peer can read it (tsig-keygen, or the peer's own tooling), hand
        it over out of band, and import it here; a secret EasyDNS generated is readable only by root in keys.conf on
        this host.
      </Callout>

      {op && (
        <KeyDialog
          op={op}
          taken={names}
          onClose={() => setOp(undefined)}
          onDone={(msg) => {
            toast.success(msg);
            setOp(undefined);
            refresh();
          }}
        />
      )}

      <Confirm
        open={!!saveFirst}
        onOpenChange={(v) => !v && setSaveFirst(undefined)}
        title="Save your changes first?"
        confirmLabel="Save and continue"
        loading={saving}
        onConfirm={async () => {
          const run = saveFirst?.run;
          setSaving(true);
          const ok = await d.saveNow();
          setSaving(false);
          setSaveFirst(undefined);
          if (ok) run?.();
          else toast.error("The draft could not be saved; see the error above the sections.");
        }}
      >
        Key operations change the saved draft on the server. This page has unsaved changes: they are saved first so
        neither is lost.
      </Confirm>

      <Confirm
        open={!!unlisting}
        onOpenChange={(v) => !v && setUnlisting(undefined)}
        title={`Remove ${unlisting ?? ""} from the draft?`}
        danger
        confirmLabel="Remove from draft"
        onConfirm={() => {
          const name = unlisting;
          d.set((p) => void (p.server.keys = (p.server.keys ?? []).filter((k) => k.name !== name)));
          setUnlisting(undefined);
        }}
      >
        <p>The saved draft uses it; these entries are errors until they are changed:</p>
        <ul className="mono mt-2 list-disc pl-5 text-[12px]">
          {(infos.find((k) => k.name === unlisting)?.used_by ?? []).map((u) => (
            <li key={u}>{u}</li>
          ))}
        </ul>
      </Confirm>

      <Confirm
        open={!!deleting}
        onOpenChange={(v) => !v && setDeleting(undefined)}
        title={`Delete key ${deleting?.name ?? ""}?`}
        danger
        confirmLabel="Delete key and secret"
        loading={del.isPending}
        onConfirm={() => deleting && del.mutate(deleting.name)}
      >
        <p>
          The key leaves the draft and its secret is deleted from the secret store; it can't be shown or recovered.
        </p>
        {!!deleting?.used_by?.length && (
          <>
            <p className="mt-2">The draft still uses it; these entries become errors:</p>
            <ul className="mono mt-1 list-disc pl-5 text-[12px]">
              {(deleting.used_by ?? []).map((u) => (
                <li key={u}>{u}</li>
              ))}
            </ul>
          </>
        )}
        {inUse && (
          <Callout tone="warn" title="The deployed configuration uses this key" className="mt-3">
            BIND uses the key now, so deleting its secret would break the next reload. Remove it from the draft, deploy,
            then delete it.
          </Callout>
        )}
        {del.error && !inUse && <ErrorBox error={del.error} className="mt-3" />}
        {del.error && inUse && <p className="mt-2 text-xs text-fg-muted">{del.error.message}</p>}
      </Confirm>
    </>
  );
}

/** KeyDialog creates a key or gives one a new secret: generated by the
 * server, or imported (a password box; sent once, then cleared). */
function KeyDialog({
  op,
  taken,
  onClose,
  onDone,
}: {
  op: KeyOp;
  taken: readonly string[];
  onClose: () => void;
  onDone: (msg: string) => void;
}) {
  const create = op.kind === "create";
  const [name, setName] = useState("");
  const [algorithm, setAlgorithm] = useState<Algorithm>("hmac-sha256");
  const [mode, setMode] = useState<"generate" | "import">("generate");
  const [secret, setSecret] = useState("");
  const [touched, setTouched] = useState(false);

  const run = useMutation({
    mutationFn: async (s: string) => {
      if (create) {
        return unwrap(api.POST("/dns/tsig-keys", { body: s ? { name, algorithm, secret: s } : { name, algorithm } }));
      }
      return unwrap(
        api.POST("/dns/tsig-keys/{name}/rotate", { params: { path: { name: op.key.name } }, body: s ? { secret: s } : undefined }),
      );
    },
  });

  const nameErr = create && touched ? tsigNameProblem(name, taken) : "";
  const secretErr = mode === "import" && touched ? base64Problem(secret) : "";
  const submit = () => {
    setTouched(true);
    if ((create && tsigNameProblem(name, taken)) || (mode === "import" && base64Problem(secret))) return;
    const s = mode === "import" ? secret.trim() : "";
    // The secret leaves the page once: the box is cleared whatever happens.
    setSecret("");
    run.mutate(s, {
      onSuccess: (k) =>
        onDone(
          create
            ? `Key ${k.name} is in the draft with its secret stored. Deploy to write it into keys.conf.`
            : `Key ${k.name} has a new secret. Deploy to make BIND use it, and give peers the same secret.`,
        ),
    });
  };
  const close = () => {
    setSecret("");
    onClose();
  };

  return (
    <Dialog
      open
      onOpenChange={(v) => !v && close()}
      title={create ? "New TSIG key" : `New secret for ${op.key.name}`}
      description={
        create
          ? "The key goes into the saved draft; the secret into the secret store."
          : "Peers using the key need the new secret once it is deployed."
      }
      wide
      footer={
        <>
          <Button onClick={close}>Cancel</Button>
          <Button variant="primary" loading={run.isPending} onClick={submit}>
            {create ? "Create key" : "Set new secret"}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {create && (
          <>
            <Field label="Name" error={nameErr} hint="As BIND and the peers know it, e.g. xfr-secondary.">
              <Input
                className="mono"
                value={name}
                autoFocus
                spellCheck={false}
                placeholder="xfr-secondary"
                onChange={(e) => setName(e.target.value.trim())}
              />
            </Field>
            <Field label="Algorithm" hint={TSIG_TERMS[algorithm].help}>
              <Select value={algorithm} onChange={(e) => setAlgorithm(e.target.value as Algorithm)}>
                {TSIG_ALGORITHMS.map((a) => (
                  <option key={a} value={a}>
                    {TSIG_TERMS[a].label} ({a})
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
        {!create && (
          <p className="text-sm text-fg-muted">
            Algorithm: <Explained term={TSIG_TERMS[op.key.algorithm as Algorithm]} raw={op.key.algorithm} />
          </p>
        )}
        <div className="space-y-2">
          <div className="text-xs font-medium text-fg-muted">Secret</div>
          <label className="flex cursor-pointer items-start gap-2 text-sm">
            <input type="radio" name="tsig-secret" checked={mode === "generate"} onChange={() => setMode("generate")} className="mt-1 accent-accent" />
            <span>
              Generate
              <span className="block text-xs text-fg-muted">
                EasyDNS makes a random secret of the algorithm's digest size. It is never shown: use it only with peers
                that get the secret from this host's keys.conf.
              </span>
            </span>
          </label>
          <label className="flex cursor-pointer items-start gap-2 text-sm">
            <input type="radio" name="tsig-secret" checked={mode === "import"} onChange={() => setMode("import")} className="mt-1 accent-accent" />
            <span>
              Import
              <span className="block text-xs text-fg-muted">
                Paste the base64 secret the peer uses (the secret "..." of its key statement). It is sent once and
                never shown again.
              </span>
            </span>
          </label>
          {mode === "import" && (
            <div className="pl-6">
              <Input
                type="password"
                autoComplete="off"
                spellCheck={false}
                className="mono"
                value={secret}
                placeholder="base64 secret"
                aria-label="Secret"
                aria-invalid={!!secretErr || undefined}
                onChange={(e) => setSecret(e.target.value)}
              />
              <FieldError text={secretErr} className="mt-1" />
            </div>
          )}
        </div>
        {run.error && <ErrorBox error={run.error} />}
      </div>
    </Dialog>
  );
}
