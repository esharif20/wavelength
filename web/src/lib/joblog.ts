// A job's trip through the pipeline and the Radar's event log, both read from delivery hop timestamps.
import type { ActivityEvent, InboxItem } from "./jobtypes";

/** A service the job reached, and how it got there: the Pub/Sub topic it came through, or a gRPC/HTTP call. */
export interface TripStep { key: string; node: string; via?: { kind: "pubsub" | "grpc" | "http"; name: string }; at: string | null; ms: number | null; note?: string }

/** Pub/Sub topics are dashed hand-offs, gRPC is the router -> matcher call (plan §Pub/Sub, §gRPC). */
export function tripOf(it: InboxItem): TripStep[] {
  const h = it.hops ?? {};
  const t = (x?: string) => (x ? Date.parse(x) : null);
  const gap = (a?: string, b?: string) => { const x = t(a), y = t(b); return x !== null && y !== null ? y - x : null; };
  const calls = it.route?.calls ?? [];
  return [
    { key: "published", node: it.event.source, at: it.event.published_at, ms: null, note: it.event.company?.name },
    { key: "ingest", node: "ingest", via: { kind: "http", name: "poll" }, at: h.published ?? null, ms: null, note: "cleaned, deduped" },
    { key: "embedded", node: "embedder", via: { kind: "pubsub", name: "events.raw" }, at: h.embedded ?? null, ms: gap(h.published, h.embedded), note: "bge-small, 384 numbers" },
    { key: "routed", node: "router", via: { kind: "pubsub", name: "events.embedded" }, at: h.routed ?? null, ms: gap(h.embedded, h.routed), note: "hard rules ride along" },
    { key: "matched", node: `${calls.length || ""} matchers`.trim(), via: { kind: "grpc", name: "Match" }, at: h.matched ?? null, ms: gap(h.routed, h.matched), note: `index v${it.index_version} · ${it.score.toFixed(2)}` },
    { key: "delivered", node: "api", via: { kind: "pubsub", name: "matches" }, at: h.delivered ?? null, ms: gap(h.matched, h.delivered), note: "written to your inbox" },
  ];
}

export interface LogLine { at: string; topic: string; text: string; kind: "delivered" | "below" | "removed" | "closed"; event_id?: string }

/** GET /activity events as log lines, oldest first: each posting and what became of it. */
export function logOf(events: ActivityEvent[]): LogLine[] {
  return events.map((e): LogLine => {
    const what = `${e.title}${e.company?.name ? ` · ${e.company.name}` : ""}`;
    const base = { at: e.arrived_at, event_id: e.event_id };
    switch (e.outcome) {
      case "delivered": return { ...base, topic: "matches", text: `matched${e.index_version ? ` v${e.index_version}` : ""} ${e.score.toFixed(2)}, delivered: ${what}`, kind: "delivered" };
      case "above_bar": return { ...base, topic: "matcher", text: `above bar ${e.score.toFixed(2)}, over the daily cap: ${what}`, kind: "delivered" };
      case "removed": return { ...base, topic: "router", text: `removed: ${e.rule ?? "rule"}: ${what}`, kind: "removed" };
      case "closed": return { ...base, topic: "events.raw", text: `closed: ${what}`, kind: "closed" };
      default: return { ...base, topic: "matcher", text: `below bar by ${Math.abs(e.gap).toFixed(2)} (${e.score.toFixed(2)}): ${what}`, kind: "below" };
    }
  }).sort((a, b) => a.at.localeCompare(b.at));
}
