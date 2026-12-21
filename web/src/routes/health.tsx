// Health: the live state of the host and of every service EasyDNS manages,
// in the grammar of EasyIMS's and EasyOpen5GS's Health pages: a KPI row, the
// host (with time sync, from chrony), the problems, then one card per service
// group.
import { useEffect, useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import { HeartPulse, RefreshCw, RotateCw, Server, TriangleAlert } from "lucide-react";
import type { ServiceInfo } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { lastStarted, problems } from "@/lib/health";
import { groupServices, serviceCounts, unitTitle } from "@/lib/servicegroups";
import { lastSpan, maxColumns, tileColumns } from "@/lib/tiles";
import { fmtRelative } from "@/lib/utils";
import { Page } from "@/components/layout/AppShell";
import { Badge, Button, Card, CardHeader, Dot, Empty, ErrorBox, PageHeader } from "@/components/ui";
import { HostCard, useHostTime, useSystem } from "@/components/overview/HostCard";
import { KpiCard, N, drill } from "@/components/overview/parts";
import { serviceLabel, serviceTone, useServices } from "@/routes/services";
import { useDnsStatus } from "@/components/dns/useDnsDraft";
import { DnsServerCard } from "@/components/dns/review/DnsServerCard";

/** TileGrid lays cards out in equal-width columns and equal-height rows with
 * one gap, choosing the column count so rows are full and letting a short last
 * row stretch to the edge, so the cards tile with no holes. */
function TileGrid({ children }: { children: React.ReactNode[] }) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const count = children.length;
  const cols = tileColumns(count, maxColumns(width, 330, 16));
  const span = lastSpan(count, cols);
  return (
    <div ref={ref} className="grid items-stretch gap-4" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
      {children.map((c, i) => (
        <div key={i} className="flex min-w-0 flex-col *:flex-1" style={i === count - 1 && span > 1 ? { gridColumn: `span ${span}` } : undefined}>
          {c}
        </div>
      ))}
    </div>
  );
}

/** GroupCard is one service group: each unit with its state, since when and
 * its automatic restarts. Actions are on the Services page. */
