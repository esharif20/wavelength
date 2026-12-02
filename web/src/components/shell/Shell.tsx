import type { ReactNode } from "react";
import { href, VIEWS, VIEW_LABEL, type View } from "../../lib/route";
import { setTheme, useTheme } from "../../lib/theme";
import { TOUR, useTour } from "../../lib/tour";
import { Segment } from "../bits";
import { AccountBar } from "../Account";
import { BriefIcon, InspectIcon, LabIcon, Moon, SteerIcon, Sun } from "./Icons";

/** 28px mark: a two-cycle sine (the wavelength) inside PE-style crop marks. */
export function BrandMark({ size = 28 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 28 28" aria-hidden="true" className="flex-none text-ink">
      <path d="M1 6V1h5M22 1h5v5M27 22v5h-5M6 27H1v-5" fill="none" stroke="var(--line)" strokeWidth="1" />
      <path d="M5 14c1.5-5 3-5 4.5 0s3 5 4.5 0 3-5 4.5 0 3 5 4.5 0" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" />
    </svg>
  );
}

const VIEW_ICON: Record<View, (p: { size?: number }) => ReactNode> = { steer: SteerIcon, inspect: InspectIcon, lab: LabIcon, briefing: BriefIcon };

export function TopBar({ view }: { view: View }) {
  return (
    <header className="topbar">
      <div className="flex min-w-0 items-center gap-3">
        <BrandMark />
        <div className="min-w-0">
          <h1 className="t-brand m-0 brand-size">Wavelength</h1>
        </div>
        <p className="t-meta m-0 hidden truncate xl:block">Subscribe to meaning. Steer it. See why it reached you.</p>
      </div>
      <nav aria-label="Views" className="viewnav">
        {VIEWS.map((v) => (
          <a key={v} href={href(v)} aria-current={v === view ? "page" : undefined} className="t-tab">{VIEW_LABEL[v]}</a>
        ))}
      </nav>
      <div className="ml-auto flex items-center gap-3">
        <TourCard />
        <span className="hide-phone"><AccountBar /></span>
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
      className="tourcard hide-phone" aria-label={`Tour, ${n} of ${TOUR.length} steps done`}>
      <span className="t-label">Tour</span>
      <span className="flex gap-[2px]" aria-hidden="true">
        {TOUR.map((s) => <span key={s.id} className="h-[6px] w-[22px]" style={{ background: done.includes(s.id) ? "var(--match)" : "var(--line-mid)" }} />)}
      </span>
      <span className="t-data">{n}/{TOUR.length}</span>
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
      {VIEWS.map((v) => {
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
