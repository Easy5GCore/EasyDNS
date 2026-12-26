import { useEffect, useState, type ReactNode } from "react";
import { useLiveQuery } from "@/lib/live";
import { Link, useRouterState } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import type { LucideIcon } from "lucide-react";
import {
  Activity,
  Globe,
  BookOpen,
  ChevronDown,
  Clock,
  FileCog,
  HeartPulse,
  Gauge,
  LineChart,
  KeyRound,
  ListChecks,
  LogOut,
  Menu as MenuIcon,
  Moon,
  ScrollText,
  Server,
  ShieldCheck,
  Sun,
  UserCircle,
  Layers,
  Network,
  Settings2,
  X,
  UserRound,
  Bot,
  Search,
  ServerCog,
  Rocket,
  LockKeyhole,
  RadioTower,
  Cable,
} from "lucide-react";
import { navSections, type NavDefItem } from "@/lib/nav";
import { EMBED, withBase } from "@/lib/base";
import { api, unwrap } from "@/lib/api";
import { useCan, useLogout, useMe } from "@/lib/auth";
import { useTheme } from "@/lib/theme";
import { socket, type SocketState } from "@/lib/ws";
import { cn } from "@/lib/utils";
import { groupComponents } from "@/lib/componentNav";
import { componentsDef } from "@/lib/nav";
import { Badge, Dot, Tip } from "@/components/ui";
import { ManagedBadge } from "@/components/owner/Managed";

type NavItem = {
  to: string;
  label: string;
  icon: ReactNode;
  perm?: string;
  exact?: boolean;
};

/** The icons the sidebar draws, by the lucide names nav.json gives them.
 * Typed loosely on purpose: nav.test.ts checks every name nav.json uses is
 * a key here. */
const navIcons: Record<string, LucideIcon> = {
  Gauge,
  HeartPulse,
  Search,
  LineChart,
  ScrollText,
  ListChecks,
  Globe,
  RadioTower,
  ServerCog,
  LockKeyhole,
  Rocket,
  Cable,
  Network,
  Server,
  Settings2,
  Layers,
  UserRound,
  Bot,
  KeyRound,
  ShieldCheck,
  FileCog,
  Clock,
};

function iconNode(name: string, size: string): ReactNode {
  const I = navIcons[name] ?? FileCog;
  return <I className={size} />;
}

/** The icon of a component in the sidebar, by its name and subgroup
 * (lib/componentNav; the icons are named in nav.json). */
function componentIcon(sub: string, name: string): ReactNode {
  const d = componentsDef;
  const member = (d.memberIcons as Record<string, string>)[name];
  const group = d.groups.find((g) => g.key === sub)?.icon ?? d.otherGroup.icon;
  return iconNode(member ?? group, "size-3.5");
}

/**
 * Logo mark plus wordmark, as in EasyRMM. The sidebar is dark in both themes, so it passes `onDark`; elsewhere the
 * wordmark switches to its light-background variant in the light theme.
 */
export function Logo({
  className,
  onDark = false,
  large = false,
}: {
  className?: string;
  onDark?: boolean;
  large?: boolean;
}) {
  const mark = large ? "size-12" : "size-8";
  const word = cn("w-auto", large ? "h-10" : "h-7");
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <img src={withBase("/logo.svg")} alt="" className={cn("shrink-0", mark)} />
      {onDark ? (
        <img src={withBase("/wordmark.svg")} alt="EasyDNS" className={word} />
      ) : (
        <>
          <img
            src={withBase("/wordmark.svg")}
            alt="EasyDNS"
            className={cn("hidden dark:block", word)}
          />
          <img
            src={withBase("/wordmark-light.svg")}
            alt="EasyDNS"
            className={cn("dark:hidden", word)}
          />
        </>
      )}
    </span>
  );
}

export function ThemeToggle({ className }: { className?: string }) {
  const [theme, toggle] = useTheme();
  return (
    <button
      type="button"
      onClick={toggle}
      aria-label={
        theme === "dark" ? "Switch to light theme" : "Switch to dark theme"
      }
      title={theme === "dark" ? "Light theme" : "Dark theme"}
      className={cn(
        "inline-flex size-8 items-center justify-center rounded-md text-fg-muted hover:bg-surface-3 hover:text-fg",
        className,
      )}
    >
      {theme === "dark" ? (
        <Sun className="size-4" aria-hidden />
      ) : (
        <Moon className="size-4" aria-hidden />
      )}
    </button>
  );
}

