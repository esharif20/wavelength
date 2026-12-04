import { describe, expect, it } from "vitest";
import { settle } from "./LiveDock";
import type { Blip } from "../../lib/liveradar";

// final-4 N6: the pipeline's figures are today's totals from the first frame (they used to count up from 0).
describe("settle", () => {
  it("counts every job at each node it reaches: removed stops at the router, below at the matcher", () => {
    const b = (fate: Blip["fate"]) => ({ fate }) as Blip;
    expect(settle([b("picked"), b("picked"), b("above"), b("below"), b("removed")])).toEqual([5, 5, 5, 4, 3]);
    expect(settle([])).toEqual([0, 0, 0, 0, 0]);
  });
});
