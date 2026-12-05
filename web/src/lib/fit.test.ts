import { describe, expect, it } from "vitest";
import { fitScore, fitWords } from "./fit";

describe("fitScore", () => {
  it("puts the bar at 60 and the bar plus or minus 0.2 at 100 and 0, clamped", () => {
    expect(fitScore(0.47, 0.47)).toBe(60);
    expect(fitScore(0.67, 0.47)).toBe(100);
    expect(fitScore(0.27, 0.47)).toBe(0);
    expect(fitScore(0.9, 0.47)).toBe(100);
    expect(fitScore(0.1, 0.47)).toBe(0);
    expect(fitScore(0.57, 0.47)).toBe(80);
    expect(fitScore(0.42, 0.47)).toBe(45);
  });
  it("60 or more always clears the bar, whatever the bar", () => {
    for (const bar of [0.3, 0.47, 0.69]) {
      expect(fitScore(bar + 0.001, bar)).toBeGreaterThanOrEqual(60);
      expect(fitScore(bar - 0.002, bar)).toBeLessThan(60);
    }
  });
  it("says it in words", () => {
    expect(fitWords(0.47, 0.47)).toBe("Clears your bar");
    expect(fitWords(0.465, 0.47)).toBe("Just below your bar");
    expect(fitWords(0.6, 0.47)).toBe("Well above your bar");
    expect(fitWords(0.3, 0.47)).toBe("Below your bar");
  });
});
