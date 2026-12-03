import { useEffect, useState } from "react";
import { Panel } from "../shell/Panel";
import { describeChange, previewLine, type TasteProposal, type TasteResult } from "../../lib/whatif";

/**
 * Profile tab: what your keeps and skips say about your dials, with the jobs a change would add or drop.
 * `load` is GET /taste; `accept` applies one proposal (lane ui wires it to the subscription PATCH).
 */
export function TastePanel({ load, accept }: { load(): Promise<TasteResult>; accept(p: TasteProposal): Promise<void> }) {
  const [data, setData] = useState<TasteResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<Set<string>>(new Set());
  const [pending, setPending] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    load().then((d) => live && setData(d), (e) => live && setError(e instanceof Error ? e.message : "Request failed"));
    return () => { live = false; };
  }, [load]);

  async function take(p: TasteProposal) {
    setPending(p.concept); setError(null);
    try { await accept(p); setDone((s) => new Set(s).add(p.concept)); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not apply"); }
    finally { setPending(null); }
  }

  return (
    <Panel title="Taste mirror">
      <div className="flex flex-col gap-3" style={{ padding: "var(--pad)" }}>
        {error && <p role="alert" className="pill fault t-meta">{error}</p>}
        {!data && !error && <p className="t-meta">Reading your keeps and skips…</p>}
        {data && (
          <>
            <p className="t-meta">From {data.kept} kept and {data.skipped} skipped jobs.</p>
            {data.proposals.length === 0 && <p className="t-body">Your dials already match what you keep.</p>}
            <ul className="flex flex-col gap-3">
              {data.proposals.map((p) => (
                <li key={p.concept} className="panel" style={{ padding: "var(--pad)" }}>
                  <div className="flex items-baseline gap-3">
                    <h3 className="t-object t-item">{p.concept}</h3>
                    <span className="t-data">{describeChange(p.from, p.to)}</span>
                    <button type="button" className="btn primary ml-auto" disabled={pending !== null || done.has(p.concept)}
                      aria-label={`Accept change to ${p.concept}`} onClick={() => void take(p)}>
                      {done.has(p.concept) ? "Accepted" : "Accept"}
                    </button>
                  </div>
                  <p className="t-meta">Kept jobs score {p.kept_mean.toFixed(2)} on this Concept, skipped jobs {p.skipped_mean.toFixed(2)}. {previewLine(p)}</p>
                  <div className="grid grid-cols-2 gap-3">
                    <JobList label="Would add" jobs={p.add} />
                    <JobList label="Would drop" jobs={p.drop} />
                  </div>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Panel>
  );
}

function JobList({ label, jobs }: { label: string; jobs: TasteProposal["add"] }) {
  return (
    <div>
      <h4 className="t-label">{label}</h4>
      {jobs.length === 0 ? <p className="t-meta">None</p> : (
        <ul>{jobs.map((j) => <li key={j.event_id} className="t-data">{j.title}, {j.company}</li>)}</ul>
      )}
    </div>
  );
}
