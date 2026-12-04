import { shortLabel } from "./shortlabel";

describe("shortLabel", () => {
  it("keeps a short label as written", () => {
    expect(shortLabel("Security")).toBe("Security");
    expect(shortLabel("practical implementation")).toBe("Practical implementation");
  });
  it("derives at most three words from long text, whole words only", () => {
    const l = shortLabel("Experience supporting software deployment in production environments");
    expect(l.split(" ").length).toBeLessThanOrEqual(3);
    expect(l).not.toMatch(/…/);
    expect(l.split(" ").every((x) => "Experience supporting software deployment in production environments".split(" ").includes(x) || x === "Experience")).toBe(true);
  });
  it("never starts or ends on a short joint word", () => {
    const l = shortLabel("Strong grasp of data structures and algorithms");
    expect(l).not.toMatch(/^(of|and|in|to)\b|\b(of|and|in|to)$/i);
  });
  it("avoids words that sibling texts also use", () => {
    expect(shortLabel("Experience with Kubernetes clusters", ["Experience with Postgres databases"])).toMatch(/Kubernetes|clusters/);
  });
});
