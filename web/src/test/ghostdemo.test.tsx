// Cover v6: the ghost demo plays once on the first open of a written letter (Letter view), stops on any key, and is
// not played again on this device.
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };
const RECT = new DOMRect(100, 100, 40, 20);

beforeEach(() => {
  localStorage.removeItem("wl.cover.view");
  // jsdom lays nothing out: every box is a 40x20 rect, so the ghost has somewhere to go.
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue(RECT);
  Range.prototype.getBoundingClientRect = () => RECT;
  Range.prototype.getClientRects = (() => [RECT]) as never;
});
afterEach(() => vi.restoreAllMocks());

describe("cover v6 ghost demo", () => {
  it("plays once, stops on a key, and is not played again", async () => {
    const first = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} />);
    expect(await screen.findByTestId("cover-demo")).toHaveAttribute("aria-hidden", "true");
    expect(localStorage.getItem("wl.cover.demo")).toBe("seen");
    fireEvent.keyDown(window, { key: "x" });
    await waitFor(() => expect(screen.queryByTestId("cover-demo")).toBeNull());
    first.unmount();
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} />);
    await act(async () => { await new Promise((r) => setTimeout(r, 200)); });
    expect(screen.queryByTestId("cover-demo")).toBeNull();
  });
});
