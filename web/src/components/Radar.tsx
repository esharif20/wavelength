import { useRef, useState, type ReactNode } from "react";
import type { Concept, Weights } from "../lib/types";
import { shortLabel } from "../lib/shortlabel";
import { clampWeight, roundWeight } from "../lib/weights";

/** Radar geometry. Spokes run from the centre; the zero ring sits at R/2 so negative weights have room inward. */
export interface Geom { cx: number; cy: number; r: number }
const TEST_GEOM: Geom = { cx: 270, cy: 220, r: 160 };
export const RADAR_W = 720;
export const RADAR_H = 600;
export const GEOM: Geom = { cx: RADAR_W / 2, cy: RADAR_H / 2, r: 196 };

/** Spoke angle: first Concept at 12 o'clock, clockwise. */
export function spokeAngle(i: number, n: number): number {
  return (i / n) * Math.PI * 2 - Math.PI / 2;
}

/** Weight -> distance from centre along its spoke. 0 sits on the mid ring. */
export function weightToRadius(w: number, max: number, g: Geom = TEST_GEOM): number {
  return g.r / 2 + (w / max) * (g.r / 2);
}

/** Pointer position -> weight, by projecting onto the spoke axis. */
export function pointToWeight(x: number, y: number, angle: number, max: number, g: Geom = TEST_GEOM): number {
  const proj = (x - g.cx) * Math.cos(angle) + (y - g.cy) * Math.sin(angle);
  return ((proj - g.r / 2) / (g.r / 2)) * max;
}

/** Break a long Concept name onto two lines at the space nearest its middle. */
export function splitLabel(name: string): string[] {
  if (name.length <= 12 || !name.includes(" ")) return [name];
  const mid = name.length / 2;
  let best = -1;
  for (let i = 0; i < name.length; i++) if (name[i] === " " && (best < 0 || Math.abs(i - mid) < Math.abs(best - mid))) best = i;
  return [name.slice(0, best), name.slice(best + 1)];
}

/**
 * The two poles of a Concept. Outward is the Concept itself; inward is what pushing away selects. Taken from
 * "A vs B" names, else from the description's ", versus B", else "less".
 */
export function poles(c: Concept): { pos: string; neg: string } {
  const vs = c.name.split(/\s+vs\.?\s+/i);
  if (vs.length === 2) return { pos: vs[0], neg: vs[1] };
  const m = /,?\s+versus\s+(.+?)\.?$/i.exec(c.description ?? "");
  return { pos: c.name, neg: m ? m[1] : "less" };
}

const KEY_STEP = 0.05;
const CHAR_W = 6.2; // condensed 12px sentence case with +0.02em tracking (type-pass: labels are no longer caps)

export interface RadarProps {
  concepts: Concept[];
  weights: Weights;
  onChange(w: Weights): void;
  disabled?: boolean;
  /** Concept ids to highlight (the selected item's largest contributions). */
  highlight?: string[];
  /** Extra SVG drawn above the polygon, in viewBox units (callout leaders, the tour halo). */
  overlay?: ReactNode;
  /** Called when a drag or a key press ends; a key press passes the new weights (the parent has not re-rendered yet). */
  onDragEnd?(w?: Weights): void;
  compact?: boolean;
  /** Rendered px per viewBox unit, so chip text and handles keep their real sizes (12px floor, 14px dots). */
  scale?: number;
}

