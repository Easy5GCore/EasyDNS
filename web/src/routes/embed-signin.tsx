import { Spinner } from "@/components/ui";

/** Shown inside EasyManager's console while this node has no session for the
 * person: the console has been told (lib/api.ts, router.tsx) and signs them
 * in again; it reloads the page when it has. */
export function EmbedSignInPage() {
  return (
    <div className="grid h-full min-h-64 place-items-center px-4">
      <div className="flex items-center gap-3 text-sm text-fg-muted" role="status">
        <Spinner />
        Signing in through EasyManager…
      </div>
    </div>
  );
}
