import { useState } from "react";
import { contributionRows, contributionSum, matchLine } from "../lib/explain";
import { hopSpans, totalMs } from "../lib/hops";
import type { Concept, Delivery } from "../lib/types";

type Tab = "why" | "route" | "raw";

export function Why({ delivery, concepts }: { delivery: Delivery | null; concepts: Concept[] }) {
  const [tab, setTab] = useState<Tab>("why");
  if (!delivery) return <p className="p-4 text-soft">Select a delivery to see why it matched.</p>;
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div role="tablist" aria-label="Explanation" className="flex gap-4 px-4 pt-3">
        {(["why", "route", "raw"] as const).map((t) => (
          <button
            key={t} role="tab" aria-selected={tab === t} onClick={() => setTab(t)}
            className={`border-0 bg-transparent px-0 pb-1 text-sm ${tab === t ? "border-b-2 font-semibold text-ink" : "text-soft"}`}
            style={tab === t ? { borderBottom: "2px solid var(--match)" } : undefined}
          >
            {t === "why" ? "Why" : t === "route" ? "Route" : "Raw"}
          </button>
        ))}
      </div>
      <div role="tabpanel" tabIndex={0} className="min-h-0 flex-1 overflow-auto p-4">
        <h3 className="m-0 mb-1 text-base font-semibold leading-snug">
          <a href={delivery.event.url} target="_blank" rel="noreferrer" className="text-ink underline decoration-miss">{delivery.event.title}</a>
        </h3>
        {tab === "why" && <WhyTab d={delivery} concepts={concepts} />}
        {tab === "route" && <RouteTab d={delivery} />}
        {tab === "raw" && (
          <pre className="num m-0 overflow-auto bg-sunken p-3 text-xs">{JSON.stringify(delivery, null, 2)}</pre>
        )}
      </div>
    </div>
  );
}

function WhyTab({ d, concepts }: { d: Delivery; concepts: Concept[] }) {
  const rows = contributionRows(d.contributions, concepts);
  const max = Math.max(0.001, ...rows.map((r) => Math.abs(r.value)));
  return (
    <>
      <p className="num m-0 mb-3 text-sm text-match-strong">{matchLine(d)}</p>
      <ul className="m-0 list-none p-0" aria-label="Contributions">
        {rows.map((r) => (
          <li key={r.key} className="grid grid-cols-[9rem_1fr_4rem] items-center gap-2 py-1 text-sm">
            <span className="truncate" title={r.label}>{r.label}</span>
            <span aria-hidden className="relative h-2 bg-sunken">
              <span
                className={`absolute inset-y-0 ${r.value >= 0 ? "bg-match" : "bg-miss"}`}
                style={{ width: `${(Math.abs(r.value) / max) * 50}%`, [r.value >= 0 ? "left" : "right"]: "50%" }}
              />
              <span className="absolute inset-y-0 left-1/2 w-px bg-ink" />
            </span>
            <span className="num text-right">{r.value >= 0 ? "+" : ""}{r.value.toFixed(3)}</span>
          </li>
        ))}
        <li className="grid grid-cols-[9rem_1fr_4rem] gap-2 border-t border-miss/40 pt-1 text-sm font-semibold">
          <span>Score</span><span />
          <span className="num text-right">{contributionSum(d.contributions).toFixed(3)}</span>
        </li>
      </ul>
      <p className="mt-3 text-xs text-soft">Similarity measures closeness, not causal relevance. Index version {d.index_version}.</p>
    </>
  );
}

function RouteTab({ d }: { d: Delivery }) {
  const spans = hopSpans(d.hops);
  const total = totalMs(d.hops);
  return (
    <>
      <p className="m-0 mb-2 text-sm">
        Mode <span className="num">{d.route.mode}</span>, {d.route.shards.length} shards, {d.route.calls.length} matcher calls
        {d.route.degraded && <strong className="ml-2 text-warn">degraded: a shard lost both replicas</strong>}
      </p>
      <table className="num w-full border-collapse text-xs [&_td]:px-2 [&_td]:py-0.5 [&_th]:px-2 [&_th]:py-1">
        <thead><tr className="text-left text-soft"><th>Worker</th><th>Shards</th><th>Status</th><th className="text-right">ms</th></tr></thead>
        <tbody>
          {d.route.calls.map((c, i) => (
            <tr key={i}>
              <td>{c.worker}</td><td>{c.shards.join(",")}</td>
              <td className={c.status === "ok" ? "" : "text-warn"}>{c.status}</td>
              <td className="text-right">{(c.latency_us / 1000).toFixed(1)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h4 className="mb-1 mt-4 text-sm font-semibold">Hops{total !== null && <span className="num font-normal text-soft"> · {total} ms end to end</span>}</h4>
      {spans.length === 0 ? <p className="m-0 text-sm text-soft">No hop timestamps recorded.</p> : (
        <ul className="num m-0 list-none p-0 text-xs">
          {spans.map((s) => (
            <li key={s.to} className="flex justify-between py-0.5">
              <span>{s.from} → {s.to}</span>
              <span>{s.ms} ms{s.possibleColdStart && <em className="ml-2 not-italic text-warn">possible cold start</em>}</span>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
