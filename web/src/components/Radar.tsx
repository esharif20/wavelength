import { useRef } from "react";
import type { Concept, Weights } from "../lib/types";
import { clampWeight, roundWeight } from "../lib/weights";

const W = 540;
const H = 440;
const CX = W / 2;
const CY = H / 2;
const R = 160; // spoke length; the zero ring sits at R/2 so negative weights have room to go inward

/** Spoke angle: first Concept at 12 o'clock, clockwise. */
export function spokeAngle(i: number, n: number): number {
  return (i / n) * Math.PI * 2 - Math.PI / 2;
}

/** Weight -> distance from centre along its spoke. 0 sits on the mid ring. */
export function weightToRadius(w: number, max: number): number {
  return R / 2 + (w / max) * (R / 2);
}

/** Pointer position -> weight, by projecting onto the spoke axis. */
export function pointToWeight(x: number, y: number, angle: number, max: number): number {
  const proj = (x - CX) * Math.cos(angle) + (y - CY) * Math.sin(angle);
  return ((proj - R / 2) / (R / 2)) * max;
}

const KEY_STEP = 0.05;

export function Radar({
  concepts, weights, onChange, disabled,
}: { concepts: Concept[]; weights: Weights; onChange(w: Weights): void; disabled?: boolean }) {
  const svg = useRef<SVGSVGElement>(null);
  const n = concepts.length;

  const set = (c: Concept, w: number) => {
    const next = roundWeight(clampWeight(c, w));
    if (next === (weights[c.id] ?? 0)) return;
    onChange({ ...weights, [c.id]: next });
  };

  const drag = (c: Concept, i: number) => (e: React.PointerEvent) => {
    if (disabled) return;
    const el = svg.current;
    if (!el) return;
    (e.target as Element).setPointerCapture?.(e.pointerId);
    const move = (ev: PointerEvent) => {
      const r = el.getBoundingClientRect();
      const x = ((ev.clientX - r.left) / r.width) * W;
      const y = ((ev.clientY - r.top) / r.height) * H;
      set(c, pointToWeight(x, y, spokeAngle(i, n), c.max_weight));
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    move(e.nativeEvent);
  };

  const key = (c: Concept) => (e: React.KeyboardEvent) => {
    if (disabled) return;
    const w = weights[c.id] ?? 0;
    const step = e.shiftKey ? KEY_STEP * 4 : KEY_STEP;
    const next: Record<string, number> = {
      ArrowRight: w + step, ArrowUp: w + step, ArrowLeft: w - step, ArrowDown: w - step,
      PageUp: w + KEY_STEP * 4, PageDown: w - KEY_STEP * 4, Home: -c.max_weight, End: c.max_weight,
    };
    if (e.key === "0") return set(c, 0);
    if (e.key in next) {
      e.preventDefault();
      set(c, next[e.key]);
    }
  };

  const pts = concepts.map((c, i) => {
    const a = spokeAngle(i, n);
    const r = weightToRadius(weights[c.id] ?? 0, c.max_weight);
    return [CX + r * Math.cos(a), CY + r * Math.sin(a)] as const;
  });

  return (
    <svg
      ref={svg}
      viewBox={`0 0 ${W} ${H}`}
      className="h-full max-h-full w-full touch-none select-none"
      role="group"
      aria-label="Concept weights"
    >
      {/* rings: outer = +max, mid = 0, inner = -max */}
      <circle cx={CX} cy={CY} r={R} fill="none" stroke="var(--miss)" strokeOpacity=".4" />
      <circle cx={CX} cy={CY} r={R / 2} fill="none" stroke="var(--miss)" strokeDasharray="3 4" />
      {concepts.map((c, i) => {
        const a = spokeAngle(i, n);
        return (
          <line key={c.id} x1={CX} y1={CY} x2={CX + R * Math.cos(a)} y2={CY + R * Math.sin(a)} stroke="var(--miss)" strokeOpacity=".5" />
        );
      })}
      {n > 0 && (
        <polygon points={pts.map((p) => p.join(",")).join(" ")} fill="var(--match)" fillOpacity=".14" stroke="var(--match)" strokeWidth="1.5" />
      )}
      {concepts.map((c, i) => {
        const a = spokeAngle(i, n);
        const w = weights[c.id] ?? 0;
        const [x, y] = pts[i];
        const lx = CX + (R + 16) * Math.cos(a);
        const ly = CY + (R + 20) * Math.sin(a);
        const anchor = Math.abs(Math.cos(a)) < 0.2 ? "middle" : Math.cos(a) > 0 ? "start" : "end";
        return (
          <g key={c.id}>
            <text x={lx} y={ly} textAnchor={anchor} dominantBaseline="middle" fontSize="15" fill="var(--ink-soft)">
              {splitLabel(c.name).map((line, li, all) => (
                <tspan key={li} x={lx} dy={li === 0 ? `${-(all.length - 1) * 0.55}em` : "1.1em"}>{line}</tspan>
              ))}
            </text>
            <circle
              cx={x} cy={y} r={9}
              fill="var(--match)"
              stroke="var(--panel)" strokeWidth="2"
              tabIndex={disabled ? -1 : 0}
              role="slider"
              aria-label={c.name}
              aria-orientation="vertical"
              aria-valuemin={-c.max_weight}
              aria-valuemax={c.max_weight}
              aria-valuenow={w}
              aria-valuetext={`${w >= 0 ? "+" : ""}${w.toFixed(2)}`}
              aria-disabled={disabled || undefined}
              style={{ cursor: disabled ? "not-allowed" : "grab", transition: "none" }}
              onPointerDown={drag(c, i)}
              onKeyDown={key(c)}
            />
          </g>
        );
      })}
    </svg>
  );
}

/** Break a long Concept name onto two lines at the space nearest its middle. */
export function splitLabel(name: string): string[] {
  if (name.length <= 12 || !name.includes(" ")) return [name];
  const mid = name.length / 2;
  let best = -1;
  for (let i = 0; i < name.length; i++) if (name[i] === " " && (best < 0 || Math.abs(i - mid) < Math.abs(best - mid))) best = i;
  return [name.slice(0, best), name.slice(best + 1)];
}
