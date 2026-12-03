import { useLayoutEffect, useRef, useState } from "react";
import type { Bullet, InboxItem, Market } from "../../lib/jobtypes";
import { Check } from "../shell/Icons";
import { fitWord } from "../../lib/scorewords";

const MET = 0.6;

/**
 * The job against your CV: its requirements on the left, the CV bullets that best meet them on the right,
 * joined by lines whose weight and label are the fit score (requirement_fit from the api).
 * Met requirements come first, strongest first; the unmet fold behind "N not met" (they are also listed under
 * "Not covered by your CV"). Hover or focus one requirement and only its line and bullet stay lit. Long
 * requirements are cut to two lines, with More where the text really overflows.
 */
export function FitMap({ it, bullets, market }: { it: InboxItem; bullets: Bullet[]; market: Market | null }) {
  const fits = it.requirement_fit ?? [];
  const byId = new Map(bullets.map((b) => [b.id, b]));
  const ranked = fits.map((f, i) => ({ f, i })).sort((a, b) => Number(b.f.score >= MET) - Number(a.f.score >= MET) || b.f.score - a.f.score);
  const metN = ranked.filter((r) => r.f.score >= MET).length;
  const unmetN = fits.length - metN;
  const [open, setOpen] = useState(false);
  // With nothing met there is nothing to fold behind: show them all.
  const shown = open || metN === 0 ? ranked : ranked.slice(0, metN);
  const used = [...new Set(shown.map((r) => r.f.bullet_id))].filter((id) => byId.has(id));
  const box = useRef<HTMLDivElement>(null);
  const [lines, setLines] = useState<{ x1: number; y1: number; x2: number; y2: number; s: number; i: number }[]>([]);
  const [hover, setHover] = useState<number | null>(null);
  // Requirements whose text overflows two lines (measured), and the ones opened with More.
  const [long, setLong] = useState<ReadonlySet<number>>(new Set());
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(new Set());
  const shownKey = shown.map((r) => r.i).join(",");

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => {
      const o = el.getBoundingClientRect();
      setLines(shown.map((r) => {
        const a = el.querySelector(`[data-req="${r.i}"]`)?.getBoundingClientRect();
        const b = el.querySelector(`[data-bullet="${r.f.bullet_id}"]`)?.getBoundingClientRect();
        if (!a || !b) return null;
        return { x1: a.right - o.left, y1: a.top + a.height / 2 - o.top, x2: b.left - o.left, y2: b.top + b.height / 2 - o.top, s: r.f.score, i: r.i };
      }).filter((x): x is NonNullable<typeof x> => x !== null));
      const over = [...el.querySelectorAll<HTMLElement>("[data-req-text].clamp-2")].filter((t) => t.scrollHeight > t.clientHeight + 1).map((t) => Number(t.dataset.reqText));
      setLong((prev) => (over.every((i) => prev.has(i)) ? prev : new Set([...prev, ...over])));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [it.event_id, fits.length, shownKey, expanded]); // eslint-disable-line react-hooks/exhaustive-deps

  if (fits.length === 0) return <p className="t-meta m-0">This posting listed no requirements to match against.</p>;
  const toggle = (i: number) => setExpanded((e) => { const n = new Set(e); if (n.has(i)) n.delete(i); else n.add(i); return n; });
  return (
    <div className="fitmap-wrap">
      <p className="t-body m-0"><strong className="text-ink-strong">{metN} of {fits.length}</strong> requirements have a strong match in your CV.</p>
      <div ref={box} className="fitmap" onMouseLeave={() => setHover(null)}>
        <ol className="fit-col m-0 list-none p-0" aria-label="Requirements">
          {shown.map(({ f, i }) => {
            const ok = f.score >= MET;
            const cut = !expanded.has(i);
            return (
              <li key={i} data-req={i} tabIndex={0} className={`fit-req ${hover === i ? "is-on" : ""} ${ok ? "is-met" : "is-unmet"}`}
                onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} onBlur={() => setHover(null)}>
                <span className="fit-req-row">
                  {ok && <Check size={14} className="fit-req-mark" />}
                  <span data-req-text={i} className={`t-body min-w-0 ${cut ? "clamp-2" : ""}`}>{f.requirement}</span>
                </span>
                {/* Narrow stage: no lines; the bullet that meets it sits under the requirement instead. */}
                <span className="fit-req-via t-meta" aria-hidden="true">{byId.get(f.bullet_id) ? <>{byId.get(f.bullet_id)!.section}: {byId.get(f.bullet_id)!.text} </> : "No bullet "}<span className="text-soft" title={`fit ${f.score.toFixed(2)}`}>({fitWord(f.score).toLowerCase()})</span></span>
                {long.has(i) && <button type="button" className="linkbtn t-meta" aria-expanded={!cut} onClick={() => toggle(i)}>{cut ? "More" : "Less"}</button>}
                <span className="sr-only">: {ok ? "met" : "not met"}, best matched by "{byId.get(f.bullet_id)?.text ?? "no bullet"}", {fitWord(f.score).toLowerCase()} fit, {f.score.toFixed(2)}</span>
              </li>
            );
          })}
        </ol>
        <svg className="fit-lines" aria-hidden="true">
          {lines.map((l) => {
            const mx = (l.x1 + l.x2) / 2;
            const on = hover === null || hover === l.i;
            return (
              <g key={l.i} data-on={on} opacity={on ? 1 : 0.08} style={{ transition: "opacity 160ms var(--ease-out)" }}>
                <path d={`M${l.x1} ${l.y1} C ${mx} ${l.y1}, ${mx} ${l.y2}, ${l.x2} ${l.y2}`} fill="none"
                  stroke={l.s >= MET ? "var(--match)" : "var(--line-mid)"} strokeWidth={1 + l.s * 3} strokeDasharray={l.s >= MET ? undefined : "4 4"} />
                {/* Labels sit at the requirement end, where every line has its own row, so they never stack
                    where several lines converge on one bullet. */}
                <text x={l.x1 + 8} y={l.y1 - 6} textAnchor="start" paintOrder="stroke" stroke="var(--stage)" strokeWidth={5}
                  fill={l.s >= MET ? "var(--match-text)" : "var(--ink-soft)"} style={{ font: "500 12px var(--font-text)" }}>{fitWord(l.s)}<title>{`fit ${l.s.toFixed(2)}`}</title></text>
              </g>
            );
          })}
        </svg>
        <ul className="fit-col m-0 list-none p-0" aria-label="Your matching bullets">
          {used.map((id) => (
            <li key={id} data-bullet={id} className={`fit-bullet ${hover !== null && fits[hover]?.bullet_id === id ? "is-on" : hover !== null ? "is-off" : ""}`}>
              <span className="t-label block">{byId.get(id)!.section}</span>
              <span className="t-meta text-ink">{byId.get(id)!.text}</span>
            </li>
          ))}
        </ul>
      </div>
      {metN > 0 && unmetN > 0 && (
        <button type="button" className="linkbtn t-meta self-start" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
          {open ? `Hide ${unmetN} not met` : `${unmetN} not met`}
        </button>
      )}
      <Gaps it={it} market={market} />
    </div>
  );
}

