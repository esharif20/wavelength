import { PipelineToday } from "./PipelineToday";
import { StatusStrip } from "../stream";
import { useEffect, useRef, useState } from "react";
import { logOf, tripOf, type LogLine } from "../../lib/joblog";
import type { Activity, InboxItem, Profile } from "../../lib/jobtypes";
import { RouteDock } from "./RouteDock";
import { TodayRadar } from "./TodayRadar";
import { hopCounts, hopOf, HOPS, indexVersion, sweepText, type Hop } from "./idle";
import type { Load } from "../../lib/jobs";
import { useReducedMotionPref } from "../../lib/theme";
import { devTools } from "../../lib/devtools";
import { Play } from "../shell/Icons";
import { Segment } from "../bits";
import { Panel, SampleNote } from "../shell/Panel";

const hhmmss = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

/** Bottom dock: this job's trip through the pipeline, and the Radar's event log beside it. */
export function TripDock({ it, activity, sample, ready, profile, latestLive, open = true, onFold, items = [] }: { latestLive?: InboxItem | null;
  /** Every delivery the inbox holds: the Engineering view's pipeline reads them (no request of its own). */
  items?: InboxItem[];
  /** Folded, the dock is only its header; onFold switches it (wide screens only, see .dock-folded). */
  open?: boolean; onFold?(): void; it: InboxItem | null; activity: Load<Activity>; sample: boolean; ready: number; profile?: Profile | null }) {
  const [now, setNow] = useState(Date.now());
  const [view, setView] = useState<"pipe" | "route" | "boxes">("pipe");
  // JR-65: the plain-words funnel is the default; the pipeline internals sit behind "Engineering view".
  const [mode, setMode] = useState<"today" | "eng">("today");
  useEffect(() => { const t = window.setInterval(() => setNow(Date.now()), 1000); return () => window.clearInterval(t); }, []);
  // JR-57: a live arrival pops its boxes over the stage, then they settle into the dock.
  const arrivedId = latestLive?.event_id ?? null;
  const seen = useRef<string | null>(arrivedId);
  const [pop, setPop] = useState<InboxItem | null>(null);
  const reduceMotion = useReducedMotionPref();
  useEffect(() => {
    if (arrivedId === seen.current) return;
    const first = seen.current === null;
    seen.current = arrivedId;
    if (first || !latestLive || reduceMotion) return;
    setPop(latestLive);
  }, [arrivedId]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!pop) return;
    const t = window.setTimeout(() => setPop(null), 2600);
    return () => window.clearTimeout(t);
  }, [pop]);
  const act = activity.state === "ready" ? activity.data : null;
  const h = it?.hops;
  const lastHop = h?.matched && h.delivered ? Date.parse(h.delivered) - Date.parse(h.matched) : undefined;
  const total = h?.published && h.delivered ? Date.parse(h.delivered) - Date.parse(h.published) : undefined;
  const idx = indexVersion(it, profile ?? null, act);
  return (
    <>
    {pop && <ArrivalPop it={pop} />}
    <Panel area="a-dock" title={mode === "today" ? "Today's radar" : "Trip and event log"} titleId="trip-title" note={sample ? <SampleNote>Sample timings</SampleNote> : undefined} headClass="dock-head" className={mode === "today" ? "dock-today" : ""}
      actions={<>
        {onFold && <button type="button" className="btn ghost t-tab dock-fold hide-phone" aria-expanded={open} onClick={onFold}>{open ? "Hide" : "Show"}</button>}
        {sample && it && devTools(sample) && <button type="button" className="btn ghost t-tab" onClick={() => setPop(it)}>Simulate arrival</button>}
        <Segment label="Dock view" value={mode} onChange={(v) => setMode(v as "today" | "eng")} items={[{ value: "today", label: "Today's radar" }, { value: "eng", label: "Engineering view" }]} />
        {mode === "eng" && <Segment label="Trip view" value={it || view === "pipe" ? view : "pipe"} onChange={(v) => setView(v as "pipe" | "route" | "boxes")}
          items={[{ value: "pipe", label: "Pipeline" }, ...(it ? [{ value: "boxes", label: "Boxes" }, { value: "route", label: "Route" }] : [])]} />}
      </>}>
      {mode === "today" ? (
        <TodayRadar activity={act} it={it} latestLive={latestLive} ready={ready}
          note={activity.state === "error" ? `Activity unavailable: ${activity.message}` : activity.state === "loading" ? "Loading activity." : undefined} />
      ) : (
        <>
      <div className="border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}>
        <StatusStrip label="Pipeline readings" readings={[
          { name: "index", label: "index", title: "Index version this match used", value: idx ? `v${idx}` : undefined },
          { name: "hop", label: "last hop", title: "Matched to delivered, this job", value: lastHop, suffix: "ms" },
          { name: "trip", label: "trip", title: "Published to delivered, this job", value: total === undefined ? undefined : (total / 1000).toFixed(2), suffix: "s" },
          { name: "ready", label: "ready", title: "Applications with a tailored CV ready", value: ready },
          { name: "sweep", label: "sweep", title: "Next source check due in", value: sweepText(act, now) },
        ]} />
      </div>
      <div className="tripdock min-h-0 flex-1">
        {view === "pipe" ? <PipelineToday items={items} activity={act} mySub={profile?.sub_id} now={now} />
          : !it ? <IdleTrip activity={act} />
          : view === "route" ? <RouteDock key={it.event_id} it={it} latest={latestLive} idle={<IdleTrip activity={act} hint={false} />} />
          : <Trip key={it.event_id} it={it} />}
        <EventLog lines={activity.state === "ready" ? logOf(activity.data.events) : []} focus={it?.event_id}
          note={activity.state === "error" ? `Activity unavailable: ${activity.message}` : activity.state === "loading" ? "Loading activity." : undefined} />
      </div>
        </>
      )}
    </Panel>
    </>
  );
}

