// The DNS draft as a page edits it, shared by every DNS page (Zones, DNS
// server, DNSSEC, the setup wizard): load GET /dns/plan with its ETag, edit
// a working copy, save it with PUT /dns/plan and If-Match (412 when the
// draft changed elsewhere since), then Review & deploy on the Deployments
// page, which previews and deploys the saved draft.
import { useEffect, useState } from "react";
import { useLiveQuery } from "@/lib/live";
import { useBlocker, useNavigate } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, unwrap } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { dnsAccess } from "@/lib/permissions";
import { canon, strip, type DnsState, type Plan } from "@/lib/dnsplan";

export const dnsPlanKey = ["dns-plan"] as const;
export const dnsStatusKey = ["dns-status"] as const;
export const tsigKeysKey = ["dns-tsig-keys"] as const;

export interface PlanDoc {
  state: DnsState;
  etag: string;
}

/** fetchPlan reads the draft and its ETag. */
export async function fetchPlan(): Promise<PlanDoc> {
  const p = api.GET("/dns/plan");
  const { response } = await p;
  const state = await unwrap(p);
  return { state, etag: response.headers.get("ETag") ?? "" };
}

/** useDnsPlan is the draft as stored (no working copy). */
export function useDnsPlan(enabled = true) {
  return useQuery({ queryKey: dnsPlanKey, queryFn: fetchPlan, enabled });
}

/** useDnsStatus is GET /dns/status: named, the last deployments, zones. */
export function useDnsStatus(enabled = true) {
  return useLiveQuery({ topic: "status:dns", queryKey: dnsStatusKey, queryFn: () => unwrap(api.GET("/dns/status")), enabled });
}

/** useDnsAccess is what the signed-in user may do with DNS. */
export function useDnsAccess() {
  const { data } = useMe();
  return dnsAccess(data?.permissions);
}

export function useDnsDraft() {
  const access = useDnsAccess();
  const writable = access.write;
  const qc = useQueryClient();
  const navigate = useNavigate();
  const st = useDnsPlan(access.read);
  const [work, setWork] = useState<Plan>();
  const [base, setBase] = useState<string>();
  const [etag, setEtag] = useState<string>();
  const [toReview, setToReview] = useState(false);

  const load = (d: PlanDoc) => {
    const w = strip(d.state.plan);
    setWork(w);
    setBase(canon(w));
    setEtag(d.etag);
  };
  const current = work ? canon(work) : "";
  const dirty = !!work && base !== undefined && current !== base;

  // Load the draft on first read, and again when it changed elsewhere
  // (a TSIG key added, another tab saved) while this page has no edits.
  useEffect(() => {
    if (st.data && (!work || (!dirty && st.data.etag !== etag))) load(st.data);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [st.data, dirty]);

  const save = useMutation({
    mutationFn: async (p: Plan) => {
      const r = api.PUT("/dns/plan", { body: p, params: { header: etag ? { "If-Match": etag } : {} } });
      const { response } = await r;
      const state = await unwrap(r);
      return { state, etag: response.headers.get("ETag") ?? "" } as PlanDoc;
    },
    onSuccess: (d) => {
      qc.setQueryData(dnsPlanKey, d);
      void qc.invalidateQueries({ queryKey: dnsStatusKey });
      void qc.invalidateQueries({ queryKey: tsigKeysKey });
      load(d);
    },
  });
  /** The save failed because the draft changed since this page read it. */
  const stale = save.error instanceof ApiError && save.error.status === 412;

  const blocker = useBlocker({
    shouldBlockFn: () => dirty,
    enableBeforeUnload: () => dirty,
    disabled: !dirty,
    withResolver: true,
  });

  /** set changes the working copy through a function on a copy of it. */
  const set = (fn: (p: Plan) => void) =>
    setWork((cur) => {
      const n = structuredClone(cur!);
      fn(n);
      return n;
    });

  /** saveNow stores the draft when it differs; false when saving failed. */
  const saveNow = async () => {
    if (!dirty || !writable || !work) return true;
    try {
      await save.mutateAsync(work);
      return true;
    } catch {
      return false;
    }
  };
  const discard = () => {
    save.reset();
    if (st.data) load(st.data);
  };
  /** reload reads the draft again and drops this page's edits (after a
   * 412). */
  const reload = async () => {
    save.reset();
    const d = await qc.fetchQuery({ queryKey: dnsPlanKey, queryFn: fetchPlan, staleTime: 0 });
    load(d);
  };
  /** review saves the working copy, then opens the review on Deployments. */
  const review = async () => {
    setToReview(true);
    const ok = await saveNow();
    setToReview(false);
    if (ok) {
      // The edits are saved: leave without the unsaved-changes question.
      setBase(current);
      void navigate({ to: "/deployments", search: { tab: "review" }, ignoreBlocker: true });
    }
  };

  return {
    access,
    writable,
    st,
    state: st.data?.state,
    work,
    set,
    setWork,
    dirty,
    save,
    saveNow,
    stale,
    discard,
    reload,
    review,
    toReview,
    blocker,
  };
}

export type DnsDraft = ReturnType<typeof useDnsDraft>;
