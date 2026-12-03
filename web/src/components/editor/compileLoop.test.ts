import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createCompileLoop, type LoopState } from "./compileLoop";

type Pending = { tex: string; signal: AbortSignal; resolve(v: string): void; reject(e: unknown): void };

function harness(delay = 500) {
  const calls: Pending[] = [];
  const results: string[] = [];
  const errors: unknown[] = [];
  const states: LoopState[] = [];
  const loop = createCompileLoop<string>({
    delay,
    compile: (tex, signal) => new Promise((resolve, reject) => calls.push({ tex, signal, resolve, reject })),
    onResult: (r) => results.push(r),
    onError: (e) => errors.push(e),
    onState: (s) => states.push(s),
  });
  return { loop, calls, results, errors, states };
}

describe("compile loop", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("waits for a 500 ms pause before compiling", async () => {
    const h = harness();
    h.loop.push("a");
    await vi.advanceTimersByTimeAsync(300);
    h.loop.push("ab");
    await vi.advanceTimersByTimeAsync(499);
    expect(h.calls).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(h.calls.map((c) => c.tex)).toEqual(["ab"]);
  });

  it("keeps one compile in flight and only the newest source queued", async () => {
    const h = harness();
    h.loop.push("v1");
    await vi.advanceTimersByTimeAsync(500);
    h.loop.push("v2");
    await vi.advanceTimersByTimeAsync(500);
    h.loop.push("v3");
    await vi.advanceTimersByTimeAsync(500);
    expect(h.calls.map((c) => c.tex)).toEqual(["v1"]);
    h.calls[0].resolve("pdf1");
    await vi.advanceTimersByTimeAsync(0);
    // v2 was superseded while waiting: it never reaches the server.
    expect(h.calls.map((c) => c.tex)).toEqual(["v1", "v3"]);
    expect(h.results).toEqual(["pdf1"]);
    h.calls[1].resolve("pdf3");
    await vi.advanceTimersByTimeAsync(0);
    expect(h.results).toEqual(["pdf1", "pdf3"]);
    expect(h.states.at(-1)).toBe("idle");
  });

  it("does not recompile a source it already compiled", async () => {
    const h = harness();
    h.loop.push("same");
    await vi.advanceTimersByTimeAsync(500);
    h.calls[0].resolve("pdf");
    await vi.advanceTimersByTimeAsync(0);
    h.loop.push("same");
    await vi.advanceTimersByTimeAsync(1000);
    expect(h.calls).toHaveLength(1);
  });

  it("now() skips the pause, and a failure reports without stopping the loop", async () => {
    const h = harness();
    h.loop.now("bad");
    expect(h.calls.map((c) => c.tex)).toEqual(["bad"]);
    h.calls[0].reject(new Error("line 3"));
    await vi.advanceTimersByTimeAsync(0);
    expect(h.errors).toHaveLength(1);
    h.loop.push("good");
    await vi.advanceTimersByTimeAsync(500);
    h.calls[1].resolve("pdf");
    await vi.advanceTimersByTimeAsync(0);
    expect(h.results).toEqual(["pdf"]);
  });

  it("a failed source can be compiled again (the compiler may have been cold)", async () => {
    const h = harness();
    h.loop.now("x");
    h.calls[0].reject(new Error("502"));
    await vi.advanceTimersByTimeAsync(0);
    h.loop.now("x");
    expect(h.calls).toHaveLength(2);
  });

  it("dispose aborts the compile in flight and drops its result", async () => {
    const h = harness();
    h.loop.now("a");
    h.loop.push("b");
    h.loop.dispose();
    expect(h.calls[0].signal.aborted).toBe(true);
    h.calls[0].resolve("late");
    await vi.advanceTimersByTimeAsync(1000);
    expect(h.results).toEqual([]);
    expect(h.calls).toHaveLength(1);
  });

  it("states go waiting, compiling, idle", async () => {
    const h = harness();
    h.loop.push("a");
    expect(h.states).toEqual(["waiting"]);
    await vi.advanceTimersByTimeAsync(500);
    expect(h.states).toEqual(["waiting", "compiling"]);
    h.calls[0].resolve("p");
    await vi.advanceTimersByTimeAsync(0);
    expect(h.states).toEqual(["waiting", "compiling", "idle"]);
  });

  it("reads a lazy source once, when the pause ends", async () => {
    const h = harness();
    let reads = 0;
    for (const t of ["a", "ab", "abc"]) h.loop.push(() => { reads++; return t; });
    await vi.advanceTimersByTimeAsync(500);
    expect(reads).toBe(1);
    expect(h.calls.map((c) => c.tex)).toEqual(["abc"]);
  });
});
