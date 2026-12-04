import { useState } from "react";
import type { FeedItem } from "../lib/demo";
import { contributionRows, contributionSum, matchLine } from "../lib/explain";
import { hopSpans, totalMs } from "../lib/hops";
import { href } from "../lib/route";
import type { Concept, Delivery } from "../lib/types";
import { Figure } from "./bits";
import { Arrow, External, SourceGlyph } from "./shell/Icons";
import { Panel, SampleNote, Tabs, tabPanelProps } from "./shell/Panel";

type Tab = "why" | "route" | "raw";

export const fmtTime = (iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
};
export const SOURCE_NAME: Record<string, string> = { arxiv: "arXiv", hn: "Hacker News", github: "GitHub" };

export function Why({ item, concepts, area = "a-details", onFollow }: { item: FeedItem | null; concepts: Concept[]; area?: string; onFollow?(): void }) {
  const [tab, setTab] = useState<Tab>("why");
  return (
    <Panel title="Why this matched" area={area} titleId="why-title">
      {!item ? (
        <p className="t-meta m-0 p-4">Select an item in the feed to see why it reached you.</p>
      ) : (
        <>
          <div className="px-4">
            <Tabs<Tab> variant="line" idPrefix="why" label="Explanation" value={tab} onChange={setTab}
              tabs={[{ id: "why", label: "Why" }, { id: "route", label: "Route" }, { id: "raw", label: "Raw" }]} />
          </div>
          <div {...tabPanelProps("why", tab)} tabIndex={0} key={item.id} className="scroll swap-in flex-1 border-t px-4 pb-4 pt-3" style={{ borderColor: "var(--line-soft)" }}>
            <h3 className="t-object clamp-4 m-0 t-item" style={{ textTransform: "none" }} title={item.event.title}>
              <a href={item.event.url} target="_blank" rel="noreferrer" className="no-underline hover:underline">
                {item.event.title}<External size={14} className="ml-1 inline-block align-[-1px] text-soft" />
                <span className="sr-only"> (opens the source)</span>
              </a>
            </h3>
            <p className="t-meta m-0 mt-1 flex items-center gap-1.5">
              <SourceGlyph source={item.event.source} />{SOURCE_NAME[item.event.source] ?? item.event.source} · {fmtTime(item.event.published_at)}
            </p>
            {tab === "why" && <WhyTab item={item} concepts={concepts} />}
            {tab === "route" && (item.delivery ? <RouteTab d={item.delivery} /> : <p className="t-meta">This item came from a replay, so it has no recorded route. Delivered items carry one.</p>)}
            {tab === "raw" && (
              <pre className="t-data scroll m-0 mt-3 max-h-[420px] border p-3 text-[13px] leading-[20px]" tabIndex={0} aria-label="Raw delivery JSON" style={{ borderColor: "var(--line-soft)" }}>
                {JSON.stringify(item.delivery ?? item, null, 2)}
              </pre>
            )}
          </div>
          {item.delivery && (
            <div className="flex-none border-t p-3" style={{ borderColor: "var(--line-soft)" }}>
              <a id="follow-home" href={href("inspect", item.delivery.id)} onClick={onFollow} className="btn primary t-tab w-full no-underline">
                Follow it home <Arrow />
              </a>
            </div>
          )}
        </>
      )}
    </Panel>
  );
}

