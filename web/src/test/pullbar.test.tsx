// bits/PullBar: a signed meter. Keys move the thumb without a commit; Enter commits once; a delta inside the dead band
// reads "no change" (a paraphrase never looks like a steer); a gap is shown, never a slider; stops limit the sides.
import { render, screen } from "@testing-library/react";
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
});
