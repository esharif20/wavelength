import { useCallback, useEffect, useState } from "react";
import { Figure, Segment } from "../bits";
import { coverage, duration, SOURCE_NAME, stamp } from "./format";
import type { BaselineStats, Baselines, BaselinesApi, MissedCompany, Sighting } from "./types";

type Load = { state: "loading" } | { state: "ready"; data: Baselines } | { state: "error"; message: string };

/**
 * JR-38b "Vs LinkedIn and Trackr": for each job a baseline showed the owner, whether Wavelength
 * already had it and how much earlier. Reads GET /baselines; the api writes nothing here.
 */
export function BaselinesPanel({ api, sample }: { api: BaselinesApi; sample?: boolean }) {
  const [days, setDays] = useState(30);
  const [load, setLoad] = useState<Load>({ state: "loading" });
  useEffect(() => {
    let live = true;
    setLoad({ state: "loading" });
    api.baselines(days).then(
      (data) => live && setLoad({ state: "ready", data }),
      (e: unknown) => live && setLoad({ state: "error", message: e instanceof Error ? e.message : "request failed" }),
    );
    return () => { live = false; };
  }, [api, days]);

  return (
    <div className="mx-auto flex max-w-[820px] flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="t-label m-0" id="baselines-title">Vs LinkedIn and Trackr</h2>
        {sample && <span className="t-meta">Sample data</span>}
        <Segment label="Window" value={String(days)} onChange={(v) => setDays(Number(v))}
          items={[{ value: "7", label: "7 days" }, { value: "30", label: "30 days" }, { value: "90", label: "90 days" }]} />
      </div>
      {load.state === "error" && <p role="alert" className="t-body text-fault m-0">Couldn't load the baselines: {load.message}</p>}
      {load.state === "loading" && <p className="t-meta m-0" role="status">Loading.</p>}
      {load.state === "ready" && <Body data={load.data} api={api} />}
    </div>
  );
}

function Body({ data, api }: { data: Baselines; api: BaselinesApi }) {
  const none = data.linkedin.seen + data.capture.seen === 0;
  return (
    <>
      <div className="grid gap-3" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))" }}>
        <Headline name={SOURCE_NAME.linkedin_alert} stats={data.linkedin} />
        <Headline name={SOURCE_NAME.capture} stats={data.capture} />
      </div>
      {none ? (
        <p className="t-meta m-0">Nothing to compare yet. Forward LinkedIn alerts from your profile, or capture a job from a page, and each one lands here with the time we had it.</p>
      ) : (
        <section aria-labelledby="sightings-title" className="flex flex-col gap-1">
          <h3 className="t-label m-0" id="sightings-title">Recent sightings</h3>
          <ul className="m-0 flex list-none flex-col p-0">
            {data.recent.map((s) => <Row key={`${s.source}-${s.event_id}`} s={s} />)}
          </ul>
        </section>
      )}
      <Missed list={data.missed_companies} api={api} />
    </>
  );
}

function Headline({ name, stats }: { name: string; stats: BaselineStats }) {
  const pct = coverage(stats.had_first, stats.seen);
  return (
    <section aria-label={`Against ${name}`} className="flex flex-col gap-2 border p-3 bg-panel" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label">{name}</span>
      <div className="flex flex-wrap items-baseline gap-x-8 gap-y-2">
        <Stat label="Had first" value={stats.had_first} suffix={` of ${stats.seen}`} />
        <Stat label="Missed" value={stats.missed} />
      </div>
      <p className="t-meta m-0">
        {stats.had_first === 0
          ? stats.seen === 0 ? "No jobs seen in this window." : "We had none of these first."
          : <>{pct}% already in Wavelength. Median lead {duration(stats.lead_median_s)}, 90th percentile {duration(stats.lead_p90_s)}.</>}
      </p>
    </section>
  );
}

function Stat({ label, value, suffix }: { label: string; value: number; suffix?: string }) {
  return (
    <span className="flex flex-col">
      <span className="t-meta">{label}</span>
      <span className="t-data text-ink-strong" style={{ fontSize: 28, lineHeight: 1.1 }}><Figure value={value} decimals={0} suffix={suffix} /></span>
    </span>
  );
}

