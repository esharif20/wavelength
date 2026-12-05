// Cover v6: the endings for the sentence at the knob are asked for once the knob rests on a finished letter; the knob
// wears a dot while they are ready, and V opens the scrubber from the cache (no second call).
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };

describe("cover v6 endings prefetch", () => {
  it("asks once on rest, shows the ready dot, and V uses the cache", async () => {
    const u = userEvent.setup();
    const variants = vi.fn(async () => ({ variants: [{ text: "Warm wishes." }] }));
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} variants={variants as never} />);
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent).toMatch(/Best wishes/));
    const knob = container.querySelector<HTMLButtonElement>(".sp-main")!;
    await waitFor(() => expect(variants).toHaveBeenCalledTimes(1), { timeout: 4000 });
    await waitFor(() => expect(knob).toHaveAttribute("data-endings"));
    knob.focus();
    await u.keyboard("v");
    await new Promise((r) => setTimeout(r, 50));
    expect(variants).toHaveBeenCalledTimes(1);
    await act(async () => {});
  });
});