/** Under the graph: what your CV doesn't cover for this job, and its skills against your CV. */
function Gaps({ it, market }: { it: InboxItem; market: Market | null }) {
  const missing = (it.requirement_fit ?? []).filter((f) => f.score < MET);
  const skills = it.event.skills ?? [];
  const info = new Map((market?.skills ?? []).map((m) => [m.skill, m]));
  return (
    <div className="fit-gaps">
      <section aria-labelledby="gap-req" className="paper">
        <h3 id="gap-req" className="t-label m-0">Not covered by your CV</h3>
        {missing.length === 0 ? <p className="t-meta m-0 mt-2">Every requirement has a bullet that meets it.</p> : (
          <ul className="m-0 mt-2 flex list-none flex-col gap-1 p-0">
            {missing.map((f, i) => (
              <li key={i} className="grid grid-cols-[minmax(0,1fr)_auto] gap-2">
                <span className="t-body">{f.requirement}</span>
                <span className="t-meta text-soft" title={`Best bullet's fit: ${f.score.toFixed(2)}`}>{fitWord(f.score)}<span className="sr-only"> fit, {f.score.toFixed(2)}</span></span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section aria-labelledby="gap-skills" className="paper">
        <h3 id="gap-skills" className="t-label m-0">Skills in this job</h3>
        {skills.length === 0 ? <p className="t-meta m-0 mt-2">No skills recognised in this posting.</p> : (
          <ul className="m-0 mt-2 flex list-none flex-wrap gap-1 p-0" aria-label="Skills in this job">
            {skills.map((sk) => {
              const m = info.get(sk);
              const ok = m?.covered;
              return (
                <li key={sk} className={`pill t-data ${ok ? "match" : "below"}`} title={m ? `${m.companies} compan${m.companies === 1 ? "y" : "ies"} ask for it` : undefined}>
                  {ok && <Check size={12} />}{sk}<span className="sr-only">{ok ? ", covered by your CV" : ", not covered by your CV"}</span>
                  {m && <span className="text-soft">· {m.companies}</span>}
                </li>
              );
            })}
          </ul>
        )}
        <p className="t-meta m-0 mt-2">Ticked skills are covered by a CV bullet. The number is how many companies in your feed ask for it.</p>
      </section>
    </div>
  );
}
