/**
 * The provisioned Grafana dashboards (scripts/gen-dashboards.py), by what they
 * show. Link to one with the in-app page (dashboardPage) or Grafana itself
 * (dashboardURL); the Go side has the same UIDs in
 * internal/observability/observability.go.
 */
import { withBase } from "./base.ts";
export const dashboards = {
  routing: "edns-routing",
  dns: "edns-dns",
  host: "edns-host",
} as const;

export type DashboardKey = keyof typeof dashboards;

/** Grafana's own page for a dashboard, behind the app's session. */
export function dashboardURL(key: DashboardKey) {
  return withBase(`/grafana/d/${dashboards[key]}`);
}

/** The app's Dashboards page with a dashboard chosen, as a router location. */
export function dashboardPage(key: DashboardKey) {
  return { to: "/dashboards", search: { board: dashboards[key] } } as const;
}
