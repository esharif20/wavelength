import { describe, expect, it } from "vitest";
import { TIERS, parseAim, tierOf } from "../lib/aim";

describe("aim tiers are the Steer dial's numbers", () => {
  it("maps a tier to its weight and a dialled weight back to the nearest tier", () => {
    expect(TIERS.map((t) => t.weight)).toEqual([0.35, 0.25, 0.15]);
    for (const t of TIERS) expect(tierOf(t.weight)).toBe(t.id);
    expect(tierOf(0.5)).toBe("primary");
    expect(tierOf(0.27)).toBe("open");
    expect(tierOf(0.05)).toBe("maybe");
    expect(tierOf(0)).toBeNull();
    expect(tierOf(-0.2)).toBeNull();
  });
});

// Mirrors services/api/internal/aim for the sample store; the api decides for real.
describe("parseAim (sample store mirror)", () => {
  it("reads the owner's phrasing: chips, FDE spelled out, early career as role types", () => {
    const p = parseAim("AI engineering, FDE, general software engineering, data systems, early career");
    expect(p.chips.map((c) => c.label)).toEqual(["AI engineering", "FDE", "general software engineering", "data systems"]);
    expect(p.chips[1].text).toBe("forward deployed engineer");
    expect(p.chips.every((c) => c.tier === "open")).toBe(true);
    expect(p.role_types).toEqual(["graduate", "junior", "internship"]);
  });
  it("sends level words to role types and hedges to tiers", () => {
    const g = parseAim("ai engineering grad roles");
    expect(g.chips.map((c) => c.label)).toEqual(["ai engineering"]);
    expect(g.role_types).toEqual(["graduate"]);
    const h = parseAim("Mainly compilers, maybe robotics");
    expect(h.chips.map((c) => [c.label, c.tier])).toEqual([["compilers", "primary"], ["robotics", "maybe"]]);
  });
});
