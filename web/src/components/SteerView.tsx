import { useEffect, useMemo, useState } from "react";
import { useSteer } from "../lib/steer";
import { useConcepts, useDeliveries } from "../lib/hooks";
import { useSession } from "../lib/session";
import type { Subscription } from "../lib/types";
import { Radar } from "./Radar";
import { Feed } from "./Feed";
import { Why } from "./Why";

const SAVE_LABEL = { idle: "", saving: "Saving", saved: "Saved", error: "Not saved" } as const;

export function SteerView({ sub }: { sub: Subscription }) {
  const { api, role } = useSession();
  const { concepts, state: cState } = useConcepts();
  const steer = useSteer(api, sub);
  const { deliveries, state } = useDeliveries(sub.id);
  const [selected, setSelected] = useState<string | null>(null);
  useEffect(() => {
    if (!selected && deliveries[0]) setSelected(deliveries[0].id);
  }, [deliveries, selected]);
  const current = useMemo(() => deliveries.find((d) => d.id === selected) ?? null, [deliveries, selected]);
  const sandbox = role !== "owner";

  return (
    <div className="grid grid-cols-1 gap-3 lg:h-full lg:min-h-0 lg:grid-cols-[minmax(320px,5fr)_minmax(300px,4fr)_minmax(300px,3fr)]">
      <section aria-label="Steer" className="rise flex min-h-0 flex-col bg-panel">
        <div className="p-4 pb-0">
          <label htmlFor="sub-text" className="text-sm text-soft">Subscription</label>
          <textarea
            id="sub-text" rows={2} value={steer.text} onChange={(e) => steer.setText(e.target.value)}
            className="mt-1 block w-full resize-none border-0 bg-sunken p-2 font-sans text-base text-ink"
          />
          <div className="mt-2 flex items-center gap-3 text-sm">
            <label htmlFor="threshold">Threshold</label>
            <input
              id="threshold" type="range" min={0.3} max={0.95} step={0.01} value={steer.threshold}
              onChange={(e) => steer.setThreshold(Number(e.target.value))} className="flex-1 accent-[var(--match)]"
            />
            <output htmlFor="threshold" className="num w-10 text-right">{steer.threshold.toFixed(2)}</output>
          </div>
          <p className="num m-0 mt-1 h-4 text-xs text-soft" role="status" aria-label="Save status" aria-live="polite">
            {steer.error ? <span className="text-fault">{steer.error}</span> : SAVE_LABEL[steer.save]}
            {steer.save === "saved" && ` · index v${steer.indexVersion}`}
          </p>
        </div>
        <div className="h-[420px] min-h-0 p-2 lg:h-auto lg:flex-1">
          {cState === "error" ? <p className="p-2 text-fault">Could not load Concepts.</p> : (
            <Radar concepts={concepts} weights={steer.weights} onChange={steer.setWeights} />
          )}
        </div>
        <Preview steer={steer} />
      </section>

      <section aria-label="Feed" className="rise flex min-h-0 flex-col bg-panel" style={{ animationDelay: "70ms" }}>
        <h2 className="m-0 px-4 pb-1 pt-3 text-base font-semibold">Feed{sandbox && <span className="ml-2 text-sm font-normal text-soft">sandbox</span>}</h2>
        <div className="max-h-[60vh] min-h-0 flex-1 overflow-auto lg:max-h-none" tabIndex={0} aria-label="Feed list">
          <Feed deliveries={deliveries} selectedId={selected} onSelect={setSelected} state={state} />
        </div>
      </section>

      <section aria-label="Why this matched" className="rise flex min-h-0 flex-col bg-panel" style={{ animationDelay: "140ms" }}>
        <Why delivery={current} concepts={concepts} />
      </section>
    </div>
  );
}

function Preview({ steer }: { steer: ReturnType<typeof useSteer> }) {
  return (
    <div tabIndex={0} className="max-h-44 overflow-auto border-t border-miss/30 px-4 py-2" aria-label="Replay preview">
      <h2 className="m-0 mb-1 text-sm font-semibold">
        Last 7 days with these weights{steer.previewing && <span className="ml-2 font-normal text-soft">updating</span>}
      </h2>
      {steer.preview === null ? (
        <p className="m-0 text-sm text-soft">Drag a spoke to preview which archived Events would match.</p>
      ) : steer.preview.length === 0 ? (
        <p className="m-0 text-sm text-soft">No archived Events match at this threshold.</p>
      ) : (
        <ol className="m-0 list-none p-0 text-sm">
          {steer.preview.slice(0, 8).map((m, i) => (
            <li key={i} className="flex justify-between gap-3 py-0.5">
              <span className="truncate">{m.event.title}</span>
              <span className="num text-match-strong">{m.score.toFixed(2)}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}
