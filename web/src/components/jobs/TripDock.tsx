import { StatusStrip } from "../stream";
import { useEffect, useRef, useState } from "react";
import { logOf, tripOf, type LogLine } from "../../lib/joblog";
import type { Activity, InboxItem } from "../../lib/jobtypes";
import type { Load } from "../../lib/jobs";
import { useReducedMotionPref } from "../../lib/theme";
import { Play } from "../shell/Icons";
import { Panel, SampleNote } from "../shell/Panel";

const hhmmss = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

/** Bottom dock: this job's trip through the pipeline, and the Radar's event log beside it. */
export function TripDock({ it, activity, sample, ready }: { it: InboxItem | null; activity: Load<Activity>; sample: boolean; ready: number }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => { const t = window.setInterval(() => setNow(Date.now()), 1000); return () => window.clearInterval(t); }, []);
  const due = activity.state === "ready" ? Math.min(...activity.data.sources.map((s) => Date.parse(s.next_due)).filter(Number.isFinite)) : NaN;
  const h = it?.hops;
  const lastHop = h?.matched && h.delivered ? Date.parse(h.delivered) - Date.parse(h.matched) : undefined;
  const total = h?.published && h.delivered ? Date.parse(h.delivered) - Date.parse(h.published) : undefined;
  const secs = Number.isFinite(due) ? Math.max(0, Math.round((due - now) / 1000)) : undefined;
  return (
    <Panel area="a-dock" title="Trip and event log" titleId="trip-title" headClass="dock-head"
      actions={sample ? <SampleNote>Sample timings</SampleNote> : undefined}>
      <div className="border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}>
        <StatusStrip label="Pipeline readings" readings={[
          { name: "index", label: "index", title: "Index version this match used", value: it ? `v${it.index_version}` : undefined },
          { name: "hop", label: "last hop", title: "Matched to delivered, this job", value: lastHop, suffix: "ms" },
          { name: "trip", label: "trip", title: "Published to delivered, this job", value: total === undefined ? undefined : (total / 1000).toFixed(2), suffix: "s" },
          { name: "ready", label: "ready", title: "Applications with a tailored CV ready", value: ready },
          { name: "sweep", label: "sweep", title: "Next source check due in", value: secs === undefined ? undefined : `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")}` },
        ]} />
      </div>
      <div className="tripdock min-h-0 flex-1">
        {it ? <Trip key={it.event_id} it={it} /> : <p className="t-meta m-0 p-4">Pick a job to see its trip.</p>}
        <EventLog lines={activity.state === "ready" ? logOf(activity.data.events) : []} focus={it?.event_id}
          note={activity.state === "error" ? `Activity unavailable: ${activity.message}` : activity.state === "loading" ? "Loading activity." : undefined} />
      </div>
    </Panel>
  );
}

function Trip({ it }: { it: InboxItem }) {
  const steps = tripOf(it);
  const reduce = useReducedMotionPref();
  const [lit, setLit] = useState(steps.length);
  const timer = useRef(0);
  const play = () => {
    window.clearInterval(timer.current);
    if (reduce) { setLit(steps.length); return; }
    setLit(0);
    let n = 0;
    // One hop every 380 ms; the real gaps are printed, not acted out (a 3.5 s embed would stall the replay).
    timer.current = window.setInterval(() => { n += 1; setLit(n); if (n >= steps.length) window.clearInterval(timer.current); }, 380);
  };
  useEffect(() => () => window.clearInterval(timer.current), []);
  const total = it.hops?.published && it.hops?.delivered ? Date.parse(it.hops.delivered) - Date.parse(it.hops.published) : null;
  return (
    <div className="trip scroll p-3">
      <div className="mb-2 flex items-center gap-3">
        <button type="button" className="btn t-tab" onClick={play}><Play />Replay trip</button>
        {total !== null && <span className="t-data">{(total / 1000).toFixed(2)} s published to delivered</span>}
      </div>
      <ol className="tripline m-0 list-none p-0" aria-label={`Trip of ${it.event.title}`}>
        {steps.map((s, i) => (
          <li key={s.key} className={`tripstep ${i < lit ? "is-lit" : ""}`}>
            {s.via && (
              <span className={`tripedge ${s.via.kind}`}>
                <span className="t-data topic">{s.via.name}</span>
              </span>
            )}
            <span className="tripnode" title={s.note}>
              <span className="t-tab">{s.node}</span>
              <span className="t-data text-soft">{s.ms !== null ? `+${s.ms < 1000 ? `${Math.round(s.ms)} ms` : `${(s.ms / 1000).toFixed(1)} s`}` : s.at ? hhmmss(s.at) : "–"}</span>
              {s.key === "matched" && s.note && <span className="t-meta">{s.note}</span>}
            </span>
          </li>
        ))}
      </ol>
      <p className="t-meta m-0 mt-2"><span className="legend dashed" aria-hidden="true" /> Pub/Sub topic <span className="legend solid ml-3" aria-hidden="true" /> gRPC call</p>
    </div>
  );
}

function EventLog({ lines, focus, note }: { lines: LogLine[]; focus?: string; note?: string }) {
  const [now, setNow] = useState(() => Date.now());
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), 2000); return () => clearInterval(t); }, []);
  const shown = lines.filter((l) => Date.parse(l.at) <= now).slice(-60);
  // Scroll the log itself to the newest line; scrollIntoView would scroll the page too.
  useEffect(() => { const el = end.current; if (el) el.scrollTop = el.scrollHeight; }, [shown.length]);
  return (
    <div className="eventlog">
      <h3 className="t-label m-0 px-3 pb-1 pt-3">Event log</h3>
      {note && <p className="t-meta m-0 px-3">{note}</p>}
      {/* role=log can't sit on a list, so lines are plain divs; tabIndex lets keyboard users scroll it. */}
      <div ref={end} role="log" aria-label="Event log" tabIndex={0} className="scroll t-data m-0 min-h-0 flex-1 p-3 pt-1">
        {shown.map((l, i) => (
          <div key={i} className={`logline k-${l.kind} ${focus && l.event_id === focus ? "is-focus" : ""}`}>
            <span className="text-soft" title={l.text}>{hhmmss(l.at)}</span> <span className="topic">{l.topic}</span> {l.text}
          </div>
        ))}
      </div>
    </div>
  );
}
