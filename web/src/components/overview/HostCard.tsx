// The host card of the Overview and Health pages: load, memory, disk, uptime
// (GET /system) and time synchronisation (GET /system/time, from chrony).
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Clock, Gauge } from "lucide-react";
import { api, unwrap } from "@/lib/api";
import { useCan } from "@/lib/auth";
import { fmtBytes, fmtDuration } from "@/lib/utils";
import { Cell, Meter, N, Split, SplitCard, drill } from "@/components/overview/parts";

/** fmtOffset is chrony's clock offset in the largest unit under 1000. */
function fmtOffset(s?: number) {
  if (s === undefined) return "—";
  const a = Math.abs(s);
  const sign = s >= 0 ? "+" : "−";
  if (a < 1e-3) return `${sign}${(a * 1e6).toFixed(0)} µs`;
  if (a < 1) return `${sign}${(a * 1e3).toFixed(2)} ms`;
  return `${sign}${a.toFixed(3)} s`;
}

/** useHostTime reads the host's clock state (needs system.read). */
export function useHostTime() {
  const can = useCan();
  return useQuery({
    queryKey: ["host-time"],
    queryFn: () => unwrap(api.GET("/system/time")),
    enabled: can("system.read"),
    refetchInterval: 15_000,
  });
}

/** useSystem reads GET /system (needs system.read). */
export function useSystem(refetchInterval = 10_000) {
  const can = useCan();
  return useQuery({
    queryKey: ["system"],
    queryFn: () => unwrap(api.GET("/system")),
    enabled: can("system.read"),
    refetchInterval,
  });
}

export function HostCard() {
  const can = useCan();
  const sys = useSystem();
  const time = useHostTime();
  if (!can("system.read")) return null;
  const h = sys.data?.host;
  const memUsed = h ? h.mem_total - h.mem_available : 0;
  const disk = h?.disks?.[0];
  const st = time.data?.state;
  const tr = st?.tracking;
  return (
    <SplitCard
      className="mb-4"
      icon={<Gauge />}
      title="Host"
      link={
        <Link to="/system" className={drill}>
          System
        </Link>
      }
    >
      <Split className="grid-cols-2 xl:grid-cols-5 max-xl:[&>a:last-child>*]:col-span-2">
        <Cell
          label="Load"
          value={h ? h.load1.toFixed(2) : "—"}
          muted={!h}
          sub={
            h ? (
              <>
                <N>{h.cpus}</N> CPUs · {h.load5.toFixed(2)} / {h.load15.toFixed(2)}
              </>
            ) : undefined
          }
          tip="The host's load average over 1 minute (big number), then 5 and 15 minutes, and its CPU count: a load near the CPU count is a fully busy host."
        />
        <Cell
          label="Memory"
          value={h ? fmtBytes(memUsed) : "—"}
          muted={!h}
          sub={h ? <div className="mt-1.5"><Meter value={memUsed} max={h.mem_total} /></div> : undefined}
          tip={h ? `Memory in use (total less what the kernel reports as available), of ${fmtBytes(h.mem_total)}.` : "Memory in use."}
        />
        <Cell
          label="Disk"
          value={disk ? fmtBytes(disk.total - disk.free) : "—"}
          muted={!disk}
          sub={disk ? <div className="mt-1.5"><Meter value={disk.total - disk.free} max={disk.total} /></div> : "not reported"}
          tip={
            disk
              ? `Used on ${disk.mount}, of ${fmtBytes(disk.total)}: the database, the logs, the zones and Prometheus's data live here unless they have their own file system.`
              : "The host doesn't report disk use."
          }
        />
        <Cell
          label="Uptime"
          value={h ? fmtDuration(h.uptime_seconds) : "—"}
          muted={!h}
          sub={h?.kernel}
          tip="How long the host has been up since its last boot, and its kernel."
        />
        <Link to="/config/$component" params={{ component: "chrony" }} className="contents">
          <Cell
            label="Time sync"
            value={st ? (st.synchronized ? "Synchronised" : st.chrony_active ? "Not synced" : "chrony off") : "—"}
            muted={!st}
            tone={st ? (st.synchronized ? "ok" : "warn") : "neutral"}
            icon={<Clock />}
            sub={tr ? `offset ${fmtOffset(tr.offset)} · stratum ${tr.stratum}` : "from chrony"}
            tip="Whether chrony keeps the clock synchronised, its offset and stratum. DNSSEC signatures, TSIG-signed transfers and the logs need the right time. Select to open Chrony, where the time is set."
          />
        </Link>
      </Split>
    </SplitCard>
  );
}
