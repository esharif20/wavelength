import { useEffect, useMemo, useRef, useState } from "react";
import { useWorkbench } from "../lib/workbench";
import { buildTimeline, NODES, segmentProgress, type Segment } from "../lib/timeline";
import type { Delivery } from "../lib/types";

const W = 760, H = 300;
const POS: Record<string, [number, number]> = {
  ingest: [60, 150], embedder: [190, 150], router: [330, 150],
  "matcher-0": [520, 60], "matcher-1": [520, 150], "matcher-2": [520, 240], api: [690, 150],
};
const SPEEDS = [1, 0.1] as const;

export function Inspector({ deliveries }: { deliveries: Delivery[] }) {
  const [pinId, setPinId] = useState<string | null>(null);
  const d = deliveries.find((x) => x.id === pinId) ?? deliveries[0] ?? null;
  if (!d) return <p className="p-4 text-soft">No deliveries to inspect yet. Start a replay from the Lab, then pin a delivery here.</p>;
  return (
    <div className="grid grid-cols-1 gap-3 lg:h-full lg:min-h-0 lg:grid-cols-[minmax(240px,1fr)_minmax(0,3fr)]">
      <section aria-label="Deliveries" tabIndex={0} className="max-h-48 min-h-0 overflow-auto bg-panel lg:max-h-none">
        <h2 className="m-0 px-4 pb-1 pt-3 text-base font-semibold">Pin a delivery</h2>
        <ul className="m-0 list-none p-0">
          {deliveries.map((x) => (
            <li key={x.id}>
              <button type="button" aria-pressed={x.id === d.id} onClick={() => setPinId(x.id)}
                className={`block w-full border-0 px-4 py-2 text-left text-sm ${x.id === d.id ? "bg-sunken" : "bg-transparent hover:bg-sunken/60"}`}>
                {x.event.title}
              </button>
            </li>
          ))}
        </ul>
      </section>
      <Stage key={d.id} d={d} />
    </div>
  );
}

function Stage({ d }: { d: Delivery }) {
  const { segments, totalMs } = useMemo(() => buildTimeline(d), [d]);
  const [t, setT] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<(typeof SPEEDS)[number]>(1);
  const raf = useRef(0);
  const reduce = useMemo(() => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches, []);

  // t is on the delivery's own clock (ms since published). Real time advances it by `speed`.
  useEffect(() => {
    if (!playing) return;
    let last = performance.now();
    const tick = (now: number) => {
      const next = now - last;
      last = now;
      setT((cur) => {
        const v = cur + next * speed;
        if (v >= totalMs) { setPlaying(false); return totalMs; }
        return v;
      });
      raf.current = requestAnimationFrame(tick);
    };
    raf.current = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf.current);
  }, [playing, speed, totalMs]);

  const called = new Set(segments.filter((s) => s.id.startsWith("call-")).map((s) => s.to));
  const failed = new Set(segments.filter((s) => s.status !== "ok" && s.id.startsWith("call-") && s.status !== "hedged" && s.status !== "failover").map((s) => s.to));

  return (
    <section aria-label="Network inspector" className="rise flex min-h-0 flex-col bg-panel">
      <svg viewBox={`0 0 ${W} ${H}`} className="aspect-[760/300] min-h-0 w-full lg:aspect-auto lg:flex-1" role="img"
        aria-label={`Route of "${d.event.title}" through ${[...called].join(", ") || "no matchers"}, ${Math.round(totalMs)} ms`}>
        {segments.map((s) => <Link key={s.id} s={s} t={t} />)}
        {([...NODES, ...[...called].filter((c) => !(NODES as readonly string[]).includes(c))] as string[]).map((n) => {
          const [x, y] = POS[n] ?? [520, 150];
          const idle = n.startsWith("matcher") && !called.has(n);
          return (
            <g key={n} opacity={idle ? 0.45 : 1}>
              <rect x={x - 42} y={y - 16} width={84} height={32} fill="var(--sunken)" stroke={failed.has(n) ? "var(--warn)" : "var(--miss)"} strokeWidth={failed.has(n) ? 2 : 1} />
              <text x={x} y={y + 4} textAnchor="middle" fontSize="12" fill="var(--ink)" fontFamily="var(--font-mono)">{n}</text>
            </g>
          );
        })}
        {segments.map((s) => <Dot key={s.id} s={s} t={t} />)}
      </svg>
      <div className="flex items-center gap-3 px-4 py-2 text-sm">
        <button type="button" onClick={() => { if (t >= totalMs) setT(0); setPlaying((p) => !p); }} disabled={reduce}
          className="border border-ink bg-transparent px-3 py-1 text-ink disabled:opacity-40">{playing ? "Pause" : "Play"}</button>
        <input type="range" aria-label="Scrub" min={0} max={Math.max(1, Math.round(totalMs))} value={Math.round(t)} onChange={(e) => { setPlaying(false); setT(Number(e.target.value)); }} className="flex-1 accent-[var(--match)]" />
        <span className="num w-28 text-right">{Math.round(t)} / {Math.round(totalMs)} ms</span>
        <div role="group" aria-label="Playback speed" className="flex">
          {SPEEDS.map((s) => (
            <button key={s} type="button" aria-pressed={speed === s} onClick={() => setSpeed(s)} className={`num border-0 px-2 py-1 ${speed === s ? "bg-ink text-ground" : "bg-transparent text-soft"}`}>{s}x</button>
          ))}
        </div>
      </div>
      {reduce && <p className="m-0 px-4 text-xs text-soft">Reduced motion is on, so the animation is off. The table has every timing.</p>}
      <TraceTable segments={segments} t={t} />
    </section>
  );
}

