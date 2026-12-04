// Cover v4 D1: the plan before prose. Before a letter is spent, each body paragraph is shown as the requirement it
// answers, the CV line it uses and at most one company fact. The owner swaps a line, picks or drops the fact, moves or
// removes a paragraph, then writes. Ranked from the job's axes (the embedder, no model call); nothing here costs a
// letter until "Write this letter".
import { useRef, useState } from "react";
import { ANSWER_PREFIX } from "../../lib/gapanswers";
import type { CoverOutline } from "../../lib/cover";
import { sounds as cues } from "../../lib/spaceship/sounds";

const isAnswer = (id: string) => id.startsWith(ANSWER_PREFIX);

const xOf = (el: Element | null) => { const r = el?.getBoundingClientRect(); return r && r.width ? r.left + r.width / 2 + scrollX : innerWidth / 2; };

export function OutlinePanel({ outline, onWrite }: { outline: CoverOutline; onWrite: (o: CoverOutline) => void }) {
  const [o, setO] = useState(outline);
  const box = useRef<HTMLElement>(null);
  const x = () => xOf(box.current);
  const set = (i: number, f: (p: CoverOutline["outline"][number]) => CoverOutline["outline"][number]) =>
    setO((cur) => ({ ...cur, outline: cur.outline.map((p, k) => (k === i ? f(p) : p)) }));
  /** Moves paragraph `i` to place `j` (a drag drop, or one step by an arrow button). */
  const moveTo = (i: number, j: number) => {
    if (i === j || j < 0 || j >= o.outline.length) return;
    const next = [...o.outline];
    const [p] = next.splice(i, 1);
    next.splice(j, 0, p);
    setO({ ...o, outline: next });
    cues.variantFlip(j, x());
  };
  const move = (i: number, d: number) => moveTo(i, i + d);
  // QA final P0 1: Up/Down/Remove read as a raw form. Paragraphs move by a drag handle (or the arrow buttons, for the
  // keyboard); the paragraph being dragged and the row it would land on are marked.
  const [drag, setDrag] = useState<{ from: number; over: number } | null>(null);
  return (
    <section ref={box} className="ov flex flex-col gap-3" aria-label="Outline">
      <div className="flex items-baseline justify-between gap-3">
        <h2 className="t-panel m-0">Outline</h2>
        <span className="t-meta">No letter used until you write it</span>
      </div>
      <p className="t-body m-0 cv-outline-intro">Your letter's plan: each paragraph answers one requirement with one CV line. Change a line, add a company fact, or drag to reorder, then write.</p>
      <ol className="m-0 flex list-none flex-col gap-3 p-0">
        {o.outline.map((p, i) => (
          <li key={`${p.requirement}-${i}`} className="cv-outline-row" data-dragging={drag?.from === i ? "" : undefined} data-over={drag && drag.over === i && drag.from !== i ? "" : undefined}
            onDragOver={(e) => { if (!drag) return; e.preventDefault(); if (drag.over !== i) setDrag({ ...drag, over: i }); }}
            onDrop={(e) => { e.preventDefault(); if (drag) moveTo(drag.from, i); setDrag(null); }}>
            <article className="sp-req flex flex-col gap-2" aria-label={`Paragraph ${i + 2}: ${p.requirement}`}>
              <div className="flex items-center justify-between gap-2">
                <span className="flex items-center gap-2">
                  <span className="cv-drag" draggable aria-hidden="true" title="Drag to reorder"
                    onDragStart={(e) => { e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", String(i)); setDrag({ from: i, over: i }); cues.boxGrab(x()); }}
                    onDragEnd={() => setDrag(null)}>⠿</span>
                  <span className="t-meta">Paragraph {i + 2} answers</span>
                </span>
                <span className="flex items-center gap-1">
                  <span className="pill match">{p.requirement}</span>
                  <button type="button" className="icon-btn" disabled={i === 0} aria-label={`Move paragraph ${i + 2} up`} title="Move up" onClick={() => move(i, -1)}>↑</button>
                  <button type="button" className="icon-btn" disabled={i === o.outline.length - 1} aria-label={`Move paragraph ${i + 2} down`} title="Move down" onClick={() => move(i, 1)}>↓</button>
                  <button type="button" className="icon-btn" disabled={o.outline.length < 2} aria-label={`Remove paragraph ${i + 2}`} title="Remove this paragraph"
                    onClick={() => { setO({ ...o, outline: o.outline.filter((_, k) => k !== i) }); cues.reject(x()); }}>✕</button>
                </span>
              </div>
              <label className="t-meta flex flex-col gap-1">CV line
                <select className="input" value={p.bullets[0]?.bullet_id ?? ""} onChange={(e) => {
                  const id = e.target.value;
                  set(i, (q) => ({ ...q, bullets: [...q.bullets.filter((b) => b.bullet_id === id), ...q.bullets.filter((b) => b.bullet_id !== id)] }));
                  cues.evidenceSwap(x());
                }}>
                  {p.bullets.map((b) => <option key={b.bullet_id} value={b.bullet_id}>{isAnswer(b.bullet_id) ? `${b.text} (from your answer)` : b.text}</option>)}
                </select>
              </label>
              {o.facts.length > 0 && (
                <label className="t-meta flex flex-col gap-1">Company fact
                  <select className="input" value={p.fact} onChange={(e) => { const f = Number(e.target.value); set(i, (q) => ({ ...q, fact: f })); cues.evidenceSwap(x()); }}>
                    <option value={-1}>No fact</option>
                    {o.facts.map((f, k) => <option key={k} value={k}>{f}</option>)}
                  </select>
                </label>
              )}
            </article>
          </li>
        ))}
      </ol>
      <div>
        <button type="button" className="btn primary t-tab" onClick={() => { cues.accept(x()); onWrite(o); }}>Write this letter</button>
      </div>
    </section>
  );
}
