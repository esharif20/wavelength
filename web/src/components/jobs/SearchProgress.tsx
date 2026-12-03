import { useEffect, useState } from "react";
import { StatusStrip } from "../stream";

/**
 * The search request has no stage events, so the bar is indeterminate and the label says what the server
 * is doing as a whole, not which step it is on. The elapsed time is the real wall clock of the request.
 */
export function SearchProgress({ days, asked }: { days: number; asked: string }) {
  const [ms, setMs] = useState(0);
  useEffect(() => {
    const t0 = performance.now();
    const t = window.setInterval(() => setMs(performance.now() - t0), 100);
    return () => window.clearInterval(t);
  }, []);
  return (
    <div className="flex flex-col gap-2 pb-3" role="status" aria-label="Search progress">
      <p className="t-meta m-0">
        Searching: embedding your query, scanning jobs posted in the last {days} days, applying your rules, ranking.
      </p>
      <div className="relative h-[3px] overflow-hidden" style={{ background: "var(--line-soft)" }} aria-hidden="true">
        <span className="search-bar absolute inset-y-0 w-1/3" style={{ background: "var(--primary)" }} />
      </div>
      <StatusStrip label="Search readings" live readings={[
        { name: "elapsed", label: "ELAPSED", title: "Seconds since the search was sent", value: (ms / 1000).toFixed(1), suffix: "s" },
        { name: "window", label: "WINDOW", title: "Days of postings scanned", value: days, suffix: "d" },
        { name: "query", label: "QUERY", title: "What was asked", value: asked.length > 24 ? `${asked.slice(0, 24)}…` : asked || undefined },
      ]} />
    </div>
  );
}

/** Placeholder rows with the real table's columns, so the real rows land in the same place. */
export function SkeletonRows({ n = 6 }: { n?: number }) {
  return (
    <table className="dtable bg-panel" aria-hidden="true">
      <tbody>
        {Array.from({ length: n }, (_, i) => (
          <tr key={i} data-skeleton>
            <td className="r"><span className="skel block h-3 w-8" /></td>
            <td className="w-[48%]"><span className="skel block h-3" style={{ width: `${70 - (i % 3) * 14}%` }} /></td>
            <td><span className="skel block h-3 w-3/4" /></td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function SearchError({ message, onRetry }: { message?: string; onRetry(): void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3">
      <p className="t-body m-0 text-fault">Couldn't search: {message || "the search did not finish"}.</p>
      <button type="button" className="btn ghost t-tab" onClick={onRetry}>Retry</button>
    </div>
  );
}
