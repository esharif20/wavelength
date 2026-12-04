// Cover v3 C2: the margin handles. Each paragraph after the opening has a length thumb and a tone pad; nothing asks a
// model while one moves; Enter (or a release) asks the fast model once and puts the paragraph in, kept with no model
// call (restore); Esc undoes.
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role at Example Co.\n\nIn my last role I ran a fleet of Go services.\n\nI would like to bring that to Example Co.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };

function setup() {
  const asked: { dials: Dials; kept: string }[] = [];
  const kept: string[] = [];
  const prewrite = vi.fn(async (dials: Dials, k: string) => {
    asked.push({ dials, kept: k });
    return { prewritten: true, text: "In my last role I ran, and loved running, a fleet of Go services.\n\nI would like to join." };
  });
  // eslint-disable-next-line require-yield
  const write = async function* () { throw new Error("no write in this test"); };
  render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} prewrite={prewrite} keep={async (t) => { kept.push(t); }} />);
  return { asked, kept, prewrite };
}

describe("Cover v3 C2 margin handles", () => {
  it("paragraphs after the opening get handles; moving asks nothing, Enter puts the stop in, Esc undoes", async () => {
    const u = userEvent.setup();
    const { asked, kept, prewrite } = setup();
    const pads = await screen.findAllByRole("slider", { name: /^Tone of paragraph/ });
    // Two handles: paragraphs 2 and 3. The opening has none (rewriting it from nothing is a first draft).
    expect(pads).toHaveLength(2);
    expect(screen.getAllByRole("slider", { name: /^Length of paragraph/ })).toHaveLength(2);
    pads[0].focus();
    await u.keyboard("{ArrowRight}");
    expect(prewrite).not.toHaveBeenCalled();
    await u.keyboard("{Enter}");
    await waitFor(() => expect(prewrite).toHaveBeenCalledTimes(1));
    // The stop asked for: warmer, the rest as the base; kept is the letter before paragraph 2.
    expect(asked[0].dials).toMatchObject({ warmth: 0.83, technical: 0.5 });
    expect(asked[0].kept).toBe("I am applying for the Platform role at Example Co.\n\n");
    const text = () => screen.getByTestId("cover-text").textContent!.replace(/\s+/g, " ");
    await waitFor(() => expect(text()).toMatch(/I ran, and loved running, a fleet of Go services\. I would like to bring that to Example Co\./));
    // Kept (restore): the third paragraph untouched.
    expect(kept.at(-1)).toBe("I am applying for the Platform role at Example Co.\n\nIn my last role I ran, and loved running, a fleet of Go services.\n\nI would like to bring that to Example Co.");
    const ghost = document.querySelector(".sp-ghost")!;
    expect(ghost.querySelector("ins")?.textContent).toMatch(/and/);
    await u.keyboard("{Escape}");
    await waitFor(() => expect(text()).toMatch(/In my last role I ran a fleet of Go services\./));
    expect(kept.at(-1)).toBe(LETTER);
    // The same stop again comes from the cache: no second call.
    pads[0].focus();
    await u.keyboard("{ArrowRight}");
    await waitFor(() => expect(document.querySelector(".sp-ghost")).toHaveAttribute("data-state", "preview"));
    await u.keyboard("{Enter}");
    await waitFor(() => expect(text()).toMatch(/loved running/));
    expect(prewrite).toHaveBeenCalledTimes(1);
    await act(async () => {});
  });
});
