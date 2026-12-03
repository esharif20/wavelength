// One drawn icon set: 24x24, 1.75 stroke, currentColor. Decorative unless the caller names it.
import type { ReactNode, SVGProps } from "react";

function I({ children, size = 16, ...p }: { children: ReactNode; size?: number } & SVGProps<SVGSVGElement>) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75}
      strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false" {...p}>
      {children}
    </svg>
  );
}
type P = { size?: number; className?: string };

export const Play = (p: P) => <I {...p}><path d="M7 5v14l12-7z" fill="currentColor" /></I>;
export const Pause = (p: P) => <I {...p}><path d="M8 5v14M16 5v14" /></I>;
export const StepIcon = (p: P) => <I {...p}><path d="M6 5v14l9-7zM18 5v14" /></I>;
export const Back = (p: P) => <I {...p}><path d="M15 6l-6 6 6 6" /></I>;
export const Reset = (p: P) => <I {...p}><path d="M4 12a8 8 0 1 0 2.4-5.7M4 4v4h4" /></I>;
export const Undo = (p: P) => <I {...p}><path d="M9 14L4 9l5-5" /><path d="M4 9h10a6 6 0 0 1 0 12h-3" /></I>;
export const Stop = (p: P) => <I {...p}><rect x="6" y="6" width="12" height="12" fill="currentColor" /></I>;
export const External = (p: P) => <I {...p}><path d="M14 4h6v6M20 4l-9 9M18 14v6H4V6h6" /></I>;
export const Arrow = (p: P) => <I {...p}><path d="M5 12h14M13 6l6 6-6 6" /></I>;
export const Chevron = (p: P) => <I {...p}><path d="M9 6l6 6-6 6" /></I>;
export const Sun = (p: P) => <I {...p}><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" /></I>;
export const Moon = (p: P) => <I {...p}><path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z" /></I>;
export const Menu = (p: P) => <I {...p}><path d="M4 7h16M4 12h16M4 17h16" /></I>;
export const Close = (p: P) => <I {...p}><path d="M6 6l12 12M18 6L6 18" /></I>;
export const Copy = (p: P) => <I {...p}><rect x="8" y="8" width="12" height="12" /><path d="M16 8V4H4v12h4" /></I>;
export const Expand = (p: P) => <I {...p}><path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" /></I>;
export const Keyboard = (p: P) => <I {...p}><rect x="3" y="6" width="18" height="12" /><path d="M7 10h.01M11 10h.01M15 10h.01M7 14h10" /></I>;
export const Eye = (p: P) => <I {...p}><path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></I>;

// View icons (bottom nav).
export const SteerIcon = (p: P) => <I {...p}><path d="M12 3l8 5v8l-8 5-8-5V8z" /><path d="M12 8l4 3-2 5h-4l-2-5z" /></I>;
export const InspectIcon = (p: P) => <I {...p}><circle cx="5" cy="12" r="2" /><circle cx="19" cy="6" r="2" /><circle cx="19" cy="18" r="2" /><path d="M7 12h5l5-5M12 12l5 5" /></I>;
export const LabIcon = (p: P) => <I {...p}><path d="M4 20h16M6 16l4-6 4 3 5-8" /></I>;
export const InboxIcon = (p: P) => <I {...p}><path d="M3 13l3-8h12l3 8v6H3z" /><path d="M3 13h5l1 3h6l1-3h5" /></I>;
export const QueueIcon = (p: P) => <I {...p}><rect x="3" y="4" width="5" height="16" /><rect x="10" y="4" width="5" height="10" /><rect x="17" y="4" width="4" height="6" /></I>;
export const TailorIcon = (p: P) => <I {...p}><path d="M4 20l4-1 11-11-3-3L5 16z" /><path d="M14 7l3 3" /></I>;
export const ProfileIcon = (p: P) => <I {...p}><circle cx="12" cy="8" r="4" /><path d="M4 21c1-4 4-6 8-6s7 2 8 6" /></I>;
export const Upload = (p: P) => <I {...p}><path d="M12 16V4M7 9l5-5 5 5M4 20h16" /></I>;
export const Download = (p: P) => <I {...p}><path d="M12 4v12M7 11l5 5 5-5M4 20h16" /></I>;
export const Check = (p: P) => <I {...p}><path d="M5 12l5 5 9-10" /></I>;
export const SearchIcon = (p: P) => <I {...p}><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></I>;
export const Plus = (p: P) => <I {...p}><path d="M12 5v14M5 12h14" /></I>;
export const BriefIcon = (p: P) => <I {...p}><path d="M5 3h10l4 4v14H5z" /><path d="M9 11h6M9 15h6" /></I>;

// Feed sources: not coloured, 12px in --ink-soft.
export function SourceGlyph({ source, size = 12 }: { source: string; size?: number }) {
  if (source === "github") return <I size={size}><circle cx="6" cy="6" r="2" /><circle cx="6" cy="18" r="2" /><circle cx="18" cy="8" r="2" /><path d="M6 8v8M18 10c0 4-6 3-10 6" /></I>;
  if (source === "hn") return <I size={size}><rect x="3" y="3" width="18" height="18" /><path d="M8 7l4 6 4-6M12 13v5" /></I>;
  return <I size={size}><path d="M6 3h9l4 4v14H6z" /><path d="M9 9h6M9 13h6M9 17h4" /></I>;
}

// Inspector node glyphs (§7.5.1).
export function NodeGlyph({ kind, size = 24 }: { kind: string; size?: number }) {
  switch (kind) {
    case "ingest": return <I size={size}><path d="M6 4h10l3 3v11H6z" /><path d="M4 7v13h12" /><path d="M9 9h6M9 12h6" /></I>;
    case "embedder": return <I size={size}>{[6, 12, 18].flatMap((x) => [6, 12, 18].map((y) => <circle key={`${x}${y}`} cx={x} cy={y} r="1.4" fill="currentColor" />))}</I>;
    case "router": return <I size={size}><path d="M4 12h6l6-6h4M10 12l6 6h4M10 12h10" /></I>;
    case "api": return <I size={size}><path d="M6 3h9l4 4v14H6z" /><path d="M9 13l2 2 4-4" /></I>;
    default: return <I size={size}><circle cx="12" cy="12" r="8" /><circle cx="12" cy="12" r="2" /><path d="M12 4v3M12 17v3M4 12h3M17 12h3" /></I>;
  }
}
