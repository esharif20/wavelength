import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { Weights } from "../../lib/types";

// The real radar needs SVG geometry jsdom lacks; this one sends a move, then releases the way a pointer does (no weights).
vi.mock("../Radar", async (orig) => ({
  ...(await orig<typeof import("../Radar")>()),
  Radar: ({ onChange, onDragEnd }: { onChange(w: Weights): void; onDragEnd?(w?: Weights): void }) => (
    <>
      <button type="button" onClick={() => onChange({ systems: 0.3 })}>move</button>
      <button type="button" onClick={() => onDragEnd?.()}>release</button>
    </>
  ),
}));

const { IdleStage } = await import("./IdleStage");

describe("IdleStage release", () => {
  // The stage draws the radar only once it has measured a box; jsdom measures 0.
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(900);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(700);
  });
  afterEach(() => vi.restoreAllMocks());

  it("saves the last weights a move sent, even when the page has not applied that move yet", () => {
    const onCommit = vi.fn();
    // The page applies moves once per frame: here it never does, so the weights prop stays where the drag began.
    render(<IdleStage weights={{ systems: 0.1 }} hovered={null} onChange={() => {}} onCommit={onCommit} />);
    fireEvent.click(screen.getByText("move"));
    fireEvent.click(screen.getByText("release"));
    expect(onCommit).toHaveBeenCalledWith({ systems: 0.3 });
  });
});
