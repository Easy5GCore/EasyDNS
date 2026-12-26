// Run: npm --prefix web test. DNS permission gating.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { navSections } from "./nav.ts";
import { DNS_PERMISSIONS, HA_PERMISSIONS, SOURCES_PERMISSIONS, dnsAccess, deployBlocked, editBlocked, pagePermission, sourcesAccess, sourcesBlocked } from "./permissions.ts";

test("dns access follows the role's permissions", () => {
  assert.deepEqual(dnsAccess(undefined), { read: false, write: false, deploy: false });
  assert.deepEqual(dnsAccess([]), { read: false, write: false, deploy: false });
  assert.deepEqual(dnsAccess(["dns.read"]), { read: true, write: false, deploy: false });
  assert.deepEqual(dnsAccess(["dns.read", "dns.write"]), { read: true, write: true, deploy: false });
  assert.deepEqual(dnsAccess(["dns.read", "dns.write", "dns.deploy"]), { read: true, write: true, deploy: true });
  // Writing or deploying without reading the plan is nothing.
  assert.deepEqual(dnsAccess(["dns.write", "dns.deploy"]), { read: false, write: false, deploy: false });
  assert.deepEqual([...DNS_PERMISSIONS], ["dns.read", "dns.write", "dns.deploy"]);
});

test("controls say why they are off", () => {
  assert.equal(editBlocked(dnsAccess(["dns.read", "dns.write"])), "");
  assert.match(editBlocked(dnsAccess(["dns.read"])), /dns\.write/);
  assert.match(editBlocked(dnsAccess([])), /dns\.read/);
  assert.equal(deployBlocked(dnsAccess(["dns.read", "dns.deploy"])), "");
  assert.match(deployBlocked(dnsAccess(["dns.read", "dns.write"])), /dns\.deploy/);
});

test("every DNS page needs dns.read", () => {
  for (const p of ["/zones", "/zones/example.net", "/server", "/dnssec", "/deployments", "/lookup", "/dns-setup"]) {
    assert.equal(pagePermission(p), "dns.read", p);
  }
  assert.equal(pagePermission("/network"), "");
  assert.equal(pagePermission("/telecom"), "sources.read");
  assert.equal(pagePermission("/integrations"), "sources.read");
  assert.equal(pagePermission("/zonesx"), "");
});

// The sidebar is drawn from nav.json (lib/nav.ts), the list the server serves.
const navPerm = (path: string) => navSections.flatMap((s) => s.items).find((i) => i.path === path)?.permission;

test("the sidebar hides DNS pages without dns.read", () => {
  for (const p of ["/zones", "/server", "/dnssec", "/deployments", "/lookup"]) {
    assert.equal(navPerm(p), "dns.read", `${p} is gated by dns.read in the sidebar`);
  }
});

test("appliance access follows sources.read and sources.write", () => {
  assert.deepEqual([...SOURCES_PERMISSIONS], ["sources.read", "sources.write"]);
  assert.deepEqual(sourcesAccess(undefined), { read: false, write: false });
  assert.deepEqual(sourcesAccess(["sources.read"]), { read: true, write: false });
  assert.deepEqual(sourcesAccess(["sources.read", "sources.write"]), { read: true, write: true });
  // Writing without reading the list is nothing.
  assert.deepEqual(sourcesAccess(["sources.write"]), { read: false, write: false });
  assert.equal(sourcesBlocked(sourcesAccess(["sources.read", "sources.write"])), "");
  assert.match(sourcesBlocked(sourcesAccess(["sources.read"])), /sources\.write/);
  assert.match(sourcesBlocked(sourcesAccess([])), /sources\.read/);
});

test("the sidebar hides Telecom DNS and Appliances without sources.read", () => {
  for (const p of ["/telecom", "/integrations"]) {
    assert.equal(navPerm(p), "sources.read", `${p} is gated by sources.read in the sidebar`);
  }
  // Telecom DNS sits in the DNS group after Zones; Appliances in Integrations.
  const group = (id: string) => navSections.find((s) => s.id === id)?.items.map((i) => i.path);
  assert.deepEqual(group("dns")?.slice(0, 2), ["/zones", "/telecom"]);
  assert.deepEqual(group("integrations"), ["/integrations"]);
});

test("the HA permissions are the server's", () => {
  const rbac = readFileSync(new URL("../../../internal/auth/rbac.go", import.meta.url), "utf8");
  assert.deepEqual([...HA_PERMISSIONS], ["ha.read", "ha.write"]);
  for (const p of HA_PERMISSIONS) assert.ok(rbac.includes(`"${p}"`), p);
});