function GroupCard({ title, description, units }: { title: string; description: string; units: ServiceInfo[] }) {
  const running = units.filter((u) => u.active_state === "active").length;
  return (
    <Card>
      <CardHeader
        title={
          <span>
            {title} <span className="font-normal text-fg-subtle">· {running}/{units.length} running</span>
          </span>
        }
        description={description}
      />
      <ul className="divide-y divide-line/70">
        {units.map((u) => (
          <li key={u.name} id={`unit-${u.name}`} className="flex items-center gap-2.5 px-4 py-2 text-[13px]">
            <Dot tone={serviceTone(u)} pulse={u.active_state === "activating"} />
            <span className="min-w-0 flex-1">
              <span className="block truncate">{unitTitle(u)}</span>
              <span className="mono block truncate text-[11.5px] text-fg-subtle">{u.name}</span>
            </span>
            {u.n_restarts > 0 && (
              <span className="inline-flex items-center gap-1 text-[12px] text-warn" title="Automatic restarts by systemd">
                <RotateCw className="size-3" />
                {u.n_restarts}
              </span>
            )}
            <span className="text-right text-[12px] text-fg-muted">
              <Badge tone={serviceTone(u)}>{serviceLabel(u)}</Badge>
              {u.active_state === "active" && u.active_since && (
                <span className="block pt-0.5 text-[11.5px] text-fg-subtle">{fmtRelative(u.active_since)}</span>
              )}
            </span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

export function HealthPage() {
  const can = useCan();
  const svc = useServices();
  const sys = useSystem();
  const time = useHostTime();
  const units = svc.data ?? [];
  const c = svc.data ? serviceCounts(units) : undefined;
  const list = problems({
    units: svc.data,
    system: sys.data ? { db_ok: sys.data.db_ok, agent_error: sys.data.agent_error } : undefined,
    time: time.data?.state,
  });
  const youngest = lastStarted(units);
  const mostRestarts = [...units].sort((a, b) => b.n_restarts - a.n_restarts)[0];
  const groups = groupServices(units);
  const known = !!svc.data;
  const dnsRead = can("dns.read");
  const dns = useDnsStatus(10_000, dnsRead);

  return (
    <Page>
      <PageHeader
        icon={<HeartPulse className="size-4.5" />}
        title="Health"
        description="Live state of this host and of every service EasyDNS manages: systemd, the clock, the database and the root agent, read every 10 seconds."
        actions={
          <Button
            onClick={() => {
              void svc.refetch();
              void sys.refetch();
              void time.refetch();
              if (dnsRead) void dns.refetch();
            }}
            loading={svc.isFetching || sys.isFetching}
          >
            <RefreshCw className="size-3.5" /> Refresh
          </Button>
        }
      />
      <ErrorBox error={svc.error ?? sys.error} className="mb-4" />
      <div className="mb-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard
          label="Services running"
          icon={<Server />}
          tone={!c ? "neutral" : c.running === c.expected ? "ok" : c.failed.length ? "err" : "warn"}
          value={
            c ? (
              <span>
                {c.running}
                <span className="text-fg-subtle">/{c.expected}</span>
              </span>
            ) : (
              "—"
            )
          }
          sub={!c ? "" : c.running === c.expected ? "every expected unit runs" : "see the problems below"}
          tip="Units EasyDNS manages that run, out of those that should: units not started at boot (BIND before the first DNS deployment) and on-demand units are not counted."
        />
        <KpiCard
          label="Problems"
          icon={<TriangleAlert />}
          tone={list.some((p) => p.tone === "err") ? "err" : list.length ? "warn" : known ? "ok" : "neutral"}
          value={known ? list.length : "—"}
          sub={
            list.length ? (
              <span className={list[0].tone === "err" ? "text-err" : "text-warn"}>
                {list[0].where}: {list[0].text}
              </span>
            ) : known ? (
              "no problems found"
            ) : (
              ""
            )
          }
          tip="Units failed, not installed or stopped though they start at boot; the database or the root agent not answering; the clock not synchronised."
        />
        <KpiCard
          label="Automatic restarts"
          icon={<RotateCw />}
          tone={c && c.restarts > 0 ? "warn" : known ? "ok" : "neutral"}
          value={c ? c.restarts : "—"}
          sub={
            mostRestarts && mostRestarts.n_restarts > 0 ? (
              <>
                most: {unitTitle(mostRestarts)} <N tone="warn">{mostRestarts.n_restarts}</N>
              </>
            ) : known ? (
              "none"
            ) : (
              ""
            )
          }
          tip="How many times systemd restarted the units by itself after they exited, counted since each unit was last started by hand or at boot: a growing number is a unit that keeps crashing."
        />
        <KpiCard
          label="Last start"
          icon={<RefreshCw />}
          value={youngest ? fmtRelative(youngest.active_since) : "—"}
          sub={youngest ? `${unitTitle(youngest)} started` : known ? "no unit running" : ""}
          tip="The unit that started most recently and when: a unit restarting by itself shows up here."
        />
      </div>
      <HostCard />
      {dnsRead && <DnsServerCard status={dns.data} error={dns.error} />}
      {list.length > 0 && (
        <Card className="mb-4">
          <CardHeader title="Problems" />
          <ul className="divide-y divide-line/70">
            {list.map((p) => (
              <li key={p.where + p.text} className="flex items-center gap-2.5 px-4 py-2 text-[13px]">
                <Dot tone={p.tone} />
                {p.unit ? (
                  <a href={`#unit-${p.unit}`} className="font-medium hover:text-accent">
                    {p.where}
                  </a>
                ) : p.where === "Time" ? (
                  <Link to="/config/$component" params={{ component: "chrony" }} className="font-medium hover:text-accent">
                    {p.where}
                  </Link>
                ) : (
                  <span className="font-medium">{p.where}</span>
                )}
                <span className="min-w-0 flex-1 text-fg-muted">{p.text}</span>
                {p.unit && can("logs.read") && (
                  <Link to="/logs" search={{ unit: p.unit }} className={drill}>
                    Logs
                  </Link>
                )}
              </li>
            ))}
          </ul>
        </Card>
      )}
      {svc.data && (
        <>
          <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1">
            <h2 className="label-caps">Services</h2>
            {groups.map(({ group: g, units: us }) => {
              const ok = us.filter((u) => u.active_state === "active").length;
              return (
                <span key={g.key} className="inline-flex items-center gap-1.5 text-[12px] text-fg-muted">
                  <Dot tone={us.some((u) => u.active_state === "failed") ? "err" : ok === us.length ? "ok" : "neutral"} />
                  {g.title} {ok}/{us.length}
                </span>
              );
            })}
            <span className="flex-1" />
            <Link to="/services" className={drill}>
              Start, stop and restart on Services
            </Link>
          </div>
          {groups.length === 0 ? (
            <Card>
              <Empty title="No service to show" />
            </Card>
          ) : (
            <TileGrid>
              {groups.map(({ group: g, units: us }) => (
                <GroupCard key={g.key} title={g.title} description={g.description} units={us} />
              ))}
            </TileGrid>
          )}
        </>
      )}
    </Page>
  );
}
