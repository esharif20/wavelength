import { useEffect, useRef, useState } from "react";
import { segments, useBriefing, type SocketFactory } from "../lib/briefing";
import { useConcepts } from "../lib/hooks";
import { useSession } from "../lib/session";
import type { Concept, Subscription, Weights } from "../lib/types";
import { Working } from "./bits";
import { StatusStrip, StreamText } from "./stream";
import { FitRadar } from "./FitRadar";
import { IsoGrid, Panel } from "./shell/Panel";

const cacheKey = (id: string) => `wl-briefing-${id}`;

export function Briefing({ sub, factory, demo, concepts: given }: { sub: Subscription; factory?: SocketFactory; demo?: boolean; concepts?: Concept[] }) {
  // The workbench already holds the Concepts (demo mode has no api to fetch them from).
  const fetched = useConcepts();
  const concepts = given && given.length ? given : fetched.concepts;
  const { role, wsQuery, startSandbox, sandboxError } = useSession();
  const [weights, setWeights] = useState<Weights>(sub.weights ?? {});
  const { state, start, stop, setWeights: sendWeights } = useBriefing(sub.id, factory, undefined, wsQuery);
  const live = state.status === "streaming" || state.status === "connecting";
  const exhausted = state.error?.code === "budget_exhausted";
  const [last, setLast] = useState<string | null>(() => { try { return localStorage.getItem(cacheKey(sub.id)); } catch { return null; } });
  const text = state.tokens.join("");
  // Timings for the status strip, measured here: when the request started and when the first token came.
  const timing = useRef<{ start?: number; first?: number; last?: number }>({});
  if (state.status === "connecting" && timing.current.start === undefined) timing.current = { start: performance.now() };
  if (state.tokens.length > 0 && timing.current.first === undefined) timing.current.first = performance.now();
  if (state.status === "streaming") timing.current.last = performance.now();
  if (state.status === "idle") timing.current = {};
  const t = timing.current;
  const liveRate = t.first !== undefined && t.last !== undefined && t.last - t.first > 300 ? ((state.tokens.length - 1) * 1000) / (t.last - t.first) : undefined;
  const rate = state.status === "done" && state.tokPerS !== null ? state.tokPerS : liveRate;

  // Keep the last finished briefing, so a return visit opens on text rather than an empty card.
  useEffect(() => {
    if (state.status !== "done" || !text) return;
    try { localStorage.setItem(cacheKey(sub.id), text); } catch { /* private mode: nothing to keep */ }
    setLast(text);
  }, [state.status, text, sub.id]);

  const change = (w: Weights) => {
    setWeights(w);
    if (live) sendWeights(w);
  };

  return (
    <div className="bench no-dock brief">
      <Panel area="a-list" title="Steer the writing" titleId="brief-weights-title">
        <div className="scroll flex flex-1 flex-col p-4">
          <p className="t-meta m-0">Drag a spoke while the text streams. New weights apply from the next token, and a marker shows where.</p>
          <FitRadar concepts={concepts} weights={weights} onChange={change} />
          {role !== "owner" && <p className="t-meta m-0" role="note">Sandbox: 3 briefings per visitor per day, from a shared daily GPU budget.</p>}
        </div>
      </Panel>

      <section aria-label="Briefing" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage p-4">
          <IsoGrid />
          <div className="codecard relative z-[1] flex min-h-0 flex-1 flex-col">
            <div className="codecard-head">
              <h2 className="t-panel m-0">Briefing</h2>
              <span className="t-meta hide-phone">{sub.text ? `“${sub.text.slice(0, 60)}${sub.text.length > 60 ? "…" : ""}”` : ""}</span>
              <span className="ml-auto" />
              {live ? (
                <button type="button" onClick={stop} className="btn stop t-tab">Stop</button>
              ) : (
                <button type="button" onClick={() => start(weights)} disabled={exhausted || demo} className="btn primary t-tab">
                  {state.status === "idle" ? "Write a briefing" : "Write again"}
                </button>
              )}
            </div>
            {live && <div className="exec-bar" aria-hidden="true" />}
            <p className="t-meta m-0 border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }} role="note">
              Steered text, not a factual summary. A small model writes it from this Subscription's recent deliveries, and the Concept weights steer it.
            </p>
            {demo && (
              <div className="m-4 mb-0 flex flex-wrap items-center gap-3 border p-3" style={{ borderColor: "var(--line)", background: "var(--tint)" }}>
                <span className="t-body">Briefings run on a GPU and need your own Subscription. A sandbox gives you one for an hour.</span>
                <button type="button" className="btn primary t-tab" onClick={() => void startSandbox()}>Start a sandbox</button>
                {sandboxError && <p role="alert" className="t-meta m-0 w-full text-fault">{sandboxError}</p>}
              </div>
            )}
            {state.error && (
              <div role="alert" className="m-4 mb-0 border p-3" style={{ borderColor: exhausted ? "var(--route)" : "var(--fault)", background: "var(--tint)" }}>
                <strong className={exhausted ? "text-warn" : "text-fault"}>{exhausted ? "Today's GPU budget is spent." : state.error.message}</strong>
                {exhausted && <span className="text-soft"> {state.error.message} {state.cachedText ? "Showing the last briefing." : ""}</span>}
              </div>
            )}
            <div className="border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}>
              <StatusStrip label="Briefing readings" live={state.status === "streaming"} readings={[
                { name: "state", label: "state", title: "Model state", value: state.status === "idle" ? "ready" : state.status },
                { name: "rate", label: "rate", title: "Tokens per second", value: rate === undefined ? undefined : rate.toFixed(1), suffix: "tok/s" },
                { name: "latency", label: "first", title: "Time to first token", value: t.start !== undefined && t.first !== undefined ? Math.round(t.first - t.start) : undefined, suffix: "ms" },
                { name: "tokens", label: "tokens", title: "Tokens written", value: state.tokens.length },
                { name: "steers", label: "steers", title: "Steering changes applied mid-stream", value: state.markers.length },
                ...(state.budgetRemainingS !== null ? [{ name: "gpu", label: "gpu", title: "GPU minutes left today", value: Math.floor(state.budgetRemainingS / 60), suffix: "min" }] : []),
              ]} />
            </div>
            <div role="log" tabIndex={0} aria-live="polite" aria-label="Briefing text" className="briefing-text scroll min-h-[200px] flex-1 px-4 py-4">
              {state.tokens.length === 0 && !exhausted && state.status === "idle" && (
                last ? <><p className="t-eyebrow m-0 mb-2">Last briefing</p><p className="m-0 whitespace-pre-wrap text-soft">{last}</p></>
                  : <p className="m-0 text-soft">Write a briefing to stream text about this Subscription's recent deliveries, then drag a spoke to steer it.</p>
              )}
              {exhausted && state.cachedText && <p className="m-0 whitespace-pre-wrap">{state.cachedText}</p>}
              {segments(state.tokens, state.markers).map((s, i) => (
                <span key={i}>
                  {s.marker && <MarkerChip at={s.marker.atToken} w={s.marker.weights} prev={i > 0 ? state.markers[state.markers.indexOf(s.marker) - 1]?.weights ?? sub.weights ?? {} : sub.weights ?? {}} concepts={concepts} />}
                  <StreamText className="whitespace-pre-wrap" text={s.text} />
                </span>
              ))}
            </div>
          </div>
        </div>
      </section>

      <Panel area="a-details" title="Monitor" titleId="monitor-title">
        <div className="scroll flex-1 p-4">
          <p className="t-data m-0" role="status" aria-label="Briefing status">
            {state.status === "connecting" && "Connecting. The GPU may be starting."}
            {state.status === "streaming" && `${state.tokens.length} tokens`}
            {state.status === "done" && state.tokPerS !== null && `${state.tokens.length} tokens · ${state.tokPerS.toFixed(1)} tok/s`}
            {state.budgetRemainingS !== null && ` · ${Math.floor(state.budgetRemainingS / 60)} GPU min left today`}
          </p>
          {live && <div className="mt-3"><Working status="working" label={state.status === "connecting" ? "Starting the model" : "Writing"} /></div>}
          <MonitorLog status={state.status} tokens={state.tokens.length} markers={state.markers} concepts={concepts} />
        </div>
      </Panel>
    </div>
  );
}