const navItemClasses = (active: boolean) =>
  cn(
    "flex items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors",
    active
      ? "bg-sidebar-active font-medium text-white"
      : "hover:bg-sidebar-active/60 hover:text-white",
  );

const isActive = (item: NavItem, path: string) =>
  item.exact
    ? path === item.to
    : path === item.to || path.startsWith(item.to + "/");

/** The sidebar's pages, from nav.json (the same list GET /api/v1/ui/nav
 * serves). */
const toNavItem = (i: NavDefItem): NavItem => ({
  to: i.path,
  label: i.label,
  icon: iconNode(i.icon, "size-4"),
  perm: i.permission,
  exact: i.exact,
});
const navItems: { key: string; title: string; items: NavItem[] }[] = navSections.map((s) => ({
  key: s.id,
  title: s.title,
  items: s.items.map(toNavItem),
}));

const collapsedKey = "easydns.nav.collapsed";

/** Which sidebar sections are folded, remembered in this browser. */
function useCollapsedSections() {
  const [collapsed, setCollapsed] = useState<Set<string>>(() => {
    try {
      const v: unknown = JSON.parse(localStorage.getItem(collapsedKey) ?? "[]");
      return new Set(Array.isArray(v) ? v.map(String) : []);
    } catch {
      return new Set();
    }
  });
  const toggle = (key: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      try {
        localStorage.setItem(collapsedKey, JSON.stringify([...next]));
      } catch {
        // Private mode: the choice lasts for this page only.
      }
      return next;
    });
  return [collapsed, toggle] as const;
}

/** A titled sidebar section that folds; the one holding the current page
 * stays open. */
function NavGroup({
  title,
  open,
  onToggle,
  nested = false,
  children,
}: {
  title: string;
  open: boolean;
  onToggle: () => void;
  /** A section inside another one: closer to its neighbours. */
  nested?: boolean;
  children: ReactNode;
}) {
  return (
    <div className={nested ? "mt-1.5" : "mt-3"}>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="mb-1 flex w-full items-center gap-1 rounded px-3 py-0.5 text-[11px] font-semibold tracking-wide text-sidebar-fg/60 uppercase hover:text-sidebar-fg"
      >
        <span className="flex-1 text-left">{title}</span>
        <ChevronDown
          className={cn("size-3 transition-transform", !open && "-rotate-90")}
          aria-hidden
        />
      </button>
      {open && <div className="space-y-0.5">{children}</div>}
    </div>
  );
}

function NavLink({ item }: { item: NavItem }) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const active = isActive(item, path);
  return (
    <Link to={item.to} className={navItemClasses(active)}>
      <span className="shrink-0">{item.icon}</span>
      <span className="truncate">{item.label}</span>
    </Link>
  );
}

function ComponentNav({
  collapsed,
  onToggle,
  isSubCollapsed,
  onToggleSub,
}: {
  collapsed: boolean;
  onToggle: () => void;
  isSubCollapsed: (key: string) => boolean;
  onToggleSub: (key: string) => void;
}) {
  const can = useCan();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const { data } = useQuery({
    queryKey: ["components"],
    queryFn: () => unwrap(api.GET("/config/components")),
    enabled: can("config.read"),
    staleTime: 15_000,
  });
  if (!can("config.read")) return null;
  const byName = new Map((data ?? []).map((c) => [c.name, c]));
  return (
    <NavGroup
      title="Components"
      open={!collapsed || path.startsWith("/config/")}
      onToggle={onToggle}
    >
      {groupComponents(data ?? []).map((g) => (
        <NavGroup
          key={g.key}
          nested
          title={g.title}
          open={
            !isSubCollapsed(g.key) ||
            g.entries.some((e) => path === `/config/${e.name}` || path.startsWith(`/config/${e.name}/`))
          }
          onToggle={() => onToggleSub(g.key)}
        >
          {g.entries.map((e) => {
            const c = byName.get(e.name)!;
            const to = `/config/${c.name}`;
            const active = path === to || path.startsWith(to + "/");
            return (
              <Link
                key={c.name}
                to="/config/$component"
                params={{ component: c.name }}
                className={cn(
                  "flex items-center gap-2.5 rounded-md px-3 py-1.5 text-sm transition-colors",
                  active
                    ? "bg-sidebar-active font-medium text-white"
                    : "hover:bg-sidebar-active/60 hover:text-white",
                )}
              >
                <span className={active ? "text-white" : "text-sidebar-fg/70"}>
                  {componentIcon(g.key, c.name)}
                </span>
                <span className="flex-1 truncate">{e.title}</span>
                {/* The sidebar is dark in both themes, so its status dots take the dark tones. */}
                {c.has_draft && (
                  <Tip content="Unapplied changes">
                    <span className="dark size-1.5 rounded-full bg-warn" />
                  </Tip>
                )}
                {c.busy && (
                  <span className="dark size-1.5 animate-pulse rounded-full bg-info" />
                )}
              </Link>
            );
          })}
        </NavGroup>
      ))}
    </NavGroup>
  );
}

