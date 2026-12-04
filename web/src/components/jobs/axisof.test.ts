import { describe, expect, it } from "vitest";
import { axisOf, dialOf } from "./ProfileView";

describe("axisOf (F15: a bullet's dial tag)", () => {
  const spokes = [{ label: "compilers" }, { label: "data platforms" }];
  it("names the dial whose words the bullet shares", () => {
    expect(axisOf("Built a compiler pass in Rust", spokes)).toBe("compilers");
    expect(axisOf("Ran data pipelines", spokes)).toBe("data platforms");
  });
  it("tags nothing when no dial fits", () => { expect(axisOf("Led a team of four", spokes)).toBeNull(); });
});

describe("dialOf (final-4 F15: every bullet tagged with a radar dial)", () => {
  it("prefers the owner's own interest, else the dial its words point to, else none", () => {
    expect(dialOf("Built a compiler pass in Rust", [{ label: "compilers" }])).toBe("compilers");
    expect(dialOf("Moved three services onto Kubernetes with Helm charts", [])).toBe("Infra");
    expect(dialOf("Trained a PyTorch classifier to triage tickets", [])).toBe("ML and AI");
    expect(dialOf("Wrote SQL migrations for the warehouse", [])).toBe("Data");
    expect(dialOf("Led a team of four", [])).toBeNull();
    // "ml" only as a word: html is Frontend, not ML.
    expect(dialOf("Wrote the HTML and CSS for the site", [])).toBe("Frontend");
  });
});
