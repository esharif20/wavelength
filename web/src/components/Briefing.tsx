import { useState } from "react";
import { segments, useBriefing, type SocketFactory } from "../lib/briefing";
import { useConcepts } from "../lib/hooks";
import { useSession } from "../lib/session";
import type { Subscription, Weights } from "../lib/types";
import { Radar } from "./Radar";

export function Briefing({ sub, factory, demo }: { sub: Subscription; factory?: SocketFactory; demo?: boolean }) {
  void demo;
  const { concepts } = useConcepts();
  const { role, wsQuery } = useSession();
  const [weights, setWeights] = useState<Weights>(sub.weights ?? {});
  const { state, start, stop, setWeights: sendWeights } = useBriefing(sub.id, factory, undefined, wsQuery);
  const live = state.status === "streaming" || state.status === "connecting";
  const exhausted = state.error?.code === "budget_exhausted";
  const names = new Map(concepts.map((c) => [c.id, c.name]));

  const change = (w: Weights) => {
    setWeights(w);
    if (live) sendWeights(w);
  };

  return (
    <div className="grid grid-cols-1 gap-3 lg:h-full lg:min-h-0 lg:grid-cols-[minmax(320px,5fr)_minmax(0,7fr)]">
      <section aria-label="Briefing weights" className="rise flex min-h-0 flex-col bg-panel">
        <p className="m-0 px-4 pt-3 text-sm text-soft">Drag while the text is streaming. New weights apply from the next token.</p>
        <div className="h-[420px] min-h-0 p-2 lg:h-auto lg:flex-1"><Radar concepts={concepts} weights={weights} onChange={change} /></div>
      </section>

      <section aria-label="Briefing" className="rise flex min-h-0 flex-col bg-panel" style={{ animationDelay: "70ms" }}>
        <div className="flex items-center gap-3 px-4 py-3">
          <h2 className="m-0 text-base font-semibold">Briefing</h2>
          {live ? (
            <button type="button" onClick={stop} className="border border-ink bg-transparent px-3 py-1 text-sm text-ink">Stop</button>
          ) : (
            <button type="button" onClick={() => start(weights)} disabled={exhausted} className="border-0 bg-match-strong px-3 py-1 text-sm font-semibold text-on-match disabled:opacity-50">
              {state.status === "idle" ? "Write a briefing" : "Write again"}
            </button>
          )}
          <span className="num ml-auto text-xs text-soft" role="status" aria-label="Briefing status">
            {state.status === "connecting" && "Connecting. The GPU may be starting."}
            {state.status === "streaming" && `${state.tokens.length} tokens`}
            {state.status === "done" && state.tokPerS !== null && `${state.tokens.length} tokens · ${state.tokPerS.toFixed(1)} tok/s`}
            {state.budgetRemainingS !== null && ` · ${Math.floor(state.budgetRemainingS / 60)} GPU min left today`}
          </span>
        </div>

        <p className="mx-4 mb-2 mt-0 text-xs text-soft" role="note">
          Steered text, not a factual summary. A small model writes it from this Subscription's recent deliveries, and the Concept weights steer it.
        </p>

        {role !== "owner" && <p className="mx-4 mb-2 mt-0 text-xs text-soft" role="note">Sandbox: 3 briefings per visitor per day, from a shared daily GPU budget.</p>}

        {state.error && (
          <div role="alert" className="mx-4 mb-2 bg-sunken p-3 text-sm">
            <strong className={exhausted ? "text-warn" : "text-fault"}>
              {exhausted ? "Today's GPU budget is spent." : state.error.message}
            </strong>
            {exhausted && <span className="text-soft"> {state.error.message} {state.cachedText ? "Showing the last briefing." : ""}</span>}
          </div>
        )}

        <div role="log" tabIndex={0} className="min-h-[200px] flex-1 lg:min-h-0 overflow-auto px-4 pb-4 leading-relaxed" aria-live="polite" aria-label="Briefing text">
          {state.tokens.length === 0 && !exhausted && state.status === "idle" && <p className="m-0 text-soft">Write a briefing to stream text about this Subscription's recent deliveries, then drag a spoke to steer it.</p>}
          {exhausted && state.cachedText && <p className="m-0 whitespace-pre-wrap">{state.cachedText}</p>}
          {segments(state.tokens, state.markers).map((s, i) => (
            <span key={i}>
              {s.marker && (
                <mark className="num mx-1 inline-block bg-sunken px-1 text-xs text-match-strong" title={weightLine(s.marker.weights, names)}>
                  weights changed at token {s.marker.atToken}
                </mark>
              )}
              <span className="whitespace-pre-wrap">{s.text}</span>
            </span>
          ))}
        </div>
      </section>
    </div>
  );
}

function weightLine(w: Weights, names: Map<string, string>): string {
  const parts = Object.entries(w).map(([k, v]) => `${names.get(k) ?? k} ${v >= 0 ? "+" : ""}${v.toFixed(2)}`);
  return parts.length ? parts.join(", ") : "all weights zero";
}