export function Radar({ concepts, weights, onChange, disabled, highlight = [], overlay, onDragEnd, compact, scale = 1 }: RadarProps) {
  const svg = useRef<SVGSVGElement>(null);
  const [dragging, setDragging] = useState<string | null>(null);
  const [focus, setFocus] = useState<string | null>(null);
  const n = concepts.length;
  const g = GEOM;

  const set = (c: Concept, w: number): Weights => {
    const next = roundWeight(clampWeight(c, w));
    if (next === (weights[c.id] ?? 0)) return weights;
    const all = { ...weights, [c.id]: next };
    onChange(all);
    return all;
  };

  // Track phase is 1:1: the handle follows the pointer projection with no easing (gestures skill).
  const drag = (c: Concept, i: number) => (e: React.PointerEvent) => {
    if (disabled) return;
    const el = svg.current;
    if (!el) return;
    e.preventDefault();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    setDragging(c.id);
    const latest = { w: weights };
    // Read once on press: the radar does not move during a drag, and a read per pointermove after the list's
    // re-render forced a layout each time (lag trace, .tsf/review/lag.md).
    const ctm = el.getScreenCTM();
    const inv = ctm?.inverse();
    const move = (ev: PointerEvent) => {
      if (!inv) return;
      const p = new DOMPoint(ev.clientX, ev.clientY).matrixTransform(inv);
      const next = roundWeight(clampWeight(c, pointToWeight(p.x, p.y, spokeAngle(i, n), c.max_weight, g)));
      if (next === (latest.w[c.id] ?? 0)) return;
      latest.w = { ...latest.w, [c.id]: next };
      onChange(latest.w);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      setDragging(null);
      onDragEnd?.();
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  const key = (c: Concept) => (e: React.KeyboardEvent) => {
    if (disabled) return;
    const w = weights[c.id] ?? 0;
    const step = e.shiftKey ? KEY_STEP * 4 : KEY_STEP;
    const next: Record<string, number> = {
      ArrowRight: w + step, ArrowUp: w + step, ArrowLeft: w - step, ArrowDown: w - step,
      PageUp: w + KEY_STEP * 4, PageDown: w - KEY_STEP * 4, Home: -c.max_weight, End: c.max_weight,
    };
    // set() must run even without an onDragEnd; an optional call would skip evaluating its argument.
    if (e.key === "0") { const all = set(c, 0); onDragEnd?.(all); return; }
    if (e.key in next) {
      e.preventDefault();
      const all = set(c, next[e.key]);
      onDragEnd?.(all);
    }
  };

  const pts = concepts.map((c, i) => {
    const a = spokeAngle(i, n);
    const r = weightToRadius(weights[c.id] ?? 0, c.max_weight, g);
    return [g.cx + r * Math.cos(a), g.cy + r * Math.sin(a)] as const;
  });
  const k = 1 / Math.max(0.3, Math.min(scale || 1, 1.4));
  const fs = (compact ? 14 : 13.5) * k;
  const chips = placeChips(concepts, fs, k, g);

  return (
    <svg
      ref={svg}
      viewBox={`0 0 ${RADAR_W} ${RADAR_H}`}
      className="block h-full w-full touch-none select-none overflow-visible"
      role="group"
      aria-label="Concept weights"
    >
      {/* rings: outer = +max, dashed = 0, inner = -max (the centre) */}
      <circle cx={g.cx} cy={g.cy} r={g.r} fill="var(--panel)" fillOpacity=".6" stroke="var(--line)" />
      <circle cx={g.cx} cy={g.cy} r={g.r / 2} fill="none" stroke="var(--line-mid)" strokeDasharray="4 4" />
      <circle cx={g.cx} cy={g.cy} r={g.r * 0.25} fill="none" stroke="var(--line-soft)" />
      {concepts.map((c, i) => {
        const a = spokeAngle(i, n);
        return <line key={c.id} x1={g.cx} y1={g.cy} x2={g.cx + g.r * Math.cos(a)} y2={g.cy + g.r * Math.sin(a)} stroke="var(--line-soft)" />;
      })}
      {n > 0 && (
        <polygon points={pts.map((p) => p.join(",")).join(" ")} fill="var(--active)" fillOpacity=".10" stroke="var(--active)" strokeWidth="1.75" strokeLinejoin="round" />
      )}
      {chips.map(({ c, x, y, w, h, lines, pushed, cos, sin }) => {
        const lit = highlight.includes(c.id) || dragging === c.id || focus === c.id;
        return (
          <g key={c.id} aria-hidden="true">
            {pushed && <line x1={g.cx + g.r * cos} y1={g.cy + g.r * sin} x2={x - (cos * w) / 2} y2={y - (sin * h) / 2} stroke="var(--line-mid)" />}
            <rect x={x - w / 2} y={y - h / 2} width={w} height={h} rx={8 * k} fill="var(--panel)" stroke={lit ? "var(--active)" : "var(--line-soft)"} />
            <text x={x} y={y - ((lines.length - 1) * (fs + 4 * k)) / 2} textAnchor="middle" dominantBaseline="central"
              fill={lit ? "var(--ink-strong)" : "var(--ink)"} style={{ fontWeight: 700, fontSize: `${fs}px`, lineHeight: 1, fontFamily: "var(--font-cond)", fontStretch: "85%", letterSpacing: ".02em" }}>
              <title>{poles(c).pos}</title>
              {lines.map((l, li) => <tspan key={li} x={x} dy={li === 0 ? 0 : fs + 4 * k}>{l}</tspan>)}
            </text>
          </g>
        );
      })}
      {overlay}
      {concepts.map((c, i) => {
        const a = spokeAngle(i, n);
        const w = weights[c.id] ?? 0;
        const [x, y] = pts[i];
        const active = dragging === c.id || focus === c.id;
        const p = poles(c);
        const inner = g.r * 0.25 - 14 * k;
        return (
          <g key={c.id}>
            {active && (
              <text x={g.cx + inner * Math.cos(a)} y={g.cy + inner * Math.sin(a)} textAnchor="middle" dominantBaseline="central" aria-hidden="true"
                fill="var(--ink-soft)" style={{ fontWeight: 600, fontSize: `${12 * k}px`, lineHeight: 1, fontFamily: "var(--font-cond)", fontStretch: "85%", letterSpacing: ".02em" }}>
                {`← ${shortLabel(p.neg)}`}
              </text>
            )}
            {focus === c.id && <circle cx={x} cy={y} r={11 * k} fill="none" stroke="var(--active)" strokeWidth="2" aria-hidden="true" />}
            <circle cx={x} cy={y} r={(dragging === c.id ? 9 : 7) * k} fill={active || highlight.includes(c.id) ? "var(--active)" : "var(--primary)"} stroke="var(--panel)" strokeWidth={2 * k}
              className="radar-dot" style={{ transition: "r 120ms var(--ease-out), transform 120ms var(--ease-out)" }} pointerEvents="none" aria-hidden="true" />
            <circle
              cx={x} cy={y} r={22 * k}
              fill="transparent"
              tabIndex={disabled ? -1 : 0}
              role="slider"
              aria-label={c.name}
              aria-orientation="vertical"
              aria-valuemin={-c.max_weight}
              aria-valuemax={c.max_weight}
              aria-valuenow={w}
              aria-valuetext={`${w >= 0 ? "+" : ""}${w.toFixed(2)}, toward ${w >= 0 ? p.pos : p.neg}`}
              aria-disabled={disabled || undefined}
              data-dragging={dragging === c.id || undefined}
              style={{ cursor: disabled ? "not-allowed" : dragging === c.id ? "grabbing" : "grab", outline: "none" }}
              onPointerDown={drag(c, i)}
              onKeyDown={key(c)}
              onFocus={() => setFocus(c.id)}
              onBlur={() => setFocus(null)}
            />
          </g>
        );
      })}
    </svg>
  );
}

/**
 * Spoke label chips outside the ring. Each sits just past the ring on its spoke; a chip that would overlap one
 * already placed slides further out along its own spoke until it clears (then a thin tick joins it to the ring).
 */
export function placeChips(concepts: Concept[], fs: number, k: number, g: Geom = GEOM) {
  const n = concepts.length;
  const placed: { c: Concept; x: number; y: number; w: number; h: number; lines: string[]; pushed: boolean; cos: number; sin: number }[] = [];
  const gap = 4 * k;
  const hits = (x: number, y: number, w: number, h: number) =>
    placed.some((p) => Math.abs(p.x - x) * 2 < p.w + w + gap && Math.abs(p.y - y) * 2 < p.h + h + gap);
  concepts.forEach((c, i) => {
    const a = spokeAngle(i, n);
    const cos = Math.cos(a), sin = Math.sin(a);
    const lines = [shortLabel(poles(c).pos)]; // one line: a derived label is at most three words, so it never needs to wrap
    const w = Math.max(...lines.map((l) => l.length)) * CHAR_W * (fs / 12) + 16 * k;
    const h = lines.length * (fs + 4 * k) + 8 * k;
    // Pushed out along the spoke by half its own extent, so the chip's near edge sits 12 units off the ring.
    const d0 = g.r + 12 * k + Math.abs(cos) * w / 2 + Math.abs(sin) * h / 2;
    let d = d0;
    for (let step = 0; step < 24 && hits(g.cx + d * cos, g.cy + d * sin, w, h); step++) d += 6 * k;
    placed.push({ c, x: g.cx + d * cos, y: g.cy + d * sin, w, h, lines, pushed: d > d0, cos, sin });
  });
  return placed;
}

/** Handle position in viewBox units, for callouts anchored on a spoke. */
export function handlePoint(concepts: Concept[], weights: Weights, id: string): { x: number; y: number; a: number } | null {
  const i = concepts.findIndex((c) => c.id === id);
  if (i < 0) return null;
  const c = concepts[i];
  const a = spokeAngle(i, concepts.length);
  const r = weightToRadius(weights[c.id] ?? 0, c.max_weight, GEOM);
  return { x: GEOM.cx + r * Math.cos(a), y: GEOM.cy + r * Math.sin(a), a };
}
