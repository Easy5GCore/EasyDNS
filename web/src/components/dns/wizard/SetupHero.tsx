// The Overview's welcome while no DNS configuration is deployed: what the
// setup asks, and the way in (/dns-setup).
import { Link } from "@tanstack/react-router";
import { ArrowRight, CheckCircle2, Globe, Network, Server } from "lucide-react";
import { Button, Card } from "@/components/ui";
import { cn } from "@/lib/utils";
import { withBase } from "@/lib/base";

const steps = [
  { icon: <Server />, title: "Mode", text: "Standalone, or the DNS of your Easy5GCore" },
  { icon: <Network />, title: "Listeners", text: "The addresses clients reach it on" },
  { icon: <Globe />, title: "Resolver & first zone", text: "Recursion, forwarders and a zone" },
  { icon: <CheckCircle2 />, title: "Review & deploy", text: "BIND checks every change, then go" },
];

export function SetupHero({ canOpen }: { canOpen: boolean }) {
  return (
    <Card className="mb-4 overflow-hidden">
      <div className="flex flex-col items-center gap-3 px-6 pt-10 pb-6 text-center">
        <img src={withBase("/logo.svg")} alt="" className="size-16" />
        <h2 className="text-xl font-semibold text-fg">Set up your DNS server</h2>
        <p className="max-w-xl text-sm text-fg-muted">
          No DNS configuration is deployed on this host yet. The setup walks you through a few short steps; the defaults give a
          working resolver for this host, so you can go straight through and deploy.
        </p>
        {canOpen && (
          <Link to="/dns-setup" className="mt-2">
            <Button variant="primary">
              Set up DNS <ArrowRight className="size-4" />
            </Button>
          </Link>
        )}
      </div>
      <ol className="grid border-t border-line sm:grid-cols-2 lg:grid-cols-4">
        {steps.map((x, i) => (
          <li
            key={x.title}
            className={cn(
              "flex items-start gap-3 px-5 py-4",
              i > 0 && "border-t border-line sm:border-t-0 lg:border-l",
              i === 2 && "sm:border-t lg:border-t-0",
              i === 3 && "sm:border-t sm:border-l lg:border-t-0",
              i === 1 && "sm:border-l",
            )}
          >
            <span className="grid size-8 shrink-0 place-items-center rounded-md bg-accent-soft text-accent [&>svg]:size-4">{x.icon}</span>
            <span className="min-w-0">
              <span className="block text-[13px] font-semibold">
                {i + 1}. {x.title}
              </span>
              <span className="block text-[12.5px] text-fg-muted">{x.text}</span>
            </span>
          </li>
        ))}
      </ol>
    </Card>
  );
}
