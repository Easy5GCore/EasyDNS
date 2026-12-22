// The Integrations and Telecom DNS guides cover every token the pages
// show: link states, policies, node roles and certificate checks, the
// waiting reasons, set statuses, the telecom deployment's results,
// the rules and the zone purposes.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  NODE_ROLE_TERMS,
  PIN_STATE_TERMS,
  PURPOSE_TERMS,
  RULE_TERMS,
  SET_STATUS_TERMS,
  SOURCE_POLICY_TERMS,
  SOURCE_STATE_TERMS,
  TELECOM_DEPLOY_TERMS,
  WAITING_TERMS,
} from "./telecom.ts";

const guide = (slug: string) => readFileSync(new URL(`../docs/dns/${slug}.md`, import.meta.url), "utf8");

function missing(text: string, tokens: readonly string[]): string[] {
  return tokens.filter((t) => t !== "" && !text.includes(`\`${t}\``));
}

test("the Integrations guide covers every link state, policy, node role and certificate check", () => {
  const text = guide("integrations");
  assert.deepEqual(missing(text, Object.keys(SOURCE_STATE_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(SOURCE_POLICY_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(NODE_ROLE_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(PIN_STATE_TERMS)), []);
});

test("the Telecom DNS guide covers every status, reason, rule and zone purpose", () => {
  const text = guide("telecom-dns");
  assert.deepEqual(missing(text, Object.keys(SET_STATUS_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(WAITING_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(TELECOM_DEPLOY_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(RULE_TERMS)), []);
  assert.deepEqual(missing(text, Object.keys(PURPOSE_TERMS)), []);
  for (const k of ["admin", "all", "global", "host-local"]) assert.ok(text.includes(`\`${k}\``), k);
});
