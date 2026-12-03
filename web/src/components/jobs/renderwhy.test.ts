import { describe, expect, it } from "vitest";
import { renderWhy } from "./TailorEditor";

describe("renderWhy", () => {
  it("never shows the raw service prefix or an empty reason", () => {
    expect(renderWhy("tailor: invalid cv: ")).toBe("Couldn't make the PDF. Try again; your choices are kept.");
    expect(renderWhy("tailor: invalid cv: body.alts: Input should be a valid dictionary")).toBe("Couldn't make the PDF (body.alts: Input should be a valid dictionary). Try again; your choices are kept.");
    expect(renderWhy("tailor: not found")).toMatch(/this tailoring is gone/);
    expect(renderWhy("")).toBe("Couldn't make the PDF. Try again; your choices are kept.");
  });
});
