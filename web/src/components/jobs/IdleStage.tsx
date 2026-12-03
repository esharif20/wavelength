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
  // The bottom belongs to the add-a-spoke box and the hint, stacked in one column: measured together, so the
  // radar's lowest labels never sit under them and the two never overlap when the hint wraps on a phone.
  const [footH, setFootH] = useState(0);
  const foot = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = foot.current;
    if (!el) return;
    const f = () => setFootH(el.offsetHeight);
    f();
    const ro = new ResizeObserver(f);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // The add-a-spoke box folds to one button on a short stage, so the radar keeps its size; unmeasured (tests,
  // first paint) it starts open. The owner's own open or close wins.
  const [addOpen, setAddOpen] = useState<boolean | null>(null);
  // The foot plus its 12 px offset, plus 36 px for the lowest spoke labels, which sit outside the radar box.
  const room = Math.max(onAddSpoke ? 130 : 24, footH + 12 + 36);
  // JR-F4: on a phone the fill counts are one line above the radar, never a card on top of it.
  const narrow = box.cw > 0 && box.cw < 600;
  const strip = fill && narrow ? 44 : 0;
  const cards = cardsFor(hovered, weights);
  // Callouts never sit on the radar's spoke labels (impeccable #8): beside it in their own columns when the
  // stage is wide enough, else in one row above it, with the radar sized to what is left.
  // Beside it only when the radar still gets 480 px between the two callout columns.
  const side = cards.length > 0 && box.cw >= 2 * (CW + 24) + 480;
  const perRow = Math.max(1, Math.floor((box.cw - 16) / (CW + 8)));
  // e2e-live #13: a row of three callouts over a short stage left the radar ~110 px with its labels on top of
  // each other. Otherwise only the strongest spoke's callout shows, unless the stage is tall; phones hide
  // callouts (CSS), so none is placed and no row is kept for them.
  const shown = narrow ? [] : side ? cards : cards.slice(0, box.ch >= 760 ? perRow : 1);
  // One callout goes beside the radar, on its spoke's side, when the radar sized without a callout row leaves
  // room for it: its leader then never crosses the radar or a spoke label.
  const free = Math.min(box.cw - 24, (box.ch - room - strip) * aspect);
  const beside = !side && shown.length === 1 && (box.cw - free) / 2 >= CW + 24;
  const top = !side && !beside && shown.length ? CH + 20 : 0;
  const wideMax = side ? box.cw - 2 * (CW + 24) : beside ? box.cw - 2 * (CW + 24) : box.cw - 24;
  const w = Math.max(0, Math.min(wideMax, (box.ch - room - strip - top) * aspect));
  const h = w / aspect, s = w / RADAR_W;
  const ox = (box.cw - w) / 2, oy = (box.ch - room - strip - top - h) / 2 + 12 + strip + top;
  const placed = shown.flatMap((c, i) => {
    const p = handlePoint(concepts, weights, c.id);
    if (!p || !box.cw) return [];
    if (beside) {
      const ax = ox + p.x * s, ay = oy + p.y * s, right = ax >= box.cw / 2;
      const x = right ? box.cw - CW - 12 : 12, y = Math.max(12 + strip, Math.min(box.ch - room - CH, ay - CH / 2));
      return [{ ...c, x, y, ax, ay, lx: right ? x : x + CW, ly: y + CH / 2 }];
    }
    if (!side) {
      // In the row above, a leader would cross the radar and its labels; the outlined spoke label and the
      // callout's title name the same spoke instead.
      const x = 12 + i * (CW + 8), y = 12 + strip;
      return [{ ...c, x, y, ax: ox + p.x * s, ay: oy + p.y * s, lx: x + CW / 2, ly: y + CH, noLeader: true }];
    }
    const right = Math.cos(p.a) >= 0;
    const x = right ? box.cw - CW - 12 : 12, y = 56 + i * (CH + 8);
    return [{ ...c, x, y, ax: ox + p.x * s, ay: oy + p.y * s, lx: right ? x : x + CW, ly: y + CH / 2 }];
  });
  return (
    <div ref={ref} className="absolute inset-0" aria-label="Your dials">
      {w > 0 && (
        <div className="absolute" style={{ left: ox, top: oy, width: w, height: h }}>
          <Radar concepts={concepts} weights={weights} onChange={onChange} onDragEnd={(w) => onCommit(w ?? latest.current)} scale={s} highlight={(shown.length ? shown : cards).map((c) => c.id)} />
        </div>
      )}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 z-[3]">
        <svg className="absolute inset-0 h-full w-full overflow-visible">
          {placed.filter((p) => !("noLeader" in p)).map((p) => (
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
      <div ref={foot} className="absolute bottom-3 left-1/2 z-[4] flex w-[min(420px,calc(100%-24px))] -translate-x-1/2 flex-col items-center gap-2">
        {onAddSpoke && <AddSpoke own={own} onAdd={onAddSpoke} onRemove={onRemoveSpoke}
          open={addOpen ?? (box.ch === 0 || box.ch >= 760)} onToggle={(o) => setAddOpen(o)} />}
        <p className="t-meta pointer-events-none m-0 text-center" aria-live="polite">
          {hovered ? `${hovered.event.title}: what each dial added to its score.` : cards.length ? "Your dials. Select a job to see what each added to its score." : "Your dials are all at zero. Drag a spoke to steer."}
        </p>
      </div>
      {fill && (narrow
        ? <div className="absolute left-2 right-2 top-2 z-[4]"><FillCounts fill={fill} compact /></div>
        : <div className="absolute left-3 top-14 z-[4] max-w-[260px]"><FillCounts fill={fill} /></div>)}
      {own.length >= 3 && <button type="button" className="btn ghost t-tab absolute left-3 top-3 z-[4]" aria-pressed={fine} onClick={() => setFine((v) => !v)}>{fine ? "Hide fine-tune" : "Fine-tune"}</button>}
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
function AddSpoke({ own, onAdd, onRemove, open = true, onToggle }: { own: OwnSpoke[]; onAdd(label: string): Promise<void>; onRemove?(id: string): Promise<void>; open?: boolean; onToggle?(open: boolean): void }) {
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
  if (!open) {
    return (
      <div>
        <button type="button" className="btn t-tab bg-panel" aria-expanded={false} onClick={() => onToggle?.(true)}>
          <span aria-hidden="true">+</span> Add a spoke{own.length > 0 && <span className="t-meta normal-case tracking-normal">· {own.length} of yours</span>}
        </button>
      </div>
    );
  }
  return (
    <div className="relative flex w-full flex-col gap-2 border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }}>
      {onToggle && <button type="button" className="linkbtn t-meta absolute right-3 top-3" aria-expanded={true} onClick={() => onToggle(false)}>Fold</button>}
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