function SocketStatus() {
  const [state, setState] = useState<SocketState>(socket.state);
  useEffect(() => {
    // The header's own subscription keeps the shared socket open while the
    // app is open (pages subscribe only to their own topics). "jobs" is
    // allowed to anyone who may read jobs; for anyone else the hub answers
    // "forbidden" on that topic and leaves the socket open, so the dot still
    // shows the link.
    const offTopic = socket.subscribe("jobs", () => {});
    const off = socket.onState(setState);
    setState(socket.state);
    return () => {
      off();
      offTopic();
    };
  }, []);
  const view = {
    idle: { tone: "neutral", tip: "Live updates are off: the page is not connected to the appliance" },
    connecting: { tone: "neutral", tip: "Connecting to live updates" },
    up: { tone: "ok", tip: "Live updates connected: job progress, logs and status arrive as they happen" },
    reconnecting: { tone: "warn", tip: "Live updates dropped; reconnecting. Pages still refresh on their own timers" },
  }[state] as { tone: "neutral" | "ok" | "warn"; tip: string };
  return (
    <Tip content={view.tip} side="bottom">
      <span className="flex items-center gap-1.5 text-xs text-fg-muted" data-socket-state={state}>
        <Dot tone={view.tone} pulse={state === "reconnecting"} />
        live
      </span>
    </Tip>
  );
}

/** Opens the built-in documentation (/docs), next to the live indicator. */
function DocsButton({ active }: { active: boolean }) {
  return (
    <Tip content="Documentation" side="bottom">
      <Link
        to="/docs"
        aria-label="Documentation"
        aria-current={active ? "page" : undefined}
        className={cn(
          "inline-flex size-8 items-center justify-center rounded-md hover:bg-surface-3 hover:text-fg",
          active ? "bg-surface-3 text-accent" : "text-fg-muted",
        )}
      >
        <BookOpen className="size-4" aria-hidden />
      </Link>
    </Tip>
  );
}

