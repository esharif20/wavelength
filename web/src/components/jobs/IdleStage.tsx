import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { type FillStats, type InboxItem, type OwnSpoke } from "../../lib/jobtypes";
import { phraseConcepts } from "../../lib/live";
import type { Weights } from "../../lib/types";
import { Figure } from "../bits";
import { handlePoint, Radar, RADAR_H, RADAR_W } from "../Radar";
import { dragged } from "./FirstRun";
import { cardsFor } from "./idle";
import { DialEffects } from "./DialEffects";
import type { SteerSound } from "../../lib/sound/useSteerSound";

/** A job the drag moved in the list: its place before the drag and now (0 is the top). */
export interface RankMove { id: string; title: string; from: number; to: number }

/** The radar's floor in px (its ring is 392/720 of this). */
const MIN_W = 360;

/**
 * The Jobs stage when no job is open: the Research radar's dial ring with its callout boxes, bound to your real
 * dial weights, or to the contributions of the inbox row under the pointer. Dragging a spoke saves the dial.
 */
export function IdleStage({ weights, hovered, onChange, onCommit, fill, own = [], onAddSpoke, onRemoveSpoke, moves = [], sound }: {
  /** The jobs the drag has moved most, shown beside the chart. */
  moves?: RankMove[];
  sound?: SteerSound;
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
  // Undo (spaceship-gap #5): the weights from before a drag, offered back for a few seconds after it ends.
  const before = useRef<Weights | null>(null);
  const [undo, setUndo] = useState<Weights | null>(null);
  useEffect(() => { if (!undo) return; const t = window.setTimeout(() => setUndo(null), 8000); return () => window.clearTimeout(t); }, [undo]);
  // The last weights a move sent: the page applies moves once per frame, so the prop can be a move behind at release.
  const sent = useRef<Weights | null>(null);
  const change = (w: Weights) => {
    if (!before.current) { before.current = latest.current; sound?.grab(innerWidth / 2); }
    sent.current = w;
    sound?.spoke(w, innerWidth / 2);
    onChange(w);
  };
  const movedRef = useRef(false);
  movedRef.current = moves.length > 0;
  const commit = (w: Weights) => {
    const prev = before.current;
    before.current = null;
    sent.current = null;
    sound?.release(movedRef.current, innerWidth / 2);
    onCommit(w);
    dragged();
    if (prev) setUndo(prev);
  };
  const ghost = useGhost("wl.ghost.steer");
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
  // The bottom belongs to the add-a-spoke button and the hint, stacked in one column and measured together. The
  // add-a-spoke box opens as a popover above them, so opening it never takes height from the radar.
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
  // Folded to one button once measured; unmeasured (tests, first paint) it starts open. The owner's choice wins.
  const [addOpen, setAddOpen] = useState<boolean | null>(null);
  const room = Math.max(onAddSpoke ? 64 : 24, footH + 16);
  // JR-F4: on a phone the fill counts are one line above the radar, never a card on top of it.
  const narrow = box.cw > 0 && box.cw < 600;
  const strip = fill && narrow ? 44 : 0;
  const cards = narrow ? [] : cardsFor(hovered, weights);
  // Jobs redesign: on a wide stage the dial effects and the rank moves sit in a rail beside the chart, where the
  // eye already is while dragging; the radar takes the rest of the width. Narrower, the effects stay one line above.
  const rail = box.cw >= 760;
  // Wider on a big stage, so a 2560 screen's width goes to the readout, not hatch.
  const railW = rail ? Math.min(box.cw >= 1500 ? 360 : 280, box.cw * 0.26) + 24 : 0;
  const top = cards.length > 0 && !rail ? 36 : 0;
  // The radar fits the stage's height down to MIN_W (final-3 F3: a 640 floor clipped it at 1024x768 and 1280x800);
  // only a stage shorter than that scrolls.
  const cw = box.cw - railW;
  const fit = Math.min(cw - 24, (box.ch - room - strip - top - 12) * aspect);
  const w = Math.max(0, Math.max(fit, Math.min(cw - 24, MIN_W)));
  const h = w / aspect, s = w / RADAR_W;
  const ox = (cw - w) / 2;
  const oy = Math.max(12 + strip + top, (box.ch - room - strip - top - h) / 2 + 12 + strip + top);
  const need = Math.ceil(oy + h + room);
  return (
    <div ref={ref} className="absolute inset-0" aria-label="Your dials">
      {/* Gives the scrolling stage its height when the radar is taller than the room left for it. */}
      {need > box.ch && <div aria-hidden="true" style={{ position: "absolute", top: 0, left: 0, width: 1, height: need }} />}
      {w > 0 && (
        <div className="absolute" style={{ left: ox, top: oy, width: w, height: h }}>
          <Radar concepts={concepts} weights={weights} onChange={change} onDragEnd={(w) => commit(w ?? sent.current ?? latest.current)} scale={s} highlight={cards.map((c) => c.id)} />
        </div>
      )}
      {ghost.on && w > 0 && concepts.length > 0 && (() => {
        // Teach by doing: once, a ghost handle slides out along the first dial and back, then is gone.
        const p = handlePoint(concepts, weights, concepts[0].id);
        if (!p) return null;
        return <span aria-hidden="true" className="ghost-drag" onAnimationEnd={ghost.done}
          style={{ left: ox + p.x * s, top: oy + p.y * s, ["--gx" as string]: `${Math.cos(p.a) * 40}px`, ["--gy" as string]: `${Math.sin(p.a) * 40}px` }} />;
      })()}
      {rail && (
        <aside className="steer-rail" aria-label="What your dials do" style={{ top: Math.max(12, oy), width: railW - 24 }}>
          <section className="flex flex-col gap-2">
            <h3 className="ov-eyebrow m-0">{hovered ? "Dials on this job" : "Your strongest dials"}</h3>
            {cards.length === 0 ? <p className="ov-text m-0">All dials at zero. Drag one out to steer.</p> : (
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {cards.map((c) => {
                  const v = Number(c.value.replace("−", "-"));
                  return (
                    <li key={c.id} className="mover"><span className="truncate">{c.title}</span><span className="t-data text-ink-strong">{c.value}</span>
                      <span className="mover-bar" aria-hidden="true"><span style={{ ["--k" as string]: Math.min(1, Math.abs(v) / (hovered ? 0.3 : 1)) }} /></span></li>
                  );
                })}
              </ul>
            )}
          </section>
          {moves.length > 0 && (
            <section className="flex flex-col gap-2" aria-live="polite">
              <h3 className="ov-eyebrow m-0">Rank moves</h3>
              <ul className="m-0 flex list-none flex-col gap-1 p-0">
                {moves.map((m) => (
                  <li key={m.id} className="mover"><span className="truncate" title={m.title}>{m.title}</span>
                    {/* Words, not an arrow glyph: the bundled font subsets lack one, and the system fallback it pulled in cost a
                        150 ms layout at 6x on the first move (trace 2026-12-04). */}
                    <span className={`rank-chip ${m.to < m.from ? "up" : "down"}`}>{m.from + 1} to {m.to + 1}</span></li>
                ))}
              </ul>
            </section>
          )}
        </aside>
      )}
      {cards.length > 0 && !rail && (
        <ul className="dial-list row m-0 list-none p-0" style={{ top: 12 + strip }}
          aria-label={hovered ? `What each dial added to ${hovered.event.title}` : "Your strongest dials"}>
          {cards.map((c) => (
            <li key={c.id}><span className="t-label">{c.title}</span> <span className="t-data text-ink-strong">{c.value}</span></li>
          ))}
        </ul>
      )}
      <div ref={foot} className="absolute left-1/2 z-[4] flex w-[min(440px,calc(100%-24px))] -translate-x-1/2 flex-col items-center gap-2" style={{ top: need > box.ch ? need - room + 4 : undefined, bottom: need > box.ch ? undefined : 12 }}>
        <div className="flex w-full items-end justify-center gap-2">
          {undo && <button type="button" className="btn t-tab flex-none bg-panel" onClick={() => { onChange(undo); onCommit(undo); setUndo(null); }}>Undo drag</button>}
          {onAddSpoke && <AddSpoke own={own} onAdd={onAddSpoke} onRemove={onRemoveSpoke}
            open={addOpen ?? box.ch === 0} onToggle={(o) => setAddOpen(o)} />}
          {own.length >= 3 && <button type="button" className="btn ghost t-tab flex-none bg-panel" aria-pressed={fine} onClick={() => setFine((v) => !v)}>{fine ? "Hide fine-tune" : "Fine-tune"}</button>}
        </div>
        {/* The stage hint above already says what to do; this line is for screen readers only. */}
        <p className="sr-only" aria-live="polite">
          {hovered ? `${hovered.event.title}: what each dial added to its score.` : cards.length ? "Your dials. Select a job to see what each added to its score." : "Your dials are all at zero. Drag one out to steer."}
        </p>
      </div>
      {fill && (narrow
        ? <div className="absolute left-2 right-2 top-2 z-[4]"><FillCounts fill={fill} compact /></div>
        : <div className="absolute left-3 top-14 z-[4] max-w-[260px]"><FillCounts fill={fill} /></div>)}
    </div>
  );
}

/**
 * A one-time hint, remembered under `key`. Off under reduced motion and in tests (no matchMedia), where a moving
 * hand teaches nothing.
 */
export function useGhost(key: string): { on: boolean; done(): void } {
  const [on, setOn] = useState(() => {
    try {
      if (typeof window.matchMedia !== "function" || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return false;
      return !localStorage.getItem(key);
    } catch { return false; }
  });
  const done = () => { try { localStorage.setItem(key, "1"); } catch { /* private mode */ } setOn(false); };
  return { on, done };
}

/** First run: the fill's counts, open to passed rules to above the bar to picked. */
export function FillCounts({ fill, compact }: { fill: FillStats; compact?: boolean }) {
  const steps: [string, number][] = [["Open jobs", fill.open], ["Passed your rules", fill.passed_rules], ["Above your bar", fill.above_bar], ["Picked", fill.picked]];
  if (compact) {
    return (
      <p className="t-meta m-0 flex flex-wrap items-baseline gap-x-3 border bg-panel px-2 py-1" style={{ borderColor: "var(--line-soft)" }} aria-label="Filling your inbox from the last 7 days" role="group">
        <span className="t-eyebrow">Filling your inbox</span>
        {steps.map(([label, n]) => <span key={label}><span className="t-data text-ink-strong"><Figure value={n} decimals={0} /></span> {label.toLowerCase()}</span>)}
      </p>
    );
  }
  return (
    <ol className="m-0 flex list-none flex-col gap-1 border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }} aria-label="Filling your inbox from the last 7 days">
      <li className="t-eyebrow">Filling your inbox</li>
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
  const toggle = (
    <button type="button" className="btn t-tab bg-panel" aria-expanded={open} onClick={() => onToggle?.(!open)}>
      <span aria-hidden="true">{open ? "−" : "+"}</span> Add a dial{own.length > 0 && <span className="t-meta normal-case tracking-normal">· {own.length} of yours</span>}
    </button>
  );
  if (!open) return <div>{toggle}</div>;
  return (
    <div className="flex flex-col items-center">
    {onToggle && toggle}
    <div className={`${onToggle ? "spoke-pop" : "relative"} flex w-full flex-col gap-2 border bg-panel p-3`} style={{ borderColor: "var(--line-mid)" }}>
      {onToggle && <button type="button" className="linkbtn t-meta absolute right-3 top-3" onClick={() => onToggle(false)}>Fold</button>}
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-2" aria-label="Add a dial">
        <label htmlFor="spoke-phrase" className="t-eyebrow">Add a dial</label>
        <div className="flex gap-2">
          <input id="spoke-phrase" className="field t-body min-w-0 flex-1" maxLength={40} value={text} onChange={(e) => setText(e.target.value)} placeholder="e.g. robotics" disabled={busy || own.length >= 8} />
          <button type="submit" className="btn primary t-tab" disabled={busy || own.length >= 8}>{busy ? "Adding…" : "Add"}</button>
        </div>
        {own.length >= 8 && <p className="t-meta m-0">Eight phrases is the most. Remove one to add another.</p>}
        {err && <p role="alert" className="t-meta m-0 text-fault">{err}</p>}
      </form>
      {/* Spaceship S4 (lane mail): which dial would change the top 10 most, measured locally. */}
      <DialEffects own={own} />
      {own.length > 0 && (
        <ul className="m-0 flex list-none flex-wrap gap-1 p-0" aria-label="Your own dials">
          {own.map((s) => (
            <li key={s.id} className="chip t-tab">{s.label}
              {onRemove && <button type="button" className="linkbtn" aria-label={`Remove the ${s.label} dial`} onClick={() => void onRemove(s.id)}>×</button>}
            </li>
          ))}
        </ul>
      )}
    </div>
    </div>
  );
}
