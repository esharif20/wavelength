import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import { App } from "./App";
import { ErrorBoundary } from "./components/shell/ErrorBoundary";
import { SessionProvider } from "./lib/session";
import { defaultAuth } from "./lib/auth";
import { firestoreSource } from "./lib/feed";
import { rewriteShareTarget } from "./components/capture/capture";

// Android share target lands on /capture?url=..; the router reads the hash.
rewriteShareTarget();

// The push worker (JR-32b) is registered on the real app only; it handles push and notificationclick,
// never fetch, so nothing is cached. mock.html's msw worker owns the scope there instead.
if ("serviceWorker" in navigator && import.meta.env.PROD) void navigator.serviceWorker.register("/sw.js").catch(() => {});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <SessionProvider auth={defaultAuth()} live={firestoreSource}>
      <ErrorBoundary><App /></ErrorBoundary>
    </SessionProvider>
  </StrictMode>,
);
