import type { ReactNode } from "react";
import { useEffect, useMemo, useRef, useState } from "react";
import { buildTimeline } from "../../lib/timeline";
import type { InboxItem } from "../../lib/jobtypes";
import { useReducedMotionPref } from "../../lib/theme";
import type { Delivery } from "../../lib/types";
import { hopDuration, hopsOf, Network } from "../Inspector";
import { Play } from "../shell/Icons";

/**
 * JR-48: the Research route animation for one inbox job: a packet travelling ingest, embedder, router, the
 * matchers it was sent to, and the api, each hop taking as long (on a log scale) as it was measured to take.
 * It plays once when the job opens; Replay plays it again. The Inspector's own Network drawing is reused.
 */
export function RouteDock({ it, latest, idle }: { it: InboxItem; latest?: InboxItem | null; idle?: ReactNode }) {
  const hasRoute = (x: InboxItem | null | undefined) => !!x && ((x as unknown as Delivery).route?.calls?.length ?? 0) > 0;
  if (hasRoute(it)) return <RouteStage it={it} />;
  // First-fill jobs were matched from the archive at upload: no live route. Show the newest live one, said plainly.
  const live = hasRoute(latest) ? latest! : null;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <p className="t-meta m-0 px-3 pt-2" role="note">
        Matched from the archive when you uploaded your CV, so it has no live route{live ? "; here is the latest live delivery." : ". No live delivery has arrived yet."}
      </p>
      {live ? <div className="min-h-0 flex-1"><RouteStage key={live.event_id} it={live} /></div> : (
        <div className="min-h-0 flex-1 overflow-auto">
          <p className="t-meta m-0 px-3 pt-1">Your next live match will draw its route here. Until then, how many events reached each hop:</p>
          {idle}
        </div>
      )}
    </div>
  );
}

function RouteStage({ it }: { it: InboxItem }) {
  const d = it as unknown as Delivery;
  const { segments, totalMs } = useMemo(() => buildTimeline(d), [d]);
  const hops = useMemo(() => hopsOf(d, segments), [d, segments]);
  const reduce = useReducedMotionPref();
  const [step, setStep] = useState(reduce ? hops.length : 0);
  const [phase, setPhase] = useState(0);
  const [playing, setPlaying] = useState(!reduce);
  const [run, setRun] = useState(0);
  const raf = useRef(0);
  useEffect(() => {
    if (!playing || reduce) return;
    // The clock lives in a ref so StrictMode's double effects cannot skip a hop.
    const clock = { step: 0, phase: 0 };
    setStep(0); setPhase(0);
    let last = performance.now();
    const tick = (now: number) => {
      const dur = hopDuration(hops[Math.min(clock.step, hops.length - 1)].ms);
      clock.phase += (now - last) / dur;
      last = now;
      if (clock.phase >= 1) {
        clock.phase = 0; clock.step += 1; setStep(clock.step);
        if (clock.step >= hops.length) { setPlaying(false); setPhase(0); return; }
      }
      setPhase(clock.phase);
      raf.current = requestAnimationFrame(tick);
    };
    raf.current = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf.current);
  }, [playing, run, hops, reduce]);
  const current = playing ? Math.min(step, hops.length - 1) : null;
  const measured = hops.some((h) => h.ms !== null);
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="netwrap route-fill min-h-0 flex-1 p-2">
      <div className="route-bar flex items-center gap-3">
        <button type="button" className="btn t-tab" onClick={() => { setStep(0); setPhase(0); setPlaying(true); setRun((n) => n + 1); }}><Play />Replay route</button>
        <span className="t-data" role="status">
          {playing && current !== null ? `${hops[current].name}${hops[current].ms === null ? "" : `: ${Math.round(hops[current].ms!)} ms`}` : measured && totalMs > 0 ? `${(totalMs / 1000).toFixed(2)} s published to delivered` : "Hop times not recorded"}
        </span>
      </div>
        <Network d={d} hops={hops} step={step} phase={phase} playing={playing} current={current} reduce={reduce} totalMs={totalMs} wide />
      </div>
    </div>
  );
}
