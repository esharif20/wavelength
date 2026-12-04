import { describe, expect, it } from "vitest";
import { lastSentence } from "./writer";

describe("lastSentence (final-5 R1: the scrubber at the letter's end)", () => {
  it("splits before the last sentence, keeping the trailing space with it", () => {
    expect(lastSentence("I built a thing. It ran well. I would like to talk. ")).toEqual(["I built a thing. It ran well. ", "I would like to talk. "]);
    expect(lastSentence("One sentence only.")).toEqual(["", "One sentence only."]);
    expect(lastSentence('He said "yes." Then left.')).toEqual(['He said "yes." ', "Then left."]);
  });
});
