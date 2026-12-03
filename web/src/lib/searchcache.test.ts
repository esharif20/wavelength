import { describe, expect, it } from "vitest";
import { clearCached, getCached, putCached, searchKey } from "./searchcache";
import type { SearchResult } from "./jobtypes";

describe("searchcache", () => {
  it("keys on normalised text, window, filters and weights rounded to 0.05", () => {
    const a = searchKey({ text: "ML  Platform engineer", days: 7, weights: { ml_ai: 0.2, platform: 0.51 }, role_types: ["junior", "graduate"] });
    const b = searchKey({ text: "ml platform engineer", days: 7, weights: { platform: 0.5, ml_ai: 0.21 }, role_types: ["graduate", "junior"] });
    expect(a).toBe(b);
    expect(searchKey({ text: "ml", days: 3 })).not.toBe(searchKey({ text: "ml", days: 7 }));
  });
  it("survives a reload through sessionStorage", () => {
    clearCached();
    const data = { bar: 0.5, days: 30, results: [] } as SearchResult;
    putCached("k", data, 1000);
    expect(getCached("k")).toEqual({ data, at: 1000 });
    expect(sessionStorage.getItem("wl-search:k")).not.toBeNull();
  });
});
