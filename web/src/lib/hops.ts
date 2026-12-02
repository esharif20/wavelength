import type { Hops } from "./types";

export const HOP_ORDER = ["published", "embedded", "routed", "matched", "delivered"] as const;
export type HopName = (typeof HOP_ORDER)[number];

export interface HopSpan {
  /** Stage the event travelled through, named after the receiving hop. */
  from: HopName;
  to: HopName;
  ms: number;
  /** Over COLD_START_MS: the wait is probably a scale-from-zero. Shown as a label, not asserted. */
  possibleColdStart: boolean;
}

/** Cloud Run scale-from-zero for these services is above this; a hop this long is labelled, never hidden. */
export const COLD_START_MS = 1000;

/** Durations between consecutive recorded hops. A missing timestamp ends the chain; nothing is filled in. */
export function hopSpans(hops: Hops): HopSpan[] {
  const spans: HopSpan[] = [];
  for (let i = 1; i < HOP_ORDER.length; i++) {
    const a = hops[HOP_ORDER[i - 1]];
    const b = hops[HOP_ORDER[i]];
    if (!a || !b) continue;
    const ms = Date.parse(b) - Date.parse(a);
    if (Number.isNaN(ms) || ms < 0) continue;
    spans.push({ from: HOP_ORDER[i - 1], to: HOP_ORDER[i], ms, possibleColdStart: ms >= COLD_START_MS });
  }
  return spans;
}

export function totalMs(hops: Hops): number | null {
  const a = hops.published;
  const b = hops.delivered;
  if (!a || !b) return null;
  const ms = Date.parse(b) - Date.parse(a);
  return Number.isNaN(ms) ? null : ms;
}
