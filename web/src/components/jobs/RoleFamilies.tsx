import { memo } from "react";
import { num, useLoad } from "../../lib/jobs";
import type { FamilySkill, MarketFamilies, RoleFamily } from "../../lib/jobtypes";
import type { JobsApi } from "../../lib/jobsapi";

/** #/profile?skill=&lift= opens the CV editor with the skill to name (CvStage reads it). */
export const askHref = (skill: string, lift: number, family: string) =>
  `#/profile?${new URLSearchParams({ skill, lift: String(lift), family })}`;

/**
 * Role families (owner: "feel intelligent"): the market's tech roles grouped nightly, each with its jobs this week,
 * a 28-day trend, and the skills its ads ask for most, lit where your CV covers them. A missing skill opens the CV
 * editor; "+5" is how many of the family's jobs one bullet naming it lifts over your bar. Static markup: nothing here
 * animates, so scrolling the grid is all the frame work.
 */
export const RoleFamilies = memo(function RoleFamilies({ api }: { api: JobsApi | null }) {
  const [res] = useLoad<MarketFamilies>((a) => a.marketFamilies(), api);
  if (res.state === "loading") return <p className="t-meta m-0 p-4" role="status">Grouping roles.</p>;
  if (res.state === "error") return <p role="alert" className="t-meta m-0 p-4 text-fault">Couldn't load role families: {res.message}</p>;
  const fams = res.data.families;
  if (!fams.length) return <p className="t-meta m-0 p-4">No families yet. They are built each night from the last 30 days.</p>;
  return (
    <ul className="fams" aria-label="Role families">
      {fams.map((f) => <Family key={f.id} f={f} />)}
    </ul>
  );
});

const Family = memo(function Family({ f }: { f: RoleFamily }) {
  const titleId = `fam-${f.id}`;
  return (
    <li className="fam" aria-labelledby={titleId}>
      <div className="fam-head">
        <h4 id={titleId} className="t-body m-0 font-semibold">{f.name}</h4>
        <span className="fam-week"><span className="t-data">{num(f.week)}</span> <span className="t-eyebrow">this week</span></span>
      </div>
      <Spark trend={f.trend} label={`${f.name}: jobs posted per day over ${f.trend.length} days, ${num(f.jobs)} in all`} />
      {f.above > 0 && <p className="t-meta m-0"><span className="t-data">{num(f.above)}</span> over your bar</p>}
      <ul className="fam-skills" aria-label={`${f.name} skills`}>
        {f.skills.map((s) => <SkillChip key={s.skill} s={s} family={f.name} />)}
      </ul>
    </li>
  );
});

function SkillChip({ s, family }: { s: FamilySkill; family: string }) {
  const up = s.rising ? <span className="fam-up" aria-hidden="true">↑</span> : null;
  if (s.covered) {
    return <li><span className="fam-chip is-lit" title={`${s.jobs} ads`}>{s.skill}{up}<span className="sr-only">: on your CV{s.rising ? ", rising" : ""}</span></span></li>;
  }
  const what = s.lift > 0 ? `one bullet naming it lifts ${s.lift} ${s.lift === 1 ? "job" : "jobs"} over your bar` : "not on your CV";
  return (
    <li>
      <a className="fam-chip" href={askHref(s.skill, s.lift, family)} aria-label={`${s.skill}${s.rising ? ", rising" : ""}: ${what}. Open the CV editor.`}>
        {s.skill}{up}{s.lift > 0 && <span className="fam-lift t-data">+{s.lift}</span>}
      </a>
    </li>
  );
}

/** Jobs per day as one path; drawn once, scaled by the box. */
function Spark({ trend, label }: { trend: number[]; label: string }) {
  if (trend.length < 2) return null;
  const top = Math.max(1, ...trend);
  const w = trend.length - 1;
  const pts = trend.map((n, i) => `${i},${(10 - (n / top) * 9).toFixed(2)}`).join(" ");
  return (
    <svg className="fam-spark" viewBox={`0 0 ${w} 10`} preserveAspectRatio="none" role="img" aria-label={label}>
      <polygon points={`0,10 ${pts} ${w},10`} className="fam-spark-fill" />
      <polyline points={pts} className="fam-spark-line" />
      <rect x={w - 6} y={0} width={6} height={10} className="fam-spark-week" />
    </svg>
  );
}
