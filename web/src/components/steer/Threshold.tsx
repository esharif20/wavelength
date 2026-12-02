import { useRef } from "react";
import { Figure } from "../bits";

const MIN = 0.3, MAX = 0.95;
const clamp = (v: number) => Math.round(Math.min(MAX, Math.max(MIN, v)) * 100) / 100;

/**
 * The bar. A custom slider (the native range was the one browser-looking control on the page): a track with
 * the current bar as a tick and a rolling readout. Arrows ±0.01, Shift ±0.05, PageUp/Down ±0.05, Home/End.
 */
export function Threshold({ value, onChange, onCommit, scores = [] }: {
  value: number; onChange(v: number): void; onCommit?(): void; scores?: number[];
}) {
  const track = useRef<HTMLDivElement>(null);
  const pct = ((value - MIN) / (MAX - MIN)) * 100;
  const fromX = (x: number) => {
    const r = track.current!.getBoundingClientRect();
    return clamp(MIN + ((x - r.left) / r.width) * (MAX - MIN));
  };
  const down = (e: React.PointerEvent) => {
    e.preventDefault();
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
    (e.currentTarget as HTMLElement).focus();
    onChange(fromX(e.clientX));
    const move = (ev: PointerEvent) => onChange(fromX(ev.clientX));
    const up = () => { removeEventListener("pointermove", move); removeEventListener("pointerup", up); onCommit?.(); };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
  };
  const key = (e: React.KeyboardEvent) => {
    const step = e.shiftKey ? 0.05 : 0.01;
    const next: Record<string, number> = {
      ArrowRight: value + step, ArrowUp: value + step, ArrowLeft: value - step, ArrowDown: value - step,
      PageUp: value + 0.05, PageDown: value - 0.05, Home: MIN, End: MAX,
    };
    if (!(e.key in next)) return;
    e.preventDefault();
    onChange(clamp(next[e.key]));
    onCommit?.();
  };
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3">
      <span className="t-label" id="threshold-label">Threshold</span>
      <div
        ref={track} role="slider" tabIndex={0} aria-labelledby="threshold-label"
        aria-valuemin={MIN} aria-valuemax={MAX} aria-valuenow={value} aria-valuetext={`${value.toFixed(2)}: items scoring this or more are delivered`}
        onPointerDown={down} onKeyDown={key}
        className="relative h-8 cursor-ew-resize touch-none"
      >
        {/* Score marks: where this week's items sit, so the bar's effect is visible before you move it. */}
        <div className="absolute inset-x-0 top-1/2 h-[6px] -translate-y-1/2 bg-tint" style={{ border: "1px solid var(--line-mid)" }}>
          {scores.map((s, i) => {
            const x = ((s - MIN) / (MAX - MIN)) * 100;
            if (x < 0 || x > 100) return null;
            return <span key={i} className="absolute top-0 h-full w-px" style={{ left: `${x}%`, background: s >= value ? "var(--match)" : "var(--ink-faint)" }} />;
          })}
        </div>
        <span className="absolute top-1/2 h-5 w-[3px] -translate-x-1/2 -translate-y-1/2 bg-primary" style={{ left: `${pct}%` }} />
      </div>
      <span className="t-data text-[15px] text-ink-strong" aria-hidden="true"><Figure value={value} /></span>
    </div>
  );
}
