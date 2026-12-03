import { shardRuns, shardsByWorker } from "../lib/placement";
import { useEffect, useMemo, useRef, useState } from "react";
import { buildTimeline, type Segment } from "../lib/timeline";
import { navigate } from "../lib/route";
import { useReducedMotionPref } from "../lib/theme";
import type { Delivery } from "../lib/types";
import { useWorkbench } from "../lib/workbench";
import { Figure, Mark, Segment as Seg, type MarkStatus } from "./bits";
import { Back, NodeGlyph, Pause, Play, Reset, StepIcon } from "./shell/Icons";
import { IsoGrid, Panel, SampleNote, Tabs, tabPanelProps } from "./shell/Panel";
import { fmtTime, SOURCE_NAME } from "./Why";

// Network layout, viewBox units. Ingest -> embedder -> router -> 3 matchers (fanned) -> api.
const VW = 900, VH = 470, NW = 120, NH = 84;
const POS: Record<string, [number, number]> = {
  ingest: [90, 200], embedder: [270, 200], router: [450, 200],
  "matcher-0": [630, 70], "matcher-1": [630, 200], "matcher-2": [630, 330], api: [810, 200],
};
const NODE_INFO: Record<string, { label: string; sub: string; kind: string; hue: string }> = {
  ingest: { label: "Ingest", sub: "Cloud Run · Go", kind: "ingest", hue: "var(--publish)" },
  embedder: { label: "Embedder", sub: "Cloud Run · Python", kind: "embedder", hue: "var(--embed)" },
  router: { label: "Router", sub: "Cloud Run · Go", kind: "router", hue: "var(--route)" },
  // Shards held per matcher come from the index placement (2 replicas), never a fixed split.
  ...Object.fromEntries(Object.entries(shardsByWorker()).map(([w, xs]) => [w, { label: `Matcher ${w.slice(-1)}`, sub: `shards ${shardRuns(xs)}`, kind: "matcher", hue: "var(--route)" }])),
  api: { label: "Api", sub: "Cloud Run · Go", kind: "api", hue: "var(--match)" },
};
const SPEEDS = ["0.1", "0.5", "1"] as const;

interface Hop {
  key: string;
  name: string;
  service: string;
  nodes: string[];
  lanes: Segment[];
  startMs: number | null;
  ms: number | null;
  hue: string;
  sentence: string;
  status: "ok" | "failed" | "hedged";
  coldStart: boolean;
}

export function hopsOf(d: Delivery, segs: Segment[]): Hop[] {
  const by = (id: string) => segs.filter((s) => s.id === id || (id === "call" && s.id.startsWith("call-")));
  const span = (ls: Segment[]) => (ls.length ? { startMs: Math.min(...ls.map((s) => s.startMs)), ms: Math.max(...ls.map((s) => s.startMs + s.durMs)) - Math.min(...ls.map((s) => s.startMs)) } : { startMs: null, ms: null });
  const calls = by("call");
  const failed = calls.some((c) => c.status === "unavailable" || c.status === "timeout");
  const hedged = calls.some((c) => c.status === "hedged" || c.status === "failover");
  const src = SOURCE_NAME[d.event.source] ?? d.event.source;
  const mk = (key: string, name: string, service: string, nodes: string[], lanes: Segment[], hue: string, sentence: string, status: Hop["status"] = "ok"): Hop => ({
    key, name, service, nodes, lanes, hue, sentence, status, ...span(lanes), coldStart: lanes.some((l) => l.possibleColdStart),
  });
  return [
    { ...mk("published", "Published", "ingest", ["ingest"], [], "var(--publish)", `${src} published it; ingest read it and put it on events.raw.`), startMs: 0, ms: 0 },
    mk("embedded", "Embedded", "embedder", ["ingest", "embedder"], by("embed"), "var(--embed)", "The embedder turned the text into a 384-number vector with bge-small."),
    mk("routed", "Routed", "router", ["embedder", "router"], by("route"), "var(--route)", "The router chose which shards to ask and sent the vector to their matchers."),
    mk("matched", "Matched", `${calls.length} matchers`, ["router", ...calls.map((c) => c.to)], calls, "var(--route)", `${calls.length} matchers scored it against their shards' Subscriptions in parallel.`, failed ? "failed" : hedged ? "hedged" : "ok"),
    mk("delivered", "Delivered", "api", ["router", "api"], by("deliver"), "var(--match)", "The api wrote the Delivery, so it appeared in your feed."),
  ];
}

