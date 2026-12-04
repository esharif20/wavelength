import { startTransition, useEffect, useRef, useState } from "react";
import { tripOf } from "../../lib/joblog";
import type { Activity, InboxItem, Profile } from "../../lib/jobtypes";
import type { Load } from "../../lib/jobs";
import { useReducedMotionPref } from "../../lib/theme";
import { devTools } from "../../lib/devtools";
import { Segment } from "../bits";
import { LiveDock, type LiveMode } from "./LiveDock";
import { Panel, SampleNote } from "../shell/Panel";

const hhmmss = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

/**
 * Bottom dock (owner ask): one Live view. A radar of today's jobs (angle = role family, distance = fit, new arrivals
 * ping), or the same jobs as dots down the pipeline with each hop's real time. Numbers and motion, no sentences.
 * InboxView keeps this memoised (StillDock): its props stay stable across a drag.
 */
export function TripDock({ it, activity, sample, latestLive, open = true, onFold, items = [], picked, steered }: { latestLive?: InboxItem | null;
  /** Bumped when a dial is released (the Live dock sends the picks through once). */
  steered?: number;
  /** Today's picks (ids joined by ","), handed to the Live dock so You counts what the list shows. */
  picked?: string;
  /** Every delivery the inbox holds: the radar and the pipeline read them (no request of their own). */
  items?: InboxItem[];
  /** Folded, the dock is only its header; onFold switches it (wide screens only, see .dock-folded). */
  open?: boolean; onFold?(): void; it: InboxItem | null; activity: Load<Activity>; sample: boolean; ready?: number; profile?: Profile | null }) {
  // Pipeline first (identity layout, owner 2026-12-04): the distributed system, counted hop by hop, is what the dock is
  // for; the Steer stage beside it already draws a radar.
  const [mode, setMode] = useState<LiveMode>("pipeline");
  // JR-57: a live arrival pops its boxes over the stage, then they settle into the dock; the radar pings it.
  const arrivedId = latestLive?.event_id ?? null;
  const seen = useRef<string | null>(arrivedId);
  const [pop, setPop] = useState<InboxItem | null>(null);
  const [arrival, setArrival] = useState<{ it: InboxItem; n: number } | null>(null);
  const reduceMotion = useReducedMotionPref();
  const land = (x: InboxItem) => setArrival((a) => ({ it: x, n: (a?.n ?? 0) + 1 }));
  useEffect(() => {
    if (arrivedId === seen.current) return;
    const first = seen.current === null;
    seen.current = arrivedId;
    if (first || !latestLive) return;
    land(latestLive);
    if (!reduceMotion) setPop(latestLive);
  }, [arrivedId]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!pop) return;
    const t = window.setTimeout(() => setPop(null), 2600);
    return () => window.clearTimeout(t);
  }, [pop]);
  const act = activity.state === "ready" ? activity.data : null;
  // A simulated arrival is a fresh copy of the open job, delivered now, so it lands as new on the radar.
  const simulate = () => {
    const base = it ?? latestLive ?? items[0];
    if (!base) return;
    const now = Date.now(), at = (ms: number) => new Date(now - ms).toISOString();
    const x: InboxItem = { ...base, event_id: `${base.event_id}~sim${now}`, hops: { published: at(2400), embedded: at(1900), routed: at(1500), matched: at(1340), delivered: at(0) } };
    land(x);
    // The pop-up mounts a frame later: rendering it with the click cost a 33 ms frame at 6x (dock trace).
    if (!reduceMotion) startTransition(() => setPop(x));
  };
  return (
    <>
    {pop && <ArrivalPop it={pop} />}
    <Panel area="a-dock" title="Live" titleId="trip-title" note={sample ? <SampleNote>Sample timings</SampleNote> : undefined} headClass="dock-head" className="dock-live"
      actions={<>
        {onFold && <button type="button" className="btn ghost t-tab dock-fold hide-phone" aria-expanded={open} onClick={onFold}>{open ? "Hide" : "Show"}</button>}
        {sample && devTools(sample) && <button type="button" className="btn ghost t-tab" onClick={simulate}>Simulate arrival</button>}
        <Segment label="Live view" value={mode} onChange={(v) => startTransition(() => setMode(v as LiveMode))} items={[{ value: "radar", label: "Radar" }, { value: "pipeline", label: "Pipeline" }]} />
      </>}>
      {activity.state === "error" && <p className="t-meta m-0 px-4 pt-2">Activity unavailable</p>}
      <LiveDock mode={mode} items={items} activity={act} arrival={arrival} picked={picked} steered={steered} />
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
