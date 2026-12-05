// Owner 10:40 item 6: a short tour on the first written letter, one sentence per step at the real element, skippable,
// keyboard-friendly, and replayed from the "?" in the writer's toolbar.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeAll, beforeEach, describe, expect, it } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { COVER_VIEW_KEY, type Dials } from "../lib/cover";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services. I would like a chat.";
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };
const card = () => document.querySelector<HTMLElement>(".sp-tour");
beforeAll(() => { (document as unknown as Record<string, unknown>).elementFromPoint ??= () => null; });
beforeEach(() => { localStorage.removeItem("wl.cover.tour"); localStorage.setItem(COVER_VIEW_KEY, "letter"); });

describe("owner 10:40: the cover tour", () => {
  it("opens once on the first letter, steps through what is on the page, and is not shown again", async () => {
    const { unmount } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} />);
    await waitFor(() => expect(card()).not.toBeNull(), { timeout: 3000 });
    expect(card()).toHaveTextContent("Select a few words");
    // No map (no themes) and no Endings chip here: those steps are left out, so three steps.
    expect(card()).toHaveTextContent("1 of 3");
    expect(document.activeElement).not.toBe(screen.getByRole("button", { name: "Next" })); // the first-open tour takes no focus
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(card()).toHaveTextContent("Hold the circle");
    fireEvent.keyDown(card()!, { key: "ArrowRight" });
    expect(card()).toHaveTextContent("Esc puts the last rewrite back");
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(card()).toBeNull();
    unmount();
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} />);
    await new Promise((r) => setTimeout(r, 900));
    expect(card()).toBeNull();
  });

  it("the ? replays it with focus on Next; Esc on the card ends it", async () => {
    localStorage.setItem("wl.cover.tour", "done");
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} />);
    fireEvent.click(await screen.findByRole("button", { name: "How to use the cover note" }));
    await waitFor(() => expect(card()).not.toBeNull());
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Next" }));
    fireEvent.keyDown(card()!, { key: "Escape" });
    expect(card()).toBeNull();
  });
});