/** On-screen time for one hop: long hops take longer, but nothing waits more than 1.6 s at 1x. */
export const hopDuration = (ms: number | null) => Math.min(1600, Math.max(300, 120 * Math.log2(1 + (ms ?? 0))));

export function Inspector({ deliveries, pinned, onPin }: { deliveries: Delivery[]; pinned?: string; onPin?(id: string): void }) {
  const [localPin, setLocalPin] = useState<string | null>(null);
  const pinId = pinned ?? localPin;
  const d = deliveries.find((x) => x.id === pinId) ?? deliveries[0] ?? null;
  if (!d) {
    return (
      <div className="bench no-dock">
        <Panel title="Deliveries" area="a-list"><p className="t-meta m-0 p-4">Nothing is on your wavelength yet. Lower the bar in Steer, then pin an item here.</p></Panel>
        <section aria-label="Network stage" className="panel a-stage relative overflow-hidden"><IsoGrid /></section>
        <Panel title="Hop details" area="a-details"><p className="t-meta m-0 p-4">Pin a delivery to play its trip.</p></Panel>
      </div>
    );
  }
  return <Trip key={d.id} d={d} deliveries={deliveries} onPin={(id) => (onPin ? onPin(id) : setLocalPin(id))} />;
}

function Trip({ d, deliveries, onPin }: { d: Delivery; deliveries: Delivery[]; onPin(id: string): void }) {
  const { segments, totalMs } = useMemo(() => buildTimeline(d), [d]);
  const hops = useMemo(() => hopsOf(d, segments), [d, segments]);
  const reduce = useReducedMotionPref();
  // Playback state: `step` hops are complete; `phase` is progress (0..1) through hop `step`.
  const [step, setStep] = useState(0);
  const [phase, setPhase] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<(typeof SPEEDS)[number]>("1");
  const [tab, setTab] = useState<"network" | "sequence">("network");
  const [said, setSaid] = useState("");
  const raf = useRef(0);

  useEffect(() => {
    if (!playing) return;
    if (reduce) {
      // No travel: each hop lands at once, a beat apart, so the sequence is still readable.
      const t = setInterval(() => {
        setStep((s) => Math.min(hops.length, s + 1));
      }, 700 / Number(speed));
      return () => clearInterval(t);
    }
    // The clock lives in a ref and React only sees the result, so StrictMode's double updaters can't skip hops.
    let last = performance.now();
    const clock = { step, phase };
    const tick = (now: number) => {
      const dt = now - last;
      last = now;
      const dur = hopDuration(hops[Math.min(clock.step, hops.length - 1)].ms) / Number(speed);
      clock.phase += dt / dur;
      if (clock.phase >= 1) {
        clock.phase = 0;
        clock.step += 1;
        setStep(clock.step);
        if (clock.step >= hops.length) { setPlaying(false); setPhase(0); return; }
      }
      setPhase(clock.phase);
      raf.current = requestAnimationFrame(tick);
    };
    raf.current = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf.current);
  }, [playing, speed, hops, reduce]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { if (step >= hops.length) setPlaying(false); }, [step, hops.length]);

  // Announce each hop as it completes.
  useEffect(() => {
    if (step === 0) return;
    const h = hops[step - 1];
    setSaid(`Hop ${step} of ${hops.length}, ${h.name}, ${h.ms === null ? "not recorded" : `${Math.round(h.ms)} milliseconds`}`);
  }, [step, hops]);

  const current = playing || (step > 0 && step < hops.length) ? Math.min(step, hops.length - 1) : null;
  const play = () => { if (step >= hops.length) { setStep(0); setPhase(0); } setPlaying((p) => !p); };
  const stepOnce = () => { setPlaying(false); setPhase(0); setStep((s) => Math.min(hops.length, s + 1)); };
  const back = () => { setPlaying(false); setPhase(0); setStep((s) => Math.max(0, s - 1)); };
  const reset = () => { setPlaying(false); setPhase(0); setStep(0); };

  const hopStatus = (i: number): MarkStatus =>
    i < step ? (hops[i].status === "failed" ? "failed" : "done") : i === step && playing ? "running" : "pending";

  return (
    <div className="bench">
      <Panel title="Deliveries" area="a-list" titleId="deliveries-title">
        {d.sample && <p className="t-meta m-0 border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}><SampleNote>Sample timings</SampleNote> Real items; their hop timings are not measured.</p>}
        <ul className="scroll m-0 flex-1 list-none p-0" aria-label="Deliveries">
          {deliveries.map((x) => {
            const on = x.id === d.id;
            return (
              <li key={x.id} className="border-b" style={{ borderColor: "var(--line-soft)" }}>
                <button type="button" aria-pressed={on} onClick={() => onPin(x.id)}
                  className={`delivery-row block w-full border-0 px-4 py-3 text-left ${on ? "is-on" : ""}`}>
                  <span className="t-body clamp-2 font-semibold text-ink-strong">{x.event.title}</span>
                  <span className="t-meta mt-1 block">{SOURCE_NAME[x.event.source] ?? x.event.source} · {fmtTime(x.event.published_at)} · <span className="t-num">{x.score.toFixed(2)}</span></span>
                </button>
                {on && (
                  <ol className="m-0 list-none px-4 pb-3" aria-label="Hops">
                    {hops.map((h, i) => (
                      <li key={h.key} className={`grid grid-cols-[20px_minmax(0,1fr)_auto] items-center gap-2 py-1 ${i === current ? "text-ink-strong" : ""}`}>
                        <Mark status={hopStatus(i)} size={16} />
                        <span className="t-tab">{h.name}{h.status === "hedged" && <span className="dot ml-2" style={{ background: "var(--route)" }} title="A matcher call was hedged" />}</span>
                        <span className="t-data text-soft">{h.ms === null ? "–" : `${Math.round(h.ms)} ms`}</span>
                      </li>
                    ))}
                  </ol>
                )}
              </li>
            );
          })}
        </ul>
      </Panel>

      <section aria-label="Network stage" className="panel a-stage relative overflow-hidden">
        <div className="relative min-h-0 flex-1 bg-stage">
          <IsoGrid />
          <div className="absolute left-3 top-3 z-[2]">
            <Tabs<"network" | "sequence"> idPrefix="net" label="Stage view" value={tab} onChange={setTab}
              tabs={[{ id: "network", label: "Network" }, { id: "sequence", label: "Sequence", disabled: true }]} />
          </div>
          <div {...tabPanelProps("net", "network")} tabIndex={0} className="netwrap absolute inset-0 pt-12">
            <Network d={d} hops={hops} step={step} phase={phase} playing={playing} current={current} reduce={reduce} totalMs={totalMs} />
          </div>
        </div>
      </section>

      <HopDetails d={d} hops={hops} step={step} current={current} totalMs={totalMs} />

      <Panel area="a-dock" title="Trace" titleId="trace-title" headClass="dock-head"
        actions={
          <div className="transport flex items-center gap-2" role="group" aria-label="Playback">
            <Seg label="Playback speed" value={speed} onChange={(v) => setSpeed(v as typeof speed)} items={SPEEDS.map((s) => ({ value: s, label: `${s}×` }))} />
            <button type="button" className="btn icon" aria-label="Back one hop" onClick={back} disabled={step === 0}><Back /></button>
            <button type="button" className="btn primary t-tab min-w-[92px]" onClick={play}>{playing ? <><Pause />Pause</> : <><Play />Play</>}</button>
            <button type="button" className="btn t-tab" onClick={stepOnce} disabled={step >= hops.length}><StepIcon />Step</button>
            <button type="button" className="btn t-tab" onClick={reset}><Reset />Reset</button>
          </div>
        }>
        <p role="status" className="sr-only">{said}</p>
        <TraceTable segments={segments} hops={hops} current={current} step={step} />
      </Panel>
    </div>
  );
}

