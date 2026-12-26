import { useState, type FormEvent, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Router, Server } from "lucide-react";
import { api, setCsrf, unwrap } from "@/lib/api";
import { meKey } from "@/lib/auth";
import { MANAGED_SETUP_FLAG, SETUP_PATH_TERMS, type SetupPath } from "@/lib/owner";
import { cn } from "@/lib/utils";
import {
  Button,
  Callout,
  ErrorBox,
  Field,
  Input,
  Spinner,
} from "@/components/ui";
import { OwnerCodePanel } from "@/components/owner/OwnerCard";
import { useOwner } from "@/components/owner/useOwner";
import { AuthFrame } from "./login";
import { withBase } from "@/lib/base";

const PATH_ICONS: Record<SetupPath, ReactNode> = { managed: <Router />, standalone: <Server /> };

/** PathChoice is the first run's first question: what is this server for. */
function PathChoice({ onPick }: { onPick: (p: SetupPath) => void }) {
  const [pick, setPick] = useState<SetupPath>();
  return (
    <div className="flex flex-col gap-3">
      {(Object.keys(SETUP_PATH_TERMS) as SetupPath[]).map((p) => (
        <button
          key={p}
          type="button"
          onClick={() => setPick(p)}
          aria-pressed={pick === p}
          className={cn(
            "flex items-start gap-3 rounded-lg border px-3.5 py-3 text-left transition-colors",
            pick === p ? "border-accent bg-accent-soft" : "border-line hover:bg-surface-2",
          )}
        >
          <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-md bg-accent-soft text-accent [&>svg]:size-4">{PATH_ICONS[p]}</span>
          <span className="min-w-0">
            <span className="block text-[13.5px] font-semibold">{SETUP_PATH_TERMS[p].label}</span>
            <span className="block text-[12.5px] text-fg-muted">{SETUP_PATH_TERMS[p].help}</span>
          </span>
        </button>
      ))}
      <Button variant="primary" className="mt-1 w-full" disabled={!pick} onClick={() => pick && onPick(pick)}>
        Continue <ArrowRight className="size-4" />
      </Button>
    </div>
  );
}

/** OwnerCodeStep is the managed path's last page: this node's owner code. */
function OwnerCodeStep() {
  const owner = useOwner();
  if (!owner.data) return owner.error ? <ErrorBox error={owner.error} /> : <Spinner />;
  return (
    <div className="flex flex-col gap-3">
      <div className="-mx-2 rounded-lg border border-line">
        <OwnerCodePanel st={owner.data} auto={!owner.data.code} />
      </div>
      {owner.data.owned && owner.data.owner && (
        <Callout tone="ok" title={`Claimed by EasyOpen5GS ${owner.data.owner.name}`}>
          The core sets this server up now.
        </Callout>
      )}
      <Button variant="primary" className="w-full" onClick={() => window.location.assign(withBase("/"))}>
        Continue to EasyDNS <ArrowRight className="size-4" />
      </Button>
    </div>
  );
}

export function SetupPage() {
  const status = useQuery({
    queryKey: ["setup-status"],
    queryFn: () => unwrap(api.GET("/setup/status")),
  });
  const [token, setToken] = useState("");
  const [username, setUsername] = useState("admin");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [path, setPath] = useState<SetupPath>();
  const [made, setMade] = useState(false);
  const qc = useQueryClient();

  if (status.isLoading) {
    return (
      <div className="grid h-full place-items-center">
        <Spinner />
      </div>
    );
  }
  if (made) {
    return (
      <AuthFrame title="Give this server to EasyOpen5GS" subtitle="Paste this owner code into the EasyOpen5GS core (a core HA pair needs both EasyDNS nodes' codes). The core does the rest.">
        <OwnerCodeStep />
      </AuthFrame>
    );
  }
  if (status.data && !status.data.needs_setup) {
    window.location.replace(withBase("/login"));
    return null;
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password !== confirm) {
      setError("The passwords don't match.");
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      const res = await unwrap(
        api.POST("/setup/admin", {
          body: {
            setup_token: token.trim(),
            username,
            display_name: displayName || undefined,
            password,
          },
        }),
      );
      setCsrf(res.me?.csrf_token);
      if (path === "managed") {
        // The owner code follows here, or once two-factor sign-in is set up.
        sessionStorage.setItem(MANAGED_SETUP_FLAG, "1");
        if (res.me && !res.me.mfa_setup_required) {
          qc.setQueryData(meKey, res.me);
          setMade(true);
          return;
        }
      }
      window.location.assign(withBase("/"));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  if (!path) {
    return (
      <AuthFrame title="Welcome to EasyDNS" subtitle="What is this server for?">
        <PathChoice onPick={setPath} />
      </AuthFrame>
    );
  }

  return (
    <AuthFrame
      title="Welcome to EasyDNS"
      subtitle={
        <>
          {SETUP_PATH_TERMS[path].label}: create the first administrator account
          {path === "managed" ? "; the owner code follows." : "."}{" "}
          <button type="button" className="text-accent hover:underline" onClick={() => setPath(undefined)}>
            Change
          </button>
        </>
      }
    >
      <form onSubmit={submit} className="flex flex-col gap-3.5">
        <Callout tone="info">
          The setup token is on the appliance in{" "}
          <code>/var/lib/easydns/setup-token</code>. Read it as root, for
          example <code>sudo cat /var/lib/easydns/setup-token</code>.
        </Callout>
        <Field label="Setup token">
          <Input
            autoFocus
            value={token}
            onChange={(e) => setToken(e.target.value)}
            className="mono"
            required
          />
        </Field>
        <Field label="Username">
          <Input
            autoComplete="username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            required
            minLength={2}
          />
        </Field>
        <Field label="Display name" hint="Optional.">
          <Input
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
          />
        </Field>
        <Field label="Password" hint="At least 12 characters.">
          <Input
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            minLength={12}
          />
        </Field>
        <Field label="Repeat password">
          <Input
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            required
            minLength={12}
          />
        </Field>
        <ErrorBox error={error} />
        <Button
          type="submit"
          variant="primary"
          className="mt-1 w-full"
          loading={busy}
        >
          Create administrator
        </Button>
      </form>
    </AuthFrame>
  );
}
