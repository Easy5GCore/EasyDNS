// The "Managed by EasyOpen5GS" surfaces: the shell's badge, the note on an
// owned area's page, and the Overview's hero on the managed path.
import { Link } from "@tanstack/react-router";
import { ArrowRight, Cable, Router } from "lucide-react";
import { Badge, Button, Callout, Card, Tip } from "@/components/ui";
import { CODE_STATE_TERMS, OWNED_AREA_TERMS, managedBy, ownedNote, type OwnedArea } from "@/lib/owner";
import { useOwner } from "./useOwner";
import { useMe } from "@/lib/auth";
import { withBase } from "@/lib/base";

/** ManagedBadge is the shell's note while a core owns the node. */
export function ManagedBadge() {
  const st = useOwner().data;
  const note = managedBy(st);
  if (!note || !st?.owner) return null;
  const areas = (st.areas ?? []).map((a) => OWNED_AREA_TERMS[a as OwnedArea]?.label.toLowerCase() ?? a).join(", ");
  return (
    <Tip content={`${note}. The core alone changes ${areas}; open Integrations → Appliances for the owner.`}>
      <Link to="/integrations" className="hidden min-w-0 md:inline-flex">
        <Badge tone="accent" className="truncate">
          <Router className="size-3" aria-hidden /> {note}
        </Badge>
      </Link>
    </Tip>
  );
}

/** ManagedCallout is the note at the top of an owned area's page. */
export function ManagedCallout({ area, className }: { area: OwnedArea; className?: string }) {
  const { data: me } = useMe();
  const st = useOwner().data;
  // A person the owner signed in (EasyManager's console) makes the owned writes.
  const note = me?.via_owner ? "" : ownedNote(st, area);
  if (!note) return null;
  return (
    <Callout tone="info" title={note} className={className}>
      {OWNED_AREA_TERMS[area].help} This page is read-only here; the owner is under{" "}
      <Link to="/integrations" className="text-accent hover:underline">
        Integrations → Appliances
      </Link>
      .
    </Callout>
  );
}

/** ManagedHero replaces the DNS setup's welcome on the managed path: the
 * core sets the server up, or a code waits for it. */
export function ManagedHero() {
  const st = useOwner().data;
  if (!st) return null;
  const waiting = !st.owned && st.code;
  return (
    <Card className="mb-4 overflow-hidden">
      <div className="flex flex-col items-center gap-3 px-6 pt-10 pb-8 text-center">
        <img src={withBase("/logo.svg")} alt="" className="size-16" />
        <h2 className="text-xl font-semibold text-fg">{st.owner ? managedBy(st) : "Waiting for EasyOpen5GS"}</h2>
        <p className="max-w-xl text-sm text-fg-muted">
          {st.owner
            ? `${st.owner.name} sets this server up: its network, the HA pair, its link and the deployments. Nothing is deployed yet; the core does it.`
            : `This server waits for an EasyOpen5GS core: paste its owner code into the core (the code is ${
                waiting ? CODE_STATE_TERMS[waiting.state].label : "not made yet"
              }). A lost code can't be shown again: make a new one.`}
        </p>
        <Link to="/integrations" className="mt-1">
          <Button variant={st.owner ? "outline" : "primary"}>
            <Cable className="size-4" /> {st.owner ? "The owner" : "Owner code"} <ArrowRight className="size-4" />
          </Button>
        </Link>
      </div>
    </Card>
  );
}