/** `wide` (the dock) squeezes the matchers' vertical spread so the diagram's shape fits a short, wide box. */
function center(id: string, wide = false): [number, number] {
  const [x, y] = POS[id] ?? [630, 200];
  return [x, wide ? 200 + (y - 200) * 0.7 : y];
}

function laneEnds(s: Segment, wide = false): [number, number, number, number] {
  const [x1, y1] = center(s.from, wide), [x2, y2] = center(s.to, wide);
  // Leave from the right edge of the source card, arrive at the left edge of the target.
  return [x1 + NW / 2, y1, x2 - NW / 2, y2];
}

function useCamera(target: [number, number, number, number], reduce: boolean) {
  const [vb, setVb] = useState(target);
  const from = useRef(target);
  const key = target.join(",");
  useEffect(() => {
    if (reduce) { setVb(target); from.current = target; return; }
    const start = performance.now();
    const a = from.current;
    let id = 0;
    const ease = (t: number) => 1 - Math.pow(1 - t, 4);
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / 620);
      const v = a.map((x, i) => x + (target[i] - x) * ease(t)) as [number, number, number, number];
      from.current = v;
      setVb(v);
      if (t < 1) id = requestAnimationFrame(tick);
    };
    id = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(id);
  }, [key, reduce]); // eslint-disable-line react-hooks/exhaustive-deps
  return vb;
}

