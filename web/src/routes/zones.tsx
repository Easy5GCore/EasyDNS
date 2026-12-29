// Zones (/zones) and one zone (/zones/$zone with Records, Settings,
// DNSSEC and History). Both edit a working copy of the DNS draft (GET/PUT
// /dns/plan): Save draft stores it, Review & deploy makes it live.
import { Link, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { ArrowLeft, Globe } from "lucide-react";
import { Page } from "@/components/layout/AppShell";
import { Card, Empty, ErrorBox, PageHeader, Segmented, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { useMe } from "@/lib/auth";
import { editBlocked } from "@/lib/permissions";
import { problemsAt, zoneIndex, type Zone } from "@/lib/dnsplan";
import { DRAFT_STATE_TERMS, LIVE_STATE_TERMS, draftState, liveState, unsavedZone, zoneFromParam, zoneParam, zoneStatuses } from "@/lib/dnszones";
import type { ZoneTab } from "@/lib/routesearch";
import { useDnsDraft, useDnsStatus, type DnsDraft } from "@/components/dns/useDnsDraft";
import { DnsActionBar, DraftProblems, SaveError } from "@/components/dns/DnsActionBar";
import { Explained } from "@/components/dns/parts";
import { SectionLayout } from "@/components/layout/SectionLayout";
import { EMBED } from "@/lib/base";
import { pickSection, type SectionItem } from "@/lib/sectionnav";
import { ZoneTypeBadge } from "@/components/dns/zones/common";
import { ZoneList } from "@/components/dns/zones/ZoneList";
import { RecordsTab } from "@/components/dns/zones/RecordsTab";
import { SettingsTab } from "@/components/dns/zones/SettingsTab";
import { DnssecTab } from "@/components/dns/zones/DnssecTab";
import { HistoryTab } from "@/components/dns/zones/HistoryTab";

/** A zone's sections: its second navbar (per zone, so not in EasyManager's tree: framed, the page switches them itself). */
const ZONE_SECTIONS: SectionItem<ZoneTab>[] = [
  { id: "records", label: "Records" },
  { id: "settings", label: "Settings" },
  { id: "dnssec", label: "DNSSEC" },
  { id: "history", label: "History" },
];

/** Loading, no permission, or the draft's read error; null when ready. */
function NotReady({ d }: { d: DnsDraft }) {
  const me = useMe();
  if (me.isLoading) return <Spinner />;
  if (!d.access.read) return <ErrorBox error={editBlocked(d.access)} />;
  if (d.st.error) return <ErrorBox error={d.st.error} />;
  return <Spinner />;
}

export function ZonesPage() {
  const d = useDnsDraft();
  const status = useDnsStatus(d.access.read);
  const header = (
    <PageHeader
      icon={<Globe className="size-4.5" />}
      title="Zones"
      description="The zones this server answers for: primaries hold their records here, secondaries, stubs and mirrors copy theirs, forward and static-stub zones send queries on. Changes go to the DNS draft; nothing is live until you deploy."
      actions={<HistoryButton kind="dns" />}
    />
  );
  if (!d.work || !d.state) {
    return (
      <Page>
        {header}
        <NotReady d={d} />
      </Page>
    );
  }
  const problems = (d.state.problems ?? []).filter((p) => p.field.startsWith("zones"));
  return (
    <Page>
      {header}
      <SaveError d={d} className="mb-4" />
      <DraftProblems plan={d.state.plan} problems={problems} dirty={d.dirty} className="mb-4" />
      <ZoneList work={d.work} state={d.state} status={status.data} writable={d.writable} blocked={editBlocked(d.access)} set={d.set} />
      <ErrorBox error={status.error} className="mt-4" />
      <DnsActionBar d={d} what="zone" />
    </Page>
  );
}

export function ZonePage() {
  const params = useParams({ strict: false }) as { zone?: string };
  const search = useSearch({ strict: false }) as { tab?: ZoneTab };
  const navigate = useNavigate();
  const name = zoneFromParam(params.zone);
  const d = useDnsDraft();
  const status = useDnsStatus(d.access.read);
  const tab: ZoneTab = pickSection(ZONE_SECTIONS, search.tab, "records") ?? "records";
  const setTab = (t: ZoneTab) =>
    void navigate({
      to: "/zones/$zone",
      params: { zone: zoneParam(name) },
      search: t === "records" ? {} : { tab: t },
      replace: true,
      // Tabs share the page's working copy: no leave-without-saving question.
      ignoreBlocker: true,
    });
  const title = name === "." ? ". (root)" : name;
  const wrap = (page: React.ReactNode) => (
    <SectionLayout id="zone" title={title} sections={ZONE_SECTIONS} current={tab} onSelect={setTab}>
      {page}
    </SectionLayout>
  );
  const back = (
    <Link to="/zones" className="inline-flex items-center gap-1 text-[12.5px] text-accent hover:underline">
      <ArrowLeft className="size-3.5" /> All zones
    </Link>
  );

  if (!d.work || !d.state) {
    return wrap(
      <Page>
        <PageHeader icon={<Globe className="size-4.5" />} title={title} description={back} actions={<HistoryButton kind="dns" />} />
        <NotReady d={d} />
      </Page>,
    );
  }
  const i = zoneIndex(d.work, name);
  if (i < 0) {
    return wrap(
      <Page>
        <PageHeader icon={<Globe className="size-4.5" />} title={title} description={back} actions={<HistoryButton kind="dns" />} />
        <Card>
          <Empty icon={<Globe className="size-6" />} title={`There is no zone ${title} in the draft`}>
            It may have been deleted or renamed, or not saved yet.{" "}
            <Link to="/zones" className="text-accent hover:underline">
              Back to the zones
            </Link>
            .
          </Empty>
        </Card>
      </Page>,
    );
  }
  const zone = d.work.zones[i];
  const plan = d.work;
  const si = zoneIndex(d.state.plan, name);
  const savedZone = si >= 0 ? d.state.plan.zones[si] : undefined;
  const problems = d.state.problems ?? [];
  const zoneProblems = si >= 0 ? problemsAt(problems, `zones[${si}]`) : [];
  const setZone = (fn: (z: Zone) => void) =>
    d.set((p) => {
      const z = p.zones?.[i];
      if (z) fn(z);
    });
  const applied = d.state.deployed ? d.state.applied : undefined;
  const ds = draftState(name, d.state.plan, applied);
  const live = liveState(zoneStatuses(status.data?.zones, name), !!applied?.zones?.some((z) => z.name === name));

  return wrap(
    <Page>
      <PageHeader
        icon={<Globe className="size-4.5" />}
        title={title}
        description={
          <span className="flex flex-wrap items-center gap-2">
            {back}
            <ZoneTypeBadge type={zone.type} />
            <Explained term={DRAFT_STATE_TERMS[ds]} raw={ds} />
            {unsavedZone(zone, d.state.plan) && <Explained term={DRAFT_STATE_TERMS.unsaved} raw="unsaved" tone="warn" />}
            {status.data && <Explained term={LIVE_STATE_TERMS[live]} raw={live} tone={live === "loaded" || live === "nofile" ? "ok" : live === "undeployed" ? "neutral" : "warn"} />}
          </span>
        }
        actions={<HistoryButton kind="dns" />}
      />
      <SaveError d={d} className="mb-4" />
      <DraftProblems plan={d.state.plan} problems={zoneProblems} dirty={d.dirty} className="mb-4" />
      {EMBED && (
        // A zone's sections are not in EasyManager's tree (one entry per zone would not fit it): framed, the page keeps its own switch.
        <div className="mb-4 flex justify-center">
          <Segmented<ZoneTab> value={tab} onChange={setTab} options={ZONE_SECTIONS.map((s) => ({ value: s.id, label: s.label }))} />
        </div>
      )}
      {tab === "records" && (
        <RecordsTab
          zone={zone}
          plan={plan}
          savedZone={savedZone}
          si={si}
          problems={problems}
          writable={d.writable}
          setZone={setZone}
          goSettings={() => setTab("settings")}
        />
      )}
      {tab === "settings" && <SettingsTab key={i} zone={zone} plan={plan} si={si} problems={problems} writable={d.writable} setZone={setZone} />}
      {tab === "dnssec" && <DnssecTab zone={zone} plan={plan} si={si} problems={problems} writable={d.writable} setZone={setZone} />}
      {tab === "history" && <HistoryTab zone={name} />}
      <DnsActionBar d={d} what="zone" />
    </Page>,
  );
}
