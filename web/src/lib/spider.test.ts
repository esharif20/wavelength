import { describe, expect, it } from "vitest";
import type { TailoredBullet } from "./jobtypes";
import { altsFor, cycleAlt, pickSteps, rungAt } from "./spider";

const step = (text: string, addresses: number[], ok = true) => ({ text, why: "", adds_facts: false, addresses, guard: { ok, new_tokens: [], claim_ok: true }, fit: 0.5 });
const bullet = (id: string, steps: ReturnType<typeof step>[], budget = 2): TailoredBullet => ({ bullet_id: id, original: steps[0].text, ladder: steps, lines_budget: budget });

describe("pickSteps", () => {
  const b = bullet("b1", [step("orig", []), step("uses k8s", [0]), step("uses k8s and go", [0, 1]), step("blocked", [0, 1, 2], false), step("x".repeat(400), [0, 1, 2])]);
  it("changes nothing at rest", () => expect(pickSteps([b], {})).toEqual({ b1: null }));
  it("takes the step addressing the weighted requirement, never a rejected or over-budget one", () => {
    expect(pickSteps([b], { r0: 0.6 })).toEqual({ b1: 1 });
    expect(pickSteps([b], { r0: 0.6, r1: 0.5 })).toEqual({ b1: 2 });
    expect(pickSteps([b], { r2: 1 })).toEqual({ b1: null });
  });
  it("ignores negative weights and spokes past the drawn ones", () => {
    expect(pickSteps([b], { r0: -0.5 })).toEqual({ b1: null });
    expect(pickSteps([b], { r9: 1 }, 8)).toEqual({ b1: null });
  });
});

describe("alternatives (JR-68c)", () => {
  const alt = (text: string, fit: number) => ({ ...step(text, [0]), fit });
  const rung = { ...alt("best", 0.8), alternatives: [alt("best", 0.8), alt("second", 0.7), alt("third", 0.6)] };
  const b = bullet("b1", [step("orig", []), rung, { ...step("solo", [0]), alternatives: [step("solo", [0])] }]);
  it("shows the rung's best by default and the picked alternative after cycling", () => {
    expect(rungAt(b, 1, {}).text).toBe("best");
    expect(rungAt(b, 1, cycleAlt(b, 1, {}, 1)).text).toBe("second");
    expect(rungAt(b, 1, cycleAlt(b, 1, {}, -1)).text).toBe("third");
  });
  it("does nothing on a rung with one candidate or none", () => {
    const a = {};
    expect(cycleAlt(b, 2, a, 1)).toBe(a);
    expect(cycleAlt(b, 0, a, 1)).toBe(a);
  });
  it("sends only non-first alternatives of chosen steps", () => {
    expect(altsFor({ b1: 1 }, { "b1:1": 2, "b1:2": 1 })).toEqual({ b1: 2 });
    expect(altsFor({ b1: 2 }, { "b1:1": 2 })).toEqual({});
  });
});

describe("failed tailoring reasons (F6)", async () => {
  const { failedWhy } = await import("../components/jobs/TailorEditor");
  it("says the budget is used up and when it resets, and the rest plainly", () => {
    expect(failedWhy("budget")).toBe("Today's AI budget is used up; it resets at midnight UTC.");
    expect(failedWhy("latex_timeout")).toMatch(/didn't compile/);
    expect(failedWhy(undefined)).toBe("Tailoring failed after several tries.");
  });
});