function Link({ s, t }: { s: Segment; t: number }) {
  const [x1, y1] = POS[s.from] ?? [0, 0];
  const [x2, y2] = POS[s.to] ?? [520, 150];
  const p = segmentProgress(s, t);
  const bad = s.status !== "ok" && s.status !== "hedged" && s.status !== "failover";
  return (
    <>
      <line x1={x1 + 42} y1={y1} x2={x2 - 42} y2={y2} stroke={bad ? "var(--warn)" : "var(--miss)"} strokeOpacity={bad ? 0.9 : 0.4} strokeDasharray={bad ? "4 4" : undefined} />
      <line x1={x1 + 42} y1={y1} x2={x1 + 42 + (x2 - x1 - 84) * p} y2={y1 + (y2 - y1) * p} stroke={s.possibleColdStart ? "var(--warn)" : "var(--t3)"} strokeWidth={2} />
    </>
  );
}

function Dot({ s, t }: { s: Segment; t: number }) {
  const p = segmentProgress(s, t);
  if (p <= 0 || p >= 1) return null;
  const [x1, y1] = POS[s.from] ?? [0, 0];
  const [x2, y2] = POS[s.to] ?? [520, 150];
  return <circle cx={x1 + 42 + (x2 - x1 - 84) * p} cy={y1 + (y2 - y1) * p} r={5} fill="var(--match)" />;
}

function TraceTable({ segments, t }: { segments: Segment[]; t: number }) {
  return (
    <div className="max-h-52 overflow-auto px-4 pb-3" tabIndex={0} aria-label="Trace table scroll area">
      <table className="num w-full border-collapse text-xs [&_td]:px-2 [&_td]:py-0.5 [&_th]:px-2 [&_th]:py-1" aria-label="Trace">
        <thead><tr className="text-left text-soft"><th>Span</th><th>From → to</th><th className="text-right">Start ms</th><th className="text-right">Duration ms</th><th>Status</th></tr></thead>
        <tbody>
          {segments.map((s) => {
            const live = t >= s.startMs && t < s.startMs + s.durMs;
            return (
              <tr key={s.id} className={live ? "bg-sunken" : ""}>
                <td>{s.label}</td>
                <td>{s.from} → {s.to}</td>
                <td className="text-right">{s.startMs.toFixed(0)}{s.startAssumed && <span title="Scatter calls record latency, not a start time. Drawn from routed_at."> *</span>}</td>
                <td className="text-right">{s.durMs.toFixed(1)}</td>
                <td className={s.status === "ok" ? "" : "text-warn"}>
                  {s.status}{s.possibleColdStart && <em className="ml-2 not-italic text-warn">possible cold start</em>}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <p className="mb-0 mt-1 text-xs text-soft">* Matcher calls start at routed_at; only their latency is recorded.</p>
    </div>
  );
}

export function InspectView({ pinned }: { pinned?: string }) {
  void pinned;
  const wb = useWorkbench();
  const ds = wb.items.filter((i) => i.above && i.delivery).map((i) => i.delivery!);
  return <Inspector deliveries={ds} />;
}
