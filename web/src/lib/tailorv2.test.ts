import { describe, expect, it } from "vitest";
import type { Tailoring } from "./jobtypes";
import { coverage, loadChoices, matchOf, saveChoices, toScore } from "./tailorv2";

const rung = (text: string, cover: number[], ok = true) => ({ text, why: "", adds_facts: false, fit: Math.max(...cover), cover,
  guard: { ok, new_tokens: [], claim_ok: ok } });
const T: Tailoring = { model: "m", status: "ready", created_at: "", requirements: ["Go", "Kubernetes"], coverage_base: [0.7, 0.6],
  bullets: [{ bullet_id: "b1", original: "a", lines_budget: 1, ladder: [rung("a", [0.7, 0.55]), rung("b", [0.72, 0.8]), rung("c", [0.9, 0.9], false)] }] };

describe("tailor v2 numbers", () => {
  it("scales cosine 0.5..0.9 to 0..100", () => {
    expect([toScore(0.4), toScore(0.5), toScore(0.7), toScore(0.9), toScore(0.95)]).toEqual([0, 0, 50, 100, 100]);
  });
  it("coverage now is the best line per requirement and never below the CV as written", () => {
    const { before, now } = coverage(T, { b1: 1 }, {});
    expect(before).toEqual([0.7, 0.6]);
    expect(now).toEqual([0.72, 0.8]);
    expect(matchOf(before)).toBe(38);
    expect(matchOf(now)).toBe(65);
    expect(coverage(T, {}, {}).now).toEqual([0.7, 0.6]);
  });
  it("keeps choices per job", () => {
    localStorage.clear();
    expect(loadChoices("e1")).toBeNull();
    saveChoices("e1", { choice: { b1: 1 }, at: 2, pos: {}, alts: {} });
    expect(loadChoices("e1")).toEqual({ choice: { b1: 1 }, at: 2, pos: {}, alts: {} });
    expect(loadChoices("e2")).toBeNull();
  });
});
