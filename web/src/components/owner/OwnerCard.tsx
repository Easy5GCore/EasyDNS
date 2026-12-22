// The EasyOpen5GS owner on Integrations → Appliances: who owns this node
// (GET /owner), or the owner code that gives it to a core (POST and
// DELETE /owner/code). The code is shown once, when it is made; the first
// run's managed path shows the same panel.
import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { KeyRound, RefreshCw, Router, Trash2 } from "lucide-react";
import { api } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { fmtRelative, fmtTime } from "@/lib/utils";
import {
  CODE_STATE_TERMS,
  MANAGED_SETUP_FLAG,
  OWNED_AREA_TERMS,
  codeTimeLeft,
  type OwnedArea,
  type OwnerCodeInfo,
  type OwnerNewCode,
  type OwnerStatus,
} from "@/lib/owner";
import { Button, Card, CardHeader, Confirm, ErrorBox, Field, Input, Spinner } from "@/components/ui";
import { CopyButton } from "@/components/apidocs/common";
import { Explained } from "@/components/dns/parts";
import { TermBadge } from "@/components/dns/review/parts";
import { Facts, problemOf } from "@/components/integrations/common";
import { ownerKey, useOwner } from "./useOwner";

function useNow(every = 1000) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), every);
    return () => clearInterval(t);
  }, [every]);
  return now;
}

function CodeFacts({ c }: { c: OwnerCodeInfo }) {
  const now = useNow();
  const left = codeTimeLeft(c, now);
  return (
    <Facts
      items={[
        ["State", <span className="inline-flex items-center gap-1.5"><TermBadge t={CODE_STATE_TERMS[c.state]} />{left && <span className="text-fg-muted">{left}</span>}</span>],
        ["Address", <span className="mono">{c.address}</span>],
        ["Certificate", <span className="mono text-[12px] break-all">{c.fingerprint}</span>],
        ["Made", <span title={fmtTime(c.created_at)}>{fmtRelative(c.created_at)}{c.created_by ? ` by ${c.created_by}` : ""}</span>],
        ...(c.contacted_by
          ? [["Contacted by", <span>EasyOpen5GS {c.contacted_by.name} {c.contacted_at && <span className="text-fg-muted">({fmtRelative(c.contacted_at)})</span>}</span>] as [string, React.ReactNode]]
          : []),
        ...(c.failures ? [["Wrong attempts", `${c.failures} of 5`] as [string, React.ReactNode]] : []),
      ]}
    />
  );
}

/** OwnerCodePanel makes, shows (once) and revokes the owner code. auto
 * makes one at once (the first run's managed path). */
export function OwnerCodePanel({ st, auto = false }: { st: OwnerStatus | undefined; auto?: boolean }) {
  const qc = useQueryClient();
  const [made, setMade] = useState<OwnerNewCode>();
  const [address, setAddress] = useState("");
  const [askAddress, setAskAddress] = useState(false);
  const [revoking, setRevoking] = useState(false);
  const refresh = () => void qc.invalidateQueries({ queryKey: ownerKey });
  const make = useMutation({
    mutationFn: async () => {
      const r = await api.POST("/owner/code", { body: address.trim() ? { address: address.trim() } : {} });
      if (!r.response.ok || !r.data) {
        const code = (r.error as { code?: string } | undefined)?.code;
        if (code === "owner.address_needed") setAskAddress(true);
        throw new Error(problemOf(r.error, r.response.status));
      }
      return r.data;
    },
    onSuccess: (c) => {
      setMade(c);
      setAskAddress(false);
      sessionStorage.removeItem(MANAGED_SETUP_FLAG);
    },
    onSettled: refresh,
  });
  const revoke = useMutation({
    mutationFn: async () => {
      const r = await api.DELETE("/owner/code");
      if (!r.response.ok) throw new Error(problemOf(r.error, r.response.status));
    },
    onSuccess: () => {
      setMade(undefined);
      setRevoking(false);
      toast.success("The owner code is revoked.");
    },
    onError: (e) => toast.error(`Revoking failed: ${e.message}`),
    onSettled: refresh,
  });
  const [started, setStarted] = useState(false);
  useEffect(() => {
    if (auto && !started) {
      setStarted(true);
      make.mutate();
    }
  }, [auto, started, make]);

  const live = st?.code && made && st.code.id === made.info.id ? st.code : made?.info ?? st?.code;
  const shown = made && live?.id === made.info.id && (live.state === "waiting" || live.state === "contacted") ? made.code : "";

  return (
    <div>
      {shown ? (
        <div className="space-y-2 px-4 pt-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12.5px] font-medium">Owner code: paste it into the EasyOpen5GS core. It is shown only now.</span>
            <CopyButton text={shown} label="Copy code" />
          </div>
          <pre className="mono rounded-md border border-line bg-surface-2 px-3 py-2 text-[12.5px] leading-relaxed break-all whitespace-pre-wrap select-all">
            {shown}
          </pre>
        </div>
      ) : (
        live && (
          <p className="px-4 pt-3 text-[12.5px] text-fg-muted">
            {live.state === "used"
              ? "The last code was used."
              : "A code is shown only when it is made. Lost it? Make a new one: it replaces this one."}
          </p>
        )
      )}
      {live && <CodeFacts c={live} />}
      {askAddress && (
        <div className="px-4 pb-1">
          <Field label="Management address" hint="The address the core reaches this node on (this page came in on a loopback address).">
            <Input value={address} onChange={(e) => setAddress(e.target.value)} placeholder="192.0.2.10" className="mono max-w-64" />
          </Field>
        </div>
      )}
      <ErrorBox error={make.error?.message} className="mx-4 mb-2" />
      <div className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-3">
        <Button variant={live ? "outline" : "primary"} size="sm" loading={make.isPending} onClick={() => make.mutate()}>
          {live ? <RefreshCw className="size-3.5" /> : <KeyRound className="size-3.5" />} {live ? "New code" : "Make owner code"}
        </Button>
        {!askAddress && (
          <Button variant="ghost" size="sm" onClick={() => setAskAddress(true)} title="Name another management address in the code">
            Other address
          </Button>
        )}
        {live && (live.state === "waiting" || live.state === "contacted") && (
          <Button variant="ghost" size="sm" onClick={() => setRevoking(true)}>
            <Trash2 className="size-3.5" /> Revoke
          </Button>
        )}
        <span className="text-[12px] text-fg-muted">One use, valid one hour, burnt after 5 wrong attempts.</span>
      </div>
      <Confirm
        open={revoking}
        onOpenChange={setRevoking}
        title="Revoke the owner code?"
        confirmLabel="Revoke"
        loading={revoke.isPending}
        onConfirm={() => revoke.mutate()}
      >
        The code stops working at once; a core that has not claimed the node yet can't any more.
      </Confirm>
    </div>
  );
}

