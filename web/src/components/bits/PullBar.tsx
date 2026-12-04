// PullBar: a signed meter for one steering axis (Cover's job axes and Style; Tailor reuses it). Zero is the centre.
// The requested pull is a thumb the owner drags; the measured position is a fill from the centre that animates to
// where the text actually is, with the last change beside it. Nothing is asked while the thumb moves: onCommit fires
// on release (or Enter), once. A theme with no evidence is a "gap": shown, never a dial.
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

export type PullBarProps = {
  label: string;
  /** -1 to 1: where the owner asked the text to be (the thumb). */
  requested: number;
  /** -1 to 1: where the text measures now (the fill), or null while unknown. */
  measured?: number | null;
  /** The measured change of the last steer (shown signed), or null. Within `deadBand` it reads as no change. */
  delta?: number | null;
  deadBand?: number;
  /** Shown under the label: what the axis would draw on (an evidence bullet), or why it is a gap. */
  hint?: string;
  gap?: boolean;
  busy?: boolean;
  disabled?: boolean;
  /** The pull snaps to these on release (the server's prompt bands). */
  stops?: number[];
  onCommit?: (v: number) => void;
  /** The thumb moved to a new stop (no model call is ever made from here). */
  onMove?: (v: number) => void;
  onHover?: (on: boolean) => void;
  /** "centre" (default): signed, -1 to 1, zero in the middle. "start": 0 to 1 from the left (Tailor's Me ↔ Job). */
  origin?: "centre" | "start";
  /** Words at the two ends of the track, shown (Tailor: "Me", "Job"). */
  ends?: [string, string];
  /** A short tooltip on the track. */
  title?: string;
  /** How the value reads to a screen reader (default "asked +0.50"). */
  valueText?: (v: number) => string;
  /** How the delta reads (default signed, two decimals; Tailor shows points on its 0 to 100 scale). */
  fmt?: (v: number) => string;
};

const STOPS = [-1, -0.5, 0, 0.5, 1];
const snapTo = (v: number, stops: number[]) => stops.reduce((a, b) => (Math.abs(b - v) < Math.abs(a - v) ? b : a));
/** Marks the page while a bar is dragged, so looping decoration beside it (the Cover playhead hint) can pause. */
const dragging = (on: boolean) => { document.documentElement.toggleAttribute("data-dragging", on); };
const signed = (v: number) => `${v > 0 ? "+" : v < 0 ? "−" : "±"}${Math.abs(v).toFixed(2)}`;

export function PullBar({ label, requested, measured = null, delta = null, deadBand = 0, hint, gap, busy, disabled, stops = STOPS, onCommit, onMove, onHover, origin = "centre", ends, title, valueText, fmt = signed }: PullBarProps) {
  const start = origin === "start";
  const lo = start ? 0 : -1;
  const clampV = (v: number) => Math.max(lo, Math.min(1, v));
  const pct = (v: number) => (start ? clampV(v) * 100 : 50 + clampV(v) * 50);
  const track = useRef<HTMLDivElement>(null);
  const thumb = useRef<HTMLSpanElement>(null);
  // The track's box is read once per drag: read on every move, it forced a layout each time (the last move had
  // just moved the thumb).
  const drag = useRef<{ v: number; stop: number; box: DOMRect } | null>(null);
  const [kb, setKb] = useState<number | null>(null);
  const shown = kb ?? requested;

  // The thumb moves on every pointer move by a custom property its translate reads (index.css), so a move is a
  // style change on one composited element: no layout, no paint, no React render. React hears only a new stop.
  const place = (v: number) => { thumb.current?.style.setProperty("--at", String(pct(v) / 100)); };
  useEffect(() => place(shown));
  useEffect(() => () => { if (drag.current) dragging(false); }, []);

  if (gap) {
    return (
      <div className="pullbar" data-gap="" title={hint}>
        <span className="pullbar-label">{label}</span>
        <span className="pill warn">gap</span>
        {hint && <span className="pullbar-hint">{hint}</span>}
      </div>
    );
  }

  const at = (e: PointerEvent, r: DOMRect = drag.current?.box ?? track.current!.getBoundingClientRect()) => {
    const f = r.width ? (e.clientX - r.left) / r.width : 0;
    return clampV(start ? f : f * 2 - 1);
  };
  const still = disabled || busy;
  const within = delta !== null && Math.abs(delta) < deadBand;
  const m = measured === null ? null : clampV(measured);
  return (
    <div className="pullbar" data-busy={busy ? "" : undefined} data-origin={origin} onPointerEnter={() => onHover?.(true)} onPointerLeave={() => onHover?.(false)}>
      <span className="pullbar-label">{label}</span>
      <div ref={track} className="pullbar-track" role="slider" tabIndex={still ? -1 : 0} aria-label={label} aria-disabled={still || undefined}
        aria-valuemin={lo} aria-valuemax={1} aria-valuenow={shown} title={title}
        aria-valuetext={valueText ? valueText(shown) : `asked ${signed(shown)}${m === null ? "" : `, measured ${signed(m)}`}`}
        onPointerDown={(e) => {
          if (still) return;
          e.stopPropagation();
          e.currentTarget.setPointerCapture?.(e.pointerId);
          const box = e.currentTarget.getBoundingClientRect();
          const v = at(e, box);
          drag.current = { v, stop: snapTo(v, stops), box };
          dragging(true);
          place(v);
        }}
        onPointerMove={(e) => {
          if (!drag.current) return;
          e.stopPropagation();
          const v = at(e);
          place(v);
          const s = snapTo(v, stops);
          if (s !== drag.current.stop) onMove?.(s);
          drag.current = { ...drag.current, v, stop: s };
        }}
        onPointerUp={(e) => {
          const d = drag.current;
          drag.current = null;
          if (!d) return;
          dragging(false);
          e.stopPropagation();
          place(d.stop);
          if (d.stop !== requested) onCommit?.(d.stop);
        }}
        onPointerCancel={() => { if (drag.current) dragging(false); drag.current = null; place(requested); }}
        onKeyDown={(e: KeyboardEvent) => {
          if (still) return;
          const i = stops.indexOf(snapTo(shown, stops));
          const next = e.key === "ArrowRight" || e.key === "ArrowUp" ? stops[Math.min(stops.length - 1, i + 1)]
            : e.key === "ArrowLeft" || e.key === "ArrowDown" ? stops[Math.max(0, i - 1)] : e.key === "Home" ? 0 : null;
          if (next !== null) { e.preventDefault(); setKb(next); onMove?.(next); return; }
          if (e.key === "Enter" && kb !== null) { e.preventDefault(); if (kb !== requested) onCommit?.(kb); setKb(null); }
          if (e.key === "Escape" && kb !== null) { e.preventDefault(); setKb(null); }
        }}
        onBlur={() => setKb(null)}>
        {!start && <span className="pullbar-zero" aria-hidden="true" />}
        {ends && <><span className="pullbar-end" data-at="start" aria-hidden="true">{ends[0]}</span><span className="pullbar-end" data-at="end" aria-hidden="true">{ends[1]}</span></>}
        {m !== null && <span className="pullbar-fill" aria-hidden="true" data-sign={start ? "start" : m < 0 ? "-" : "+"}
          style={{ transform: `scaleX(${Math.abs(m)})` }} />}
        <span ref={thumb} className="pullbar-thumb" aria-hidden="true" />
      </div>
      <span className="pullbar-delta" data-dead={within ? "" : undefined}>
        {busy ? "…" : delta === null ? "" : within ? "no change" : fmt(delta)}
      </span>
      {hint && <span className="pullbar-hint">{hint}</span>}
    </div>
  );
}
