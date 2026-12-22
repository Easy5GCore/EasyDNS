// The first-run DNS setup (/dns-setup), as the siblings' core setup: numbered
// steps Mode, Listeners, Resolver, (Appliances, in Integrated mode), First
// zone, Review and Deploy, Back and Next, and the bottom bar (Save draft,
// Discard, Review & deploy). Each step edits the DNS draft (useDnsDraft);
// Appliances pairs EasyOpen5GS cores, whose zones the server merges into
// the draft (saved first, read again after). Review saves it first,
// previews it and deploys it, Deploy follows the job. Running it again on a
// deployed server changes the draft the same way.
import { useEffect, useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { Cable, ChevronLeft, ChevronRight, FileDiff, Globe, Network, Play, Save, Server, Signpost, Undo2, Waypoints } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { cn, fmtRelative } from "@/lib/utils";
import { draftProblemsTitle, type Plan } from "@/lib/dnsplan";
import { STATE_TERMS } from "@/lib/dnsreview";
import {
  WIZARD_STEP_TITLES,
  applyFirstZone,
  firstAddress,
  hostAddresses,
  zoneDefaults,
  type Mode,
  type WizardStep,
  wizardSteps,
  type ZoneAnswers,
} from "@/lib/dnswizard";
import { Page } from "@/components/layout/AppShell";
import { Button, Callout, Confirm, ErrorBox, PageActionBar, PageHeader, Segmented, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { SaveError } from "@/components/dns/DnsActionBar";
import { useDnsDraft } from "@/components/dns/useDnsDraft";
import { Review } from "@/components/dns/review/Review";
import { DeployStep } from "@/components/dns/review/DeployStep";
import { TermBadge } from "@/components/dns/review/parts";
import { ModeStep } from "@/components/dns/wizard/ModeStep";
import { ListenersStep } from "@/components/dns/wizard/ListenersStep";
import { ResolverStep } from "@/components/dns/wizard/ResolverStep";
import { ZoneStep } from "@/components/dns/wizard/ZoneStep";
import { AppliancesStep } from "@/components/dns/wizard/AppliancesStep";
import { WizardProblems } from "@/components/dns/wizard/WizardProblems";

const icons: Record<WizardStep, typeof Server> = {
  mode: Server,
  listeners: Network,
  resolver: Waypoints,
  appliances: Cable,
  zone: Globe,
  review: FileDiff,
  deploy: Play,
};

export function DnsSetupPage() {
  const d = useDnsDraft();
  const can = useCan();
  const netRead = can("network.read");
  const net = useQuery({ queryKey: ["network"], queryFn: () => unwrap(api.GET("/network")), enabled: netRead && d.access.read });
  const hosts = useMemo(() => (net.data ? hostAddresses(net.data.links) : undefined), [net.data]);

  const [step, setStep] = useState<WizardStep>("mode");
  const [mode, setMode] = useState<Mode>("standalone");
  const [jobId, setJobId] = useState<number>();
  const [toReview, setToReview] = useState(false);
  // The first zone's answers, whether the step is on, and the zones this
  // run added to the draft (replaced as the answers change).
  const [zone, setZone] = useState<ZoneAnswers>();
  const [zoneOn, setZoneOn] = useState(false);
  const [own, setOwn] = useState<string[]>([]);

  useEffect(() => {
    if (d.work && !zone) {
      setZone(zoneDefaults(d.work));
      setZoneOn(!(d.work.zones ?? []).length);
    }
  }, [d.work, zone]);

  if (!d.work || !d.state || !zone) {
    return (
      <Page>
        {!d.access.read && <Callout tone="warn" title="Needs the dns.read permission">Your account can't read the DNS configuration.</Callout>}
        <ErrorBox error={d.st.error} />
        {d.access.read && !d.st.error && <Spinner />}
      </Page>
    );
  }
  const work = d.work;
  const state = d.state;
  const writable = d.writable;
  const problems = state.problems ?? [];
  const unsaved = d.dirty || !state.saved;

  const edit = (p: Plan) => d.setWork(p);
  const putZone = (a: ZoneAnswers, on = zoneOn) => {
    setZone(a);
    const r = applyFirstZone(work, on ? a : null, own);
    d.setWork(r.plan);
    setOwn(r.own);
  };
  /** saveFirst stores the draft when it differs or was never saved: the
   * preview and the deployment use the saved draft. */
  const saveFirst = async () => {
    if (!writable || (!d.dirty && state.saved)) return true;
    try {
      await d.save.mutateAsync(work);
      return true;
    } catch {
      return false;
    }
  };
  const review = async () => {
    setToReview(true);
    const ok = await saveFirst();
    setToReview(false);
    if (ok) setStep("review");
  };
  const go = (s: WizardStep) => {
    if (s === "review") return void review();
    // The name server's address defaults to the first listener picked.
    if (s === "zone" && !zone.nsAddress && firstAddress(work)) putZone({ ...zone, nsAddress: firstAddress(work) });
    setStep(s);
  };
  const discard = () => {
    d.discard();
    const saved = d.st.data?.state.plan;
    const kept = own.filter((n) => saved?.zones?.some((z) => z.name === n));
    setOwn(kept);
    if (!kept.length && saved) {
      setZone(zoneDefaults(saved));
      setZoneOn(!(saved.zones ?? []).length);
    }
  };
  const steps = wizardSteps(mode);
  const idx = steps.indexOf(step);
  // The steps before Review have Back and Next; the last of them, Review.
  const reviewIdx = steps.indexOf("review");

  return (
    <Page>
      <PageHeader
        icon={<Signpost className="size-4.5" />}
        title={state.deployed ? "DNS setup" : "Set up your DNS server"}
        description={
          state.deployed
            ? `A DNS configuration is in force${state.deployed_at ? `, deployed ${fmtRelative(state.deployed_at)}` : ""}. Go through the steps to change it, review what changes, then deploy again.`
            : "Set up BIND in a few steps. The defaults give a working resolver for this host: you can go straight through and deploy, and add zones now or later."
        }
        actions={<HistoryButton kind="dns" />}
      />
      <SaveError d={d} className="mb-4" />
      {problems.length > 0 && step !== "review" && step !== "deploy" && (
        <Callout tone={problems.some((p) => p.severity === "error") ? "warn" : "info"} title={draftProblemsTitle(problems)} className="mb-4">
          <WizardProblems plan={work} problems={problems} own={own} goStep={go} />
          <p className="mt-1.5 text-xs text-fg-muted">
            {problems.some((p) => p.severity === "error") ? "Deployment refuses a draft with errors." : "Warnings don't stop a deployment."}
            {d.dirty && " These are the saved settings: save to check your changes."}
          </p>
        </Callout>
      )}

      <div className="mb-4 flex justify-center">
        <Segmented<WizardStep>
          value={step}
          onChange={go}
          options={steps.map((s, i) => {
            const Icon = icons[s];
            return {
              value: s,
              disabled: (s === "deploy" && !jobId) || (s === "review" && d.save.isPending),
              label: (
                <>
                  <span
                    className={cn(
                      "grid size-4 place-items-center rounded-full border text-[10px]",
                      step === s ? "border-accent text-accent" : "border-line-strong",
                    )}
                  >
                    {i + 1}
                  </span>
                  <Icon className="size-3.5" /> {WIZARD_STEP_TITLES[s]}
                </>
              ),
            };
          })}
        />
      </div>

      <fieldset disabled={!writable} className="min-w-0">
        {step === "mode" && <ModeStep mode={mode} setMode={setMode} deployed={state.deployed} />}
        {step === "listeners" && (
          <ListenersStep
            plan={work}
            onChange={edit}
            hosts={hosts}
            hostsLoading={netRead && net.isPending}
            hostsError={net.error}
            canReadNetwork={netRead}
            problems={problems}
          />
        )}
        {step === "resolver" && <ResolverStep plan={work} onChange={edit} problems={problems} />}
        {step === "zone" && (
          <ZoneStep
            plan={work}
            on={zoneOn}
            setOn={(v) => {
              setZoneOn(v);
              putZone(zone, v);
            }}
            answers={zone}
            setAnswers={(a) => putZone(a)}
            own={own}
            problems={problems}
          />
        )}
      </fieldset>
      {step === "appliances" && (
        <AppliancesStep
          deployed={state.deployed}
          before={saveFirst}
          onPaired={() => {
            // The appliance brings zones: the first zone is no longer
            // needed unless this run added one already.
            if (!own.length) setZoneOn(false);
          }}
        />
      )}
      {step === "review" && (
        <Review
          onDeployed={(j) => {
            setJobId(j);
            setStep("deploy");
          }}
          onFollow={(j) => {
            setJobId(j);
            setStep("deploy");
          }}
          renderProblems={(ps) => <WizardProblems plan={work} problems={ps} own={own} goStep={go} />}
        />
      )}
      {step === "deploy" && (
        <DeployStep
          jobId={jobId}
          onBack={() => void review()}
          success={
            <>
              <Link to="/zones">
                <Button size="sm" variant="secondary">
                  Zones
                </Button>
              </Link>
              <Link to="/">
                <Button size="sm" variant="primary">
                  Overview
                </Button>
              </Link>
            </>
          }
        />
      )}

      {idx < reviewIdx && (
        <div className="mt-4 flex justify-between">
          <Button variant="ghost" disabled={idx === 0} onClick={() => go(steps[idx - 1])}>
            <ChevronLeft className="size-4" /> Back
          </Button>
          <Button variant="primary" loading={idx === reviewIdx - 1 && toReview} onClick={() => go(steps[idx + 1])}>
            {idx === reviewIdx - 1 ? "Review" : step === "appliances" ? "Next (or skip)" : "Next"} <ChevronRight className="size-4" />
          </Button>
        </div>
      )}

      <PageActionBar>
        <TermBadge t={state.deployed ? STATE_TERMS.deployed : STATE_TERMS.notDeployed} />
        {state.pending && state.saved && !d.dirty && <TermBadge t={STATE_TERMS.pending} />}
        {!writable && <TermBadge t={STATE_TERMS.readOnly} />}
        {d.dirty && <TermBadge t={STATE_TERMS.unsaved} />}
        {writable && d.dirty && (
          <Button variant="ghost" size="sm" onClick={discard} disabled={d.save.isPending}>
            <Undo2 className="size-3.5" /> Discard
          </Button>
        )}
        {writable && (
          <Button
            variant="outline"
            size="sm"
            disabled={!unsaved}
            loading={d.save.isPending && !toReview}
            onClick={() => d.save.mutate(work, { onSuccess: () => toast.success("Draft saved. Review & deploy to make it live.") })}
          >
            <Save className="size-3.5" /> Save draft
          </Button>
        )}
        <Button variant="primary" size="sm" disabled={step === "review" || step === "deploy"} loading={toReview} onClick={() => void review()}>
          <Play className="size-3.5" /> Review & deploy
        </Button>
      </PageActionBar>
      <Confirm
        open={d.blocker.status === "blocked"}
        onOpenChange={(v) => !v && d.blocker.reset?.()}
        title="Leave without saving?"
        confirmLabel="Discard changes"
        danger
        onConfirm={() => d.blocker.proceed?.()}
      >
        Your DNS setup changes are not saved and will be lost.
      </Confirm>
    </Page>
  );
}
