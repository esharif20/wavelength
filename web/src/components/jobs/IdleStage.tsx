import { useLayoutEffect, useRef, useState } from "react";
import { TECH_DIALS, type FillStats, type InboxItem } from "../../lib/jobtypes";
import type { Weights } from "../../lib/types";
import { Figure } from "../bits";
import { handlePoint, Radar, RADAR_H, RADAR_W } from "../Radar";
import { cardsFor } from "./idle";

const CW = 220, CH = 64;

/**
 * The Jobs stage when no job is open: the Research radar's dial ring with its callout boxes, bound to your real
 * dial weights, or to the contributions of the inbox row under the pointer. Dragging a spoke saves the dial.
 */
export function IdleStage({ weights, hovered, onWeights, fill }: { weights: Weights; hovered: InboxItem | null; onWeights(w: Weights): void; fill?: FillStats | null }) {
  const ref = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState({ cw: 0, ch: 0 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => setBox({ cw: el.clientWidth, ch: el.clientHeight });
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const aspect = RADAR_W / RADAR_H;
  const w = Math.max(0, Math.min(box.cw - 24, (box.ch - 24) * aspect));
  const h = w / aspect, s = w / RADAR_W;
  const ox = (box.cw - w) / 2, oy = (box.ch - h) / 2;
  const cards = cardsFor(hovered, weights);
  const placed = cards.flatMap((c, i) => {
    const p = handlePoint(TECH_DIALS, weights, c.id);
    if (!p || !box.cw) return [];
    const right = Math.cos(p.a) >= 0;
    const x = right ? box.cw - CW - 12 : 12, y = 56 + i * (CH + 8);
    return [{ ...c, x, y, ax: ox + p.x * s, ay: oy + p.y * s, lx: right ? x : x + CW, ly: y + CH / 2 }];
  });
  return (
    <div ref={ref} className="absolute inset-0" aria-label="Your dials">
      {w > 0 && (
        <div className="absolute" style={{ left: ox, top: oy, width: w, height: h }}>
          <Radar concepts={TECH_DIALS} weights={weights} onChange={onWeights} scale={s} highlight={cards.map((c) => c.id)} />
        </div>
      )}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 z-[3]">
        <svg className="absolute inset-0 h-full w-full overflow-visible">
          {placed.map((p) => (
            <g key={p.id} className="leader">
              <path d={`M${p.ax} ${p.ay} L${p.lx} ${p.ly}`} stroke="var(--line)" strokeDasharray="4 4" fill="none" />
              <circle cx={p.ax} cy={p.ay} r={3} fill="var(--active)" />
            </g>
          ))}
        </svg>
        {placed.map((p, i) => (
          <div key={p.id} className="callout" style={{ left: p.x, top: p.y, width: CW, minHeight: CH, animationDelay: `${i * 60}ms` }}>
            <div className="t-callout">{p.title}</div>
            <div className="t-body mt-1 text-[14px] leading-[19px] text-ink">{p.body}</div>
          </div>
        ))}
      </div>
      <p className="t-meta pointer-events-none absolute bottom-3 left-1/2 m-0 -translate-x-1/2 text-center" aria-live="polite">
        {hovered ? `${hovered.event.title}: what each dial added to its score.` : cards.length ? "Your dials. Hover a job to see what each added to its score." : "Your dials are all at zero. Drag a spoke to steer."}
      </p>
      {fill && <div className="absolute left-3 top-14 z-[4] max-w-[260px]"><FillCounts fill={fill} /></div>}
    </div>
  );
}

/** First run: the fill's counts, open to passed rules to above the bar to picked. */
export function FillCounts({ fill }: { fill: FillStats }) {
  const steps: [string, number][] = [["Open jobs", fill.open], ["Passed your rules", fill.passed_rules], ["Above your bar", fill.above_bar], ["Picked", fill.picked]];
  return (
    <ol className="m-0 flex list-none flex-col gap-1 border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }} aria-label="Filling your inbox from the last 7 days">
      <li className="t-label">Filling your inbox</li>
      {steps.map(([label, n]) => (
        <li key={label} className="flex items-baseline justify-between gap-3">
          <span className="t-meta">{label}</span>
          <span className="t-data text-ink-strong"><Figure value={n} decimals={0} /></span>
        </li>
      ))}
    </ol>
  );
}
