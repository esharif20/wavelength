import { shardRuns, shardsByWorker } from "../lib/placement";
import { hopSpans } from "../lib/hops";
import { placeChips, pointToWeight, spokeAngle, splitLabel, weightToRadius } from "../components/Radar";
import { debounce } from "../lib/debounce";
import { delivery } from "./fixtures";
import type { EventDots, SubDots } from "../lib/rescore";

describe("hopSpans", () => {
  it("derives durations from recorded timestamps only", () => {
    const s = hopSpans({ published: "2026-12-02T10:00:00.000Z", embedded: "2026-12-02T10:00:00.080Z", matched: "2026-12-02T10:00:01Z" });
    expect(s).toEqual([{ from: "published", to: "embedded", ms: 80, possibleColdStart: false }]);
  });
  it("flags >= 1 s", () => {
    expect(hopSpans(delivery.hops).filter((h) => h.possibleColdStart).map((h) => h.to)).toEqual(["routed"]);
  });
});

describe("radar maths", () => {
  it("round-trips weight through position", () => {
    const a = spokeAngle(2, 8);
    const r = weightToRadius(0.3, 0.6);
    const x = 270 + r * Math.cos(a), y = 220 + r * Math.sin(a);
    expect(pointToWeight(x, y, a, 0.6)).toBeCloseTo(0.3, 6);
    expect(weightToRadius(0, 0.6)).toBe(80);
  });
});

describe("debounce", () => {
  it("fires once with the last args", () => {
    vi.useFakeTimers();
    const f = vi.fn();
    const d = debounce(f, 150);
    d(1); d(2); d(3);
    vi.advanceTimersByTime(149);
    expect(f).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(f).toHaveBeenCalledOnce();
    expect(f).toHaveBeenCalledWith(3);
    vi.useRealTimers();
  });
});

describe("splitLabel", () => {
  it("wraps long names near the middle and leaves short ones", () => {
    expect(splitLabel("Security")).toEqual(["Security"]);
    expect(splitLabel("Practical implementation")).toEqual(["Practical", "implementation"]);
    expect(splitLabel("Hype vs substance")).toEqual(["Hype vs", "substance"]);
  });
});

describe("demo re-scoring", () => {
  it("matches the steered cosine and its contributions add to the score", async () => {
    const { rescore } = await import("../lib/rescore");
    const { scoreDemo } = await import("../lib/demo");
    const { demo } = await import("./fixtures");
    const ids = demo.concepts.map((c) => c.id);
    const r = rescore(ids, demo.dots, demo.events[0], { practical: 0.2 });
    expect(r.score).toBeCloseTo(0.76 / Math.sqrt(1.04), 9);
    expect(Object.values(r.contributions).reduce((a, b) => a + b, 0)).toBeCloseTo(r.score, 12);
    const items = scoreDemo(demo as never, { practical: 0.2 }, 0.6);
    expect(items.map((i) => [i.id, i.above])).toEqual([["d1", true], ["d2", false]]);
    // Pulling hard away from "practical" drops the first item under the bar.
    expect(scoreDemo(demo as never, { practical: -0.6 }, 0.6)[0].above).toBe(false);
  });
});

describe("own interest spokes (e2e-live P0 #4)", () => {
  it("add after the normalisation: an unrelated job keeps its score", async () => {
    const { rescore } = await import("../lib/rescore");
    // base and a curated dial (b·d=0.5), plus one own spoke orthogonal to both.
    const sub = { bb: 1, bd: [0.5, 0], dd: [[1, 0], [0, 1]], add: [false, true] };
    const ids = ["startup", "own:robotics"];
    const unrelated = { eb: 0.72, ed: [0.4, 0] };
    const about = { eb: 0.72, ed: [0.4, 0.3] };
    const w0 = { startup: 0.2 };
    const w1 = { startup: 0.2, "own:robotics": 0.25 };
    expect(rescore(ids, sub, unrelated, w1).score).toBeCloseTo(rescore(ids, sub, unrelated, w0).score, 12);
    expect(rescore(ids, sub, about, w1).score).toBeCloseTo(rescore(ids, sub, about, w0).score + 0.25 * 0.3, 12);
    const r = rescore(ids, sub, about, w1);
    expect(Object.values(r.contributions).reduce((a, b) => a + b, 0)).toBeCloseTo(r.score, 12);
  });
});

describe("shard placement", () => {
  it("reproduces the deployed rendezvous placement (12 shards, 2 replicas)", () => {
    expect(shardsByWorker()).toEqual({
      "matcher-0": [0, 1, 3, 4, 5, 7, 8, 9, 10, 11],
      "matcher-1": [0, 1, 2, 4, 5, 6, 8, 9, 10, 11],
      "matcher-2": [2, 3, 6, 7],
    });
    expect(shardRuns([0, 1, 3, 4, 5, 7, 8, 9, 10, 11])).toBe("0-1, 3-5, 7-11");
  });
});

