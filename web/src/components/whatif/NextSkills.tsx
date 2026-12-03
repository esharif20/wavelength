import { Help } from "../bits/Help";
import { useEffect, useState } from "react";
import { Panel } from "../shell/Panel";
import { Figure } from "../bits";
import type { MarketNext, NextSkill } from "../../lib/jobtypes";

const jobs = (n: number) => `${n} ${n === 1 ? "job" : "jobs"}`;

/**
 * JR-54 "What to learn or put on your CV next": skills your CV does not cover, ranked by how many graduate
 * jobs from the last 30 days that pass your rules, and score just under your bar, one bullet naming the skill
 * would lift over it. Opening a skill shows that what-if inline: every job it lifts, score before and after.
 * `load` is GET /market/next, injected like WhatIfPanel's.
 */
export function NextSkills({ load, bare, want }: { load(): Promise<MarketNext>; bare?: boolean; /** JR-59 "I want this": add the skill to the ones you want to learn (PUT /profile/learn). */ want?(skill: string): Promise<void> }) {
  const [data, setData] = useState<MarketNext | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    load().then((d) => { if (live) { setData(d); setOpen(bare ? null : d.skills[0]?.skill ?? null); } },
      (e) => { if (live) setError(e instanceof Error ? e.message : "Request failed"); });
    return () => { live = false; };
  }, [load, bare]);

  const body = (
      <div className="flex flex-col gap-3" style={{ padding: "var(--pad)" }} aria-live="polite">
        {bare && <h3 className="t-label m-0">What to learn or put on your CV next</h3>}
        {!data && !error && <p className="t-meta m-0">Scoring the last 30 days of jobs.</p>}
        {error && <p role="alert" className="pill fault t-meta">Couldn't rank skills: {error}</p>}
        {data && (
          <p className="t-meta m-0">
            {jobs(data.jobs)} · <span className="t-num text-ink-strong">{data.above}</span> ≥ {data.threshold.toFixed(2)} · <span className="t-num text-ink-strong">{data.near_miss}</span> within {data.margin.toFixed(2)}
            <Help label="skills to learn">{jobs(data.jobs)} from the last 30 days pass your rules, scored for your CV. Each skill below is one your CV does not cover yet; the count is how many of the near misses one bullet naming it would lift over the bar.</Help>
          </p>
        )}
        {data && data.skills.length === 0 && (
          <p className="t-body m-0">{data.near_miss === 0 ? "No jobs sit just under your bar right now, so no single skill would add any." : "No uncovered skill lifts a near miss over your bar. Try the dials, or a skill of your own below."}</p>
        )}
        {data && data.skills.length > 0 && (
          <ol className="m-0 flex list-none flex-col gap-2 p-0" aria-label="Skills to add, most jobs gained first">
            {data.skills.map((s) => <Row key={s.skill} s={s} open={open === s.skill} onToggle={() => setOpen(open === s.skill ? null : s.skill)} want={want} />)}
          </ol>
        )}
      </div>
  );
  // bare: drawn inside another panel (the Market dock) under its own heading.
  return bare ? <section aria-label="What to learn next">{body}</section> : <Panel title="What to learn or put on your CV next">{body}</Panel>;
}

function Row({ s, open, onToggle, want }: { s: NextSkill; open: boolean; onToggle(): void; want?(skill: string): Promise<void> }) {
  const [wanted, setWanted] = useState(!!s.wanted);
  const [saving, setSaving] = useState(false);
  const id = `next-${s.skill.replace(/[^a-z0-9]+/gi, "-")}`;
  return (
    <li className="border-b pb-2" style={{ borderColor: "var(--line-soft)" }}>
      <button type="button" className="delivery-row block w-full border-0 px-2 py-2 text-left" aria-expanded={open} aria-controls={id} onClick={onToggle}>
        <span className="flex flex-wrap items-baseline gap-3">
          <span className="t-body font-semibold text-ink-strong">{s.skill}</span>
          <span className="t-data text-match-text"><Figure value={s.lifted} decimals={0} prefix="+" suffix={s.lifted === 1 ? " job over your bar" : " jobs over your bar"} /></span>
          <span className="t-meta">asked by {jobs(s.asked)} under the bar</span>
          {s.dropped > 0 && <span className="t-meta text-fault">{jobs(s.dropped)} now over it would drop under</span>}
        </span>
        <span className="t-meta mt-1 block clamp-2">{s.examples.map((e) => `${e.title}${e.company ? ` at ${e.company}` : ""}`).join(" · ")}</span>
      </button>
      {want && (
        <div className="px-2 pt-1">
          <button type="button" className="btn ghost t-tab" disabled={wanted || saving} aria-label={wanted ? `${s.skill} is on your learn list` : `I want ${s.skill}`}
            onClick={() => { setSaving(true); want(s.skill).then(() => setWanted(true), () => {}).finally(() => setSaving(false)); }}>{wanted ? "On your learn list" : "I want this"}</button>
        </div>
      )}
      {open && (
        <div id={id} className="px-2 pt-1">
          <table className="w-full">
            <caption className="t-label text-left">If your CV had a bullet naming {s.skill}</caption>
            <thead><tr className="t-label"><th scope="col" className="text-left">Job</th><th scope="col" className="text-right">Now</th><th scope="col" className="text-right">With it</th></tr></thead>
            <tbody>
              {s.gained.map((g) => (
                <tr key={g.event_id}>
                  <th scope="row" className="t-body text-left font-normal">{g.title}{g.company ? <span className="t-meta"> · {g.company}</span> : null}</th>
                  <td className="t-data text-right text-soft">{g.before.toFixed(2)}</td>
                  <td className="t-data text-right text-match-text">{g.after.toFixed(2)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </li>
  );
}
