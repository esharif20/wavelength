// One adapter per React Bits pick. Call sites use these, so the skill overrides (no bounce, no blur, token
// colours, 2px structural radius) are set once here and the vendored files stay as published.
import { useEffect, useRef, useState, type ReactElement, type ReactNode } from "react";
import Counter from "./Counter";
import ScrubField from "./ScrubField";
import StatusMark, { type StatusMarkStatus } from "./StatusMark";
import RubberSegment, { type RubberSegmentItem } from "./RubberSegment";
import LatticeLoader, { type LatticeStatus } from "./LatticeLoader";
import WarmTooltip, { WarmTooltipGroup } from "./WarmTooltip";
import { useToken } from "../../lib/theme";

/**
 * Rolling figure: score, threshold, ms. No intro roll, no bounce, no blur. At rest it is plain text; the
 * Counter mounts only while a value changes, because its stacked digit strips are ten lines of text to
 * anything that reads the page (find-in-page, copy, layout meters).
 */
// One formatter per decimals: toLocaleString with options builds a new Intl.NumberFormat on every call, and a dial drag
// renders many figures per frame (lag trace, 2026-12-03). Same output.
const figureFormats = new Map<number, Intl.NumberFormat>();
const figureText = (value: number, decimals: number) => {
  let f = figureFormats.get(decimals);
  if (!f) figureFormats.set(decimals, f = new Intl.NumberFormat("en-US", { minimumFractionDigits: decimals, maximumFractionDigits: decimals }));
  return f.format(value);
};

export function Figure({ value, decimals = 2, prefix, suffix, className }: {
  value: number; decimals?: number; prefix?: ReactNode; suffix?: ReactNode; className?: string;
}) {
  const [shown, setShown] = useState(value);
  const [rolling, setRolling] = useState(false);
  const timer = useRef(0);
  // Whole numbers (counts) are always written out: a digit strip caught between 0 and 1 reads as a "-" (e2e-live).
  const roll = decimals > 0;
  useEffect(() => {
    if (!roll) { setShown(value); return; }
    if (value === shown) return;
    setRolling(true);
    // Mount on the old value first, then hand it the new one, so the digits roll rather than appear.
    const raf = requestAnimationFrame(() => setShown(value));
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setRolling(false), 700);
    return () => cancelAnimationFrame(raf);
  }, [value]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => window.clearTimeout(timer.current), []);
  if (!roll || !rolling) {
    const text = figureText(value, decimals);
    return <span className={`t-num inline-flex items-baseline ${className ?? ""}`}>{prefix}{text}{suffix}</span>;
  }
  return (
    <Counter
      value={shown} decimals={decimals} prefix={prefix} suffix={suffix}
      bounce={0} motionBlur={false} intro={false} duration={0.4} fontSize="1em" fontWeight="inherit"
      className={`t-num ${className ?? ""}`}
    />
  );
}

/** Drag-or-type numeric field (Lab form, per-Concept weights). */
export function Scrub(props: {
  label: string; value: number; min: number; max: number; step: number; suffix?: string;
  onChange(v: number): void; onCommit?(v: number): void; disabled?: boolean; className?: string;
}) {
  const accent = useToken("--active", "#1f5fe0");
  const chip = useToken("--tint", "#f1f5fd");
  return <ScrubField {...props} size="sm" showDelta accent={accent} chipColor={chip} />;
}

export type MarkStatus = StatusMarkStatus;
/** Step / hop / run state: ring, progress arc, check or cross. */
const SPOKEN: Record<MarkStatus, string> = { pending: "Pending", running: "In progress", done: "Done", failed: "Failed", cancelled: "Cancelled" };
export function Mark({ status, label, progress, size = 18 }: { status: MarkStatus; label?: ReactNode; progress?: number; size?: number }) {
  // Always labelled, so the mark is never a stray role="img" next to the stage drawing.
  return (
    <StatusMark
      status={status} label={label ?? <span className="sr-only">{SPOKEN[status]}</span>} progress={progress} size={size} strokeWidth={1.75}
      color="var(--active)" doneColor="var(--match)" errorColor="var(--fault)" fontSize={13}
      // "Pending" means not decided yet: a plain empty ring, not the dashed one that reads as loading (impeccable #22).
      idleDash={1}
    />
  );
}

/** Radio-type choice only (speed, Live/Replay, theme). Never for view tabs. */
export function Segment({ items, value, onChange, label, size = "sm", className }: {
  items: RubberSegmentItem[]; value: string; onChange(v: string): void; label: string; size?: "sm" | "md" | "lg"; className?: string;
}) {
  return (
    <RubberSegment
      items={items} value={value} onChange={(v) => onChange(v)} aria-label={label} size={size}
      radius={2} inset={2} stretch={30} squash={1}
      trackColor="var(--tint)" thumbColor="var(--primary)" textColor="var(--ink-soft)" activeTextColor="var(--on-primary)"
      className={`seg ${className ?? ""}`}
    />
  );
}

/** "Working" row with a stopwatch: briefing streaming, run in progress, demo loading. */
export function Working({ status, label, doneLabel, errorLabel, showTimer = true }: {
  status: LatticeStatus; label: string; doneLabel?: string; errorLabel?: string; showTimer?: boolean;
}) {
  return (
    <span className="working inline-flex">
    <LatticeLoader
      status={status} label={label} doneLabel={doneLabel} errorLabel={errorLabel} showTimer={showTimer}
      color="var(--active)" doneColor="var(--match)" errorColor="var(--fault)" fontSize={13} cellSize={4} gap={2}
    />
    </span>
  );
}

/** Tooltip that never holds the only copy of anything. 350 ms in, warm siblings open instantly. */
export function Tip({ content, shortcut, side = "top", children }: {
  content: ReactNode; shortcut?: ReactNode; side?: "top" | "bottom" | "left" | "right"; children: ReactElement<Record<string, unknown>>;
}) {
  return (
    <WarmTooltip content={content} shortcut={shortcut} side={side} delay={350} radius={8} size="sm"
      surfaceColor="var(--ink-strong)" inkColor="var(--panel)">
      {children}
    </WarmTooltip>
  );
}

export { WarmTooltipGroup as TipGroup };