// `wide` crops the idle frame to the nodes (no bowed api lane): a short, wide dock shows them larger.
function frameFor(nodes: string[], wide = false): [number, number, number, number] {
  if (nodes.length === 0) return wide ? [20, 52, VW - 40, 320] : [0, 0, VW, VH];
  const xs = nodes.map((n) => center(n, wide)[0]), ys = nodes.map((n) => center(n, wide)[1]);
  let x0 = Math.min(...xs) - NW, x1 = Math.max(...xs) + NW, y0 = Math.min(...ys) - NH, y1 = Math.max(...ys) + NH;
  // Keep the stage's aspect and never zoom past 1.6x, so the camera moves rather than jumps.
  let w = Math.max(x1 - x0, VW / 1.6), h = Math.max(y1 - y0, VH / 1.6);
  if (w / h > VW / VH) h = w * VH / VW; else w = h * VW / VH;
  const cx = (x0 + x1) / 2, cy = (y0 + y1) / 2;
  x0 = Math.max(0, Math.min(VW - w, cx - w / 2)); y0 = Math.max(0, Math.min(VH - h, cy - h / 2));
  return [x0, y0, w, h];
}

export function Network({ d, hops, step, phase, playing, current, reduce, totalMs, wide }: {
  d: Delivery; hops: Hop[]; step: number; phase: number; playing: boolean; current: number | null; reduce: boolean; totalMs: number; wide?: boolean;
}) {
  const called = hops[3].lanes.map((l) => l.to);
  const nodes = ["ingest", "embedder", "router", "matcher-0", "matcher-1", "matcher-2", "api"];
  const focusNodes = current !== null && playing ? hops[current].nodes : [];
  const vb = useCamera(frameFor(focusNodes, wide), reduce);
  const bowY = wide ? 355 : 470;
  const lanes = hops.flatMap((h, i) => h.lanes.map((s) => ({ s, i, h })));
  return (
    <svg viewBox={vb.join(" ")} className="block h-full w-full" role="img"
      aria-label={`Route of "${d.event.title}" through ${called.join(", ") || "no matchers"}, ${Math.round(totalMs)} ms`}>
      {lanes.map(({ s, i, h }, li) => {
        const [x1, y1, x2, y2] = laneEnds(s, wide);
        // router -> api would run through matcher-1, so it bows under the matchers.
        const bow = s.from === "router" && s.to === "api";
        const path = bow ? `M${x1 - NW / 2} ${y1 + NH / 2} C ${x1 - NW / 2} ${bowY}, ${x2 + NW / 2} ${bowY}, ${x2 + NW / 2} ${y2 + NH / 2}` : `M${x1} ${y1} L${x2} ${y2}`;
        const at = (t: number): [number, number] => {
          if (!bow) return [x1 + (x2 - x1) * t, y1 + (y2 - y1) * t];
          const P = [[x1 - NW / 2, y1 + NH / 2], [x1 - NW / 2, bowY], [x2 + NW / 2, bowY], [x2 + NW / 2, y2 + NH / 2]];
          const u = 1 - t;
          return [0, 1].map((k) => u * u * u * P[0][k] + 3 * u * u * t * P[1][k] + 3 * u * t * t * P[2][k] + t * t * t * P[3][k]) as [number, number];
        };
        const [mx, my] = at(0.5);
        const done = i < step;
        const active = i === step && playing;
        const bad = s.status === "unavailable" || s.status === "timeout";
        // Matcher packets leave 12% of the hop apart (PE's 160 ms fan-out stagger at 1x).
        const lag = s.id.startsWith("call-") ? Number(s.id.slice(5)) * 0.12 : 0;
        const p = active ? Math.max(0, Math.min(1, (phase - lag) / 0.76)) : done ? 1 : 0;
        const [px, py] = at(p);
        return (
          <g key={s.id + li}>
            <path d={path} fill="none" stroke="var(--line)" strokeWidth={1.5} strokeDasharray="4 4" opacity={0.7} />
            {(done || active) && (
              <path d={path} fill="none" stroke={bad ? "var(--fault)" : h.hue} strokeWidth={active ? 2.4 : 1.75}
                strokeDasharray={active && !reduce ? "8 8" : bad ? "4 4" : undefined} className={active && !reduce ? "flow" : undefined}
              />
            )}
            {active && !reduce && p > 0 && p < 1 && (
              <circle cx={px} cy={py} r={5} fill={h.hue} stroke="var(--panel)" strokeWidth={2} />
            )}
            {done && (
              <text x={mx} y={my - 8} textAnchor="middle" fill="var(--ink-strong)"
                style={{ font: "500 12px var(--font-data)" }} paintOrder="stroke" stroke="var(--stage)" strokeWidth={4}>
                {s.durMs.toFixed(s.durMs < 10 ? 1 : 0)} ms
              </text>
            )}
          </g>
        );
      })}
      {nodes.map((n) => {
        const [x, y] = center(n, wide);
        const info = NODE_INFO[n];
        const idle = n.startsWith("matcher") && !called.includes(n);
        const faded = idle || (focusNodes.length > 0 && !focusNodes.includes(n));
        const failed = hops[3].lanes.some((l) => l.to === n && (l.status === "unavailable" || l.status === "timeout"));
        const reached = hops.some((h, i) => i < step && h.nodes[h.nodes.length - 1] === n) || (n.startsWith("matcher") && step > 3 && called.includes(n));
        return (
          <g key={n} opacity={faded ? 0.35 : 1} style={{ transition: "opacity 400ms var(--ease-out)" }} aria-hidden="true">
            <rect x={x - NW / 2} y={y - NH / 2} width={NW} height={NH} rx={2} fill="var(--panel)" stroke={failed ? "var(--fault)" : "var(--line)"} />
            <rect x={x - NW / 2} y={y - NH / 2} width={NW} height={3} fill={info.hue} />
            <g transform={`translate(${x - NW / 2 + 12} ${y - NH / 2 + 14})`} color={reached ? "var(--ink-strong)" : "var(--ink)"}>
              <NodeGlyph kind={info.kind} size={24} />
            </g>
            {reached && <circle cx={x + NW / 2 - 14} cy={y - NH / 2 + 16} r={4} fill={failed ? "var(--fault)" : "var(--match)"} />}
            <text x={x - NW / 2 + 12} y={y + 12} fill="var(--ink-strong)" style={{ fontWeight: 700, fontSize: 13, fontFamily: "var(--font-cond)", fontStretch: "85%", letterSpacing: ".06em" }}>{info.label.toUpperCase()}</text>
            <text x={x - NW / 2 + 12} y={y + 28} fill="var(--ink-soft)" style={{ font: "400 12px var(--font-text)" }}>{info.sub}</text>
          </g>
        );
      })}
    </svg>
  );
}

