// Run: npm --prefix web test. The sidebar's definition (nav.json) is the one
// list: the sidebar draws from it, GET /api/v1/ui/nav serves it. These fail
// when the sidebar, the router, the permissions or the server drift from it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { navIconNames, navSections, componentsDef, titleFor } from "./nav.ts";

const web = new URL("../../", import.meta.url);
const read = (p: string, base = web) => readFileSync(new URL(p, base), "utf8");
const router = read("src/router.tsx");
const shell = read("src/components/layout/AppShell.tsx");

const items = navSections.flatMap((s) => s.items);

test("every sidebar page is a route of the router", () => {
  const routes = new Set([...router.matchAll(/(?:path:\s*|route\()"(\/[^"]*)"/g)].map((m) => m[1]));
  for (const i of items) assert.ok(routes.has(i.path), `${i.path} (${i.label}) has no route`);
  for (const p of [`${componentsDef.pathPrefix}$component`]) assert.ok(routes.has(p), `${p} has no route`);
});

test("the sidebar draws from nav.json and keeps no list of its own", () => {
  assert.match(shell, /from "@\/lib\/nav"/);
  assert.doesNotMatch(shell, /\bto:\s*"\/[a-z-]*"/, "AppShell lists a page");
  assert.doesNotMatch(shell, /label:\s*"(Zones|Health|Services|Overview)"/, "AppShell names a page");
});

test("every icon nav.json names is drawn by the sidebar", () => {
  const m = shell.match(/const navIcons[^{]*\{([^}]*)\}/);
  assert.ok(m, "navIcons not found");
  const keys = new Set([...m[1].matchAll(/^\s*(\w+),?\s*$/gm)].map((x) => x[1]));
  for (const n of navIconNames()) assert.ok(keys.has(n), `icon ${n} is not in AppShell's navIcons`);
});

test("pages, scopes and permissions are well formed", () => {
  const perms = new Set([...read("../internal/auth/rbac.go", web).matchAll(/Perm\w+\s+Permission = "([a-z.]+)"/g)].map((m) => m[1]));
  assert.ok(perms.size > 10);
  const seen = new Set<string>();
  for (const s of navSections) {
    assert.ok(s.id && s.title && s.items.length, `section ${s.id}`);
    for (const i of s.items) {
      assert.ok(i.path.startsWith("/") && !seen.has(i.path), `${i.path} repeated or relative`);
      seen.add(i.path);
      assert.ok(i.label && i.icon, i.path);
      assert.ok(i.scope === "pair" || i.scope === "node", `${i.path} scope`);
      if (i.permission) assert.ok(perms.has(i.permission), `${i.path}: unknown permission ${i.permission}`);
    }
  }
  assert.ok(perms.has(componentsDef.permission));
});

test("the server embeds this same file for GET /ui/nav", () => {
  assert.match(read("embed.go"), /go:embed src\/lib\/nav\.json/);
  assert.match(read("../internal/api/ui_nav.go", web), /web\.NavJSON/);
});

test("page titles", () => {
  assert.equal(titleFor("/"), "Overview · EasyDNS");
  assert.equal(titleFor("/zones/example.org"), "Zones · EasyDNS");
  assert.equal(titleFor("/nowhere"), "EasyDNS");
});
