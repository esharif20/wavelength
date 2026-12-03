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
  it("rebased dots score exactly what the blended base would", async () => {
    const { rescore, rebase } = await import("../lib/rescore");
    const dot = (x: number[], y: number[]) => x.reduce((s, v, i) => s + v * y[i], 0);
    const unit = (x: number[]) => { const n = Math.sqrt(dot(x, x)); return x.map((v) => v / n); };
    const cv = unit([1, 0.2, 0, 0.1]), t = unit([0.3, 1, 0.2, 0]), d = unit([0, 0.4, 1, 0]), e = unit([0.5, 0.6, 0.3, 0.2]);
    const base = (s: number) => unit(cv.map((v, i) => (1 - s) * v + s * t[i]));
    const served = (s: number): [SubDots, EventDots] => {
      const b = base(s);
      return [{ bb: dot(b, b), bd: [dot(b, d)], dd: [[1]] }, { eb: dot(e, b), ed: [dot(e, d)], mix: [dot(e, cv), dot(e, t)] }];
    };
    const mix = { stretch: 0.3, cc: 1, tt: 1, ct: dot(cv, t), bd_cv: [dot(cv, d)], bd_t: [dot(t, d)] };
    const [sub0, ev0] = served(0.3);
    const w = { practical: 0.4 };
    const [sub1, ev1] = rebase(sub0, mix, ev0, 0.8);
    const [want1, wantEv1] = served(0.8);
    expect(rescore(["practical"], sub1, ev1, w).score).toBeCloseTo(rescore(["practical"], want1, wantEv1, w).score, 12);
    // At the saved stretch nothing moves; without a target part the base is kept.
    expect(rescore(["practical"], ...rebase(sub0, mix, ev0, 0.3), w).score).toBeCloseTo(rescore(["practical"], sub0, ev0, w).score, 12);
    expect(rebase(sub0, mix, { eb: 0.5, ed: [0.1] }, 0.8)[1].eb).toBe(0.5);
  });
});