function HopDetails({ d, hops, step, current, totalMs }: { d: Delivery; hops: Hop[]; step: number; current: number | null; totalMs: number }) {
  const show = current ?? (step > 0 && step < hops.length ? step - 1 : null);
  if (step >= hops.length) {
    const timed = hops.filter((h) => h.ms !== null && h.key !== "published");
    const slow = timed.sort((a, b) => (b.ms ?? 0) - (a.ms ?? 0))[0];
    const calls = hops[3].lanes;
    return (
      <Panel title="Trip summary" area="a-details" titleId="hop-title">
        <div className="scroll swap-in flex-1 p-4">
          <div className="t-figure"><Figure value={totalMs} decimals={0} suffix={<span className="t-meta ml-1">ms</span>} /></div>
          <p className="t-meta m-0">published to delivered{d.sample && <> · <SampleNote>Sample</SampleNote></>}</p>
          <dl className="facts mt-4">
            <dt>Hops</dt><dd>{hops.length}</dd>
            {slow && <><dt>Slowest</dt><dd>{slow.service} {Math.round(slow.ms ?? 0)} ms{slow.coldStart && <span className="text-warn"> · possible cold start</span>}</dd></>}
            <dt>Matchers called</dt><dd>{calls.length}</dd>
            <dt>Hedged</dt><dd>{calls.filter((c) => c.status === "hedged").length}</dd>
            <dt>Failed calls</dt><dd>{calls.filter((c) => c.status === "unavailable" || c.status === "timeout").length}</dd>
          </dl>
        </div>
      </Panel>
    );
  }
  if (show === null) {
    return (
      <Panel title="Hop details" area="a-details" titleId="hop-title">
        <div className="scroll flex-1 p-4">
          <h3 className="t-object clamp-4 m-0 t-item">{d.event.title}</h3>
          <p className="mt-3"><span className={`pill t-label ${d.score >= d.threshold ? "match" : "below"}`}>{d.score >= d.threshold ? "Matched" : "Below the bar"}</span></p>
          <div className="t-figure"><Figure value={totalMs} decimals={0} suffix={<span className="t-meta ml-1">ms</span>} /></div>
          <p className="t-meta m-0">end to end{d.sample && <> · <SampleNote>Sample</SampleNote></>}</p>
          <dl className="facts mt-4">
            <dt>Score</dt><dd>{d.score.toFixed(3)} (bar {d.threshold.toFixed(2)})</dd>
            <dt>Route mode</dt><dd>{d.route.mode}</dd>
            <dt>Shards</dt><dd>{d.route.shards.length}</dd>
            <dt>Index</dt><dd>v{d.index_version}</dd>
          </dl>
          <p className="t-meta mt-4">Press Play to follow it hop by hop, or Step to go one hop at a time.</p>
        </div>
      </Panel>
    );
  }
  const h = hops[show];
  return (
    <Panel title="Hop details" area="a-details" titleId="hop-title">
      <div key={h.key} className="scroll swap-in flex-1 p-4">
        <p className="t-tab m-0 text-soft">Hop {show + 1} of {hops.length}</p>
        <h3 className="t-object caps m-0 mt-1">{h.name}</h3>
        <p className="t-lede mb-0 mt-2">{h.sentence}</p>
        <dl className="facts mt-4">
          <dt>Service</dt><dd>{h.service}</dd>
          <dt>Started</dt><dd>{h.startMs === null ? "not recorded" : `+${Math.round(h.startMs)} ms`}</dd>
          <dt>Duration</dt><dd>{h.ms === null ? "not recorded" : <Figure value={h.ms} decimals={h.ms < 10 ? 1 : 0} suffix=" ms" />}</dd>
          <dt>Status</dt><dd><span className={`pill t-label ${h.status === "failed" ? "fault" : h.status === "hedged" || h.coldStart ? "warn" : "match"}`}>{h.status === "failed" ? "call failed" : h.status === "hedged" ? "hedged" : h.coldStart ? "possible cold start" : "ok"}</span></dd>
        </dl>
      </div>
    </Panel>
  );
}

