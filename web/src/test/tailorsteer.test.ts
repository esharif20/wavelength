// Tailor chip steer (brief tailor-steer-0015): the evidence rule that picks which bullets a chip rewrites (the same
// rule as services/tailor/steer.py), and the two calls of a steer: the draft first, then its claim check.
import { describe, expect, it } from "vitest";
import { backgroundOf, hasEvidence, kindOf, namesSkill, skillsIn, steerChecked, steerTargets, termsOf } from "../lib/tailorv2";
import type { SteerResult } from "../lib/jobtypes";

const res = (over: Partial<SteerResult>): SteerResult => ({ text: "a", draft: "b", mode: "steer", provider: "cerebras", guard: { ok: true, claim_ok: true, reasons: [] }, ...over });

describe("steer evidence", () => {
  it("matches python's rule: a shared skill or term, or a cosine at the bar", () => {
    expect(hasEvidence("Deployed Go services on Kubernetes", "Experience deploying to Kubernetes", 0.2)).toBe(true);
    expect(hasEvidence("Wrote C++ trading engines", "C++ in production", 0.1)).toBe(true);
    expect(hasEvidence("Ran the chess club", "Strong experience with AWS", 0.4)).toBe(false);
    expect(hasEvidence("Ran the chess club", "Strong experience with AWS", 0.5)).toBe(true);
    // A tailoring without cosines: unknown is not "no evidence"; the tailor computes them and decides.
    expect(hasEvidence("Ran the chess club", "Strong experience with AWS", undefined)).toBe(true);
    expect(termsOf("Strong experience with teams").size).toBe(0);
  });

  it("ranks by cosine x shared terms, drops bullets without evidence, keeps the best two", () => {
    const got = steerTargets([
      { id: "below-floor", text: "Ran the chess club", cos: 0.4 },
      { id: "terms", text: "Cut Redis cache latency for the ledger API", cos: 0.5 },
      { id: "one-term", text: "Wrote API docs", cos: 0.55 },
      { id: "far", text: "Painted the office", cos: 0.1 },
    ], "Redis cache tuning for API latency");
    expect(got).toEqual(["terms", "one-term"]);
    expect(steerTargets([{ id: "x", text: "Painted the office", cos: 0.3 }], "Kubernetes")).toEqual([]);
    expect(steerTargets([{ id: "x", text: "Painted the office", cos: undefined }, { id: "y", text: "Ran Kubernetes", cos: undefined }], "Kubernetes")).toEqual(["y", "x"]);
  });
});

describe("steerChecked", () => {
  it("shows a pending draft, then makes the same call again for its check", async () => {
    const calls: number[] = [];
    const api = { steer: async (_e: string, _b: string, r: number) => { calls.push(r); return calls.length === 1 ? res({ pending: true, guard: { ok: true, claim_ok: null, reasons: [] } }) : res({}); } };
    const shown: SteerResult[] = [];
    const done = await steerChecked(api, "e", "b", 3, (r) => shown.push(r));
    expect(calls).toEqual([3, 3]);
    expect(shown).toHaveLength(1);
    expect(shown[0]!.guard.claim_ok).toBeNull();
    expect(done!.guard.claim_ok).toBe(true);
  });

  it("skips the check when a newer ask replaced this one, and returns a settled answer as it is", async () => {
    let n = 0;
    const api = { steer: async () => { n++; return res({ pending: true, guard: { ok: true, claim_ok: null, reasons: [] } }); } };
    expect(await steerChecked(api, "e", "b", 0, () => { throw new Error("shown"); }, () => false)).toBeNull();
    expect(n).toBe(1);
    const once = { steer: async () => res({ guard: { ok: false, claim_ok: null, reasons: ["no_evidence"] } }) };
    expect((await steerChecked(once, "e", "b", 0, () => { throw new Error("shown"); }))!.guard.reasons).toEqual(["no_evidence"]);
  });
});

describe("requirement kinds (the same rule as steer.py kind)", () => {
  it("reads background, skill and other asks", () => {
    for (const r of ["A recent graduate with a background in STEM", "3–5 years of professional software development experience.",
      "MSc degree in a STEM field.", "Strong academic background in a quantitative discipline", "Right to work in the UK"]) expect(kindOf(r)).toBe("background");
    expect(kindOf("Confident in Python and excited to develop skills in PyTorch or TensorFlow")).toBe("skill");
    expect(kindOf("Go services for card payments")).toBe("skill");
    expect(kindOf("Eager to go the extra mile with ownership")).toBe("other");
    expect(kindOf("A problem-solver who thrives in collaborative teams")).toBe("other");
    expect(skillsIn("Led 6 students building a ROS 2 navigation stack in C++")).toEqual(new Set(["c++"]));
    expect(skillsIn("Wrote pytest suites for the fraud rules engine").has("python")).toBe(true);
  });

  it("never steers a C++ bullet toward Python", () => {
    expect(namesSkill("Led 6 students building a ROS 2 navigation stack in C++", "Confident in Python and PyTorch")).toBe(false);
    expect(namesSkill("Trained a PyTorch classifier", "Confident in Python and PyTorch")).toBe(true);
  });

  it("reads a background ask against the CV: met, not met or unclear", () => {
    const cv = "BSc Computer Science, University of Leeds";
    expect(backgroundOf("A recent graduate with a background in STEM", cv)).toBe("met");
    expect(backgroundOf("MSc degree in a STEM field.", cv)).toBe("not met");
    expect(backgroundOf("3–5 years of professional software development experience.", cv)).toBe("unclear");
    expect(backgroundOf("A recent graduate with a background in STEM", "Built things")).toBe("unclear");
  });
});
