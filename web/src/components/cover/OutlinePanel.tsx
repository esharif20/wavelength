// Cover v4 D1: the plan before prose. Before a letter is spent, each body paragraph is shown as the requirement it
// answers, the CV line it uses and at most one company fact. The owner swaps a line, picks or drops the fact, moves or
// removes a paragraph, then writes. Ranked from the job's axes (the embedder, no model call); nothing here costs a
// letter until "Write this letter".
import { useRef, useState } from "react";
import type { CoverOutline } from "../../lib/cover";
import { sounds as cues } from "../../lib/spaceship/sounds";

const xOf = (el: Element | null) => { const r = el?.getBoundingClientRect(); return r && r.width ? r.left + r.width / 2 + scrollX : innerWidth / 2; };

export function OutlinePanel({ outline, onWrite }: { outline: CoverOutline; onWrite: (o: CoverOutline) => void }) {
  const [o, setO] = useState(outline);
  const box = useRef<HTMLElement>(null);
  const x = () => xOf(box.current);
  const set = (i: number, f: (p: CoverOutline["outline"][number]) => CoverOutline["outline"][number]) =>
    setO((cur) => ({ ...cur, outline: cur.outline.map((p, k) => (k === i ? f(p) : p)) }));
  const move = (i: number, d: number) => {
    const j = i + d;
    if (j < 0 || j >= o.outline.length) return;
    const next = [...o.outline];
    [next[i], next[j]] = [next[j], next[i]];
    setO({ ...o, outline: next });
    cues.variantFlip(j, x());
  };
  return (
    <section ref={box} className="ov flex flex-col gap-3" aria-label="Outline">
      <div className="flex items-baseline justify-between gap-3">
        <h2 className="t-panel m-0">Outline</h2>
        <span className="t-meta">No letter used until you write it</span>
      </div>
      <ol className="m-0 flex list-none flex-col gap-3 p-0">
        {o.outline.map((p, i) => (
          <li key={`${p.requirement}-${i}`}>
            <article className="sp-req flex flex-col gap-2" aria-label={`Paragraph ${i + 2}: ${p.requirement}`}>
              <div className="flex items-baseline justify-between gap-2">
                <span className="t-meta">Paragraph {i + 2} answers</span>
                <span className="pill match">{p.requirement}</span>
              </div>
              <label className="t-meta flex flex-col gap-1">CV line
                <select className="input" value={p.bullets[0]?.bullet_id ?? ""} onChange={(e) => {
                  const id = e.target.value;
                  set(i, (q) => ({ ...q, bullets: [...q.bullets.filter((b) => b.bullet_id === id), ...q.bullets.filter((b) => b.bullet_id !== id)] }));
                  cues.evidenceSwap(x());
                }}>
                  {p.bullets.map((b) => <option key={b.bullet_id} value={b.bullet_id}>{b.text}</option>)}
                </select>
              </label>
              {o.facts.length > 0 && (
                <label className="t-meta flex flex-col gap-1">Company fact
                  <select className="input" value={p.fact} onChange={(e) => { const f = Number(e.target.value); set(i, (q) => ({ ...q, fact: f })); cues.evidenceSwap(x()); }}>
                    <option value={-1}>None</option>
                    {o.facts.map((f, k) => <option key={k} value={k}>{f}</option>)}
                  </select>
                </label>
              )}
              <div className="flex flex-wrap gap-2">
                <button type="button" className="btn ghost t-tab" disabled={i === 0} aria-label={`Move paragraph ${i + 2} up`} onClick={() => move(i, -1)}>Up</button>
                <button type="button" className="btn ghost t-tab" disabled={i === o.outline.length - 1} aria-label={`Move paragraph ${i + 2} down`} onClick={() => move(i, 1)}>Down</button>
                <button type="button" className="btn ghost t-tab" disabled={o.outline.length < 2} aria-label={`Remove paragraph ${i + 2}`}
                  onClick={() => { setO({ ...o, outline: o.outline.filter((_, k) => k !== i) }); cues.reject(x()); }}>Remove</button>
              </div>
            </article>
          </li>
        ))}
      </ol>
      <div>
        <button type="button" className="btn t-tab" onClick={() => { cues.accept(x()); onWrite(o); }}>Write this letter</button>
      </div>
    </section>
  );
}
