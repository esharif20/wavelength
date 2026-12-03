import { useLayoutEffect, useRef, useState } from "react";
import { type FillStats, type InboxItem, type OwnSpoke } from "../../lib/jobtypes";
import { phraseConcepts } from "../../lib/live";
import type { Weights } from "../../lib/types";
import { Figure } from "../bits";
import { handlePoint, Radar, RADAR_H, RADAR_W } from "../Radar";
import { cardsFor } from "./idle";

const CW = 220, CH = 64;

/**
 * The Jobs stage when no job is open: the Research radar's dial ring with its callout boxes, bound to your real
 * dial weights, or to the contributions of the inbox row under the pointer. Dragging a spoke saves the dial.
 */
export function IdleStage({ weights, hovered, onChange, onCommit, fill, own = [], onAddSpoke, onRemoveSpoke }: {
  weights: Weights; hovered: InboxItem | null;
  /** Every change of a spoke while it is dragged: the list re-ranks from it at once. */
  onChange(w: Weights): void;
  /** The drag ended: save. */
  onCommit(w: Weights): void;
  fill?: FillStats | null; own?: OwnSpoke[];
  onAddSpoke?(label: string): Promise<void>; onRemoveSpoke?(id: string): Promise<void>;
}) {
  const [fine, setFine] = useState(false);
  const concepts = phraseConcepts(own, fine);
  const latest = useRef(weights);
  latest.current = weights;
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
  // The bottom belongs to the add-a-spoke box and the hint: measured, so the radar's lowest labels never sit under it.
  const [addH, setAddH] = useState(0);
  // 48 px under the box (its bottom offset and the hint) plus 36 px for the lowest spoke labels, which sit outside the radar box.
  const room = onAddSpoke ? Math.max(130, addH + 48 + 36) : 24;
  // JR-F4: on a phone the fill counts are one line above the radar, never a card on top of it.
  const narrow = box.cw > 0 && box.cw < 600;
  const strip = fill && narrow ? 44 : 0;
  const cards = cardsFor(hovered, weights);
  // Callouts never sit on the radar's spoke labels (impeccable #8): beside it in their own columns when the
  // stage is wide enough, else in one row above it, with the radar sized to what is left.
  const side = cards.length > 0 && box.cw >= 2 * (CW + 24) + 320;
  const perRow = Math.max(1, Math.floor((box.cw - 16) / (CW + 8)));
  const shown = side ? cards : cards.slice(0, perRow);
  const top = !side && shown.length ? CH + 20 : 0;
  const wideMax = side ? box.cw - 2 * (CW + 24) : box.cw - 24;
  const w = Math.max(0, Math.min(wideMax, (box.ch - room - strip - top) * aspect));
  const h = w / aspect, s = w / RADAR_W;
  const ox = (box.cw - w) / 2, oy = (box.ch - room - strip - top - h) / 2 + 12 + strip + top;
  const placed = shown.flatMap((c, i) => {
    const p = handlePoint(concepts, weights, c.id);
    if (!p || !box.cw) return [];
    if (!side) {
      const x = 12 + i * (CW + 8), y = 12 + strip;
      return [{ ...c, x, y, ax: ox + p.x * s, ay: oy + p.y * s, lx: x + CW / 2, ly: y + CH }];
    }
    const right = Math.cos(p.a) >= 0;
    const x = right ? box.cw - CW - 12 : 12, y = 56 + i * (CH + 8);
    return [{ ...c, x, y, ax: ox + p.x * s, ay: oy + p.y * s, lx: right ? x : x + CW, ly: y + CH / 2 }];
  });
  return (
    <div ref={ref} className="absolute inset-0" aria-label="Your dials">
      {w > 0 && (
        <div className="absolute" style={{ left: ox, top: oy, width: w, height: h }}>
          <Radar concepts={concepts} weights={weights} onChange={onChange} onDragEnd={(w) => onCommit(w ?? latest.current)} scale={s} highlight={cards.map((c) => c.id)} />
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
        {hovered ? `${hovered.event.title}: what each dial added to its score.` : cards.length ? "Your dials. Select a job to see what each added to its score." : "Your dials are all at zero. Drag a spoke to steer."}
      </p>
      {fill && (narrow
        ? <div className="absolute left-2 right-2 top-2 z-[4]"><FillCounts fill={fill} compact /></div>
        : <div className="absolute left-3 top-14 z-[4] max-w-[260px]"><FillCounts fill={fill} /></div>)}
      {own.length >= 3 && <button type="button" className="btn ghost t-tab absolute left-3 top-3 z-[4]" aria-pressed={fine} onClick={() => setFine((v) => !v)}>{fine ? "Hide fine-tune" : "Fine-tune"}</button>}
      {onAddSpoke && <AddSpoke own={own} onAdd={onAddSpoke} onRemove={onRemoveSpoke} onHeight={setAddH} />}
    </div>
  );
}

/** First run: the fill's counts, open to passed rules to above the bar to picked. */
export function FillCounts({ fill, compact }: { fill: FillStats; compact?: boolean }) {
  const steps: [string, number][] = [["Open jobs", fill.open], ["Passed your rules", fill.passed_rules], ["Above your bar", fill.above_bar], ["Picked", fill.picked]];
  if (compact) {
    return (
      <p className="t-meta m-0 flex flex-wrap items-baseline gap-x-3 border bg-panel px-2 py-1" style={{ borderColor: "var(--line-soft)" }} aria-label="Filling your inbox from the last 7 days" role="group">
        <span className="t-label">Filling your inbox</span>
        {steps.map(([label, n]) => <span key={label}><span className="t-data text-ink-strong"><Figure value={n} decimals={0} /></span> {label.toLowerCase()}</span>)}
      </p>
    );
  }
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

/** "Add a spoke": type a phrase, the api embeds it as a new direction on the radar. Up to 8; each can be removed. */
function AddSpoke({ own, onAdd, onRemove, onHeight }: { own: OwnSpoke[]; onAdd(label: string): Promise<void>; onRemove?(id: string): Promise<void>; onHeight?(h: number): void }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !onHeight) return;
    const f = () => onHeight(el.offsetHeight);
    f();
    const ro = new ResizeObserver(f);
    ro.observe(el);
    return () => ro.disconnect();
  }, [onHeight]);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const label = text.trim();
    if (label.length < 2) { setErr("Type a few letters: a topic like robotics, or a kind of company."); return; }
    setBusy(true); setErr(null);
    try { await onAdd(label); setText(""); } catch (x) { setErr(x instanceof Error ? x.message : "Couldn't add it."); } finally { setBusy(false); }
  };
  return (
    <div ref={box} className="absolute bottom-12 left-1/2 z-[4] flex w-[min(420px,calc(100%-24px))] -translate-x-1/2 flex-col gap-2 border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }}>
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-2" aria-label="Add a spoke">
        <label htmlFor="spoke-phrase" className="t-label">Add a spoke</label>
        <div className="flex gap-2">
          <input id="spoke-phrase" className="field t-body min-w-0 flex-1" maxLength={40} value={text} onChange={(e) => setText(e.target.value)} placeholder="e.g. robotics" disabled={busy || own.length >= 8} />
          <button type="submit" className="btn primary t-tab" disabled={busy || own.length >= 8}>{busy ? "Adding…" : "Add"}</button>
        </div>
        {own.length >= 8 && <p className="t-meta m-0">Eight phrases is the most. Remove one to add another.</p>}
        {err && <p role="alert" className="t-meta m-0 text-fault">{err}</p>}
      </form>
      {own.length > 0 && (
        <ul className="m-0 flex list-none flex-wrap gap-1 p-0" aria-label="Your own spokes">
          {own.map((s) => (
            <li key={s.id} className="chip t-tab">{s.label}
              {onRemove && <button type="button" className="linkbtn" aria-label={`Remove the ${s.label} spoke`} onClick={() => void onRemove(s.id)}>×</button>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
