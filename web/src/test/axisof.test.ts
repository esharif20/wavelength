import { describe, expect, it } from "vitest";
import { axisOf } from "../components/jobs/ProfileView";

describe("axisOf (F15: a bullet's dial tag)", () => {
  const spokes = [{ label: "compilers" }, { label: "data platforms" }];
  it("names the dial whose words the bullet shares", () => {
    expect(axisOf("Built a compiler pass in Rust", spokes)).toBe("compilers");
    expect(axisOf("Ran data pipelines", spokes)).toBe("data platforms");
  });
  it("tags nothing when no dial fits", () => { expect(axisOf("Led a team of four", spokes)).toBeNull(); });
});
