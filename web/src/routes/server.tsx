// The DNS server page: the server-wide half of the DNS plan (listeners,
// recursion and forwarders, ACLs and transfers, TSIG keys, views, logging
// and every other BIND option). Edits go to the working copy; Save draft
// and Review & deploy in the bottom bar (DnsActionBar).
import { useNavigate, useSearch } from "@tanstack/react-router";
import { ServerCog } from "lucide-react";
import { Page } from "@/components/layout/AppShell";
import { Callout, ErrorBox, PageHeader, Spinner } from "@/components/ui";
import { HistoryButton } from "@/components/history/SettingsHistory";
import { SystemTabStack } from "@/components/system/SystemTabStack";
import { useDnsDraft } from "@/components/dns/useDnsDraft";
import { DnsActionBar, DraftProblems, SaveError } from "@/components/dns/DnsActionBar";
import { SectionLayout } from "@/components/layout/SectionLayout";
import { pickSection } from "@/lib/sectionnav";
import { withSections } from "@/lib/pagesections";
import { ListenersTab } from "@/components/dns/server/ListenersTab";
import { RecursionTab } from "@/components/dns/server/RecursionTab";
import { AccessTab } from "@/components/dns/server/AccessTab";
import { TsigTab } from "@/components/dns/server/TsigTab";
import { ViewsTab } from "@/components/dns/server/ViewsTab";
import { LoggingTab } from "@/components/dns/server/LoggingTab";
import { OptionsTab } from "@/components/dns/server/OptionsTab";
import type { TabProps } from "@/components/dns/server/common";
import type { ServerTab } from "@/lib/routesearch";

export function ServerPage() {
  const d = useDnsDraft();
  const search = useSearch({ strict: false }) as { tab?: ServerTab };
  const navigate = useNavigate();
  const sections = withSections<ServerTab>("/server");
  const tab: ServerTab = pickSection(sections, search.tab, "listeners") ?? "listeners";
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
      <SectionLayout id="server" title="DNS server" sections={sections} current={tab} onSelect={setTab}>
        <Page>
          {header}
          <Callout tone="warn" title="No access">
            The DNS server settings need the dns.read permission.
          </Callout>
        </Page>
      </SectionLayout>
    );
  }
  if (!d.work || !d.state) {
    return (
      <SectionLayout id="server" title="DNS server" sections={sections} current={tab} onSelect={setTab}>
        <Page>
          {header}
          <ErrorBox error={d.st.error} />
          {!d.st.error && <Spinner />}
        </Page>
      </SectionLayout>
    );
  }

  const problems = d.state.problems ?? [];
  const mine = problems.filter((p) => p.field.startsWith("server") || p.field.startsWith("views"));
  const props: TabProps = { plan: d.work, set: d.set, ro: !d.writable, problems };

  return (
    <SectionLayout id="server" title="DNS server" sections={sections} current={tab} onSelect={setTab}>
    <Page>
      {header}
      <SaveError d={d} className="mb-4" />
      <DraftProblems plan={d.work} problems={mine} dirty={d.dirty} className="mb-4" />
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
    </SectionLayout>
  );
}
