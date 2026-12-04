// bits/PullBar: a signed meter. Keys move the thumb without a commit; Enter commits once; a delta inside the dead band
// reads "no change" (a paraphrase never looks like a steer); a gap is shown, never a slider; stops limit the sides.
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { PullBar } from "../components/bits/PullBar";

describe("PullBar", () => {
  it("moves on keys without committing, commits once on Enter, and reads small deltas as no change", async () => {
    const u = userEvent.setup();
    const commit = vi.fn(), move = vi.fn();
    const { rerender } = render(<PullBar label="Go services" requested={0} measured={0.3} delta={0.02} deadBand={0.05} onCommit={commit} onMove={move} />);
    expect(screen.getByText("no change")).toBeInTheDocument();
    screen.getByRole("slider", { name: "Go services" }).focus();
    await u.keyboard("{ArrowRight}{ArrowRight}");
    expect(move).toHaveBeenCalledTimes(2);
    expect(commit).not.toHaveBeenCalled();
    await u.keyboard("{Enter}");
    expect(commit).toHaveBeenCalledExactlyOnceWith(1);
    rerender(<PullBar label="Go services" requested={1} measured={0.5} delta={0.2} deadBand={0.05} onCommit={commit} />);
    expect(screen.getByText("+0.20")).toBeInTheDocument();
  });

  it("offers no away side when its stops start at zero", async () => {
    const u = userEvent.setup();
    const commit = vi.fn();
    render(<PullBar label="Feature stores" requested={0} stops={[0, 0.5, 1]} onCommit={commit} />);
    screen.getByRole("slider").focus();
    await u.keyboard("{ArrowLeft}{Enter}");
    expect(commit).not.toHaveBeenCalled();
  });

  it("a gap is a pill, not a slider", () => {
    render(<PullBar gap label="Japanese" requested={0} hint="No CV evidence: not steered" />);
    expect(screen.queryByRole("slider")).toBeNull();
    expect(screen.getByText("gap")).toHaveClass("pill", "warn");
  });
  // 60 FPS at 6x CPU (Cover axis drag, p95 33.3 ms): a drag reads the track's box once, moves the thumb by a custom
  // property its translate reads (no left, so no layout), and marks the page so looping hints beside it pause.
  it("drags on one box read, by --at not left, and marks the page while dragging", () => {
    const commit = vi.fn(), move = vi.fn();
    render(<PullBar label="Go or Python" requested={0} onCommit={commit} onMove={move} />);
    const track = screen.getByRole("slider", { name: "Go or Python" });
    const thumb = track.querySelector<HTMLElement>(".pullbar-thumb")!;
    const box = vi.spyOn(track, "getBoundingClientRect").mockReturnValue({ left: 100, width: 200, top: 0, height: 28, right: 300, bottom: 28, x: 100, y: 0, toJSON: () => ({}) } as DOMRect);
    // jsdom has no PointerEvent, so clientX is set on the fired event by hand.
    const at = (type: "pointerDown" | "pointerMove" | "pointerUp", x: number) => {
      const e = type === "pointerDown" ? fireEvent.pointerDown : type === "pointerMove" ? fireEvent.pointerMove : fireEvent.pointerUp;
      e(track, { clientX: x, pointerId: 1 });
    };
    at("pointerDown", 200);
    expect(document.documentElement).toHaveAttribute("data-dragging");
    for (let x = 200; x <= 300; x += 10) at("pointerMove", x);
    expect(box).toHaveBeenCalledTimes(1);
    expect(thumb.style.left).toBe("");
    expect(thumb.style.getPropertyValue("--at")).toBe("1");
    expect(move).toHaveBeenCalled();
    at("pointerUp", 300);
    expect(document.documentElement).not.toHaveAttribute("data-dragging");
    expect(commit).toHaveBeenCalledExactlyOnceWith(1);
  });
});
