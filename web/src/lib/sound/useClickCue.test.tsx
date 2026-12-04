import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { heard, setSoundOn } from "./engine";
import { useClickCue } from "./useClickCue";
import search from "../../components/jobs/SearchView.tsx?raw";
import queue from "../../components/jobs/QueueView.tsx?raw";
import profile from "../../components/jobs/ProfileView.tsx?raw";

function Root() {
  const cue = useClickCue();
  return (
    <div {...cue}>
      <button>Open</button><button disabled>Confirm</button><button className="btn primary">Add</button>
      <button aria-label="Remove interest robotics">×</button><select aria-label="Window"><option>7</option><option>30</option></select>
      <p>plain text</p>
    </div>
  );
}

// Search, Queue and Profile: every control plays a cue (moving, accepting, undoing), none on load, none when off, none when disabled.
describe("useClickCue", () => {
  beforeEach(() => { heard.length = 0; });
  afterEach(() => setSoundOn(false));
  const wait = () => new Promise((r) => setTimeout(r, 70));

  it("plays a cue per control kind and nothing on mount", async () => {
    setSoundOn(true);
    render(<Root />);
    expect(heard).toEqual([]);
    fireEvent.click(screen.getByText("Open")); expect(heard).toEqual(["sector"]); await wait();
    fireEvent.click(screen.getByText("Add")); expect(heard.at(-1)).toBe("ladderReady"); await wait();
    fireEvent.click(screen.getByLabelText("Remove interest robotics")); expect(heard.at(-1)).toBe("remove"); await wait();
    fireEvent.change(screen.getByLabelText("Window"), { target: { value: "30" } }); expect(heard.length).toBe(4);
  });
  it("is silent for disabled controls, plain text, a toggle that is off, and clicks within 60 ms", async () => {
    setSoundOn(true);
    render(<Root />);
    fireEvent.click(screen.getByText("Confirm")); fireEvent.click(screen.getByText("plain text"));
    expect(heard).toEqual([]);
    fireEvent.click(screen.getByText("Open")); fireEvent.click(screen.getByText("Add"));
    expect(heard.length).toBe(1);
    await wait(); setSoundOn(false); heard.length = 0;
    fireEvent.click(screen.getByText("Open"));
    expect(heard).toEqual([]);
  });
  it("is attached to the Search, Queue and Profile views", () => {
    for (const [f, s] of Object.entries({ SearchView: search, QueueView: queue, ProfileView: profile })) {
      expect(s, f).toMatch(/useClickCue\(\)/);
      expect(s, f).toMatch(/\{\.\.\.cue\}/);
    }
  });
});
