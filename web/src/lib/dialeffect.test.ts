import { describe, expect, it } from "vitest";
import { measureDialEffects, measureWhenIdle, topTen, type EffectInput } from "./dialeffect";
import type { InboxItem } from "./jobtypes";

// Twelve fictional jobs on two dials: "a" splits them hard (half love it, half hate it), "b" barely separates them.
const item = (i: number): InboxItem => ({
  event_id: `e${i}`, score: 1 - i * 0.01, contributions: { base: 1 - i * 0.01 }, event: { published_at: "2026-12-01T00:00:00Z" },
  dots: { eb: 1 - i * 0.01, ed: [i % 2 ? 0.9 : -0.9, 0.001 * i] },
} as unknown as InboxItem);
const input = (): EffectInput => ({
  top: [0, 1, 2, 3, 4, 5].map(item), below: [6, 7, 8, 9, 10, 11].map(item),
  basis: { ids: ["a", "b"], sub: { bb: 1, bd: [0, 0], dd: [[1, 0], [0, 1]] } },
  weights: {}, candidates: [{ id: "a", max: 0.5 }, { id: "b", max: 0.5 }],
});

describe("dial effect (Spaceship S4)", () => {
  it("counts how many of the top 10 a dial pushed either way changes, most first", () => {
    const got = measureDialEffects(input());
    expect(got.map((g) => g.id)).toEqual(["a", "b"]);
    expect(got[0].moved).toBeGreaterThanOrEqual(6);
    expect(got[1].moved).toBe(0);
    expect(topTen(input())).toEqual(["e0", "e1", "e2", "e3", "e4", "e5", "e6", "e7", "e8", "e9"]);
  });

  it("measures from the committed weights, and a push past a dial's end is clamped", () => {
    const at = { ...input(), weights: { a: 0.5 } };
    // The top 10 at the saved weights is the base, not the list at zero.
    expect(topTen(at)).not.toEqual(topTen(input()));
    // At its top the dial can only be pushed down (0.2): odd jobs still lead, so nothing moves.
    expect(measureDialEffects(at).find((g) => g.id === "a")).toEqual({ id: "a", moved: 0, dir: 1 });
    // From just above zero, the push down crosses zero and reorders the list.
    const near = measureDialEffects({ ...input(), weights: { a: 0.05 } }).find((g) => g.id === "a")!;
    expect(near.moved).toBeGreaterThan(0);
    expect(near.dir).toBe(-1);
  });
});

describe("measureWhenIdle", () => {
  it("finishes in idle slices with the same ranking", async () => {
    const got = await new Promise<ReturnType<typeof measureDialEffects>>((ok) => { measureWhenIdle(input(), ok); });
    expect(got).toEqual(measureDialEffects(input()));
  });
});
