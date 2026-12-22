// Run: npm --prefix web test.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import type { DnsPreview, Plan, PreviewFile, ZoneStatus } from "./dnsplan.ts";
import { dnsAccess } from "./permissions.ts";
import {
  CHECK_FLAG_TERMS,
  CHECK_TOOL_TERMS,
  DEPLOY_SOURCE_TERMS,
  DEPLOY_STATUS_TERMS,
  EDITS_TERMS,
  FILE_STATUS_TERMS,
  JOB_STATUS_TERMS,
  LISTENER_CHANGE_TERMS,
  NAMED_ACTIVE_TERMS,
  NAMED_SUB_TERMS,
  PENDING_TERMS,
  RELOAD_TERMS,
  SET_CHANGE_TERMS,
  STATE_TERMS,
  UNIT_FILE_TERMS,
  ZONE_DIFF_TERMS,
  ZONE_SERVE_TERMS,
  checkTokens,
  deployBlockReason,
  deployErrorView,
  deployOfJob,
  fieldOfLocation,
  fileRow,
  namedActiveTerm,
  pendingDiff,
  previewView,
  serialAhead,
  toggleOverwrite,
  zoneServe,
} from "./dnsreview.ts";

const root = new URL("../../../", import.meta.url);
const read = (p: string) => readFileSync(new URL(p, root), "utf8");

/** enumOf reads a string union of the generated API schema. */
function enumOf(type: string, field: string): string[] {
  const s = read("web/src/api/schema.d.ts");
  const start = s.indexOf(`\n        ${type}: {`);
  assert.ok(start >= 0, `schema type ${type}`);
  const end = s.indexOf("\n        };", start);
  const block = s.slice(start, end);
  const m = new RegExp(`\\n\\s+${field}\\??: ([^;]+);`).exec(block);
  assert.ok(m, `${type}.${field}`);
  return [...m[1].matchAll(/"([^"]+)"/g)].map((x) => x[1]);
}

/** goConsts reads the string constants of a Go file whose names start with prefix. */
function goConsts(file: string, prefix: string): string[] {
  const s = read(file);
  return [...s.matchAll(new RegExp(`\\n\\s+${prefix}[A-Za-z]*\\s*=\\s*"([^"]+)"`, "g"))].map((x) => x[1]);
}

const explained = (db: Record<string, { label: string; help: string }>, tokens: string[], what: string) => {
  assert.ok(tokens.length > 0, `${what}: no tokens read`);
  for (const t of tokens) {
    assert.ok(db[t]?.help && db[t].label, `${what} "${t}" has no explanation`);
  }
};

test("every status, edit outcome, reload kind and change the API sends is explained", () => {
  explained(FILE_STATUS_TERMS, enumOf("PreviewFile", "status"), "file status");
  explained(EDITS_TERMS, enumOf("PreviewFile", "edits"), "edits");
  explained(RELOAD_TERMS, enumOf("Preview", "reload"), "reload");
  explained(LISTENER_CHANGE_TERMS, enumOf("ListenerChange", "status"), "listener change");
  explained(ZONE_DIFF_TERMS, enumOf("ZoneDiff", "status"), "zone diff status");
  explained(DEPLOY_STATUS_TERMS, enumOf("DeployRecord", "status"), "deploy status");
  explained(SET_CHANGE_TERMS, ["added", "changed", "removed"], "set change");
  explained(PENDING_TERMS, ["added", "changed", "removed"], "pending change");
});

test("every Go constant the pages show is explained", () => {
  explained(FILE_STATUS_TERMS, goConsts("internal/deploy/preview.go", "Status"), "file status");
  explained(EDITS_TERMS, goConsts("internal/deploy/preview.go", "Edits"), "edits");
  explained(RELOAD_TERMS, goConsts("internal/deploy/preview.go", "Reload"), "reload");
  explained(DEPLOY_STATUS_TERMS, goConsts("internal/deploy/deploy.go", "Deploy"), "deploy status");
  explained(DEPLOY_SOURCE_TERMS, goConsts("internal/deploy/deploy.go", "Source"), "deploy source");
  explained(JOB_STATUS_TERMS, goConsts("internal/jobs/jobs.go", "Status"), "job status");
});

