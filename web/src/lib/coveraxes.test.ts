import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AXES_MIN_MS, axesReader, resetAxesReader } from "./coveraxes";
import type { CoverAxes } from "./cover";

const READ: CoverAxes = { axes: [], gaps: [], dead_band: 0.05 };

describe("cover v4: axes readings are throttled, retried once and cached", () => {
  beforeEach(() => { resetAxesReader(); vi.useFakeTimers(); });
  afterEach(() => vi.useRealTimers());

  it("retries a failed reading once after a pause", async () => {
    let n = 0;
    const read = vi.fn(async () => { if (n++ === 0) throw new Error("503"); return READ; });
    const p = axesReader("job-a", read)("Some letter text.");
    await vi.runAllTimersAsync();
    await expect(p).resolves.toEqual(READ);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("reads the same job and text once, and asks again no sooner than 3 s later, across readers (tabs)", async () => {
    const read = vi.fn(async () => READ);
    const a = axesReader("job-b", read), b = axesReader("job-b", read);
    await a("One.");
    await b("One.");
    expect(read).toHaveBeenCalledTimes(1);
    const t0 = Date.now();
    const p = b("Two.");
    await vi.advanceTimersByTimeAsync(AXES_MIN_MS - 100);
    expect(read).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(200);
    await p;
    expect(read).toHaveBeenCalledTimes(2);
    expect(Date.now() - t0).toBeGreaterThanOrEqual(AXES_MIN_MS - 100);
  });
});
