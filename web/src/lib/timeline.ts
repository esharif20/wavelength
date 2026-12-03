import { COLD_START_MS } from "./hops";
import type { Delivery } from "./types";

export const NODES = ["ingest", "embedder", "router", "matcher-0", "matcher-1", "matcher-2", "api"] as const;
export type NodeId = (typeof NODES)[number] | string;

export interface Segment {
  id: string;
  from: NodeId;
  to: NodeId;
  label: string;
  /** ms after published_at. Everything here is measured; nothing is padded or smoothed. */
  startMs: number;
  durMs: number;
  possibleColdStart: boolean;
  /** Matcher call outcome; "ok" for every non-matcher segment. */
  status: string;
  /** Where the start time is inferred rather than recorded. */
  startAssumed?: boolean;
}

const ms = (iso?: string) => (iso ? Date.parse(iso) : NaN);

/**
 * Turn one Delivery into animation segments from its recorded hops and route calls.
 * Scatter calls record a latency but no start time, so they are drawn starting at routed_at and the
 * table says so (startAssumed). A missing hop drops its segment; no timing is invented.
 */
export function buildTimeline(d: Delivery): { segments: Segment[]; totalMs: number } {
  const t0 = ms(d.hops?.published);
  const at = (iso?: string) => ms(iso) - t0;
  const segs: Segment[] = [];
  const push = (s: Omit<Segment, "possibleColdStart" | "status"> & { status?: string }) => {
    if (!Number.isFinite(s.startMs) || !Number.isFinite(s.durMs) || s.durMs < 0) return;
    segs.push({ status: "ok", possibleColdStart: s.durMs >= COLD_START_MS, ...s });
  };

  push({ id: "embed", from: "ingest", to: "embedder", label: "events.raw → embedded", startMs: 0, durMs: at(d.hops?.embedded) });
  push({ id: "route", from: "embedder", to: "router", label: "events.embedded → routed", startMs: at(d.hops?.embedded), durMs: at(d.hops?.routed) - at(d.hops?.embedded) });
  (d.route?.calls ?? []).forEach((c, i) =>
    push({
      id: `call-${i}`, from: "router", to: c.worker,
      label: `Match shards ${(c.shards ?? []).join(",")}`,
      startMs: at(d.hops?.routed), durMs: c.latency_us / 1000, status: c.status, startAssumed: true,
    }),
  );
  push({ id: "deliver", from: "router", to: "api", label: "matches → delivered", startMs: at(d.hops?.matched), durMs: at(d.hops?.delivered) - at(d.hops?.matched) });

  const totalMs = segs.reduce((m, s) => Math.max(m, s.startMs + s.durMs), 0);
  return { segments: segs, totalMs };
}

/** 0..1 progress of a segment at playback time t (ms on the delivery's own clock). */
export function segmentProgress(s: Segment, t: number): number {
  if (s.durMs <= 0) return t >= s.startMs ? 1 : 0;
  return Math.max(0, Math.min(1, (t - s.startMs) / s.durMs));
}
