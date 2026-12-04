import { useLoad } from "../../lib/jobs";
import { useJobs } from "../jobs/JobRadar";
import type { Loops } from "./types";

const pct = (x: number) => `${Math.round(x * 100)}%`;
const hours = (h: number) => (h < 1 ? `${Math.round(h * 60)} m` : `${Math.floor(h)} h ${Math.round((h % 1) * 60)} m`);

/**
 * JR-55 "How Wavelength is doing for you": the three loops that should improve with use, each from data
 * already kept (GET /loops), with the count behind it. Below `min_n` it says so instead of showing a share.
 */
export function LoopsPanel() {
  const { api } = useJobs();
  const [loops] = useLoad<Loops>((a) => a.loops(), api);
  return (
    <section aria-labelledby="loops-h" className="flex flex-col gap-2">
      <h3 id="loops-h" className="t-label m-0">How Wavelength is doing for you</h3>
      {loops.state === "loading" && <p className="t-meta m-0">Counting the last 30 days.</p>}
      {loops.state === "error" && <p role="alert" className="t-meta m-0 text-fault">Couldn't load these numbers: {loops.message}</p>}
      {loops.state === "ready" && <Rows l={loops.data} />}
    </section>
  );
}

function Rows({ l }: { l: Loops }) {
  const f = l.first_to_know, r = l.right_for_you, h = l.never_invents;
  const short = (n: number, what: string) => `Not enough data yet: ${n} ${what}, needs ${l.min_n}.`;
  return (
    <dl className="m-0 grid gap-2" style={{ gridTemplateColumns: "minmax(7rem, auto) 1fr" }}>
      <dt className="t-eyebrow">First to know</dt>
      <dd className="t-meta m-0">
        {f.enough
          ? <><span className="t-num text-ink-strong">{hours(f.lead_median_h)}</span> ahead of LinkedIn alerts (median); had <span className="t-num text-ink-strong">{pct(f.had_first_share)}</span> of {f.counted} alert jobs first.</>
          : short(f.counted, f.counted === 1 ? "alert job" : "alert jobs")}
      </dd>
      <dt className="t-eyebrow">Right for you</dt>
      <dd className="t-meta m-0">
        {r.enough
          ? <>Kept <span className="t-num text-ink-strong">{pct(r.kept_share)}</span> of {r.shown} jobs shown{r.skips > 0 && <>; {pct(r.wrong_level_share)} of {r.skips} skips were the wrong level</>}.</>
          : short(r.shown, r.shown === 1 ? "job shown" : "jobs shown")}
      </dd>
      <dt className="t-eyebrow">Never invents</dt>
      <dd className="t-meta m-0">
        {h.enough
          ? <><span className="t-num text-ink-strong">{h.refused}</span> of {h.versions} CV versions refused by the guard; <span className="t-num text-ink-strong">{h.flagged}</span> of {h.sentences} cover sentences flagged unsupported.</>
          : short(h.versions + h.sentences, "checked versions and sentences")}
      </dd>
      <dd className="t-meta col-span-2 m-0 text-soft">Last {l.days} days. Lead counts only jobs we saw within a day of their posting date{f.backlog > 0 ? ` (${f.backlog} older ones left out)` : ""}.</dd>
    </dl>
  );
}
