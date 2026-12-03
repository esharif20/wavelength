import { describe, expect, it } from "vitest";
import { chipDetail, chipText } from "./companyfacts";
import type { CompanyFacts } from "./jobtypes";

const f = (x: Partial<CompanyFacts>): CompanyFacts => ({ id: "acme", name: "Acme", open: 12, posted_30d: 8, posted_prev_30d: 3, boards: ["greenhouse", "lever"], band: "unknown", ...x });

describe("company chip", () => {
  it("shows the band and the growth arrow, and nothing without either", () => {
    expect(chipText(f({ band: "scale-up", growth: "up" }))).toBe("Scale-up ↑");
    expect(chipText(f({ band: "large" }))).toBe("Large");
    expect(chipText(f({ band: "startup", growth: "down" }))).toBe("Startup ↓");
    expect(chipText(f({ growth: "up" }))).toBe("Hiring ↑");
    expect(chipText(f({}))).toBeNull();
    expect(chipText(undefined)).toBeNull();
  });
  it("says the facts behind it, with their source", () => {
    expect(chipDetail(f({ band: "scale-up", employees: 300, founded: 2015 }))).toBe(
      "Acme: about 300 employees (Wikidata); founded 2015; 12 open roles; 8 posted in the last 30 days, 3 in the 30 before; on greenhouse, lever.");
    expect(chipDetail(f({ open: 1, boards: [] }))).toBe("Acme: size unknown; 1 open role; 8 posted in the last 30 days, 3 in the 30 before.");
  });
});
