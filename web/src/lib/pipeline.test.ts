import { describe, expect, it } from "vitest";
import { pushFillByHour, sourceRows, subRows, todayLine } from "./pipeline";
import type { ActivityEvent, InboxItem, SourceSweep } from "./jobtypes";

// The dock's Engineering view, "what would have caught today": built only from what the page already has
// (the inbox's deliveries and /activity), no new polling.
const NOW = Date.parse("2026-12-03T15:30:00Z");
const at = (h: number, m = 0) => new Date(NOW - h * 3600e3 - m * 60e3).toISOString();
const item = (id: string, o: { mode?: string; delivered?: string; matched?: string; source?: string; sub?: string }) => ({
  event_id: id, sub_id: o.sub ?? "sub-me", kind: "job", score: 0.7, threshold: 0.5, contributions: {},
  route: { mode: o.mode ?? "sharded", shards: [], calls: [], degraded: false },
  hops: { published: "", embedded: "", routed: "", matched: o.matched ?? o.delivered ?? "", delivered: o.delivered ?? "" },
  event: { title: id, url: "", source: o.source ?? "greenhouse", published_at: "" },
}) as unknown as InboxItem;
const ev = (id: string, lifecycle: string, arrived: string) => ({ event_id: id, lifecycle, arrived_at: arrived, title: id, url: "", outcome: "above_bar", score: 0.7, bar: 0.5, gap: 0.2 }) as unknown as ActivityEvent;

describe("pipeline: push vs fill per hour", () => {
  it("buckets the last 24 h of deliveries by hour, push (live match) apart from fill", () => {
    const items = [item("a", { delivered: at(0, 10) }), item("b", { mode: "fill", delivered: at(0, 20) }), item("c", { mode: "fill", delivered: at(5) }),
      item("old", { delivered: at(30) }), item("none", {})];
    const h = pushFillByHour(items, NOW);
    expect(h).toHaveLength(24);
    expect(h[23]).toMatchObject({ push: 1, fill: 1 });
    expect(h[18]).toMatchObject({ push: 0, fill: 1 });
    expect(h.reduce((s, x) => s + x.push + x.fill, 0)).toBe(3);
  });
});

describe("pipeline: sources", () => {
  const sources: SourceSweep[] = [
    { id: "greenhouse", last_check: at(0, 5), outcome: "published", published: 4, next_due: at(-1) },
    { id: "lever", last_check: at(0, 2), outcome: "held", published: 0, next_due: at(-1) },
    { id: "ashby", last_check: at(1), outcome: "error", published: 0, next_due: at(-1), error: "HTTP 502" },
  ];
  it("puts held sources first, then errors, and counts today's opened, closed and refreshed per source", () => {
    const items = [item("j1", { source: "greenhouse" }), item("j2", { source: "greenhouse" }), item("j3", { source: "lever" })];
    const events = [ev("j1", "opened", at(1)), ev("j2", "closed", at(2)), ev("j2", "refreshed", at(3)), ev("j3", "opened", at(26)), ev("x", "opened", at(1))];
    const rows = sourceRows(sources, events, items, NOW);
    expect(rows.map((r) => r.id)).toEqual(["lever", "ashby", "greenhouse"]);
    expect(rows[0]).toMatchObject({ held: true, opened: 0 });
    expect(rows.find((r) => r.id === "greenhouse")).toMatchObject({ opened: 1, closed: 1, refreshed: 1, published: 4 });
    expect(rows.find((r) => r.id === "ashby")).toMatchObject({ error: "HTTP 502" });
  });
});

describe("pipeline: subscriptions", () => {
  it("lists each subscription with its deliveries in 24 h and its last match", () => {
    const items = [item("a", { delivered: at(1), matched: at(1, 1) }), item("b", { delivered: at(3) }), item("c", { sub: "sub-watch", delivered: at(40) })];
    const rows = subRows(items, NOW);
    expect(rows).toEqual([
      { sub_id: "sub-me", today: 2, last: at(1, 1) },
      { sub_id: "sub-watch", today: 0, last: at(40) },
    ]);
  });
});

describe("today's radar headline", () => {
  it("says what Wavelength did for you today in one sentence", () => {
    const sources: SourceSweep[] = [
      { id: "a", last_check: at(1), outcome: "published", published: 1, next_due: at(-1) },
      { id: "b", last_check: at(30), outcome: "unchanged", published: 0, next_due: at(-1) },
    ];
    expect(todayLine({ scanned: 1240, passed: 300, above: 9, picked: 6, removed: 31, ready: 2 }, sources, NOW)).toEqual({
      lead: "6 new jobs for you today",
      rest: "from 1,240 postings checked across 1 source; 31 removed by your rules; 2 tailored CVs ready",
    });
    expect(todayLine({ scanned: 0, passed: 0, above: 0, picked: 1, removed: 0, ready: 0 }, [], NOW).lead).toBe("1 new job for you today");
    expect(todayLine({ scanned: 50, passed: 3, above: 0, picked: 0, removed: 0, ready: 0 }, [], NOW).lead).toBe("No new jobs for you yet today");
  });
});
