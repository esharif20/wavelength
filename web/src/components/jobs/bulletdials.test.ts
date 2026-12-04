import { describe, expect, it } from "vitest";
import { SAMPLE_BULLET_DIALS, SAMPLE_BULLETS } from "../../lib/jobsample";

// F15 reversal: the tags are the api's vector answer for the sample CV, and every one names a sample bullet.
describe("sample bullet dials", () => {
  it("tag only sample bullets, each at or over the 0.15 floor, and leave some untagged", () => {
    const ids = new Set(SAMPLE_BULLETS.map((b) => b.id));
    for (const d of SAMPLE_BULLET_DIALS) { expect(ids.has(d.bullet_id)).toBe(true); expect(d.cos).toBeGreaterThanOrEqual(0.15); }
    expect(SAMPLE_BULLET_DIALS.length).toBeLessThan(SAMPLE_BULLETS.length);
  });
});
