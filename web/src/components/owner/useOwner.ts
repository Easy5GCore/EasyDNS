// GET /owner as a shared query: the shell's "Managed by" note, the owned
// (read-only) controls, the Overview's hero and the owner card read it.
import { api, unwrap } from "@/lib/api";
import { useLiveQuery } from "@/lib/live";
import { useMe } from "@/lib/auth";
import { ownedNote, type OwnedArea } from "@/lib/owner";

export const ownerKey = ["owner"] as const;

/** useOwner is GET /owner for any signed-in user (live: pushed, polled every 5 s
 * while the socket is down). */
export function useOwner() {
  const { data: me } = useMe();
  return useLiveQuery({
    topic: "status:owner",
    queryKey: ownerKey,
    queryFn: () => unwrap(api.GET("/owner")),
    enabled: !!me && !me.mfa_setup_required,
    retry: false,
  });
}

/** useOwnedNote is why the controls of an owned area are off here ("": not
 * owned). */
export function useOwnedNote(area: OwnedArea): string {
  const { data: me } = useMe();
  const st = useOwner().data;
  // A person the owner signed in (EasyManager's console) makes the owned writes.
  return me?.via_owner ? "" : ownedNote(st, area);
}
