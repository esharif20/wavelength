import { useEffect, useState } from "react";
import { useSession } from "./lib/session";
import { SteerView } from "./components/SteerView";
import { Inspector } from "./components/Inspector";
import { Briefing } from "./components/Briefing";
import { Lab } from "./components/Lab";
import { useDeliveries } from "./lib/hooks";
import { AccountBar, Onboarding, useActiveSubscription } from "./components/Account";

const TABS = ["Steer", "Inspector", "Lab", "Briefing"] as const;
type Tab = (typeof TABS)[number];

export function App() {
  const { api } = useSession();
  const [tab, setTab] = useState<Tab>("Steer");
  const [dark, setDark] = useState(() => document.documentElement.dataset.theme === "dark");
  const active = useActiveSubscription();

  // Opening the app wakes the scale-to-zero services so the first Event doesn't pay every cold start.
  useEffect(() => { api.wake().catch(() => {}); }, [api]);

  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    localStorage.setItem("wl-theme", dark ? "dark" : "light");
  }, [dark]);

  return (
    <div className="grid min-h-full grid-rows-[auto_1fr] gap-3 p-4 lg:h-full lg:p-6">
      <header className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <h1 className="m-0 text-xl font-bold tracking-tight">Wavelength</h1>
        <nav role="tablist" aria-label="Views" className="flex flex-wrap gap-1">
          {TABS.map((t) => (
            <button
              key={t} role="tab" aria-selected={tab === t} onClick={() => setTab(t)}
              className={`border-0 px-3 py-1.5 text-sm ${tab === t ? "bg-ink text-ground" : "bg-transparent text-soft hover:text-ink"}`}
            >{t}</button>
          ))}
        </nav>
        <div className="flex flex-wrap items-center gap-3 lg:ml-auto">
          <AccountBar />
          <button type="button" onClick={() => setDark((d) => !d)} aria-pressed={dark} className="border-0 bg-transparent text-sm text-soft hover:text-ink">
            {dark ? "Light" : "Dark"}
          </button>
        </div>
      </header>
      <main className="lg:min-h-0">
        {tab === "Lab" ? <Lab /> : active.kind !== "ready" ? <Onboarding active={active} /> : tab === "Steer" ? <SteerView sub={active.sub} /> : tab === "Inspector" ? <InspectorTab subId={active.sub.id} /> : <Briefing sub={active.sub} />}
      </main>
    </div>
  );
}

function InspectorTab({ subId }: { subId: string }) {
  const { deliveries } = useDeliveries(subId);
  return <Inspector deliveries={deliveries} />;
}
