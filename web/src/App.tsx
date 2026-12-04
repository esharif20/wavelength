import { useEffect, useState, type ReactNode } from "react";
import { useSession } from "./lib/session";
import { SteerBench } from "./components/SteerView";
import { InspectView } from "./components/Inspector";
import { Briefing } from "./components/Briefing";
import { Lab } from "./components/Lab";
import { Onboarding, useActiveSubscription } from "./components/Account";
import { BottomNav, TopBar } from "./components/shell/Shell";
import { Panes } from "./components/shell/Panes";
import { CaptureSheet } from "./components/capture/CaptureSheet";
import { radarOf, useRoute, type View } from "./lib/route";
import { JobRadar } from "./components/jobs/JobRadar";
import { DemoWorkbench, LiveWorkbench, useWorkbench } from "./lib/workbench";

/** First visit only: the four panels rise in, staggered 60 ms. Later visits and reduced motion skip it. */
function useEntrance(): boolean {
  const [on] = useState(() => {
    try { return !sessionStorage.getItem("wl-seen"); } catch { return false; }
  });
  useEffect(() => {
    try { sessionStorage.setItem("wl-seen", "1"); } catch { /* private mode */ }
  }, []);
  return on;
}

const woken = new WeakSet<object>();

export function App() {
  const { api, role } = useSession();
  const route = useRoute();
  const active = useActiveSubscription();
  const entering = useEntrance();

  // Opening the app wakes the scale-to-zero services so the first Event doesn't pay every cold start.
  // Once per api: StrictMode runs effects twice, and the second call would only hit the rate limit (429).
  // Also once per minute across reloads: a quick reload would only hit the rate limit (429) and put an error in the console.
  useEffect(() => {
    if (woken.has(api)) return; woken.add(api);
    try { const at = Number(sessionStorage.getItem("wl.woke") ?? 0); if (Date.now() - at < 60_000) return; sessionStorage.setItem("wl.woke", String(Date.now())); } catch { /* private mode */ }
    api.wake().catch(() => {});
  }, [api]);
  // The owner lands on the Job radar: an empty hash opens Jobs once the session says "owner".
  // Visitors keep the public Research view (its sandbox).
  useEffect(() => {
    if (role === "owner" && (location.hash === "" || location.hash === "#" || location.hash === "#/")) location.replace("#/jobs");
  }, [role]);
  // Moving between views puts focus on the new view for screen reader users.
  useEffect(() => { document.getElementById("main")?.focus({ preventScroll: true }); }, [route.view]);

  let content: ReactNode;
  if (route.view === "capture") content = <CaptureSheet query={route.query} />;
  else if (radarOf(route.view) === "job") content = <JobRadar view={route.view} arg={route.arg} />;
  else if (route.view === "lab") content = <Lab />;
  else if (active.kind === "loading") content = <LoadingBench />;
  else if (active.kind === "ready") content = <LiveWorkbench sub={active.sub}><ViewFor view={route.view} arg={route.arg} /></LiveWorkbench>;
  else if (active.kind === "none" && active.reason === "owner-empty") content = <Onboarding active={active} />;
  else content = <DemoWorkbench fallback={<Onboarding active={active} />}><ViewFor view={route.view} arg={route.arg} /></DemoWorkbench>;

  return (
    <div className="app">
      <a href="#main" className="skip t-tab">Skip to the workbench</a>
      <TopBar view={route.view} />
      <main id="main" tabIndex={-1} className={`main ${entering ? "entering" : ""}`}>{content}</main>
      <Panes view={route.view} />
      <BottomNav view={route.view} />
    </div>
  );
}

function ViewFor({ view, arg }: { view: View; arg?: string }) {
  const wb = useWorkbench();
  if (view === "inspect") return <InspectView pinned={arg} />;
  if (view === "briefing") return <Briefing sub={wb.sub} demo={wb.mode === "demo"} concepts={wb.concepts} />;
  return <SteerBench />;
}

/** The final layout with empty frames while sign-in resolves: no loader screen, no layout jump. */
function LoadingBench() {
  return (
    <div className="bench" aria-busy="true">
      {["a-list", "a-stage", "a-details", "a-dock"].map((a) => <div key={a} className={`panel ${a}`} />)}
    </div>
  );
}