/** The reference-site pop-up: the new job's boxes spring up over the stage one after another, then drop away. */
function ArrivalPop({ it }: { it: InboxItem }) {
  const steps = tripOf(it);
  return (
    <div className="boxpop" role="status" aria-label={`New job arrived: ${it.event.title}`}>
      <p className="t-label m-0">New match · {it.event.title}</p>
      <ol className="m-0 flex list-none flex-wrap justify-center gap-2 p-0">
        {steps.map((s, i) => (
          <li key={s.key} className="boxpop-box" style={{ animationDelay: `${i * 110}ms` }}>
            <span className="t-tab">{s.node}</span>
            <span className="t-data text-soft">{s.ms !== null ? `+${s.ms < 1000 ? `${Math.round(s.ms)} ms` : `${(s.ms / 1000).toFixed(1)} s`}` : s.at ? hhmmss(s.at) : "–"}</span>
          </li>
        ))}
      </ol>
    </div>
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

const HOP_NODE: Record<Hop, { node: string; via?: { kind: "pubsub" | "grpc" | "http"; name: string } }> = {
  published: { node: "sources" },
  ingest: { node: "ingest", via: { kind: "http", name: "poll" } },
  embedded: { node: "embedder", via: { kind: "pubsub", name: "events.raw" } },
  routed: { node: "router", via: { kind: "pubsub", name: "events.embedded" } },
  matched: { node: "matchers", via: { kind: "grpc", name: "Match" } },
  delivered: { node: "api", via: { kind: "pubsub", name: "matches" } },
};

/** No job open: the same boxes with how many events reached each hop, and a pulse on the hop the newest log line names. */
function IdleTrip({ activity, hint = true }: { activity: Activity | null; hint?: boolean }) {
  const counts = hopCounts(activity);
  const lines = activity ? logOf(activity.events) : [];
  const last = lines[lines.length - 1];
  const hop = hopOf(last);
  const [pulse, setPulse] = useState<Hop | null>(null);
  const key = last ? `${last.at}|${last.topic}|${last.event_id}` : "";
  useEffect(() => {
    if (!hop) return;
    setPulse(hop);
    const t = window.setTimeout(() => setPulse(null), 1400);
    return () => window.clearTimeout(t);
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="trip scroll p-3">
      {hint && <p className="t-meta m-0 mb-2">Pick a job to see its own trip. These are the jobs in the log, by hop.</p>}
      <ol className="tripline m-0 list-none p-0" aria-label="Pipeline hops with counts">
        {HOPS.map((h) => (
          <li key={h} className="tripstep is-lit" data-pulse={pulse === h ? "on" : undefined}>
            {HOP_NODE[h].via && <span className={`tripedge ${HOP_NODE[h].via!.kind}`}><span className="t-data topic">{HOP_NODE[h].via!.name}</span></span>}
            <span className="tripnode" style={pulse === h ? { outline: "2px solid var(--active)", outlineOffset: 1 } : undefined}>
              <span className="t-tab">{HOP_NODE[h].node}</span>
              <span className="t-data text-ink-strong">{counts[h].toLocaleString("en-US")}</span>
            </span>
          </li>
        ))}
      </ol>
    </div>
  );
}
