import { useNewBuild } from "../../lib/buildcheck";
import { useAutoTitles } from "../../lib/autotip";
import { useSettleOnResize } from "../../lib/settle";
import type { ReactNode } from "react";
import { href, navigate, radarOf, RADAR_LABEL, RADAR_VIEWS, RADARS, VIEW_LABEL, type Radar, type View } from "../../lib/route";
import { setTheme, useTheme } from "../../lib/theme";
import { SoundToggle } from "../stream";
import { TOUR, useTour } from "../../lib/tour";
import { Segment } from "../bits";
import { AccountBar } from "../Account";
import { replayTour } from "../jobs/JobsTour";
import { BriefIcon, InboxIcon, InspectIcon, LabIcon, Moon, ProfileIcon, QueueIcon, SearchIcon, SteerIcon, Sun, TailorIcon } from "./Icons";

/** 28px mark: a two-cycle sine (the wavelength) inside PE-style crop marks. */
export function BrandMark({ size = 28 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 28 28" aria-hidden="true" className="flex-none text-ink">
      <path d="M1 6V1h5M22 1h5v5M27 22v5h-5M6 27H1v-5" fill="none" stroke="var(--line)" strokeWidth="1" />
      <path d="M5 14c1.5-5 3-5 4.5 0s3 5 4.5 0 3-5 4.5 0 3 5 4.5 0" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" />
    </svg>
  );
}

const VIEW_ICON: Record<View, (p: { size?: number }) => ReactNode> = {
  steer: SteerIcon, inspect: InspectIcon, lab: LabIcon, briefing: BriefIcon,
  jobs: InboxIcon, search: SearchIcon, queue: QueueIcon, tailor: TailorIcon, capture: QueueIcon, profile: ProfileIcon,
};
const SUBTITLE: Record<Radar, string> = {
  research: "Subscribe to meaning. Steer it. See why it reached you.",
  job: "Jobs matched to your CV. See why each one fits, then tailor and apply.",
};

/** Which Radar the shell shows. A radio choice, so a segment; each Radar opens on its first view. */
export function RadarSwitch({ view }: { view: View }) {
  return (
    <Segment label="Radar" value={radarOf(view)} items={RADARS.map((r) => ({ value: r, label: RADAR_LABEL[r] }))}
      onChange={(r) => navigate(RADAR_VIEWS[r as Radar][0])} />
  );
}

export function TopBar({ view }: { view: View }) {
  const newBuild = useNewBuild();
  // The top bar is on every page once: truncated text anywhere reads whole on hover (lib/autotip).
  useAutoTitles();
  useSettleOnResize();
  return (
    <header className="topbar">
      <div className="flex min-w-0 items-center gap-3">
        <BrandMark />
        <div className="min-w-0">
          <h1 className="t-brand m-0 brand-size">Wavelength</h1>
        </div>
        <RadarSwitch view={view} />
        {/* Only where the whole bar fits on one line beside it: at 1920 it wrapped to two (final-live). */}
        <p className="t-meta m-0 hidden whitespace-nowrap min-[2200px]:block">{SUBTITLE[radarOf(view)]}</p>
      </div>
      <nav aria-label="Views" className="viewnav">
        {RADAR_VIEWS[radarOf(view)].map((v) => (
          <a key={v} href={href(v)} aria-current={v === view ? "page" : undefined} className="t-tab">{VIEW_LABEL[v]}</a>
        ))}
      </nav>
      <div className="ml-auto flex items-center gap-3">
        {radarOf(view) === "research" && <TourCard />}
        {radarOf(view) === "job" && (
          <button type="button" className="btn ghost t-tab hide-phone" onClick={() => { if (view !== "jobs") navigate("jobs"); replayTour(); }}>Take the tour</button>
        )}
        {newBuild && <button type="button" className="pill match t-label" onClick={() => location.reload()}>New version · Reload</button>}
        <span className="hide-phone"><AccountBar /></span>
        <SoundToggle />
        <ThemeSwitch />
      </div>
    </header>
  );
}

export function TourCard() {
  const { done } = useTour();
  const n = done.length;
  return (
    <a href={href("steer") } onClick={() => setTimeout(() => document.getElementById("tour")?.focus(), 0)}
      className="tourcard hide-phone">
      <span className="t-label">Tour</span>{" "}
      <span className="flex gap-[2px]" aria-hidden="true">
        {TOUR.map((s) => <span key={s.id} className="h-[6px] w-[22px]" style={{ background: done.includes(s.id) ? "var(--match)" : "var(--line-mid)" }} />)}
      </span>
      {" "}<span className="t-data">{n}/{TOUR.length}</span><span className="sr-only"> steps done</span>
    </a>
  );
}

export function ThemeSwitch() {
  const theme = useTheme();
  return (
    <Segment
      label="Theme" value={theme}
      items={[
        { value: "light", label: <><Sun size={14} /><span className="sr-only">Light</span></> },
        { value: "dark", label: <><Moon size={14} /><span className="sr-only">Dark</span></> },
      ]}
      onChange={(v) => {
        const btn = document.querySelector<HTMLElement>(`[aria-label="Theme"] [aria-checked="false"]`);
        const r = btn?.getBoundingClientRect();
        setTheme(v as "light" | "dark", r ? { x: r.left + r.width / 2, y: r.top + r.height / 2 } : undefined);
      }}
    />
  );
}

/** Phone: 56px bottom nav plus the safe area. */
export function BottomNav({ view }: { view: View }) {
  return (
    <nav aria-label="Views" className="bottomnav">
      {RADAR_VIEWS[radarOf(view)].map((v) => {
        const Icon = VIEW_ICON[v];
        return (
          <a key={v} href={href(v)} aria-current={v === view ? "page" : undefined}>
            <Icon size={20} />
            <span>{VIEW_LABEL[v]}</span>
          </a>
        );
      })}
    </nav>
  );
}
