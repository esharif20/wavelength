import { useEffect, useState } from "react";
import { useJobs } from "./JobRadar";
import { funnelOf, ruleName, timelineOf } from "../../lib/funnel";
import { todayLine } from "../../lib/pipeline";
import { num } from "../../lib/jobs";
import type { Activity, ActivityEvent, ActivitySummary, InboxItem } from "../../lib/jobtypes";
import { Figure } from "../bits";
import { RouteDock } from "./RouteDock";

/**
 * JR-65: the dock's default view. Left: what happened to today's postings, one idea per row, with the reasons for
 * removal as chips that open the jobs removed for that reason. Right: this job's own story in a line, the route animation
 * one click away. The raw log and the boxes live under "Engineering view".
 */
/** Fired when the owner says "Show anyway" on a removed job; the detail is the ActivityEvent. */
export const SHOW_ANYWAY = "wl:show-anyway";

export function TodayRadar({ activity, it, latestLive, note, ready = 0 }: { activity: Activity | null; it: InboxItem | null; latestLive?: InboxItem | null; note?: string; ready?: number }) {
  const { api } = useJobs();
  const ev = funnelOf(activity);
  // JR-69: the api's own counts for today when it has them (the event list can be capped); the lists behind each chip come from the events.
  const [sum, setSum] = useState<ActivitySummary | null>(null);
  useEffect(() => { let off = false; api.activitySummary().then((s) => { if (!off) setSum(s); }, () => {}); return () => { off = true; }; }, [api, activity]);
  const f = sum ? { ...ev, scanned: sum.scanned, passed: sum.passed, above: sum.above, picked: sum.picked,
    removed: Object.entries(sum.removed_by_reason).map(([rule, count]) => ({ rule, count, events: ev.removed.find((r) => r.rule === rule)?.events ?? [] })).sort((a, b) => b.count - a.count) } : ev;
  const [shown, setShown] = useState<Record<string, "saving" | "done" | "failed">>({});
  const showAnyway = (ev: ActivityEvent) => {
    const id = ev.event_id;
    setShown((s) => ({ ...s, [id]: "saving" }));
    // The label teaches the rules; the job also joins today's list at once (the inbox listens for this).
    api.label(id, "show_anyway").then(() => { setShown((s) => ({ ...s, [id]: "done" })); window.dispatchEvent(new CustomEvent(SHOW_ANYWAY, { detail: ev })); }, () => setShown((s) => ({ ...s, [id]: "failed" })));
  };
  const [reason, setReason] = useState<string | null>(null);
  const [route, setRoute] = useState(false);
  const open = f.removed.find((r) => r.rule === reason);
  const rows: [string, number][] = [["Scanned", f.scanned], ["Passed your rules", f.passed], ["Above your bar", f.above], ["Picked", f.picked]];
  const steps = it ? timelineOf(it) : [];
  // One glance: what Wavelength did for you today.
  const line = todayLine({ ...f, removed: f.removed.reduce((s, r) => s + r.count, 0), ready }, activity?.sources ?? [], Date.now());
  return (
    <div className="grid min-h-0 gap-6 overflow-auto p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]" style={{ lineHeight: 1.6 }}>
      <section aria-label="Today's radar" className="flex flex-col gap-3">
        <p className="m-0" data-testid="today-headline"><strong className="t-lede block font-semibold text-ink-strong">{line.lead}</strong><span className="t-body">{line.rest}.</span></p>
        {note && <p className="t-meta m-0">{note}</p>}
        <h3 className="t-label m-0">What happened to today's postings</h3>
        <ol className="m-0 flex list-none flex-wrap items-baseline gap-x-5 gap-y-2 p-0" aria-label="Funnel">
          {rows.map(([label, n], i) => (
            <li key={label} className="flex items-baseline gap-2">
              {i > 0 && <span aria-hidden="true" className="text-soft">→</span>}
              <span className="t-lede text-ink-strong"><Figure value={n} decimals={0} /></span>
              <span className="t-body">{label}</span>
            </li>
          ))}
        </ol>
        {f.removed.length > 0 && (
          <div className="flex flex-col gap-2">
            <p className="t-meta m-0">Removed by your rules. Tap one to see which jobs, in case one was cut by mistake.</p>
            <div className="flex flex-wrap gap-2" role="group" aria-label="Removed because">
              {f.removed.map((r) => (
                <button key={r.rule} type="button" className="chip t-tab" aria-pressed={reason === r.rule} onClick={() => setReason(reason === r.rule ? null : r.rule)}>
                  {num(r.count)} {ruleName(r.rule)}
                </button>
              ))}
            </div>
            {open && (
              <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label={`Jobs removed: ${ruleName(open.rule)}`}>
                {open.events.length < open.count && <li className="t-meta">Showing {open.events.length} of {open.count} from today's list.</li>}
                {open.events.map((e) => (
                  <li key={e.event_id} className="t-body">
                    <a href={e.url} target="_blank" rel="noreferrer">{e.title}</a>
                    <span className="t-meta"> · {e.company?.name} </span>
                    {shown[e.event_id] === "done" ? <span className="t-meta text-match-text" role="status">Added to your list. Jobs like it will be shown from now on</span>
                      : <button type="button" className="linkbtn t-meta" disabled={shown[e.event_id] === "saving"} onClick={() => showAnyway(e)}>{shown[e.event_id] === "failed" ? "Couldn't save, try again" : "Show anyway"}</button>}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </section>
      <section aria-label="This job" className="flex min-h-0 flex-col gap-3">
        <h3 className="t-label m-0">{it ? "This job's story" : "Pick a job"}</h3>
        {it ? (
          <>
            {steps.length > 0
              ? <p className="t-lede m-0" data-testid="human-timeline">{steps.join(" → ")}</p>
              : <p className="t-meta m-0">No times recorded for this job.</p>}
            <button type="button" className="linkbtn t-meta self-start" aria-expanded={route} onClick={() => setRoute((v) => !v)}>{route ? "Hide how it travelled" : "Show how it travelled"}</button>
            {route && <div className="h-[260px] min-h-0"><RouteDock it={it} latest={latestLive} /></div>}
          </>
        ) : <p className="t-meta m-0">Choose a job in your list to see when it was posted and how fast it reached you.</p>}
      </section>
    </div>
  );
}
