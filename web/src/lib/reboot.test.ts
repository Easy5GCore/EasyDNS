import { test } from "node:test";
import assert from "node:assert/strict";
import {
  GIVE_UP_AFTER_MS,
  NOT_DOWN_AFTER_MS,
  nextWatch,
  rebootConfirmed,
  startWatch,
  watchMessage,
} from "./reboot.ts";

test("the reboot button needs the typed word", () => {
  assert.equal(rebootConfirmed(""), false);
  assert.equal(rebootConfirmed("reboo"), false);
  assert.equal(rebootConfirmed("reboot now"), false);
  assert.equal(rebootConfirmed("reboot"), true);
  assert.equal(rebootConfirmed("  Reboot "), true);
});

test("the overlay waits for down, then up, then reports the host back", () => {
  let w = startWatch;
  w = nextWatch(w, true, 3_000); // still answering: not down yet
  assert.equal(w.phase, "waiting_down");
  assert.equal(w.notDownYet, false);
  w = nextWatch(w, false, 9_000);
  assert.equal(w.phase, "waiting_up");
  w = nextWatch(w, false, 30_000);
  assert.equal(w.phase, "waiting_up");
  w = nextWatch(w, true, 80_000);
  assert.equal(w.phase, "back");
  assert.equal(watchMessage(w), "The host is back");
  // A finished watch does not move again.
  assert.equal(nextWatch(w, false, 90_000), w);
});

test("a host that never goes down is reported after 60 s and the poll continues", () => {
  let w = startWatch;
  w = nextWatch(w, true, NOT_DOWN_AFTER_MS - 1);
  assert.equal(watchMessage(w), "Waiting for the host to go down…");
  w = nextWatch(w, true, NOT_DOWN_AFTER_MS);
  assert.equal(w.phase, "waiting_down");
  assert.equal(watchMessage(w), "The host has not gone down yet");
  // It still notices the host going down later.
  w = nextWatch(w, false, NOT_DOWN_AFTER_MS + 3_000);
  assert.equal(w.phase, "waiting_up");
  assert.equal(w.notDownYet, false);
});

test("the overlay gives up after 10 minutes", () => {
  assert.equal(nextWatch(startWatch, true, GIVE_UP_AFTER_MS).phase, "gave_up");
  const down = nextWatch(startWatch, false, 5_000);
  assert.equal(nextWatch(down, false, GIVE_UP_AFTER_MS - 1).phase, "waiting_up");
  const gave = nextWatch(down, false, GIVE_UP_AFTER_MS);
  assert.equal(gave.phase, "gave_up");
  assert.match(watchMessage(gave), /console/);
});