function TraceTable({ segments, hops, current, step }: { segments: Segment[]; hops: Hop[]; current: number | null; step: number }) {
  const hopOf = (s: Segment) => hops.findIndex((h) => h.lanes.includes(s));
  return (
    <div className="scroll flex-1" tabIndex={0} aria-label="Trace table scroll area">
      <table className="dtable t-data" aria-label="Trace">
        <thead><tr><th className="r w-10">No.</th><th>Span</th><th>From → to</th><th className="r">Start ms</th><th className="r">Duration ms</th><th>Status</th></tr></thead>
        <tbody>
          {segments.map((s, i) => {
            const hi = hopOf(s);
            const live = hi === current;
            return (
              <tr key={s.id} data-selected={live} className={hi < step ? "" : "text-soft"}>
                <td className="r">
                  <span className="dot mr-2 align-middle" style={{ background: hops[hi]?.hue ?? "var(--line)" }} aria-hidden="true" />{i + 1}
                </td>
                <td>{s.label}</td>
                <td>{s.from} → {s.to}</td>
                <td className="r">{s.startMs.toFixed(0)}{s.startAssumed && <span title="Scatter calls record latency, not a start time. Drawn from routed_at."> *</span>}</td>
                <td className="r">{s.durMs.toFixed(1)}</td>
                <td className={s.status === "ok" ? "" : "text-warn"}>
                  {s.status}{s.possibleColdStart && <em className="ml-2 not-italic text-warn">possible cold start</em>}
                </td>
              </tr>
            );
          })}
          <tr><td colSpan={6} className="t-meta whitespace-normal">* Matcher calls start at routed_at; only their latency is recorded.</td></tr>
        </tbody>
      </table>
    </div>
  );
}

export function InspectView({ pinned }: { pinned?: string }) {
  const wb = useWorkbench();
  const ds = wb.items.filter((i) => i.delivery && (i.above || i.delivery.id === pinned)).map((i) => i.delivery!);
  return <Inspector deliveries={ds} pinned={pinned} onPin={(id) => navigate("inspect", id)} />;
}
