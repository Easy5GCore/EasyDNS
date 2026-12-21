// Pure helpers for the host reboot: the confirmation gate and the state machine behind the "Rebooting the host" overlay.
// Pure, so they are tested without a browser.

/** The word the operator types to enable "Reboot now". */
export const REBOOT_WORD = "reboot";
/** How often the overlay polls /healthz. */
export const POLL_INTERVAL_MS = 3_000;
/** After this long without the host going down the overlay says so (and keeps polling). */
export const NOT_DOWN_AFTER_MS = 60_000;
/** After this long the overlay gives up. */
export const GIVE_UP_AFTER_MS = 10 * 60_000;

/** rebootConfirmed is true when the typed text is the confirmation word. */
export function rebootConfirmed(typed: string): boolean {
  return typed.trim().toLowerCase() === REBOOT_WORD;
}

export type RebootPhase = "waiting_down" | "waiting_up" | "back" | "gave_up";

export interface RebootWatch {
  phase: RebootPhase;
  /** The host has not gone down within NOT_DOWN_AFTER_MS of the request. */
  notDownYet: boolean;
}

export const startWatch: RebootWatch = { phase: "waiting_down", notDownYet: false };

/**
 * nextWatch advances the overlay by one poll: ok is whether /healthz answered,
 * elapsedMs the time since the reboot was accepted. It first waits for a
 * failure (the host went down), then for a success (it is back).
 */
export function nextWatch(w: RebootWatch, ok: boolean, elapsedMs: number): RebootWatch {
  if (w.phase === "back" || w.phase === "gave_up") return w;
  if (w.phase === "waiting_down") {
    if (!ok) return { phase: "waiting_up", notDownYet: false };
    if (elapsedMs >= GIVE_UP_AFTER_MS) return { phase: "gave_up", notDownYet: true };
    return { phase: "waiting_down", notDownYet: elapsedMs >= NOT_DOWN_AFTER_MS };
  }
  if (ok) return { phase: "back", notDownYet: false };
  if (elapsedMs >= GIVE_UP_AFTER_MS) return { phase: "gave_up", notDownYet: false };
  return w;
}

/** watchMessage is the overlay's status line. */
export function watchMessage(w: RebootWatch): string {
  switch (w.phase) {
    case "back":
      return "The host is back";
    case "gave_up":
      return "The host did not come back within 10 minutes. Check the console or your hypervisor.";
    case "waiting_up":
      return "The host is down. Waiting for it to come back…";
    default:
      return w.notDownYet ? "The host has not gone down yet" : "Waiting for the host to go down…";
  }
}
