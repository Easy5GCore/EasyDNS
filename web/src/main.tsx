import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { Toaster } from "sonner";
import { TooltipProvider } from "@/components/ui";
import { makeRouter } from "@/router";
import { StandbyGate } from "@/routes/standby";
import { ApiError } from "@/lib/api";
import { applyTheme, getStoredTheme, useTheme } from "@/lib/theme";
import { BASE, EMBED, stripBase } from "@/lib/base";
import { post, startBridge } from "@/lib/embedbridge";
import { titleFor } from "@/lib/nav";
import "./index.css";

applyTheme(getStoredTheme());

const qc = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (n, e) => !(e instanceof ApiError && e.status < 500) && n < 2,
      refetchOnWindowFocus: true,
    },
  },
});

const router = makeRouter(qc);

window.addEventListener("easydns:unauthorized", () => {
  qc.setQueryData(["me"], null);
  router.navigate({
    href: `/login?next=${encodeURIComponent(stripBase(location.pathname, BASE))}`,
  });
});

// Inside EasyManager's console: tell it where the app is on every
// navigation, and follow it when it asks to go to a page.
if (EMBED) {
  const announce = () => {
    const l = router.state.location;
    post({ type: "route", path: l.pathname + (l.searchStr ?? "") + (l.hash ? `#${l.hash}` : ""), title: titleFor(l.pathname) });
  };
  router.subscribe("onResolved", announce);
  startBridge((path) => void router.navigate({ href: path }));
}

// Toasts follow the theme; they sit on the surface like EasyRMM's.
function ThemedToaster() {
  const [theme] = useTheme();
  return (
    <Toaster
      theme={theme}
      position="bottom-right"
      toastOptions={{
        classNames: {
          toast: "!rounded-lg !border-line !bg-surface !text-fg !shadow-lg",
          description: "!text-fg-muted",
        },
      }}
    />
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <StandbyGate>
          <RouterProvider router={router} />
        </StandbyGate>
        <ThemedToaster />
      </TooltipProvider>
    </QueryClientProvider>
  </StrictMode>,
);
