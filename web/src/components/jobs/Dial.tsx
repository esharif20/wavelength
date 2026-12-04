import { memo, useRef, useState, type ReactNode } from "react";
import { graduationsOf, majorOf, numeralOf } from "../../lib/hud";
import { sounds } from "../../lib/sound/sounds";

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
  // Spaceship S3: the readout is live (orange) while the pointer holds the dial, then settles to ink.
  const [live, setLive] = useState(false);
  const st = steps ? (max - min) / (steps - 1) : step;
  const clamp = (v: number) => Math.min(max, Math.max(min, Math.round((v - min) / st) * st + min));
  const frac = (value - min) / (max - min);
  // One reading per dial (final-live): a value text that already carries a number ("Interests ×1.85") is the
  // reading, so the numeral readout and the scale's numbers would only disagree with it.
  const numeric = /\d/.test(valueText);
  const set = (v: number) => { const c = +clamp(v).toFixed(4); if (c !== value) onChange(c); return c; };

  const drag = (e: React.PointerEvent) => {
    if (disabled || !track.current) return;
    const el = track.current;
    el.setPointerCapture?.(e.pointerId);
    // The track's box is read once on press: a read per move forced a layout after each re-render (lag trace).
    const r = el.getBoundingClientRect();
    const at = (x: number) => min + ((x - r.left) / (r.width || 1)) * (max - min);
    let last = set(at(e.clientX));
    let major = majorOf((last - min) / (max - min));
    setLive(true);
    sounds.latch(true, e.clientX + scrollX);
    const move = (ev: PointerEvent) => {
      last = set(at(ev.clientX));
      // A click as the thumb crosses a numbered graduation (Spaceship's ruler); a stepped dial's owner sounds its steps.
      const m = majorOf((last - min) / (max - min));
      if (m !== major && !steps) sounds.step(m, 4, ev.clientX + scrollX);
      major = m;
    };
    const up = (ev: PointerEvent) => { removeEventListener("pointermove", move); removeEventListener("pointerup", up); setLive(false); sounds.latch(false, ev.clientX + scrollX); onCommit?.(last); };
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
    if (e.key in map) {
      e.preventDefault();
      const v = set(map[e.key]);
      // The same click a pointer crossing makes (a11y parity); a stepped dial's owner sounds its steps.
      if (!steps && v !== value) sounds.step(majorOf((v - min) / (max - min)), 4, innerWidth / 2);
      onCommit?.(v);
    }
  };

  return (
    <div className="dial">
      <span><span id={`${id}-label`} className="t-label">{label}</span>{help}</span>
      {/* One line: wrapping as the value text grows mid-drag moved the track under the pointer (lag trace). */}
      <span className="flex items-baseline gap-2" aria-hidden="true">
        <span className={`t-body min-w-0 flex-1 truncate font-semibold ${numeric ? "dial-value" : "text-ink-strong"}`} title={valueText} data-live={(numeric && live) || undefined}>{valueText}</span>
        {!numeric && <span className="dial-readout t-data flex-none" data-live={live || undefined}>{numeralOf(value)}</span>}
      </span>
      {/* Thumb and fill move by --p alone (translate / scale, in the track's container units): a drag restyles, it
          never lays out. */}
      <div ref={track} className={`dial-track ${disabled ? "is-off" : ""}`} onPointerDown={drag} style={{ "--p": +frac.toFixed(4) } as React.CSSProperties}>
        {!steps && <Graduations />}
        <div className="dial-fill" />
        {steps && Array.from({ length: steps }, (_, i) => (
          <span key={i} className={`dial-tick ${marks?.[i] ? `is-${marks[i]}` : ""}`} style={{ left: `${(i / (steps - 1)) * 100}%` }} aria-hidden="true" />
        ))}
        <div role="slider" tabIndex={disabled ? -1 : 0} aria-labelledby={`${id}-label`} aria-valuemin={min} aria-valuemax={max} aria-valuenow={value}
          aria-valuetext={valueText} aria-disabled={disabled || undefined} onKeyDown={key} aria-busy={pending || undefined}
          className={`dial-thumb ${pending ? "is-pending" : ""} ${ghost ? "ghost-nudge" : ""}`} onAnimationEnd={ghost ? onGhostDone : undefined} />
      </div>
      {!steps && !numeric && <Numerals min={min} max={max} />}
      {/* The short end keeps one line; a long end (a target role) wraps flush right instead of squeezing both. */}
      <div className="flex justify-between gap-4 t-meta" aria-hidden="true"><span className="shrink-0">{left}</span><span className="text-right">{right}</span></div>
    </div>
  );
}

/** 40 graduations, every tenth major (Spaceship's knob ruler, laid flat). Drawn once: nothing in it moves. */
const Graduations = memo(function Graduations() {
  return (
    <svg className="dial-grad" viewBox="0 0 1000 10" preserveAspectRatio="none" aria-hidden="true">
      {graduationsOf(0, 1).map((g) => (
        <line key={g.at} className={g.major ? "is-major" : undefined} x1={g.at * 1000} x2={g.at * 1000} y1={0} y2={g.major ? 10 : 5} vectorEffect="non-scaling-stroke" />
      ))}
    </svg>
  );
});

/** The numbered majors' values, under the track. */
const Numerals = memo(function Numerals({ min, max }: { min: number; max: number }) {
  return (
    <div className="dial-numerals t-data" aria-hidden="true">
      {graduationsOf(min, max).filter((g) => g.label !== undefined).map((g) => <span key={g.at} style={{ left: `${g.at * 100}%` }}>{g.label}</span>)}
    </div>
  );
});
