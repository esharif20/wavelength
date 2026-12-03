import { describe, expect, it } from "vitest";
import { toTex, toTxt } from "./cover";
import { factsOf, letterOf } from "./coverstream";

const frame = { header: ["Sam Sample", "sam@example.org", "", "3 December 2026"], salutation: "Dear Hiring Manager,", sign_off: ["Kind regards,", "Sam Sample"], words: 4, lint: [] };

describe("Cover v2 letter frame", () => {
  it("downloads the header, greeting, body, sign-off and word count in the owner's order", () => {
    expect(toTxt("One two.\n\nThree four.", frame)).toBe(
      "Sam Sample\nsam@example.org\n\n3 December 2026\n\nDear Hiring Manager,\n\nOne two.\n\nThree four.\n\nKind regards,\nSam Sample\n\nBody: 4 words\n");
    expect(toTxt("Body.")).toBe("Body.\n");
    const tex = toTex("Costs 5% & more.", frame);
    expect(tex).toContain("Sam Sample \\\\\nsam@example.org");
    expect(tex).toContain("Costs 5\\% \\& more.");
  });

  it("lists the company facts with their sources after the letter, before the word count", () => {
    const txt = toTxt("Body.", { ...frame, facts: [{ text: "Acme ships rockets.", sources: [{ title: "a.com", url: "https://a.com/x" }] }] });
    expect(txt).toContain("Kind regards,\nSam Sample\n\nCompany facts and sources:\n- Acme ships rockets. (https://a.com/x)\n\nBody: 1 words\n");
  });

  it("keeps only facts with an https source", () => {
    expect(factsOf([
      { text: "Good.", sources: [{ title: "a", url: "https://a.com" }] },
      { text: "Script.", sources: [{ title: "x", url: "javascript:alert(1)" }] },
      { text: "Plain http.", sources: [{ title: "x", url: "http://a.com" }] },
      { text: 5, sources: [{ url: "https://a.com" }] },
    ])).toEqual([{ text: "Good.", sources: [{ title: "a", url: "https://a.com" }] }]);
  });

  it("takes a well formed letter from the done event and drops a broken one", () => {
    expect(letterOf({ ...frame, lengths: [{ para: 0, name: "Opening", words: 70, min: 60, max: 90, ok: true }] })?.lengths?.[0].ok).toBe(true);
    expect(letterOf({ header: "x" })).toBeNull();
    expect(letterOf(null)).toBeNull();
  });
});