/** OwnerCard is the owner on Integrations → Appliances. */
export function OwnerCard() {
  const q = useOwner();
  const can = useCan();
  const st = q.data;
  if (q.isPending) {
    return (
      <Card className="mb-4 p-4">
        <Spinner />
      </Card>
    );
  }
  if (!st) return <ErrorBox error={q.error?.message} className="mb-4" />;
  const o = st.owner;
  if (st.owned && o) {
    return (
      <Card className="mb-4">
        <CardHeader
          title={
            <span className="inline-flex items-center gap-2">
              <Router className="size-4 text-accent" /> Managed by EasyOpen5GS {o.name}
            </span>
          }
          description="The core owns this server: it alone changes the areas below, with its owner token. Release it from the core; in an emergency, root on this server runs easydnsctl owner release (every setting stays)."
        />
        <Facts
          items={[
            ["Core", <span>{o.name} <span className="text-fg-muted">{o.product} {o.version}</span></span>],
            ["Instance", <span className="mono text-[12px]">{o.instance_id}</span>],
            [
              "Nodes",
              <span className="block space-y-0.5">
                {o.nodes.map((n) => (
                  <span key={n.url} className="block">
                    {n.name && <span className="mr-1 font-medium">{n.name}</span>}
                    <span className="mono">{n.url}</span>
                    <span className="mono block text-[11.5px] break-all text-fg-muted">{n.fingerprint}</span>
                  </span>
                ))}
              </span>,
            ],
            ["Calls from", o.caller_addresses.length ? <span className="mono">{o.caller_addresses.join(", ")}</span> : "anywhere"],
            ["Claimed", <span title={fmtTime(o.claimed_at)}>{fmtRelative(o.claimed_at)} from <span className="mono">{o.claimed_from}</span></span>],
            ["Owner token", <span><span className="mono">edns_{o.token_prefix}_…</span> <span className="text-fg-muted">(service account {o.account})</span></span>],
            [
              "Owned areas",
              <span className="flex flex-wrap gap-1">
                {(st.areas ?? []).map((a) => (
                  <Explained key={a} term={OWNED_AREA_TERMS[a as OwnedArea]} raw={a} tone="accent" />
                ))}
              </span>,
            ],
          ]}
        />
      </Card>
    );
  }
  return (
    <Card className="mb-4">
      <CardHeader
        title={
          <span className="inline-flex items-center gap-2">
            <Router className="size-4 text-fg-muted" /> EasyOpen5GS owner
          </span>
        }
        description="Standalone: no core owns this server. To give it to an EasyOpen5GS core, make an owner code and paste it into the core; the core then sets the server up (network, HA pair, its link, deployments, handover). Your own zones stay yours."
      />
      {can("users.manage") ? (
        // A first run that chose the managed path makes the code at once.
        <OwnerCodePanel st={st} auto={!st.code && sessionStorage.getItem(MANAGED_SETUP_FLAG) === "1"} />
      ) : (
        <p className="px-4 pb-3 text-[12.5px] text-fg-muted">Making an owner code needs the users.manage permission.</p>
      )}
    </Card>
  );
}
