import { useLiveQuery } from "@/lib/live";
import { api, unwrap } from "@/lib/api";

/** The role of this node and whether it is paired (public): the High availability page, the standby gate and the sidebar read it. */
export function useHARole() {
  return useLiveQuery({
    topic: "status:ha-role",
    queryKey: ["ha-role"],
    queryFn: () => unwrap(api.GET("/ha/role")),
  });
}
