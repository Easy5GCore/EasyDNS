// The wizard's first step: what this appliance is for. Informational for
// now: the plan has no mode, and pairing with EasyOpen5GS and EasyIMS comes
// in a later release, so both set up a standalone server.
import { Network, Server } from "lucide-react";
import { Callout, Card, CardHeader } from "@/components/ui";
import { cn } from "@/lib/utils";
import { MODES, MODE_TERMS, type Mode } from "@/lib/dnswizard";

const icons: Record<Mode, typeof Server> = { standalone: Server, integrated: Network };

export function ModeStep({ mode, setMode, deployed }: { mode: Mode; setMode: (m: Mode) => void; deployed: boolean }) {
  return (
    <div className="space-y-4">
      {deployed && (
        <Callout tone="info" title="A DNS configuration is already deployed">
          This setup changes the saved draft step by step; the review shows exactly what changes before anything is deployed.
        </Callout>
      )}
      <Card>
        <CardHeader title="What is this DNS server for?" description="The choice only explains the steps for now: both set up a standalone server." />
        <div className="grid gap-3 p-4 md:grid-cols-2" role="radiogroup">
          {MODES.map((m) => {
            const Icon = icons[m];
            const on = mode === m;
            return (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => setMode(m)}
                className={cn(
                  "flex items-start gap-3 rounded-lg border p-4 text-left transition-colors",
                  on ? "border-accent bg-accent-soft/40" : "border-line hover:bg-surface-2/60",
                )}
              >
                <span className={cn("grid size-9 shrink-0 place-items-center rounded-md", on ? "bg-accent text-white" : "bg-surface-3 text-fg-muted")}>
                  <Icon className="size-4.5" />
                </span>
                <span className="min-w-0">
                  <span className="block text-[13.5px] font-semibold">{MODE_TERMS[m].label}</span>
                  <span className="mt-0.5 block text-[12.5px] text-fg-muted">{MODE_TERMS[m].help}</span>
                </span>
              </button>
            );
          })}
        </div>
        {mode === "integrated" && (
          <div className="border-t border-line px-4 py-3 text-[12.5px] text-fg-muted">
            Pairing with EasyOpen5GS and EasyIMS, and taking over their local DNS, comes in a later release. Until then this server
            works standalone: set up its listeners, resolver and zones now; pairing later keeps them.
          </div>
        )}
      </Card>
    </div>
  );
}
