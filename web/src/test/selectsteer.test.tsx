// Cover v7: select to steer, and cover feel 2 D: a selection offers Rewrite and never rewrites by itself. Pressed, it
// re-writes the sentence at the selection in place as tokens stream; Esc puts the letter back; a phrase with no
// evidence asks the gap question.
import { act, within, fireEvent, render, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { reformTail, SpaceshipWriter, SELECT_SETTLE_MS, type SelectEdit } from "../components/cover/SpaceshipWriter";
import type { CoverEvent, Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nI ran Go services at scale. I built a Redis cache for the ledger.\n\nI would welcome a chat.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const flat = (s: string | null) => (s ?? "").replace(/\s+/g, " ").trim();
const write = async function* () { throw new Error("no write in this test"); };

function selectWords(el: HTMLElement, words: string) {
  const node = el.firstChild!;
  const at = (node.textContent ?? "").indexOf(words);
  const r = document.createRange();
  r.setStart(node, at); r.setEnd(node, at + words.length);
  const s = getSelection()!; s.removeAllRanges(); s.addRange(r);
  fireEvent.mouseUp(el);
}

describe("cover v7: select to steer", () => {
  it("streams the sentence at the selection in place; Esc reverts", async () => {
    const calls: SelectEdit[] = [];
    const select = vi.fn(async function* (_d: Dials, e: SelectEdit): AsyncGenerator<CoverEvent> {
      calls.push(e);
      for (const t of ["I built ", "a Redis read-through cache ", "that cut ledger latency."]) yield { type: "token", text: t };
      yield { type: "done", text: "I built a Redis read-through cache that cut ledger latency.", micro_usd: 900 };
    });
    const { container, getByRole } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} select={select} />);
    const el = await waitFor(() => container.querySelector<HTMLElement>(".sp-text")!);
    await waitFor(() => expect(flat(el.textContent)).toBe(flat(LETTER)));
    selectWords(el, "Redis cache");
    await act(async () => { await new Promise((r) => setTimeout(r, SELECT_SETTLE_MS + 50)); });
    expect(select).not.toHaveBeenCalled();
    // Cover feel 3: Rewrite is in the toolbar, for the selection.
    fireEvent.click(within(getByRole("toolbar", { name: "Sentence tools" })).getByRole("button", { name: "Rewrite" }));
    await waitFor(() => expect(flat(el.textContent)).toContain("Redis read-through cache that cut ledger latency."));
    expect(calls[0].para.trim()).toBe("I built a Redis cache for the ledger.");
    expect(calls[0].themes).toEqual([{ span: "Redis cache", source: "letter" }]);
    expect(flat(el.textContent)).toContain("I ran Go services at scale.");
    await waitFor(() => expect(container.querySelector(".sp-sel")?.textContent).toMatch(/Rewritten around “Redis cache”/));
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(flat(el.textContent)).toBe(flat(LETTER)));
  });

  it("an ad phrase with no evidence shows the gap line, and the letter is unchanged", async () => {
    const select = vi.fn(async function* (): AsyncGenerator<CoverEvent> { yield { type: "done", gap: { requirement: "Kotlin apps" } }; });
    const { container, getByRole } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} select={select} />);
    const el = await waitFor(() => container.querySelector<HTMLElement>(".sp-text")!);
    selectWords(el, "Go services");
    // Cover feel 3: Rewrite is in the toolbar, for the selection.
    fireEvent.click(within(getByRole("toolbar", { name: "Sentence tools" })).getByRole("button", { name: "Rewrite" }));
    await waitFor(() => expect(container.querySelector(".sp-sel")?.textContent).toMatch(/doesn't show “Kotlin apps” yet/));
    expect(flat(el.textContent)).toBe(flat(LETTER));
  });

  it("the old sentence's tail stays visible while the new words arrive", () => {
    expect(reformTail("I built a Redis cache for the ledger. ", "I made ")).toBe("a Redis cache for the ledger. ");
    expect(reformTail("Short one.", "A much longer new sentence")).toBe("");
  });
});