test("named's states and BIND's checks are explained", () => {
  explained(NAMED_ACTIVE_TERMS, ["active", "reloading", "inactive", "failed", "activating", "deactivating", "maintenance", "refreshing"], "active state");
  explained(NAMED_SUB_TERMS, ["running", "dead", "exited", "failed", "start", "stop", "auto-restart", "reload"], "sub state");
  explained(UNIT_FILE_TERMS, ["enabled", "disabled", "static", "masked", "not-found", "enabled-runtime", "linked", "indirect"], "unit file state");
  explained(ZONE_SERVE_TERMS, ["stopped", "error", "unloaded", "insync", "ahead", "behind"], "zone serving");
  for (const t of Object.values(STATE_TERMS)) assert.ok(t.label && t.help);
  // The agent's commands (internal/agent/bind.go): every word explained.
  const bind = read("internal/agent/bind.go");
  for (const tool of [...bind.matchAll(/check\("(named-check\w+)"/g)].map((m) => m[1])) {
    assert.ok(CHECK_TOOL_TERMS[tool], `check tool ${tool}`);
  }
  assert.ok(CHECK_FLAG_TERMS["-z"]);
  for (const cmd of ["named-checkconf -z /etc/bind/named.conf", "named-checkzone example.net /var/lib/bind/easydns/zones/db.example.net"]) {
    const toks = checkTokens(cmd);
    assert.equal(toks.length, cmd.split(" ").length);
    for (const t of toks) assert.ok(t.help.length > 10, `"${t.text}" of ${cmd}`);
  }
  assert.match(checkTokens("named-checkconf -z /etc/bind/named.conf")[1].help, /every zone/);
  // An unknown state still gets words, never a bare token.
  assert.match(namedActiveTerm("weird").help, /weird/);
  assert.match(namedActiveTerm(undefined).help, /couldn't be read/);
});

const secretText = 'key "xfr" { algorithm hmac-sha256; secret "c2VjcmV0c2VjcmV0"; };';

function file(over: Partial<PreviewFile>): PreviewFile {
  return { path: "/etc/bind/named.conf.options", status: "changed", original: "a\n", modified: "b\n", diff: "-a\n+b\n", added: 1, removed: 1, language: "bind", ...over };
}

function preview(over: Partial<DnsPreview> = {}): DnsPreview {
  return {
    files: [],
    zones: [],
    serials: [],
    listeners: [],
    checks: [],
    problems: [],
    reload: "none",
    named_active: true,
    expect: "2f6d0c4e9a1b7c33",
    ...over,
  };
}

test("keys.conf never carries its content, even when the API sends it", () => {
  const keys = file({ path: "/etc/bind/easydns/keys.conf", secret: true, original: secretText, modified: secretText, diff: "+" + secretText, added: 3, removed: 2 });
  const row = fileRow(keys);
  assert.equal(row.secret, true);
  assert.equal(row.diff, undefined);
  assert.equal(row.added, 0);
  assert.equal(row.removed, 0);
  assert.equal(row.overwritable, false);
  assert.ok(!JSON.stringify(row).includes("c2VjcmV0"));
  // Recognised by its path too, when secret isn't set.
  const unmarked = fileRow(file({ path: "/etc/bind/easydns/keys.conf", original: secretText, modified: secretText }));
  assert.equal(unmarked.secret, true);
  assert.equal(unmarked.diff, undefined);
  const v = previewView(preview({ files: [keys, file({})], reload: "full" }), true);
  assert.ok(!JSON.stringify(v).includes("c2VjcmV0"));
  assert.equal(v.files[1].diff?.modified, "b\n");
});

test("the preview's counts and the zones' order and summaries", () => {
  const v = previewView(
    preview({
      reload: "reconfig",
      files: [file({ status: "new" }), file({ status: "unchanged" }), file({ status: "unchanged" }), file({ status: "delete" }), file({ edits: "conflict" })],
      zones: [
        { zone: "b.example.net", type: "primary", status: "unchanged", settings_changed: false, added: [], changed: [], removed: [] },
        {
          zone: "example.net",
          type: "primary",
          status: "changed",
          settings_changed: true,
          added: [{ owner: "www", type: "A", before: [], after: ["192.0.2.80"], origin: { kind: "admin" } }],
          changed: [{ owner: "@", type: "MX", before: ["10 mail.example.net."], after: ["10 mail.example.net."], ttl_before: 300, ttl_after: 3600, origin: {} }],
          removed: [],
        },
        { zone: "new.example.net", type: "primary", status: "new", settings_changed: false, added: [], changed: [], removed: [] },
      ],
      problems: [
        { field: "zones[0]", message: "a warning", severity: "warning" },
        { field: "zones[1]", message: "an error", severity: "error" },
      ],
      checks: [
        { command: "named-checkconf -z /etc/bind/named.conf", ok: true, duration_ms: 40 },
        { command: "named-checkzone example.net /x", ok: false, duration_ms: 9 },
      ],
    }),
    true,
  );
  assert.deepEqual(v.counts, { new: 1, changed: 1, unchanged: 2, delete: 1 });
  assert.equal(v.changedFiles.length, 3);
  assert.equal(v.files[4].overwritable, true);
  assert.deepEqual(v.zones.map((z) => z.zone), ["new.example.net", "example.net", "b.example.net"]);
  assert.equal(v.changedZones.length, 2);
  assert.equal(v.unchangedZones.length, 1);
  const ex = v.zones[1];
  assert.equal(ex.summary, "1 added · 1 changed · settings change (2 record sets)");
  assert.equal(ex.sets[1].ttlChanged, true);
  assert.equal(ex.sets[1].dataChanged, false);
  assert.equal(ex.sets[0].scope, "global");
  assert.equal(v.errors.length, 1);
  assert.equal(v.warnings.length, 1);
  assert.equal(v.checksFailed, 1);
  assert.equal(v.nothing, false);
});

test("nothing to deploy only when the draft is in force and nothing changes", () => {
  const same = preview({ files: [file({ status: "unchanged" })] });
  assert.equal(previewView(same, false).nothing, true);
  assert.equal(previewView(same, true).nothing, false, "a pending draft is recorded even without file changes");
  assert.equal(previewView({ ...same, reload: "start", named_active: false }, false).nothing, false, "named not running");
  assert.equal(
    previewView({ ...same, listeners: [{ address: "192.0.2.53", port: 53, status: "added", role: "both" }] }, false).nothing,
    false,
  );
});

test("why Deploy is off", () => {
  const all = dnsAccess(["dns.read", "dns.write", "dns.deploy"]);
  const base = { access: all, problems: [], nothing: false, saved: true, deployed: true };
  assert.equal(deployBlockReason(base), "");
  const noDeploy = deployBlockReason({ ...base, access: dnsAccess(["dns.read", "dns.write"]) });
  assert.match(noDeploy, /dns\.deploy/);
  assert.match(deployBlockReason({ ...base, access: dnsAccess([]) }), /dns\.read/);
  // Permission comes before everything else.
  assert.match(deployBlockReason({ ...base, access: dnsAccess(["dns.read"]), nothing: true }), /dns\.deploy/);
  assert.match(deployBlockReason({ ...base, running: 42 }), /job 42/);
  assert.match(deployBlockReason({ ...base, saved: false, deployed: false }), /Save the draft/);
  assert.equal(deployBlockReason({ ...base, saved: false, deployed: true }), "", "a deployed plan with no saved draft redeploys");
  assert.match(deployBlockReason({ ...base, problems: [{ field: "", message: "x", severity: "error" }] }), /the error above/);
  assert.match(
    deployBlockReason({ ...base, problems: [{ field: "", message: "x", severity: "error" }, { field: "", message: "y", severity: "error" }] }),
    /2 errors/,
  );
  assert.equal(deployBlockReason({ ...base, problems: [{ field: "", message: "x", severity: "warning" }] }), "", "warnings don't stop it");
  assert.match(deployBlockReason({ ...base, nothing: true }), /Nothing to deploy/);
});

test("a refused deployment in words", () => {
  const stale = deployErrorView(409, { code: "dns.stale", detail: "the DNS plan or the live configuration changed since the preview; preview again" });
  assert.equal(stale.repreview, true);
  assert.match(stale.title, /changed since this preview/);
  const errs = deployErrorView(409, {
    code: "dns.plan_errors",
    detail: "the DNS plan has 2 problems; nothing was deployed",
    errors: [
      { location: "body.plan.zones[0].soa.mname", message: "bad mname" },
      { location: "body.plan", message: "BIND refused the configuration." },
    ],
  });
  assert.equal(errs.repreview, true);
  assert.deepEqual(errs.problems.map((p) => p.field), ["zones[0].soa.mname", ""]);
  assert.ok(errs.problems.every((p) => p.severity === "error"));
  const busy = deployErrorView(409, { code: "dns.busy", detail: "a DNS deployment is running; wait for it to finish (job 17)" });
  assert.equal(busy.job, 17);
  assert.equal(busy.repreview, false);
  assert.match(deployErrorView(403, { detail: "forbidden" }).text, /dns\.deploy/);
  assert.equal(deployErrorView(500, { detail: "boom" }).text, "boom");
  assert.equal(deployErrorView(502, undefined).text, "HTTP 502");
  assert.equal(fieldOfLocation("body.plan.server.listeners[1]"), "server.listeners[1]");
  assert.equal(fieldOfLocation("version.zones[2]"), "zones[2]");
});

function plan(over: Partial<Plan> = {}): Plan {
  return {
    schema: 1,
    server: {
      listeners: [{ address: "127.0.0.1", port: 53, role: "both" }],
      recursion: { enabled: true, dnssec_validation: "auto", allow_recursion: ["localhost"] },
      logging: {} as Plan["server"]["logging"],
      statistics: { enabled: true } as Plan["server"]["statistics"],
    },
    zones: [],
    ...over,
  };
}

test("the pending diff of the saved draft against the plan in force", () => {
  const applied = plan({
    zones: [
      { name: "example.net", type: "primary", records: [{ owner: "www", type: "A", data: ["192.0.2.80"] }, { owner: "old", type: "A", data: ["192.0.2.9"] }] },
      { name: "gone.example.net", type: "primary", records: [] },
      { name: "same.example.net", type: "primary", records: [{ owner: "@", type: "NS", data: ["ns1.example.net."] }] },
    ],
    views: [{ name: "inside" }],
  });
  applied.server.keys = [{ name: "xfr", algorithm: "hmac-sha256", secret_ref: "dns.tsig.xfr" }];
  const draft = structuredClone(applied);
  draft.zones[0].records = [{ owner: "www", type: "A", data: ["192.0.2.81"] }, { owner: "mail", type: "A", data: ["192.0.2.25"] }];
  draft.zones[0].default_ttl = 300;
  draft.zones.splice(1, 1);
  draft.zones.push({ name: "new.example.net", type: "secondary", primaries: [{ address: "192.0.2.1" }] });
  draft.server.recursion.forwarders = [{ address: "198.51.100.53" }];
  draft.server.allow_query = ["localnets"];
  draft.server.keys = [{ name: "xfr", algorithm: "hmac-sha512", secret_ref: "dns.tsig.xfr" }];
  draft.views = [];
  draft.dnssec_policies = [{ name: "standard", keys: [] }];

  const d = pendingDiff(draft, applied);
  assert.equal(d.deployed, true);
  const z = Object.fromEntries(d.zones.map((x) => [x.name, x]));
  assert.equal(z["example.net"].status, "changed");
  assert.equal(z["example.net"].detail, "1 set added · 1 set changed · 1 set removed · settings change");
  assert.equal(z["new.example.net"].status, "added");
  assert.equal(z["new.example.net"].type, "secondary");
  assert.equal(z["gone.example.net"].status, "removed");
  assert.equal(z["same.example.net"], undefined, "unchanged zones are not listed");
  assert.deepEqual(d.server.map((s) => [s.field, s.tab]), [["server.recursion", "recursion"], ["server.allow_query", "recursion"]]);
  assert.deepEqual(d.keys, [{ name: "xfr", status: "changed", detail: "hmac-sha256 → hmac-sha512" }]);
  assert.deepEqual(d.views.map((v) => [v.name, v.status]), [["inside", "removed"]]);
  assert.deepEqual(d.policies.map((v) => [v.name, v.status]), [["standard", "added"]]);
  assert.equal(d.total, 3 + 2 + 1 + 1 + 1);

  assert.equal(pendingDiff(applied, structuredClone(applied)).total, 0, "a draft in force has nothing pending");
  const first = pendingDiff(plan({ zones: [{ name: "example.net", type: "primary", records: [{ owner: "@", type: "NS", data: ["ns1.example.net."] }] }] }), null);
  assert.equal(first.deployed, false);
  assert.deepEqual(first.zones, [{ name: "example.net", status: "added", detail: "1 record set", type: "primary" }]);
  assert.ok(first.server.some((s) => s.field === "server.listeners"), "nothing deployed: every setting is new");

  const paired = structuredClone(applied);
  paired.server.name_servers = [{ name: "ns1.example.net.", node: "a" }];
  assert.deepEqual(pendingDiff(paired, applied).server, [{ field: "server.name_servers", label: "Name servers (HA pair)", tab: "listeners" }]);
});

test("served serials against deployed ones, and helpers", () => {
  const z = (o: Partial<ZoneStatus>): ZoneStatus => ({ zone: "example.net", path: "/x", serial: 2026122102, live_serial: 2026122102, loaded: true, ...o });
  assert.equal(zoneServe(z({}), true), "insync");
  assert.equal(zoneServe(z({}), false), "stopped");
  assert.equal(zoneServe(z({ error: "x" }), true), "error");
  assert.equal(zoneServe(z({ loaded: false }), true), "unloaded");
  assert.equal(zoneServe(z({ live_serial: 2026122105 }), true), "ahead");
  assert.equal(zoneServe(z({ live_serial: 2026122101 }), true), "behind");
  assert.equal(serialAhead(1, 4294967295), true, "RFC 1982 wrap");
  assert.deepEqual(toggleOverwrite(["/a"], "/b"), ["/a", "/b"]);
  assert.deepEqual(toggleOverwrite(["/a", "/b"], "/a"), ["/b"]);
  const rec = { id: 1, job_id: 7, source: "dns_deploy", status: "verified" as const, actor_name: "admin", zones: [], files: [], started_at: "" };
  const st = { named: { active: true, enabled: true, active_state: "active", sub_state: "running", unit_file_state: "enabled" }, deployed: true, pending: false, running: 0, zones: [], last_deploy: rec };
  assert.equal(deployOfJob(st, 7), rec);
  assert.equal(deployOfJob(st, 8), undefined);
});
