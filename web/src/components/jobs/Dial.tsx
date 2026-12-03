import { useRef, type ReactNode } from "react";

/**
 * A horizontal slider between two named ends (My CV ↔ Target role, Me ↔ Job). Continuous, or stepped when
 * `steps` is set, with a tick per step. role=slider with arrows, Page keys, Home/End; the track is the hit area.
 */
export function Dial({ id, label, help, ghost, onGhostDone, value, onChange, onCommit, min = 0, max = 1, step = 0.05, steps, left, right, valueText, disabled, marks, pending }: {
  id: string; label: string; /** A "?" beside the label, outside the slider's accessible name. */ help?: ReactNode; /** A one-time nudge of the thumb, to show it moves. */ ghost?: boolean; onGhostDone?(): void; value: number; onChange(v: number): void; onCommit?(v: number): void;
  min?: number; max?: number; step?: number; steps?: number; left: string; right: string; valueText: string; disabled?: boolean;
  /** Optional per-step marks (e.g. a guard failure) drawn under the ticks. */
  marks?: (null | "fault" | "warn")[];
  /** A ready ring on the thumb while what the dial moves through is still being written. */
  pending?: boolean;
}) {
  const track = useRef<HTMLDivElement>(null);
  const st = steps ? (max - min) / (steps - 1) : step;
  const clamp = (v: number) => Math.min(max, Math.max(min, Math.round((v - min) / st) * st + min));
  const pct = ((value - min) / (max - min)) * 100;
  const set = (v: number) => { const c = +clamp(v).toFixed(4); if (c !== value) onChange(c); return c; };

  const drag = (e: React.PointerEvent) => {
    if (disabled || !track.current) return;
    const el = track.current;
    el.setPointerCapture?.(e.pointerId);
    // The track's box is read once on press: a read per move forced a layout after each re-render (lag trace).
    const r = el.getBoundingClientRect();
    const at = (x: number) => min + ((x - r.left) / (r.width || 1)) * (max - min);
    let last = set(at(e.clientX));
    const move = (ev: PointerEvent) => { last = set(at(ev.clientX)); };
    const up = () => { removeEventListener("pointermove", move); removeEventListener("pointerup", up); onCommit?.(last); };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
  };
  const key = (e: React.KeyboardEvent) => {
    if (disabled) return;
    const big = steps ? st : st * 4;
    const map: Record<string, number> = {
      ArrowRight: value + st, ArrowUp: value + st, ArrowLeft: value - st, ArrowDown: value - st,
      PageUp: value + big, PageDown: value - big, Home: min, End: max,
    };
    // set() must run even without onCommit; an optional call would skip evaluating its argument.
    if (e.key in map) { e.preventDefault(); const v = set(map[e.key]); onCommit?.(v); }
  };

  return (
    <div className="dial">
      <span><span id={`${id}-label`} className="t-label">{label}</span>{help}</span>
      {/* One line: wrapping as the value text grows mid-drag moved the track under the pointer (lag trace). */}
      <span className="t-body block truncate font-semibold text-ink-strong" aria-hidden="true" title={valueText}>{valueText}</span>
      <div ref={track} className={`dial-track ${disabled ? "is-off" : ""}`} onPointerDown={drag}>
        <div className="dial-fill" style={{ width: `${pct}%` }} />
        {steps && Array.from({ length: steps }, (_, i) => (
          <span key={i} className={`dial-tick ${marks?.[i] ? `is-${marks[i]}` : ""}`} style={{ left: `${(i / (steps - 1)) * 100}%` }} aria-hidden="true" />
        ))}
        <div role="slider" tabIndex={disabled ? -1 : 0} aria-labelledby={`${id}-label`} aria-valuemin={min} aria-valuemax={max} aria-valuenow={value}
          aria-valuetext={valueText} aria-disabled={disabled || undefined} onKeyDown={key} aria-busy={pending || undefined}
          className={`dial-thumb ${pending ? "is-pending" : ""} ${ghost ? "ghost-nudge" : ""}`} onAnimationEnd={ghost ? onGhostDone : undefined} style={{ left: `${pct}%` }} />
      </div>
      {/* The short end keeps one line; a long end (a target role) wraps flush right instead of squeezing both. */}
      <div className="flex justify-between gap-4 t-meta" aria-hidden="true"><span className="shrink-0">{left}</span><span className="text-right">{right}</span></div>
    </div>
  );
}
