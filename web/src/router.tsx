import { lazy, Suspense } from "react";
import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  redirect,
} from "@tanstack/react-router";
import type { QueryClient } from "@tanstack/react-query";
import { AppShell } from "@/components/layout/AppShell";
import { Spinner } from "@/components/ui";
import { fetchMe, meKey } from "@/lib/auth";
import { api } from "@/lib/api";
import { LoginPage } from "@/routes/login";
import { SetupPage } from "@/routes/setup";
import { SecuritySetupPage } from "@/routes/security-setup";
import { validateNetworkSearch } from "@/lib/networktabs";
import { validateHASearch } from "@/lib/hapage";
import {
  validateDashboardsSearch,
  validateDeploymentsSearch,
  validateDnssecSearch,
  validateIntegrationsSearch,
  validateLogsSearch,
  validateLookupSearch,
  validateServerSearch,
  validateSystemSearch,
  validateTelecomSearch,
  validateUsersSearch,
  validateZoneSearch,
} from "@/lib/routesearch";
import { RestorePage } from "@/components/backup/RestoreProgress";
import { BASE, EMBED } from "@/lib/base";
import { post } from "@/lib/embedbridge";
import { EmbedSignInPage } from "@/routes/embed-signin";

// Every signed-in page loads on demand (the app shell's Suspense shows a
// spinner meanwhile): several pull in Monaco or other large modules, and the
// first page load should fetch only the shell and the page it opens. Search
// validators come from lib/routesearch so the router needn't load a page to
// check its URL.
const page = <M,>(load: () => Promise<M>, pick: (m: M) => React.ComponentType) =>
  lazy(() => load().then((m) => ({ default: pick(m) })));
const OverviewPage = page(() => import("@/routes/overview"), (m) => m.OverviewPage);
const HealthPage = page(() => import("@/routes/health"), (m) => m.HealthPage);
const ServicesPage = page(() => import("@/routes/services"), (m) => m.ServicesPage);
const LogsPage = page(() => import("@/routes/logs"), (m) => m.LogsPage);
const ConfigIndexPage = page(() => import("@/routes/config-index"), (m) => m.ConfigIndexPage);
const JobsPage = page(() => import("@/routes/jobs"), (m) => m.JobsPage);
const JobPage = page(() => import("@/routes/jobs"), (m) => m.JobPage);
const AuditPage = page(() => import("@/routes/audit"), (m) => m.AuditPage);
const UsersPage = page(() => import("@/routes/users"), (m) => m.UsersPage);
const ServiceAccountsPage = page(() => import("@/routes/service-accounts"), (m) => m.ServiceAccountsPage);
const ProfilePage = page(() => import("@/routes/profile"), (m) => m.ProfilePage);
const SecretsPage = page(() => import("@/routes/secrets"), (m) => m.SecretsPage);
const NetworkPage = page(() => import("@/routes/network"), (m) => m.NetworkPage);
const SystemPage = page(() => import("@/routes/system"), (m) => m.SystemPage);
const HAPage = page(() => import("@/routes/ha"), (m) => m.HAPage);
const DashboardsPage = page(() => import("@/routes/dashboards"), (m) => m.DashboardsPage);
const ZonesPage = page(() => import("@/routes/zones"), (m) => m.ZonesPage);
const ZonePage = page(() => import("@/routes/zones"), (m) => m.ZonePage);
const ServerPage = page(() => import("@/routes/server"), (m) => m.ServerPage);
const DnssecPage = page(() => import("@/routes/dnssec"), (m) => m.DnssecPage);
const DeploymentsPage = page(() => import("@/routes/deployments"), (m) => m.DeploymentsPage);
const LookupPage = page(() => import("@/routes/lookup"), (m) => m.LookupPage);
const DnsSetupPage = page(() => import("@/routes/dns-setup"), (m) => m.DnsSetupPage);
const TelecomPage = page(() => import("@/routes/telecom"), (m) => m.TelecomPage);
const IntegrationsPage = page(() => import("@/routes/integrations"), (m) => m.IntegrationsPage);

// The component workspace pulls in Monaco; load it on demand.
const ComponentPage = lazy(() =>
  import("@/routes/component").then((m) => ({ default: m.ComponentPage })),
);

// The built-in documentation carries its pages and diagrams; load on demand.
const DocsPage = lazy(() =>
  import("@/routes/docs").then((m) => ({ default: m.DocsPage })),
);

// The API reference reads the live OpenAPI document and bundles the
// try-it console's JSON editor; load on demand.
const ApiDocsPage = lazy(() =>
  import("@/routes/api-docs").then((m) => ({ default: m.ApiDocsPage })),
);
const ApiOperationPage = lazy(() =>
  import("@/routes/api-docs").then((m) => ({ default: m.ApiOperationPage })),
);

