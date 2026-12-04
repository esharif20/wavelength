import { describe, expect, it } from "vitest";
import { angleOf, BAR_RING, blipsOf, FAMILIES, familyOf, legMs, legsOf, radiusOf, reasonOf, removedRadius, stopOf } from "./liveradar";
import type { ActivityEvent, InboxItem } from "./jobtypes";

const DAY = Date.parse("2026-12-03T00:00:00Z");
const iso = (min: number) => new Date(DAY + min * 60e3).toISOString();

describe("live radar", () => {
  it("files a title under one family, specific ones first", () => {
    expect(familyOf("ML Platform Engineer")).toBe("ml");
    expect(familyOf("Site Reliability Engineer")).toBe("infra");
    expect(familyOf("Senior Data Analyst")).toBe("data");
    expect(familyOf("Frontend Developer (React)")).toBe("web");
    expect(familyOf("Backend Engineer, Payments")).toBe("backend");
    expect(familyOf("Office Manager")).toBe("other");
  });

  it("puts the bar on the middle ring, a better fit nearer the centre, inside the radius", () => {
    expect(radiusOf(0.6, 0.6)).toBeCloseTo(BAR_RING);
    expect(radiusOf(0.7, 0.6)).toBeLessThan(BAR_RING);
    expect(radiusOf(0.5, 0.6)).toBeGreaterThan(BAR_RING);
    expect(radiusOf(2, 0.6)).toBeGreaterThan(0);
    expect(radiusOf(-2, 0.6)).toBeLessThan(1);
  });

  it("keeps a job inside its family's sector, at the same angle every time", () => {
    const w = (2 * Math.PI) / FAMILIES.length;
    for (const id of ["a", "b", "job-42"]) {
      const a = angleOf(id, "data");
      expect(a).toBeGreaterThan(2 * w);
      expect(a).toBeLessThan(3 * w);
      expect(angleOf(id, "data")).toBe(a);
    }
  });

  it("reads each hop's real time and squeezes it for the screen", () => {
    expect(legsOf({ published: iso(0), embedded: iso(1), routed: iso(1), matched: iso(2), delivered: undefined })).toEqual([60e3, 0, 60e3, null]);
    expect(legMs(null)).toBe(320);
    expect(legMs(5)).toBeGreaterThanOrEqual(220);
    expect(legMs(3500)).toBeLessThanOrEqual(900);
    expect(legMs(3500)).toBeGreaterThan(legMs(50));
    expect([stopOf("removed"), stopOf("below"), stopOf("picked")]).toEqual([2, 3, 4]);
  });

  it("takes today's inbox jobs and today's other postings once each, oldest first, closed and older ones out", () => {
    const item = (id: string, min: number, score: number) => ({ event_id: id, score, threshold: 0.5, kind: "job", route: { mode: "sharded", shards: [3], calls: [], degraded: false },
      hops: { published: iso(min - 1), delivered: iso(min) }, event: { title: "Backend Engineer", url: `https://x/${id}`, source: "s", published_at: iso(min), company: { id: "c", name: "Co" } } }) as unknown as InboxItem;
    const ev = (id: string, min: number, outcome: string) => ({ event_id: id, title: "Data Analyst", url: "u", company: { id: "", name: "D" }, lifecycle: "opened", arrived_at: iso(min), outcome, score: 0.3, bar: 0.5 }) as unknown as ActivityEvent;
    const b = blipsOf([item("in", 30, 0.7), item("old", -30, 0.7)], [ev("in", 30, "delivered"), ev("cut", 10, "removed"), ev("shut", 20, "closed"), ev("prev", -5, "below_bar")], DAY);
    expect(b.map((x) => [x.id, x.fate, x.listed])).toEqual([["cut", "removed", false], ["in", "picked", true]]);
    expect(b[1].shard).toBe(3);
    expect(b[1].legs[0]).toBeNull();
    // A job that wasn't delivered carries its hop times from /activity (the router's stamps); none when unstamped.
    expect(b[0].legs).toEqual([null, null, null, null]);
    const timed = blipsOf([], [{ ...ev("t", 12, "below_bar"), embed_ms: 357, route_ms: 87, match_ms: 85 }], DAY);
    expect(timed[0].legs).toEqual([357, 87, 85, null]);
  });
  it("puts a removed job outside the bar ring and names its reason in at most two words", () => {
    for (const id of ["a", "b", "c", "d"]) { const r = removedRadius(id); expect(r).toBeGreaterThan(BAR_RING + 0.1); expect(r).toBeLessThanOrEqual(0.97); }
    expect(reasonOf("seniority")).toBe("Too senior");
    expect(reasonOf("junk_title")).toBe("Not a job");
    expect(reasonOf("some_new_long_rule")).toBe("Some new");
    expect(reasonOf(undefined)).toBe("Rule");
  });
});