describe("placeChips", () => {
  it("slides crowded spoke labels out along their spokes until none overlap", () => {
    const names = ["ML and AI", "Infra and platform", "Data", "Robotics software", "Compilers", "Security", "Frontend", "Research", "Startup", "Data platforms", "Distributed systems", "Developer tooling", "Embedded firmware", "Climate tech"];
    const all = [...names, ...names.map((n) => `${n} two`)];
    const cs = all.map((name, i) => ({ id: `c${i}`, name, description: "", max_weight: 1 })) as never[];
    const chips = placeChips(cs, 12, 1);
    for (let i = 0; i < chips.length; i++) for (let j = 0; j < i; j++) {
      const a = chips[i], b = chips[j];
      const overlap = Math.abs(a.x - b.x) * 2 < a.w + b.w && Math.abs(a.y - b.y) * 2 < a.h + b.h;
      expect(overlap, `${all[i]} over ${all[j]}`).toBe(false);
    }
    expect(chips.some((c) => c.pushed)).toBe(true);
  });
});

describe("Stretch preview (lag.md R2)", () => {
  it("rebased dots score exactly what the server would at the new stretch", async () => {
    const { rescore, rebase } = await import("../lib/rescore");
    const dot = (x: number[], y: number[]) => x.reduce((s, v, i) => s + v * y[i], 0);
    const unit = (x: number[]) => { const n = Math.sqrt(dot(x, x)); return x.map((v) => v / n); };
    // Curated d (in Z) and an own spoke o (additive), as served at stretch s: o is scaled by 1+s.
    const b = unit([1, 0.2, 0, 0.1]), d = unit([0, 0.4, 1, 0]), o = unit([0.1, 0, 0.2, 1]), e = unit([0.5, 0.6, 0.3, 0.2]);
    const served = (s: number): [SubDots, EventDots] => {
      const os = o.map((v) => v * (1 + s));
      return [{ bb: 1, bd: [dot(b, d), dot(b, os)], dd: [[1, dot(d, os)], [dot(d, os), dot(os, os)]], add: [false, true] },
        { eb: dot(e, b), ed: [dot(e, d), dot(e, os)] }];
    };
    const ids = ["practical", "own:x"], w = { practical: 0.4, "own:x": 0.25 };
    const [sub0, ev0] = served(0.3);
    const [want1, wantEv1] = served(0.8);
    expect(rescore(ids, ...rebase(sub0, { stretch: 0.3 }, ev0, 0.8), w).score).toBeCloseTo(rescore(ids, want1, wantEv1, w).score, 12);
    expect(rescore(ids, ...rebase(sub0, { stretch: 0.3 }, ev0, 0.3), w).score).toBeCloseTo(rescore(ids, sub0, ev0, w).score, 12);
    // No own spoke weighted: Stretch moves nothing.
    const cur = { practical: 0.4 };
    expect(rescore(ids, ...rebase(sub0, { stretch: 0.3 }, ev0, 1), cur).score).toBeCloseTo(rescore(ids, sub0, ev0, cur).score, 12);
  });
});

// Radar v2: the browser's additive score is the api's (services/api/internal/steer additive_test.go writes the fixture).
describe("additive rescore (radar v2)", () => {
  it("matches the Go scores within 1e-6, rebased Stretch too, and a raised dial never lowers a job", async () => {
    const { rescore, rebase } = await import("../lib/rescore");
    const g = (await import("./fixtures/steer_additive.json")).default as unknown as {
      ids: string[]; sub: SubDots; events: EventDots[]; weights: Record<string, number>[]; scores: number[][]; stretch: number; rebased: number[];
    };
    g.weights.forEach((w, i) => g.events.forEach((ev, j) => expect(Math.abs(rescore(g.ids, g.sub, ev, w).score - g.scores[i][j])).toBeLessThan(1e-6)));
    g.events.forEach((ev, j) => expect(Math.abs(rescore(g.ids, ...rebase(g.sub, { stretch: g.stretch }, ev, 0.8), g.weights[0]).score - g.rebased[j])).toBeLessThan(1e-6));
    for (const ev of g.events) for (const id of g.ids) {
      const w = { ...g.weights[1] };
      const before = rescore(g.ids, g.sub, ev, w).score;
      w[id] = (w[id] ?? 0) + 0.2;
      expect(rescore(g.ids, g.sub, ev, w).score).toBeGreaterThanOrEqual(before - 1e-12);
    }
  });
});


// Radar v2: the browser picks exactly as the api (services/api/internal/core picks_test.go writes the fixture).
describe("selectPicks (radar v2)", () => {
  it("picks the same jobs in the same order as Go", async () => {
    const { selectPicks } = await import("../lib/picks");
    const g = (await import("./fixtures/picks.json")).default as unknown as {
      cases: { cands: { id: string; score: number; cv: number; parts: Record<string, number> | null; tier: number }[]; n: number; w: Record<string, number>; prev: string[]; picks: number[] }[];
    };
    expect(g.cases.length).toBe(4);
    for (const c of g.cases) {
      expect(selectPicks(c.cands.map((x) => ({ ...x, parts: x.parts ?? undefined })), c.n, c.w, new Set(c.prev))).toEqual(c.picks);
    }
  });
});
