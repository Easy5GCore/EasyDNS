// The DNS server page: the server-wide half of the DNS plan (listeners,
// recursion and forwarders, ACLs and transfers, TSIG keys, views, logging
// and every other BIND option). Edits go to the working copy; Save draft
// and Review & deploy in the bottom bar (DnsActionBar).
import type { ReactNode } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { Eye, KeyRound, Network, Radio, ScrollText, ServerCog, Shield, SlidersHorizontal } from "lucide-react";
import { Page } from "@/components/layout/AppShell";
import { Callout, ErrorBox, PageHeader, Segmented, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { SystemTabStack } from "@/components/system/SystemTabStack";
import { useDnsDraft } from "@/components/dns/useDnsDraft";
import { DnsActionBar, DraftProblems, SaveError } from "@/components/dns/DnsActionBar";
import { TabLabel } from "@/components/dns/parts";
import { ListenersTab } from "@/components/dns/server/ListenersTab";
import { RecursionTab } from "@/components/dns/server/RecursionTab";
import { AccessTab } from "@/components/dns/server/AccessTab";
import { TsigTab } from "@/components/dns/server/TsigTab";
import { ViewsTab } from "@/components/dns/server/ViewsTab";
import { LoggingTab } from "@/components/dns/server/LoggingTab";
import { OptionsTab } from "@/components/dns/server/OptionsTab";
import type { TabProps } from "@/components/dns/server/common";
import type { ServerTab } from "@/lib/routesearch";

const TABS: { value: ServerTab; icon: ReactNode; text: string }[] = [
  { value: "listeners", icon: <Radio />, text: "Listeners" },
  { value: "recursion", icon: <Network />, text: "Recursion & forwarders" },
  { value: "access", icon: <Shield />, text: "Access (ACLs)" },
  { value: "tsig", icon: <KeyRound />, text: "TSIG keys" },
  { value: "views", icon: <Eye />, text: "Views" },
  { value: "logging", icon: <ScrollText />, text: "Logging" },
  { value: "options", icon: <SlidersHorizontal />, text: "All options" },
];

export function ServerPage() {
  const d = useDnsDraft();
  const search = useSearch({ strict: false }) as { tab?: ServerTab };
  const navigate = useNavigate();
  const tab: ServerTab = search.tab ?? "listeners";
  // Switching tabs keeps this page's edits: no unsaved-changes question.
  const setTab = (t: ServerTab) =>
    void navigate({ to: "/server", search: t === "listeners" ? {} : { tab: t }, replace: true, ignoreBlocker: true });

  const header = (
    <PageHeader
      icon={<ServerCog className="size-4.5" />}
      title="DNS server"
      description="The server-wide BIND settings: where it listens, whether it resolves for clients, who may query and transfer, TSIG keys, views, logging and every other BIND option. Changes go to the DNS draft; nothing is live until you deploy."
      actions={<HistoryButton kind="dns" />}
    />
  );
  if (!d.access.read) {
    return (
      <Page>
        {header}
        <Callout tone="warn" title="No access">
          The DNS server settings need the dns.read permission.
        </Callout>
      </Page>
    );
  }
  if (!d.work || !d.state) {
    return (
      <Page>
        {header}
        <ErrorBox error={d.st.error} />
        {!d.st.error && <Spinner />}
      </Page>
    );
  }

  const problems = d.state.problems ?? [];
  const mine = problems.filter((p) => p.field.startsWith("server") || p.field.startsWith("views"));
  const props: TabProps = { plan: d.work, set: d.set, ro: !d.writable, problems };

  return (
    <Page>
      {header}
      <SaveError d={d} className="mb-4" />
      <DraftProblems plan={d.work} problems={mine} dirty={d.dirty} className="mb-4" />
      <div className="mb-4 flex justify-center">
        <Segmented<ServerTab>
          value={tab}
          onChange={setTab}
          options={TABS.map((t) => ({ value: t.value, label: <TabLabel icon={t.icon} text={t.text} /> }))}
        />
      </div>
      <SystemTabStack>
        {tab === "listeners" && <ListenersTab {...props} />}
        {tab === "recursion" && <RecursionTab {...props} />}
        {tab === "access" && <AccessTab {...props} />}
        {tab === "tsig" && <TsigTab d={d} problems={problems} />}
        {tab === "views" && <ViewsTab {...props} />}
        {tab === "logging" && <LoggingTab {...props} />}
        {tab === "options" && <OptionsTab {...props} />}
      </SystemTabStack>
      <DnsActionBar d={d} what="DNS server" />
    </Page>
  );
}
