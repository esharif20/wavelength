import { describe, expect, it } from "vitest";
import { payKey } from "../lib/jobstore";
import type { SearchHit } from "../lib/jobtypes";

describe("pay sort key", () => {
  const stated = { pay: { min: 30000, max: 35000, currency: "GBP", period: "year" } } as Pick<SearchHit, "pay">;
  const est = { pay: { min: 45000, max: 55000, currency: "GBP", period: "year", layer: "estimated" } } as Pick<SearchHit, "pay">;
  it("ignores estimates unless asked", () => {
    expect(payKey(est, false)).toBe(-1);
    expect(payKey(stated, false)).toBe(35000);
    expect(payKey(est, true)).toBe(55000);
    expect(payKey({}, true)).toBe(-1);
  });
});