export function AppShell({ children }: { children: ReactNode }) {
  const { data: me } = useMe();
  const can = useCan();
  const logout = useLogout();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const [collapsed, toggleSection] = useCollapsedSections();
  const [mobileOpen, setMobileOpen] = useState(false);
  useEffect(() => setMobileOpen(false), [path]);
  const { data: sys } = useLiveQuery({
    topic: "status:system",
    queryKey: ["system"],
    queryFn: () => unwrap(api.GET("/system")),
    enabled: can("system.read") && !EMBED,
  });

  const sections = navItems
    .map((sec) => ({ ...sec, items: sec.items.filter((n) => !n.perm || can(n.perm)) }))
    .filter((sec) => sec.items.length > 0);

  const name = me?.display_name || me?.username;
  const sidebar = (
    <nav
      aria-label="Main"
      className="flex h-full flex-col bg-sidebar text-sidebar-fg"
    >
      <div className="flex h-14 shrink-0 items-center justify-between px-4 text-white">
        <Link to="/" aria-label="EasyDNS overview">
          <Logo onDark />
        </Link>
        <button
          type="button"
          className="rounded p-1 lg:hidden"
          onClick={() => setMobileOpen(false)}
          aria-label="Close menu"
        >
          <X className="size-5" aria-hidden />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-2 py-2">
        {sections.map((sec) =>
          sec.title ? (
            <NavGroup
              key={sec.key}
              title={sec.title}
              open={
                !collapsed.has(sec.key) ||
                sec.items.some((n) => isActive(n, path))
              }
              onToggle={() => toggleSection(sec.key)}
            >
              {sec.items.map((n) => (
                <NavLink key={n.to} item={n} />
              ))}
            </NavGroup>
          ) : (
            <div key={sec.key} className="space-y-0.5">
              {sec.items.map((n) => (
                <NavLink key={n.to} item={n} />
              ))}
            </div>
          ),
        )}
        <ComponentNav
          collapsed={collapsed.has("components")}
          onToggle={() => toggleSection("components")}
          isSubCollapsed={(k) => collapsed.has(`components.${k}`)}
          onToggleSub={(k) => toggleSection(`components.${k}`)}
        />
      </div>
      <div className="border-t border-white/10 px-2 py-2">
        <Link
          to="/profile"
          title="Profile & security"
          className={navItemClasses(path === "/profile")}
        >
          <UserCircle className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 flex-1">
            <span className="block truncate">{name}</span>
            <span className="block truncate text-xs font-normal text-sidebar-fg/70">
              {me?.display_name ? me.username : "Profile & security"}
            </span>
          </span>
        </Link>
        <button
          type="button"
          onClick={logout}
          className="mt-0.5 flex w-full items-center gap-2.5 rounded-md px-3 py-2 text-sm hover:bg-sidebar-active/60 hover:text-white"
        >
          <LogOut className="size-4" aria-hidden />
          Sign out
        </button>
        {sys?.version && (
          <p className="mono truncate px-3 pt-1.5 text-[11px] text-sidebar-fg/50">
            {sys.version}
          </p>
        )}
      </div>
    </nav>
  );

  // Shown inside EasyManager's console: the page only. The console has the
  // navigation, the header and the sign-out.
  if (EMBED) {
    return (
      <main id="main" className="h-full overflow-y-auto">
        {children}
      </main>
    );
  }

  return (
    <div className="flex h-full">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded focus:bg-surface focus:px-3 focus:py-2"
      >
        Skip to content
      </a>
      <aside className="hidden w-60 shrink-0 lg:block">{sidebar}</aside>
      {mobileOpen && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <div
            className="absolute inset-0 bg-black/50"
            onClick={() => setMobileOpen(false)}
            aria-hidden
          />
          <aside className="relative h-full w-64 shadow-xl">{sidebar}</aside>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center gap-3 border-b border-line bg-surface px-4">
          <button
            type="button"
            className="rounded-md p-1.5 text-fg-muted hover:bg-surface-3 lg:hidden"
            onClick={() => setMobileOpen(true)}
            aria-label="Open menu"
          >
            <MenuIcon className="size-5" aria-hidden />
          </button>
          <div className="hidden sm:block lg:hidden">
            <Logo />
          </div>
          <div className="flex min-w-0 items-center gap-2.5 text-sm">
            <Activity className="size-4 shrink-0 text-fg-subtle" />
            <span className="truncate font-medium text-fg">
              {sys?.host?.hostname ?? "—"}
            </span>
            {sys?.host && (
              <span className="hidden truncate text-fg-muted md:inline">
                {sys.host.os}
              </span>
            )}
            {sys && !sys.db_ok && (
              <Badge tone="err">database unreachable</Badge>
            )}
            {sys?.agent_error && <Badge tone="err">agent unreachable</Badge>}
            <ManagedBadge />
          </div>
          <div className="flex-1" />
          <SocketStatus />
          <DocsButton active={path === "/docs" || path.startsWith("/docs/")} />
          <ThemeToggle />
        </header>
        <main id="main" className="min-h-0 flex-1 overflow-y-auto">
          {children}
        </main>
      </div>
    </div>
  );
}

export function Page({
  children,
  wide,
  className,
}: {
  children: ReactNode;
  wide?: boolean;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "mx-auto px-4 py-5 sm:px-6 lg:px-8",
        wide ? "max-w-none" : "max-w-[1440px]",
        className,
      )}
    >
      {children}
    </div>
  );
}