function WhyTab({ item, concepts }: { item: FeedItem; concepts: Concept[] }) {
  const rows = contributionRows(item.contributions, concepts);
  // Bars share one scale with a 0.05 floor, so a 0.008 nudge does not draw as a full-width bar.
  const max = Math.max(0.05, ...rows.slice(1).map((r) => Math.abs(r.value)));
  const diff = item.score - item.threshold;
  const d = item.delivery;
  const total = d ? totalMs(d.hops) : null;
  return (
    <>
      <div className="mt-3 flex items-end justify-between gap-3">
        <div>
          <span className={`pill t-label ${item.above ? "match" : "below"}`}>{item.above ? "Matched" : "Below the bar"}</span>
          <div className="t-figure mt-2" aria-hidden="true"><Figure value={item.score} /></div>
          <p className="sr-only">{item.above ? matchLine(item) : `Below: ${item.score.toFixed(2)} < threshold ${item.threshold.toFixed(2)}`}</p>
        </div>
        <p className="t-meta m-0 pb-1 text-right">bar {item.threshold.toFixed(2)}<br />{diff >= 0 ? "+" : "−"}{Math.abs(diff).toFixed(2)} {diff >= 0 ? "over" : "under"}</p>
      </div>

      <h4 className="t-eyebrow m-0 mb-1 mt-4 text-ink-strong">Contributions</h4>
      <ul className="m-0 list-none p-0" aria-label="Contributions">
        {rows.map((r, i) => (
          <li key={r.key} className="py-[5px]" style={{ borderTop: i ? "1px solid var(--line-soft)" : undefined }}>
            <span className="flex items-baseline justify-between gap-2">
              <span className="t-body min-w-0 truncate text-[14px]" title={r.label}>{r.label}</span>
              <span className="t-data flex-none">{r.value >= 0 ? "+" : "−"}{Math.abs(r.value).toFixed(3)}</span>
            </span>
            {i > 0 && (
              <span aria-hidden="true" className="relative mt-1 block h-[5px]">
                <span className="absolute inset-y-[-2px] left-1/2 w-px bg-line" />
                <span className="absolute inset-y-0" style={{
                  width: `${(Math.abs(r.value) / max) * 50}%`, [r.value >= 0 ? "left" : "right"]: "50%",
                  background: r.value >= 0 ? "var(--active)" : "var(--ink-faint)", transition: "width 260ms var(--ease-out)",
                }} />
              </span>
            )}
          </li>
        ))}
        <li className="flex justify-between gap-2 border-t pt-1" style={{ borderColor: "var(--line)" }}>
          <span className="t-tab text-ink-strong">Score</span>
          <span className="t-data text-right font-bold text-ink-strong">{contributionSum(item.contributions).toFixed(3)}</span>
        </li>
      </ul>
      <p className="t-meta mb-0 mt-2">Similarity measures closeness, not causal relevance.</p>

      {d && (
        <dl className="facts mt-3">
          <dt>Index version</dt><dd>v{d.index_version}</dd>
          <dt>Route mode</dt><dd>{d.route?.mode}</dd>
          <dt>Shards</dt><dd>{(d.route?.shards ?? []).length} on {(d.route?.calls ?? []).length} matchers</dd>
          <dt>End to end</dt><dd>{total !== null ? `${total} ms` : "not recorded"}{d.sample && <> <SampleNote>Sample</SampleNote></>}</dd>
        </dl>
      )}
    </>
  );
}

function RouteTab({ d }: { d: Delivery }) {
  const spans = hopSpans(d.hops);
  const total = totalMs(d.hops);
  return (
    <div className="mt-3">
      {d.sample && <p className="m-0 mb-2"><SampleNote /></p>}
      <p className="t-body m-0 mb-2 text-[14px]">
        Mode <span className="t-data">{d.route?.mode}</span>, {(d.route?.shards ?? []).length} shards, {(d.route?.calls ?? []).length} matcher calls
        {d.route?.degraded && <strong className="ml-2 text-warn">degraded: a shard lost both replicas</strong>}
      </p>
      <table className="dtable t-data">
        <thead><tr><th>Worker</th><th>Shards</th><th>Status</th><th className="r">ms</th></tr></thead>
        <tbody>
          {(d.route?.calls ?? []).map((c, i) => (
            <tr key={i}>
              <td>{c.worker}</td><td>{c.shards.join(",")}</td>
              <td className={c.status === "ok" ? "" : "text-warn"}>{c.status}</td>
              <td className="r">{(c.latency_us / 1000).toFixed(1)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h4 className="t-label mb-1 mt-4 text-ink-strong">Hops{total !== null && <span className="t-data font-normal normal-case tracking-normal text-soft"> · {total} ms end to end</span>}</h4>
      {spans.length === 0 ? <p className="t-meta m-0">No hop timestamps recorded.</p> : (
        <ul className="t-data m-0 list-none p-0">
          {spans.map((s) => (
            <li key={s.to} className="flex justify-between py-0.5" style={{ borderBottom: "1px solid var(--line-soft)" }}>
              <span>{s.from} → {s.to}</span>
              <span>{s.ms} ms{s.possibleColdStart && <em className="ml-2 not-italic text-warn">possible cold start</em>}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
