import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import type { FeedItem } from "../../lib/demo";
import { useTour } from "../../lib/tour";
import { useWorkbench } from "../../lib/workbench";
import { Scrub, Tip } from "../bits";
import { handlePoint, poles, Radar, RADAR_H, RADAR_W } from "../Radar";
import { Eye, Keyboard, Reset, Undo } from "../shell/Icons";
import { IsoGrid, Tabs, tabPanelProps } from "../shell/Panel";

type StageTab = "radar" | "table";

function useBox(aspect: number, padY: number, padX: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState({ w: 0, h: 0, cw: 0, ch: 0 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => {
      const cw = el.clientWidth, ch = el.clientHeight;
      const aw = Math.max(0, cw - padX), ah = Math.max(0, ch - padY);
      const w = Math.min(aw, ah * aspect);
      setBox({ w, h: w / aspect, cw, ch });
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, [aspect, padX, padY]);
  return { ref, box };
}

export function RadarStage({ selected, area = "a-stage" }: { selected: FeedItem | null; area?: string }) {
  const wb = useWorkbench();
  const [tab, setTab] = useState<StageTab>("radar");
  const [showContrib, setShowContrib] = useState(true);
  const [help, setHelp] = useState(false);
  const { done, mark } = useTour();
  const { ref, box } = useBox(RADAR_W / RADAR_H, 96, 24);
  const s = box.w / RADAR_W;
  const ox = (box.cw - box.w) / 2, oy = 48 + (box.ch - 48 - 48 - box.h) / 2;

  // Callouts: the selected item's three largest Concept contributions, each on its spoke's handle.
  const top = selected && showContrib
    ? Object.entries(selected.contributions).filter(([k]) => k !== "base").sort((a, b) => Math.abs(b[1]) - Math.abs(a[1])).slice(0, 3)
    : [];
  const strongest = Object.entries(wb.weights).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1]))[0]?.[0] ?? wb.concepts[0]?.id;
  const touring = !done.includes("steer") && !!strongest && wb.concepts.length > 0;
  const cards: { id: string; title: string; body: ReactNode; tour?: boolean }[] = touring
    ? [{ id: strongest!, title: wb.concepts.find((c) => c.id === strongest)?.name ?? "", body: "Drag outward to pull toward it, inward to push away.", tour: true }]
    : top.map(([id, v]) => ({ id, title: wb.concepts.find((c) => c.id === id)?.name ?? id, body: <><span className="t-num">{v >= 0 ? "+" : ""}{v.toFixed(3)}</span> to this score</> }));

  const placed = placeCards(cards, wb, s, ox, oy, box.cw, box.ch);

  return (
    <section aria-label="Radar stage" className={`panel ${area}`}>
      <div ref={ref} className="relative min-h-0 flex-1 overflow-hidden bg-stage">
        <IsoGrid />
        <div className="absolute left-3 top-3 z-[2]">
          <Tabs<StageTab> idPrefix="stage" label="Steering view" value={tab} onChange={setTab}
            tabs={[{ id: "radar", label: "Radar" }, { id: "table", label: "Table" }]} />
        </div>
        {tab === "radar" ? (
          <div {...tabPanelProps("stage", "radar")} className="absolute inset-0">
            {wb.concepts.length === 0 ? (
              <p className="t-meta absolute inset-0 m-0 flex items-center justify-center">{wb.conceptsState === "error" ? "Could not load Concepts." : "Loading Concepts."}</p>
            ) : (
              <div className="absolute" style={{ left: ox, top: oy, width: box.w, height: box.h }}>
                <Radar concepts={wb.concepts} weights={wb.weights} onChange={wb.setWeights} scale={s}
                  onDragEnd={() => mark("steer")}
                  highlight={cards.map((c) => c.id)}
                  overlay={touring && strongest ? <Halo point={handlePoint(wb.concepts, wb.weights, strongest)} /> : null} />
              </div>
            )}
            <Callouts placed={placed} />
          </div>
        ) : (
          <div {...tabPanelProps("stage", "table")} className="scroll absolute inset-0 px-4 pb-16 pt-14">
            <WeightTable />
          </div>
        )}
        <div className="toolbar" role="toolbar" aria-label="Radar tools">
          <Tip content="Reset weights"><button type="button" className="btn ghost icon" aria-label="Reset weights" onClick={wb.resetWeights}><Reset /></button></Tip>
          <Tip content="Undo" shortcut="⌘Z"><button type="button" className="btn ghost icon" aria-label="Undo" disabled={!wb.canUndo} onClick={wb.undo}><Undo /></button></Tip>
          <span className="h-5 w-px bg-line-soft" aria-hidden="true" />
          <button type="button" className="btn ghost t-tab" aria-pressed={showContrib} onClick={() => setShowContrib((v) => !v)}><Eye />Contributions</button>
          <Tip content="Keyboard help"><button type="button" className="btn ghost icon" aria-label="Keyboard help" aria-expanded={help} onClick={() => setHelp((v) => !v)}><Keyboard /></button></Tip>
          {help && (
            <div className="keyhelp t-meta" role="note">
              Tab to a spoke, then Arrows ±0.05 · Shift ×4 · Page Up/Down ±0.20 · Home/End to the limits · 0 resets.
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

function Halo({ point }: { point: { x: number; y: number } | null }) {
  if (!point) return null;
  return (
    <g aria-hidden="true" pointerEvents="none">
      <circle className="halo" cx={point.x} cy={point.y} r={10} fill="none" stroke="var(--embed)" strokeWidth="2" />
    </g>
  );
}

interface Placed { id: string; title: string; body: ReactNode; tour?: boolean; x: number; y: number; ax: number; ay: number; lx: number; ly: number; side: "l" | "r" }

const CW = 232, CH = 84;
function placeCards(cards: { id: string; title: string; body: ReactNode; tour?: boolean }[], wb: ReturnType<typeof useWorkbench>, s: number, ox: number, oy: number, cw: number, ch: number): Placed[] {
  const used: Record<string, number> = {};
  return cards.flatMap((c) => {
    const p = handlePoint(wb.concepts, wb.weights, c.id);
    if (!p || !cw) return [];
    const ax = ox + p.x * s, ay = oy + p.y * s;
    const side = Math.cos(p.a) >= 0 ? "r" : "l";
    const vert = Math.sin(p.a) >= 0 ? "b" : "t";
    const k = side + vert;
    const n = used[k] = (used[k] ?? -1) + 1;
    const x = side === "r" ? cw - CW - 16 : 16;
    const y = vert === "t" ? 52 + n * (CH + 8) : ch - 16 - 104 - n * (CH + 8);
    const lx = side === "r" ? x : x + CW, ly = y + CH / 2;
    return [{ ...c, x, y, ax, ay, lx, ly, side }];
  });
}

/** Decorative mirrors of the details panel: aria-hidden; the same numbers are in "Why this matched". */
function Callouts({ placed }: { placed: Placed[] }) {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 z-[3]">
      <svg className="absolute inset-0 h-full w-full overflow-visible">
        {placed.map((p, i) => (
          <g key={p.id + i} className="leader" style={{ animationDelay: `${120 + i * 60}ms` }}>
            <path d={`M${p.ax} ${p.ay} L${p.lx} ${p.ly}`} stroke="var(--line)" strokeDasharray="4 4" fill="none" />
            <circle cx={p.ax} cy={p.ay} r={3} fill="var(--active)" />
          </g>
        ))}
      </svg>
      {placed.map((p, i) => (
        <div key={p.id + i} className="callout" style={{ left: p.x, top: p.y, width: CW, minHeight: CH, animationDelay: `${i * 60}ms` }}>
          <div className="t-callout">{p.title}</div>
          <div className="t-body mt-1 text-[14px] leading-[19px] text-ink">{p.body}</div>
        </div>
      ))}
    </div>
  );
}

/** The accessible, precise twin of the radar: one ScrubField spinbutton per Concept. */
function WeightTable() {
  const wb = useWorkbench();
  return (
    <table className="dtable">
      <caption className="sr-only">Concept weights</caption>
      <thead><tr><th scope="col">Concept</th><th scope="col">Pulls toward</th><th scope="col">Pushes toward</th><th scope="col" className="r">Weight</th></tr></thead>
      <tbody>
        {wb.concepts.map((c) => {
          const p = poles(c);
          return (
            <tr key={c.id}>
              <td className="t-tab text-ink-strong">{c.name}</td>
              <td className="t-meta whitespace-normal">{p.pos}</td>
              <td className="t-meta whitespace-normal">{p.neg}</td>
              <td className="r">
                <Scrub label={c.name} value={wb.weights[c.id] ?? 0} min={-c.max_weight} max={c.max_weight} step={0.05}
                  onChange={(v) => wb.setWeights({ ...wb.weights, [c.id]: Math.round(v * 100) / 100 })} />
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
