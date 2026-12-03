// JR-40: numbers for the Jobs page when no job is selected: strip readings, hop counters, radar callouts.
import type { LogLine } from "../../lib/joblog";
import { partName, type Activity, type ActivityEvent, type InboxItem, type Profile } from "../../lib/jobtypes";
import type { Weights } from "../../lib/types";

const BASE = ["cv", "target", "base"];

/** Seconds to the next source check, or "due" when every known check is past, or undefined when the api sent none. */
export function sweepText(a: Activity | null, now: number): string | undefined {
  // Zero or missing times parse to year 1 or NaN: those are "not scheduled", never a countdown to 0:00.
  const due = (a?.sources ?? []).map((s) => Date.parse(s.next_due)).filter((t) => Number.isFinite(t) && t > Date.UTC(2000, 0, 1));
  if (due.length === 0) return undefined;
  const next = due.filter((t) => t > now);
  if (next.length === 0) return "due";
  const s = Math.round((Math.min(...next) - now) / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** Index version for the strip: this job's match, else the profile's own, else the newest match in the log. */
export function indexVersion(it: InboxItem | null, profile: Profile | null, a: Activity | null): number | undefined {
  if (it?.index_version) return it.index_version;
  if (profile?.index_version) return profile.index_version;
  const v = [...(a?.events ?? [])].sort((x, y) => y.arrived_at.localeCompare(x.arrived_at)).find((e) => e.index_version)?.index_version;
  return v || undefined;
}

export const HOPS = ["published", "ingest", "embedded", "routed", "matched", "delivered"] as const;
export type Hop = (typeof HOPS)[number];

/** How many log events reached each hop: closed postings stop at ingest, removed ones at the router. */
export function hopCounts(a: Activity | null): Record<Hop, number> {
  const ev: ActivityEvent[] = a?.events ?? [];
  const live = ev.filter((e) => e.outcome !== "closed");
  const published = (a?.sources ?? []).reduce((n, s) => n + (s.published || 0), 0);
  return {
    published: Math.max(published, ev.length),
    ingest: ev.length,
    embedded: live.length,
    routed: live.length,
    matched: live.filter((e) => e.outcome !== "removed").length,
    delivered: ev.filter((e) => e.outcome === "delivered").length,
  };
}

const TOPIC_HOP: Record<string, Hop> = { "events.raw": "embedded", router: "routed", matcher: "matched", matches: "delivered" };
/** The hop the newest log line names. */
export const hopOf = (line: LogLine | undefined): Hop | null => (line ? TOPIC_HOP[line.topic] ?? null : null);

export interface CalloutCard { id: string; title: string; body: string; /** The signed number alone, for the compact dial list. */ value: string }

/** Radar callouts: the hovered or selected job's three largest dial contributions, else the three largest dial weights. */
export function cardsFor(it: InboxItem | null, weights: Weights): CalloutCard[] {
  if (it) {
    return Object.entries(it.contributions).filter(([k]) => !BASE.includes(k)).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1])).slice(0, 3)
      .map(([id, v]) => ({ id, title: partName(id), body: `${v >= 0 ? "+" : "−"}${Math.abs(v).toFixed(3)} to this score`, value: `${v >= 0 ? "+" : "−"}${Math.abs(v).toFixed(3)}` }));
  }
  return Object.entries(weights).filter(([, v]) => Math.abs(v) >= 0.005).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1])).slice(0, 3)
    .map(([id, v]) => ({ id, title: partName(id), body: `Dial ${v >= 0 ? "+" : "−"}${Math.abs(v).toFixed(2)}`, value: `${v >= 0 ? "+" : "−"}${Math.abs(v).toFixed(2)}` }));
}
