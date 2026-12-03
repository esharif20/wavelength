import { useLayoutEffect, useRef, useState } from "react";
import type { Bullet, InboxItem, Market } from "../../lib/jobtypes";
import { Check } from "../shell/Icons";

const MET = 0.6;

/**
 * The job against your CV: its requirements on the left, the CV bullets that best meet them on the right,
 * joined by lines whose weight and label are the fit score (requirement_fit from the api).
 */
export function FitMap({ it, bullets, market }: { it: InboxItem; bullets: Bullet[]; market: Market | null }) {
  const fits = it.requirement_fit ?? [];
  const byId = new Map(bullets.map((b) => [b.id, b]));
  const used = [...new Set(fits.map((f) => f.bullet_id))].filter((id) => byId.has(id));
  const box = useRef<HTMLDivElement>(null);
  const [lines, setLines] = useState<{ x1: number; y1: number; x2: number; y2: number; s: number; i: number }[]>([]);
  const [hover, setHover] = useState<number | null>(null);

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => {
      const o = el.getBoundingClientRect();
      setLines(fits.map((f, i) => {
        const a = el.querySelector(`[data-req="${i}"]`)?.getBoundingClientRect();
        const b = el.querySelector(`[data-bullet="${f.bullet_id}"]`)?.getBoundingClientRect();
        if (!a || !b) return null;
        return { x1: a.right - o.left, y1: a.top + a.height / 2 - o.top, x2: b.left - o.left, y2: b.top + b.height / 2 - o.top, s: f.score, i };
      }).filter((x): x is NonNullable<typeof x> => x !== null));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [it.event_id, fits.length]); // eslint-disable-line react-hooks/exhaustive-deps

  if (fits.length === 0) return <p className="t-meta m-0">This posting listed no requirements to match against.</p>;
  const met = fits.filter((f) => f.score >= MET).length;
  return (
    <div className="fitmap-wrap">
      <p className="t-body m-0"><strong className="text-ink-strong">{met} of {fits.length}</strong> requirements are met by a bullet in your CV (fit {MET.toFixed(1)} or more).</p>
      <div ref={box} className="fitmap" onMouseLeave={() => setHover(null)}>
        <ol className="fit-col m-0 list-none p-0" aria-label="Requirements">
          {fits.map((f, i) => (
            <li key={i} data-req={i} className={`fit-req ${hover === i ? "is-on" : ""} ${f.score >= MET ? "is-met" : ""}`} onMouseEnter={() => setHover(i)}>
              <span className="t-body">{f.requirement}</span>
              <span className="sr-only">: best met by "{byId.get(f.bullet_id)?.text ?? "no bullet"}", fit {f.score.toFixed(2)}</span>
            </li>
          ))}
        </ol>
        <svg className="fit-lines" aria-hidden="true">
          {lines.map((l) => {
            const mx = (l.x1 + l.x2) / 2;
            const on = hover === null || hover === l.i;
            return (
              <g key={l.i} opacity={on ? 1 : 0.25} style={{ transition: "opacity 160ms var(--ease-out)" }}>
                <path d={`M${l.x1} ${l.y1} C ${mx} ${l.y1}, ${mx} ${l.y2}, ${l.x2} ${l.y2}`} fill="none"
                  stroke={l.s >= MET ? "var(--match)" : "var(--line-mid)"} strokeWidth={1 + l.s * 3} strokeDasharray={l.s >= MET ? undefined : "4 4"} />
                {/* Labels sit at the requirement end, where every line has its own row, so they never stack
                    where several lines converge on one bullet. */}
                <text x={l.x1 + 8} y={l.y1 - 6} textAnchor="start" paintOrder="stroke" stroke="var(--stage)" strokeWidth={5}
                  fill={l.s >= MET ? "var(--match-text)" : "var(--ink-soft)"} style={{ font: "500 12px var(--font-data)" }}>{l.s.toFixed(2)}</text>
              </g>
            );
          })}
        </svg>
        <ul className="fit-col m-0 list-none p-0" aria-label="Your matching bullets">
          {used.map((id) => (
            <li key={id} data-bullet={id} className={`fit-bullet ${hover !== null && fits[hover]?.bullet_id === id ? "is-on" : ""}`}>
              <span className="t-label block">{byId.get(id)!.section}</span>
              <span className="t-meta text-ink">{byId.get(id)!.text}</span>
            </li>
          ))}
        </ul>
      </div>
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
                <span className="t-data text-soft" title="Best bullet's fit">{f.score.toFixed(2)}</span>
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
