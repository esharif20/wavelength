// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { showStatus } from "./statusline";

// final-5 R5: two readable figures; the rest behind "?".
describe("showStatus", () => {
  it("shows the words and today's calls left in words, the readings behind a ?", () => {
    const el = document.createElement("output");
    showStatus(el, { isGenerating: true, firstChunkMs: 54, wordsPerSecond: 21.4, words: 76, buffer: 0, steering: 0, calls: "14/16" });
    expect(el.textContent!.replace("?", "")).toBe("76 words14 of 16 letters left today");
    const help = el.querySelector("abbr")!;
    expect(help.textContent).toBe("?");
    expect(help.title).toMatch(/21 words a second/);
    expect(help.title).toMatch(/54 ms/);
    expect(el).toHaveAttribute("data-streaming");
    expect(el.textContent).not.toMatch(/[»▼¶◷]|w\/s|steer/);
  });
  it("leaves the calls out until the counter is read", () => {
    const el = document.createElement("output");
    showStatus(el, { isGenerating: false, words: 1, buffer: 0, steering: 2 });
    expect(el.textContent).toBe("1 wordbox 0steer 2pin 0?");
  });
  it("shows upstream's box, steer and pin zone once any is above 0", () => {
    const el = document.createElement("output");
    showStatus(el, { isGenerating: false, words: 40, buffer: 0, steering: 0, boxes: 2, pinned: 3 });
    expect(el.querySelector(".zone")!.textContent).toBe("box 2steer 0pin 3");
    expect(el.querySelector('[data-field="pinned"] b')!.textContent).toBe("3");
  });
});
