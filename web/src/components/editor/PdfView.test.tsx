import { act, render, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { paperWidth, PdfView, type PageRenderer } from "./PdfView";

const enc = (s: string) => new TextEncoder().encode(s).buffer as ArrayBuffer;

function gated() {
  const gates: Array<() => void> = [];
  let failNext = false;
  const renderer: PageRenderer = (pdf, into, _w, signal) => new Promise((resolve, reject) => {
    const fail = failNext;
    gates.push(() => {
      if (signal.aborted || fail) { reject(new Error("no")); return; }
      const c = document.createElement("canvas");
      c.dataset.src = new TextDecoder().decode(pdf);
      into.append(c);
      resolve(1);
    });
  });
  return { renderer, gates, failNext: () => { failNext = true; } };
}
const front = () => document.querySelector<HTMLElement>(".cv-layer[data-front] canvas")?.dataset.src;

describe("PdfView double buffer", () => {
  it("draws off screen and swaps only when the page is done, keeping the scroll", async () => {
    const g = gated();
    const { rerender, getByTestId } = render(<PdfView pdf={enc("one")} label="paper" renderer={g.renderer} />);
    act(() => g.gates[0]());
    await waitFor(() => expect(front()).toBe("one"));
    const sc = getByTestId("cv-paper");
    sc.scrollTop = 120;
    rerender(<PdfView pdf={enc("two")} label="paper" renderer={g.renderer} />);
    // Still drawing: the old paper stays in front.
    expect(front()).toBe("one");
    act(() => g.gates[1]());
    await waitFor(() => expect(front()).toBe("two"));
    expect(sc.scrollTop).toBe(120);
  });

  it("a newer PDF cancels an older draw, and a failed draw keeps the paper", async () => {
    const g = gated();
    const { rerender } = render(<PdfView pdf={enc("one")} label="paper" renderer={g.renderer} />);
    act(() => g.gates[0]());
    await waitFor(() => expect(front()).toBe("one"));
    rerender(<PdfView pdf={enc("two")} label="paper" renderer={g.renderer} />);
    rerender(<PdfView pdf={enc("three")} label="paper" renderer={g.renderer} />);
    act(() => { g.gates[1](); g.gates[2](); });
    await waitFor(() => expect(front()).toBe("three"));
    g.failNext();
    rerender(<PdfView pdf={enc("four")} label="paper" renderer={g.renderer} />);
    act(() => g.gates[3]());
    await new Promise((r) => setTimeout(r, 30));
    expect(front()).toBe("three");
  });
});

describe("paperWidth", () => {
  it("fits the whole page to a tall pane when that stays readable", () => {
    // 900 px tall: (900 - 32) x 8.5/11 = 671 px, narrower than the 800 px pane.
    expect(paperWidth(800, 900)).toBe(671);
  });
  it("fits the width and scrolls when the height fit would be too small to read", () => {
    expect(paperWidth(700, 600)).toBe(668);
  });
  it("never draws wider than the page at 100 %", () => {
    expect(paperWidth(2000, 2000)).toBe(816);
  });
});
