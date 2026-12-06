// Spaceship parity cost fix (spaceship-parity §5 step 0): endings are asked for only on demand (the Endings chip; V is
// no longer a key, cover feel 3), never because the knob rested.
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };

describe("endings on demand", () => {
  it("asks nothing on rest or on V; the Endings chip asks once", async () => {
    const u = userEvent.setup();
    const variants = vi.fn(async () => ({ variants: [{ text: "Warm wishes." }] }));
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} variants={variants as never} />);
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent).toMatch(/Best wishes/));
    const knob = container.querySelector<HTMLButtonElement>(".sp-main")!;
    knob.focus();
    for (let i = 0; i < 4; i++) { fireEvent.keyDown(knob, { key: "ArrowLeft" }); await new Promise((r) => setTimeout(r, 150)); }
    await new Promise((r) => setTimeout(r, 1500));
    expect(variants).not.toHaveBeenCalled();
    await u.keyboard("v");
    await new Promise((r) => setTimeout(r, 300));
    expect(variants).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Other endings for this sentence", hidden: true }));
    await waitFor(() => expect(variants).toHaveBeenCalledTimes(1));
    await act(async () => {});
  });
});