/** Two dots on a line: Wavelength first, then the baseline. A missed job has only the baseline's dot. */
function Row({ s }: { s: Sighting }) {
  const ahead = s.lead_s != null && s.ours_first_seen != null && s.lead_s > 0;
  const same = s.lead_s != null && s.lead_s <= 0 && s.ours_first_seen != null;
  const via = s.ours_source ? ` via ${s.ours_source}` : "";
  const base = SOURCE_NAME[s.source] ?? s.source;
  const outcome = ahead ? `${duration(s.lead_s!)} ahead` : same ? "same time" : "missed";
  const text = s.ours_first_seen
    ? `Wavelength saw it ${stamp(s.ours_first_seen)}${via}, ${base} ${s.source === "capture" ? "captured" : "emailed"} it ${stamp(s.baseline_at)}: ${outcome}`
    : `${base} ${s.source === "capture" ? "captured" : "emailed"} it ${stamp(s.baseline_at)}. Wavelength did not have it: missed`;
  return (
    <li className="grid items-center gap-x-3 border-b py-2" style={{ borderColor: "var(--line-soft)", gridTemplateColumns: "minmax(0,1fr) 120px auto" }}>
      <span className="min-w-0">
        <span className="t-body block truncate font-semibold">{s.title || "Untitled job"}</span>
        <span className="t-meta block">{s.company || "Unknown company"}</span>
        <span className="sr-only">{text}</span>
      </span>
      <svg width="120" height="16" viewBox="0 0 120 16" aria-hidden="true">
        {s.ours_first_seen ? (
          <>
            <line x1="10" y1="8" x2="110" y2="8" stroke={ahead ? "var(--match)" : "var(--line)"} strokeWidth="2" />
            <circle cx="10" cy="8" r="5" fill="var(--match)" />
            <circle cx="110" cy="8" r="5" fill="var(--panel)" stroke="var(--ink-strong)" strokeWidth="2" />
          </>
        ) : (
          <>
            <line x1="10" y1="8" x2="110" y2="8" stroke="var(--line)" strokeWidth="2" strokeDasharray="3 4" />
            <circle cx="110" cy="8" r="5" fill="var(--panel)" stroke="var(--fault)" strokeWidth="2" />
          </>
        )}
      </svg>
      <span className={`pill t-label ${ahead ? "match" : "fault"}`} aria-hidden="true" title={text}>{outcome}</span>
    </li>
  );
}

function Missed({ list, api }: { list: MissedCompany[]; api: BaselinesApi }) {
  const [state, setState] = useState<Record<string, "busy" | "done" | string>>({});
  const follow = useCallback(async (c: MissedCompany) => {
    setState((p) => ({ ...p, [c.company]: "busy" }));
    try {
      await api.follow(c.company_id);
      setState((p) => ({ ...p, [c.company]: "done" }));
    } catch (e) {
      setState((p) => ({ ...p, [c.company]: e instanceof Error ? e.message : "failed" }));
    }
  }, [api]);
  if (list.length === 0) return null;
  return (
    <section aria-labelledby="missed-title" className="flex flex-col gap-1">
      <h3 className="t-label m-0" id="missed-title">Companies we missed</h3>
      <ul className="m-0 flex list-none flex-col p-0">
        {list.map((c) => {
          const st = state[c.company];
          const err = st && st !== "busy" && st !== "done" ? st : null;
          return (
            <li key={c.company_id || c.company} className="flex flex-wrap items-center gap-3 border-b py-2" style={{ borderColor: "var(--line-soft)" }}>
              <span className="t-body min-w-0 flex-1 font-semibold">{c.company}</span>
              <span className="t-data">{c.count} {c.count === 1 ? "job" : "jobs"}</span>
              <button type="button" className="btn ghost t-tab" disabled={!c.company_id || st === "busy" || st === "done"}
                title={c.company_id ? undefined : "No company id on these sightings yet"}
                onClick={() => void follow(c)} aria-label={`${st === "done" ? "Following" : "Follow this company"}: ${c.company}`}>
                {st === "done" ? "Following" : st === "busy" ? "Following." : "Follow this company"}
              </button>
              {err && <span role="alert" className="t-meta text-fault">Couldn't follow {c.company}: {err}</span>}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
