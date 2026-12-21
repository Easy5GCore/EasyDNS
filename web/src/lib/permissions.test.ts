// Run: npm --prefix web test. DNS permission gating.
import { test } from "node:test";
import assert from "node:assert/strict";
import { DNS_PERMISSIONS, dnsAccess, deployBlocked, editBlocked, pagePermission } from "./permissions.ts";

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
