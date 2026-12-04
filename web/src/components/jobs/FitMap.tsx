import { useState } from "react";
import type { Bullet, InboxItem, Market, RequirementFit } from "../../lib/jobtypes";
import { Check } from "../shell/Icons";
import { CountUp } from "../fx/CountUp";

/** A requirement is met from 0.6 (its best CV bullet's fit), partial from 0.45, else missing. */
const MET = 0.6, PART = 0.45;
export type FitState = "met" | "part" | "miss";
export const fitState = (score: number): FitState => (score >= MET ? "met" : score >= PART ? "part" : "miss");
export const FIT_STATE_LABEL: Record<FitState, string> = { met: "Met", part: "Partial", miss: "Missing" };
const PILL_CLS: Record<FitState, string> = { met: "", part: "part", miss: "miss" };
const ORDER: Record<FitState, number> = { met: 0, part: 1, miss: 2 };

/**
 * The job against your CV (requirement_fit from the api): a count and meter of met requirements, then each
 * requirement as a numbered row with the CV bullet that best meets it and its state in a word: Met, Partial or
 * Missing, never one passed off as another. Met first, then partial, then missing, strongest first in each.
 * Long requirements are cut to two lines, with More.
 */
export function FitMap({ it, bullets, market }: { it: InboxItem; bullets: Bullet[]; market: Market | null }) {
  const fits = it.requirement_fit ?? [];
  const byId = new Map(bullets.map((b) => [b.id, b]));
  const ranked = fits.map((f, i) => ({ f, i, st: fitState(f.score) })).sort((a, b) => ORDER[a.st] - ORDER[b.st] || b.f.score - a.f.score);
  const metN = ranked.filter((r) => r.st === "met").length;
  const partN = ranked.filter((r) => r.st === "part").length;
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(new Set());
  if (fits.length === 0) return <p className="ov-text m-0">This posting listed no requirements to match against.</p>;
  const toggle = (i: number) => setExpanded((e) => { const n = new Set(e); if (n.has(i)) n.delete(i); else n.add(i); return n; });
  return (
    <div className="fit-stage">
      <div className="flex min-w-0 flex-col gap-4">
        <div className="req-head">
          <span className="req-count" aria-hidden="true"><CountUp to={metN} decimals={0} />/{fits.length}</span>
          <span className="req-meter" aria-hidden="true">{ranked.map((r) => <span key={r.i} className={r.st === "met" ? "is-met" : r.st === "part" ? "is-part" : ""} />)}</span>
          <p className="ov-text m-0">{metN} of {fits.length} met{partN > 0 ? `, ${partN} partly` : ""}</p>
        </div>
        <ol className="steps req-steps" aria-label="Requirements">
          {ranked.map(({ f, i, st }, n) => {
            // A bullet already shown above is named by its row, not repeated (QA 1530: rows 3 and 4 read as a bug).
            const first = ranked.findIndex((r) => r.f.bullet_id === f.bullet_id);
            return <Req key={i} f={f} n={n} st={st} bullet={byId.get(f.bullet_id)} same={first < n && byId.has(f.bullet_id) ? first + 1 : undefined} open={expanded.has(i)} onToggle={() => toggle(i)} />;
          })}
        </ol>
      </div>
      <Gaps it={it} market={market} />
    </div>
  );
}

function Req({ f, n, st, bullet, same, open, onToggle }: { f: RequirementFit; n: number; st: FitState; bullet?: Bullet; same?: number; open: boolean; onToggle(): void }) {
  // More only where the text is long enough to pass two lines in the stage's measure.
  const long = f.requirement.length > 140;
  return (
    <li className="step" tabIndex={0} data-state={st} style={{ ["--i" as string]: Math.min(n, 8) }}>
      <span className={`step-n is-${st}`} aria-hidden="true">{n + 1}</span>
      <span className="min-w-0">
        <span data-req-text className={`req-t block ${long && !open ? "clamp-2" : ""}`}>{f.requirement}</span>
        {/* A missing requirement's bullet is only the nearest one, and says so. */}
        <span className="req-ev block">{!bullet ? <span className="text-soft">No bullet in your CV</span>
          : same ? <span className="text-soft">{st === "miss" ? "Nearest: " : ""}the same bullet as row {same}</span>
          : <><b>{st === "miss" ? "Nearest" : bullet.section}</b>{bullet.text}</>}</span>
        {long && <button type="button" className="linkbtn t-meta" aria-expanded={open} onClick={onToggle}>{open ? "Less" : "More"}</button>}
      </span>
      <span className={`pill ${PILL_CLS[st]}`} title={`Best bullet's fit: ${f.score.toFixed(2)}`}>{FIT_STATE_LABEL[st]}<span className="sr-only">, fit {f.score.toFixed(2)}</span></span>
    </li>
  );
}

/** Beside the rows: what your CV doesn't cover at all (Missing only: a partial requirement is never listed here),
 *  and the job's skills against your CV. */
function Gaps({ it, market }: { it: InboxItem; market: Market | null }) {
  const missing = (it.requirement_fit ?? []).filter((f) => fitState(f.score) === "miss");
  const skills = it.event.skills ?? [];
  const info = new Map((market?.skills ?? []).map((m) => [m.skill, m]));
  return (
    <div className="fit-gaps">
      <section aria-labelledby="gap-req" className="gap-sec">
        <h3 id="gap-req" className="ov-eyebrow m-0">Not covered by your CV</h3>
        {missing.length === 0 ? <p className="t-meta m-0 mt-2">Every requirement has a bullet that meets it at least partly.</p> : (
          <ul className="m-0 mt-2 flex list-none flex-col gap-1 p-0">
            {missing.map((f, i) => (
              <li key={i} className="grid grid-cols-[minmax(0,1fr)_auto] gap-2">
                <span className="t-body">{f.requirement}</span>
                <span className="pill miss" title={`Best bullet's fit: ${f.score.toFixed(2)}`}>Missing<span className="sr-only">, fit {f.score.toFixed(2)}</span></span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section aria-labelledby="gap-skills" className="gap-sec">
        <h3 id="gap-skills" className="ov-eyebrow m-0">Skills in this job</h3>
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
        <p className="t-meta m-0 mt-2">Ticked: covered by your CV. Number: companies asking for it.</p>
      </section>
    </div>
  );
}
