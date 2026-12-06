// Cover v6 word boxes: a click on a box steps it to medium, big, then removes it. Cover feel 2 D: a drag over words is
// upstream's emphasis box now (a lead, no gist call); these boxes come from the sentence tools and the plan.
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";
import { boxesIn, loadEmphases, nextSize, saveEmphases, snapToWords, spanIn, type Emphasis } from "../lib/coveremphasis";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const FILE = "boxes-test";
const em = (over: Partial<Emphasis>): Emphasis => ({ id: "e1", span: "Go services", gist: "g", source: "letter", strength: 1, pinned: false, revs: 0, ...over });

beforeEach(() => localStorage.clear());

describe("cover v6 word boxes", () => {
  it("finds a boxed span across any spacing, only for letter spans, and steps sizes", () => {
    expect(spanIn("ran Go\n  services now", "Go services")).toEqual({ start: 4, end: 17 });
    expect(spanIn("abc", "a.c")).toBeNull();
    // Owner 10:40: a span begun or ended inside a word is drawn over the whole word.
    const t = "run detection for fraud";
    expect(spanIn(t, "tection for fr")).toEqual({ start: 4, end: t.length });
    expect(snapToWords(t, 7, 9)).toEqual({ start: 4, end: 13 });
    expect(snapToWords(t, 3, 13)).toEqual({ start: 4, end: 13 }); // a leading space is not part of the box
    expect(boxesIn(LETTER, [em({}), em({ id: "e2", source: "ad", span: "Platform" }), em({ id: "e3", span: "not there" })]))
      .toEqual([{ id: "e1", start: LETTER.indexOf("Go services"), end: LETTER.indexOf("Go services") + 11, size: 1 }]);
    expect([nextSize(1), nextSize(2), nextSize(3)]).toEqual([2, 3, null]);
  });

  it("a drag over words makes no gist call; a box's clicks step medium, big, then off", async () => {
    const gist = vi.fn(async () => ({ gist: "runs Go at scale" }));
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    // Layout stubbed from the start: the box is drawn whenever the writer next paints, which under a loaded run could
    // come before a stub set later (then it was drawn hidden and never again: a race, not slowness).
    const had = Range.prototype.getClientRects;
    Range.prototype.getClientRects = (() => [new DOMRect(10, 10, 60, 18)]) as never;
    saveEmphases(FILE, [em({})]);
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} gist={gist} filename={FILE} />);
    const el = screen.getByTestId("cover-text");
    await waitFor(() => expect(el.textContent).toMatch(/Go services/));
    const node = el.firstChild!;
    const at = node.textContent!.indexOf("Go services");
    const range = document.createRange();
    range.setStart(node, at);
    range.setEnd(node, at + "Go services".length);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(range);
    fireEvent.mouseUp(el);
    await act(async () => { await new Promise((r) => setTimeout(r, 300)); });
    expect(gist).not.toHaveBeenCalled();
    expect(loadEmphases(FILE)).toMatchObject([{ span: "Go services", source: "letter", strength: 1 }]);
    // Live 2026-12-05: the writer had no box layer, so nothing was drawn. With layout stubbed, the box is there.
    fireEvent.click(document.body);
    await waitFor(() => expect(document.querySelector('.sp-boxes > i[data-kind="emph"][data-size="1"]:not([hidden])')).not.toBeNull(), { timeout: 5000 }); // waits on the box element
    getSelection()!.removeAllRanges();
    // A click inside the box (the point maps to the middle of "Go services").
    const doc = document as Document & { caretRangeFromPoint?: (x: number, y: number) => Range | null };
    doc.caretRangeFromPoint = () => { const r = document.createRange(); r.setStart(node, at + 3); return r; };
    for (const want of [2, 3]) {
      fireEvent.click(el);
      await waitFor(() => expect(loadEmphases(FILE)[0]?.strength).toBe(want));
    }
    fireEvent.click(el);
    await waitFor(() => expect(loadEmphases(FILE)).toEqual([]));
    Reflect.deleteProperty(doc, "caretRangeFromPoint");
    Range.prototype.getClientRects = had;
    await act(async () => {});
  }, 15000); // the waits are on elements; this is only the budget for a loaded parallel run
});
