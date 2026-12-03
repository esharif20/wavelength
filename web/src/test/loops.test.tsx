import { render, screen } from "@testing-library/react";
import { LoopsPanel } from "../components/loops/LoopsPanel";
import { SAMPLE_LOOPS } from "../components/loops/sample";
import type { Loops } from "../components/loops/types";

let next: Loops = SAMPLE_LOOPS;
vi.mock("../components/jobs/JobRadar", () => ({ useJobs: () => ({ api: { loops: () => Promise.resolve(next) } }) }));

describe("How Wavelength is doing for you", () => {
  it("shows each loop with its n, and 'not enough data' below 5", async () => {
    next = SAMPLE_LOOPS;
    render(<LoopsPanel />);
    expect((await screen.findByText(/ahead of LinkedIn alerts/)).textContent).toContain("had 75% of 12 alert jobs first");
    expect(screen.getByText(/9 h 36 m/)).toBeTruthy();
    expect(screen.getByText(/Kept/).textContent).toContain("23% of 48 jobs shown; 15% of 20 skips were the wrong level");
    expect(screen.getByText(/Not enough data yet: 4 checked versions and sentences, needs 5/)).toBeTruthy();
    expect(screen.getByText(/2 older ones left out/)).toBeTruthy();
  });

  it("says not enough data for every loop on a new profile", async () => {
    next = { ...SAMPLE_LOOPS, first_to_know: { ...SAMPLE_LOOPS.first_to_know, counted: 1, enough: false, backlog: 0 }, right_for_you: { ...SAMPLE_LOOPS.right_for_you, shown: 0, enough: false } };
    render(<LoopsPanel />);
    expect(await screen.findByText(/1 alert job, needs 5/)).toBeTruthy();
    expect(screen.getByText(/0 jobs shown, needs 5/)).toBeTruthy();
  });

  it("has no axe violations", async () => {
    next = SAMPLE_LOOPS;
    const axe = (await import("axe-core")).default;
    const { container } = render(<LoopsPanel />);
    await screen.findByText(/ahead of LinkedIn alerts/);
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations).toEqual([]);
  });
});
