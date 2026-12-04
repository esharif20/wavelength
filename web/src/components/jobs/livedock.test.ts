import { describe, expect, it } from "vitest";
import { settle } from "./LiveDock";
import type { Blip } from "../../lib/liveradar";

// final-4 N6: the pipeline's figures are today's totals from the first frame (they used to count up from 0).
// final-5 R4: a pick delivered on an earlier day counts at the matcher and You only, so steering never moves the
// upstream counts.
describe("settle", () => {
  const b = (fate: Blip["fate"], today = true) => ({ fate, today }) as Blip;
  it("counts every job at each node it reaches: removed stops at the router, below at the matcher", () => {
    expect(settle([b("picked"), b("picked"), b("above"), b("below"), b("removed")])).toEqual([5, 5, 5, 4, 3]);
    expect(settle([])).toEqual([0, 0, 0, 0, 0]);
  });
  it("counts an earlier day's pick only at the matcher and You", () => {
    const day = [b("picked"), b("below"), b("removed")];
    expect(settle([...day, b("picked", false)])).toEqual([3, 3, 3, 3, 2]);
    expect(settle(day).slice(0, 3)).toEqual(settle([...day, b("picked", false)]).slice(0, 3));
  });
});
