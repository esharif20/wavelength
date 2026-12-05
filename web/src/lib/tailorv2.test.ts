import { describe, expect, it } from "vitest";
import type { Tailoring } from "./jobtypes";
import { byImpact, coverage, coveredCount, suggestionOf, draftBlocked, LIVE, loadChoices, matchOf, saveChoices, steerWhy, textOf, toScore } from "./tailorv2";

const rung = (text: string, cover: number[], ok = true) => ({ text, why: "", adds_facts: false, fit: Math.max(...cover), cover,
  guard: { ok, new_tokens: [], claim_ok: ok } });
const T: Tailoring = { model: "m", status: "ready", created_at: "", requirements: ["Go", "Kubernetes"], coverage_base: [0.7, 0.6],
  bullets: [{ bullet_id: "b1", original: "a", lines_budget: 1, ladder: [rung("a", [0.7, 0.55]), rung("b", [0.72, 0.8]), rung("c", [0.9, 0.9], false)] }] };

describe("tailor v2 numbers", () => {
  it("scales cosine on the site's fit scale: 0.5 is 0, the 0.7 bar is 60, 0.9 is 100", () => {
    expect([toScore(0.4), toScore(0.5), toScore(0.6), toScore(0.7), toScore(0.8), toScore(0.9), toScore(0.95)]).toEqual([0, 0, 30, 60, 80, 100, 100]);
  });
  it("coverage now is the best line per requirement and never below the CV as written", () => {
    const { before, now } = coverage(T, { b1: 1 }, {});
    expect(before).toEqual([0.7, 0.6]);
    expect(now).toEqual([0.72, 0.8]);
    expect(matchOf(before)).toBe(45);
    expect(matchOf(now)).toBe(72);
    expect(coverage(T, {}, {}).now).toEqual([0.7, 0.6]);
  });
  it("keeps choices per job", () => {
    localStorage.clear();
    expect(loadChoices("e1")).toBeNull();
    saveChoices("e1", { choice: { b1: 1 }, at: 2, pos: {}, alts: {} });
    expect(loadChoices("e1")).toEqual({ choice: { b1: 1 }, at: 2, pos: {}, alts: {}, live: {} });
    expect(loadChoices("e2")).toBeNull();
  });

  it("an accepted live draft shows its own text and counts as the original for the meters", () => {
    const b = { bullet_id: "b1", original: "Wrote Go.", lines_budget: 1, ladder: [{ text: "Wrote Go.", fit: 0.6, cover: [0.6], guard: { ok: true, claim_ok: true, new_tokens: [] } }] } as never;
    expect(textOf(b, LIVE, 0, {}, { b1: "Built Go services." })).toEqual({ rung: 0, text: "Built Go services." });
    expect(textOf(b, LIVE, 0, {}, {})).toEqual({ rung: 0, text: "Wrote Go." });
    expect(coverage({ requirements: ["Go"], bullets: [b] } as never, { b1: LIVE }, {}).now).toEqual([0.6]);
  });

  it("says plainly why a live rewrite did not come back, and why a draft is blocked", () => {
    expect(steerWhy("fast_spent")).toMatch(/written versions \(Gemini\) still work/);
    expect(draftBlocked({ ok: false, claim_ok: null, new_tokens: ["k8s"] })).toMatch(/^adds k8s/);
    expect(draftBlocked({ ok: true, claim_ok: false, unsupported: ["led a team"] })).toMatch(/led a team/);
    expect(draftBlocked({ ok: true, claim_ok: true })).toBeNull();
    expect(draftBlocked({ ok: false, claim_ok: false, reasons: ["claim_check"] })).toBe("the claim check did not clear it");
  });
});

describe("tailor v4 suggestions", () => {
  it("offers a rewrite only when it covers a requirement better than the bullet as written, beyond the dead band", () => {
    const sg = suggestionOf(T.bullets[0]!, {}, T.coverage_base);
    // Step 1 lifts Kubernetes from 0.55 to 0.8 and the CV as written (0.6) did not cover it; step 2 fails the guard.
    expect(sg).toMatchObject({ rung: 1, req: 1, lifts: true });
    const flat = { ...T.bullets[0]!, ladder: [rung("a", [0.7, 0.55]), rung("b", [0.71, 0.56])] };
    expect(suggestionOf(flat, {}, T.coverage_base)).toBeNull();
    const refusedOnly = { ...T.bullets[0]!, ladder: [rung("a", [0.7, 0.55]), rung("b", [0.9, 0.9], false)] };
    expect(suggestionOf(refusedOnly, {}, T.coverage_base)).toBeNull();
  });
  it("orders by requirement gained, then gain; counts requirements over the bar", () => {
    const a = { rung: 1, req: 0, gain: 0.3, lifts: false }, b = { rung: 1, req: 1, gain: 0.1, lifts: true };
    expect([a, b].sort(byImpact)).toEqual([b, a]);
    expect(coveredCount([0.7, 0.69, 0.9])).toBe(2);
  });
});