/** "↳ Security +0.40": which spoke moved, by how much. The full sentence is for screen readers. */
function MarkerChip({ at, w, prev, concepts }: { at: number; w: Weights; prev: Weights; concepts: Concept[] }) {
  const moved = concepts.filter((c) => (w[c.id] ?? 0) !== (prev[c.id] ?? 0));
  const shown = moved.length ? moved : concepts.filter((c) => (w[c.id] ?? 0) !== 0);
  const line = shown.slice(0, 2).map((c) => `${c.name} ${(w[c.id] ?? 0) >= 0 ? "+" : ""}${(w[c.id] ?? 0).toFixed(2)}`).join(", ") || "all weights zero";
  return (
    <mark className="marker t-data" title={line}>
      <span aria-hidden="true">↳ {line}</span>
      <span className="sr-only">weights changed at token {at}</span>
    </mark>
  );
}

function MonitorLog({ status, tokens, markers, concepts }: { status: string; tokens: number; markers: { atToken: number; weights: Weights }[]; concepts: Concept[] }) {
  const t0 = useRef<number | null>(null);
  const [lines, setLines] = useState<string[]>([]);
  const stamp = () => { const now = performance.now(); if (t0.current === null) t0.current = now; return `+${((now - t0.current) / 1000).toFixed(1)}s`; };
  useEffect(() => {
    if (status === "connecting") { t0.current = null; setLines([`${stamp()} connect`]); }
    else if (status === "streaming") setLines((l) => (l.some((x) => x.endsWith("first token")) ? l : [...l, `${stamp()} first token`]));
    else if (status === "done") setLines((l) => [...l, `${stamp()} done, ${tokens} tokens`]);
    else if (status === "error") setLines((l) => [...l, `${stamp()} stopped with an error`]);
  }, [status]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const m = markers[markers.length - 1];
    if (!m) return;
    const names = concepts.filter((c) => (m.weights[c.id] ?? 0) !== 0).map((c) => `${c.name} ${(m.weights[c.id] ?? 0).toFixed(2)}`).join(", ");
    setLines((l) => [...l, `${stamp()} weights at token ${m.atToken}${names ? `: ${names}` : ""}`]);
  }, [markers.length]); // eslint-disable-line react-hooks/exhaustive-deps
  if (lines.length === 0) return <p className="t-meta mt-3">The log fills in as a briefing runs: connect, first token, each weight change, done.</p>;
  return (
    <ol className="monitor t-data m-0 mt-3 list-none p-0" aria-label="Monitor log">
      {lines.map((l, i) => <li key={i}>{l}</li>)}
    </ol>
  );
}
