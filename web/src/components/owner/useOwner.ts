// GET /owner as a shared query: the shell's "Managed by" note, the owned
// (read-only) controls, the Overview's hero and the owner card read it.
import { useQuery } from "@tanstack/react-query";
import { api, unwrap } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { ownedNote, type OwnedArea, type OwnerStatus } from "@/lib/owner";

export const ownerKey = ["owner"] as const;

/** useOwner is GET /owner for any signed-in user (every 30 s; every 5 s
 * while a code waits for a core). */
export function useOwner() {
  const { data: me } = useMe();
  return useQuery({
    queryKey: ownerKey,
    queryFn: () => unwrap(api.GET("/owner")),
    enabled: !!me && !me.mfa_setup_required,
    refetchInterval: (q) => {
      const st = q.state.data as OwnerStatus | undefined;
      return st?.code?.state === "waiting" || st?.code?.state === "contacted" ? 5_000 : 30_000;
    },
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
