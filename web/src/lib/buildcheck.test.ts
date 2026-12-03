import { describe, expect, it } from "vitest";
import { liveEntry, runningEntry } from "./buildcheck";

describe("new build check", () => {
  it("reads the running entry bundle from the page's module script, none in dev", () => {
    const doc = document.implementation.createHTMLDocument("x");
    expect(runningEntry(doc)).toBeNull();
    doc.head.innerHTML = '<script type="module" crossorigin src="/assets/index-AbC12_x.js"></script>';
    expect(runningEntry(doc)).toBe("/assets/index-AbC12_x.js");
  });
  it("reads the live entry from index.html without the cache, and gives up quietly", async () => {
    let init: RequestInit | undefined;
    const ok = (async (_u: string, i?: RequestInit) => { init = i; return new Response('<script type="module" src="/assets/index-NeW99.js"></script>'); }) as unknown as typeof fetch;
    expect(await liveEntry(ok)).toBe("/assets/index-NeW99.js");
    expect(init?.cache).toBe("no-store");
    expect(await liveEntry((async () => { throw new TypeError("Failed to fetch"); }) as unknown as typeof fetch)).toBeNull();
  });
});
