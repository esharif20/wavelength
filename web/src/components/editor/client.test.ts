import { describe, expect, it } from "vitest";
import { isNetworkError, plainError } from "./client";
import { renderWhy } from "../jobs/TailorEditor";

describe("network errors in plain words", () => {
  it("knows each browser's words for a dropped request", () => {
    for (const m of ["Failed to fetch", "NetworkError when attempting to fetch resource.", "Load failed"]) expect(isNetworkError(m)).toBe(true);
    expect(isNetworkError("invalid cv: line 12")).toBe(false);
  });
  it("says what happened and what to do, never the browser's text", () => {
    expect(plainError(new TypeError("Failed to fetch"))).toBe("couldn't reach Wavelength; check your connection");
    expect(plainError(new Error("conflict"))).toBe("conflict");
    expect(renderWhy("Failed to fetch")).toBe("Couldn't make the PDF: couldn't reach Wavelength. Check your connection, then press Render PDF again; your choices are kept.");
    expect(renderWhy("Failed to fetch")).not.toMatch(/Failed to fetch/);
  });
});
