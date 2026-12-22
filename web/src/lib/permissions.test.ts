// Run: npm --prefix web test. DNS permission gating.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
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

test("the sidebar hides DNS pages without dns.read", async () => {
  const { readFileSync } = await import("node:fs");
  const shell = readFileSync(new URL("../components/layout/AppShell.tsx", import.meta.url), "utf8");
  for (const p of ["/zones", "/server", "/dnssec", "/deployments", "/lookup"]) {
    const item = new RegExp(`to: "${p}",[^}]*perm: DNS_READ`, "s");
    assert.match(shell, item, `${p} is gated by dns.read in the sidebar`);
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

test("the sidebar hides Telecom DNS and Appliances without sources.read", async () => {
  const { readFileSync } = await import("node:fs");
  const shell = readFileSync(new URL("../components/layout/AppShell.tsx", import.meta.url), "utf8");
  for (const p of ["/telecom", "/integrations"]) {
    assert.match(shell, new RegExp(`to: "${p}",[^}]*perm: SOURCES_READ`, "s"), `${p} is gated by sources.read in the sidebar`);
  }
  // Telecom DNS sits in the DNS group after Zones; Appliances in Integrations.
  assert.match(shell, /items: \["\/zones", "\/telecom",/);
  assert.match(shell, /title: "Integrations",\s*items: \["\/integrations"\]/);
});

test("the HA permissions are the server's", () => {
  const rbac = readFileSync(new URL("../../../internal/auth/rbac.go", import.meta.url), "utf8");
  assert.deepEqual([...HA_PERMISSIONS], ["ha.read", "ha.write"]);
  for (const p of HA_PERMISSIONS) assert.ok(rbac.includes(`"${p}"`), p);
});