export function makeRouter(qc: QueryClient) {
  const root = createRootRoute({ component: () => <Outlet /> });

  const login = createRoute({
    getParentRoute: () => root,
    path: "/login",
    component: LoginPage,
    validateSearch: (s: Record<string, unknown>): { next?: string } =>
      typeof s.next === "string" ? { next: s.next } : {},
  });
  const setup = createRoute({
    getParentRoute: () => root,
    path: "/setup",
    component: SetupPage,
  });
  // Embedded in EasyManager and not signed in: waits for the console.
  const embedSignIn = createRoute({
    getParentRoute: () => root,
    path: "/embed-signin",
    component: EmbedSignInPage,
  });
  // A full restore's progress: no sign-in (the restore ends every session).
  const restore = createRoute({
    getParentRoute: () => root,
    path: "/restore",
    component: RestorePage,
  });
  const securitySetup = createRoute({
    getParentRoute: () => root,
    path: "/security-setup",
    component: SecuritySetupPage,
    beforeLoad: async () => {
      const me = await qc.fetchQuery({
        queryKey: meKey,
        queryFn: fetchMe,
        staleTime: 0,
      });
      if (!me) throw redirect({ to: "/login" });
      if (!me.mfa_setup_required) throw redirect({ to: "/" });
    },
  });

  const app = createRoute({
    getParentRoute: () => root,
    id: "app",
    beforeLoad: async ({ location }) => {
      const me = await qc.fetchQuery({
        queryKey: meKey,
        queryFn: fetchMe,
        staleTime: 60_000,
      });
      if (!me) {
        // Inside EasyManager's console there is no sign-in page: the console
        // signs the person in (owner SSO) and reloads the page.
        if (EMBED) {
          post({ type: "auth" });
          throw redirect({ to: "/embed-signin" });
        }
        const { data } = await api.GET("/setup/status");
        if (data?.needs_setup) throw redirect({ to: "/setup" });
        throw redirect({
          href: `/login?next=${encodeURIComponent(location.href)}`,
        });
      }
      if (me.mfa_setup_required) throw redirect({ to: "/security-setup" });
      return { me };
    },
    component: () => (
      <AppShell>
        <Suspense
          fallback={
            <div className="grid h-64 place-items-center">
              <Spinner />
            </div>
          }
        >
          <Outlet />
        </Suspense>
      </AppShell>
    ),
  });

  const route = <P extends string>(path: P, component: () => React.ReactNode) =>
    createRoute({ getParentRoute: () => app, path, component });

  const tree = root.addChildren([
    login,
    setup,
    restore,
    embedSignIn,
    securitySetup,
    app.addChildren([
      route("/", () => <OverviewPage />),
      route("/health", () => <HealthPage />),
      route("/services", () => <ServicesPage />),
      createRoute({
        getParentRoute: () => app,
        path: "/lookup",
        component: () => <LookupPage />,
        validateSearch: validateLookupSearch,
      }),
      route("/zones", () => <ZonesPage />),
      createRoute({
        getParentRoute: () => app,
        path: "/zones/$zone",
        component: () => <ZonePage />,
        validateSearch: validateZoneSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/telecom",
        component: () => <TelecomPage />,
        validateSearch: validateTelecomSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/integrations",
        component: () => <IntegrationsPage />,
        validateSearch: validateIntegrationsSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/server",
        component: () => <ServerPage />,
        validateSearch: validateServerSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/dnssec",
        component: () => <DnssecPage />,
        validateSearch: validateDnssecSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/deployments",
        component: () => <DeploymentsPage />,
        validateSearch: validateDeploymentsSearch,
      }),
      route("/dns-setup", () => <DnsSetupPage />),
      createRoute({
        getParentRoute: () => app,
        path: "/logs",
        component: () => <LogsPage />,
        validateSearch: validateLogsSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/network",
        component: () => <NetworkPage />,
        validateSearch: validateNetworkSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/system",
        component: () => <SystemPage />,
        validateSearch: validateSystemSearch,
      }),
      createRoute({
        getParentRoute: () => app,
        path: "/ha",
        component: () => <HAPage />,
        validateSearch: validateHASearch,
      }),
      route("/config", () => <ConfigIndexPage />),
      route("/config/$component", () => <ComponentPage />),
      createRoute({
        getParentRoute: () => app,
        path: "/dashboards",
        component: () => <DashboardsPage />,
        validateSearch: validateDashboardsSearch,
      }),
      route("/jobs", () => <JobsPage />),
      route("/jobs/$id", () => <JobPage />),
      route("/audit", () => <AuditPage />),
      createRoute({
        getParentRoute: () => app,
        path: "/users",
        component: () => <UsersPage />,
        validateSearch: validateUsersSearch,
      }),
      route("/service-accounts", () => <ServiceAccountsPage />),
      route("/profile", () => <ProfilePage />),
      route("/secrets", () => <SecretsPage />),
      route("/docs", () => <DocsPage />),
      route("/docs/$section/$slug", () => <DocsPage />),
      // Static "api" segment: ranks above /docs/$section/$slug.
      route("/docs/api", () => <ApiDocsPage />),
      route("/docs/api/$operationId", () => <ApiOperationPage />),
    ]),
  ]);

  return createRouter({
    routeTree: tree,
    // Served under a proxy's prefix (X-Forwarded-Prefix): every route and
    // link is relative to it.
    basepath: BASE || undefined,
    defaultPreload: "intent",
    context: {},
  });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof makeRouter>;
  }
}
