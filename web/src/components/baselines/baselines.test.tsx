import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { BaselinesPanel } from "./BaselinesPanel";
import { coverage, duration } from "./format";
import { SAMPLE_BASELINES } from "./sample";
import type { BaselinesApi } from "./types";

const api = (over: Partial<BaselinesApi> = {}): BaselinesApi => ({
  baselines: vi.fn().mockResolvedValue(SAMPLE_BASELINES),
  follow: vi.fn().mockResolvedValue(undefined),
  ...over,
});

describe("format", () => {
  it("writes durations", () => {
    expect(duration(34680)).toBe("9 h 38 m");
    expect(duration(30)).toBe("under 1 m");
    expect(duration(7200)).toBe("2 h");
    expect(duration(3 * 86400 + 4 * 3600)).toBe("3 d 4 h");
    expect(coverage(9, 12)).toBe(75);
    expect(coverage(0, 0)).toBeNull();
  });
});

describe("BaselinesPanel", () => {
  it("shows ahead and missed sightings in words", async () => {
    render(<BaselinesPanel api={api()} />);
    expect((await screen.findAllByText(/9 h 38 m ahead/)).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/missed/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/75% already in Wavelength/)).toHaveLength(2);
  });

  it("follows a missed company, and disables the one with no id", async () => {
    const a = api();
    render(<BaselinesPanel api={a} />);
    fireEvent.click(await screen.findByRole("button", { name: "Follow this company: Nova Labs" }));
    await waitFor(() => expect(a.follow).toHaveBeenCalledWith("nova-labs"));
    expect(await screen.findByText("Following")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Follow this company: Brightwave" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("says so when the call fails, and when there is nothing yet", async () => {
    const { unmount } = render(<BaselinesPanel api={api({ baselines: vi.fn().mockRejectedValue(new Error("boom")) })} />);
    expect((await screen.findByRole("alert")).textContent).toContain("boom");
    unmount();
    const empty = { ...SAMPLE_BASELINES, recent: [], missed_companies: [], linkedin: { ...SAMPLE_BASELINES.linkedin, seen: 0, had_first: 0, missed: 0 }, capture: { ...SAMPLE_BASELINES.capture, seen: 0, had_first: 0, missed: 0 } };
    render(<BaselinesPanel api={api({ baselines: vi.fn().mockResolvedValue(empty) })} />);
    expect(await screen.findByText(/Nothing to compare yet/)).toBeTruthy();
  });

  it("refetches when the window changes", async () => {
    const a = api();
    render(<BaselinesPanel api={a} />);
    await screen.findAllByText(/9 h 38 m ahead/);
    await userEvent.setup().click(screen.getByRole("radio", { name: "7 days" }));
    await waitFor(() => expect(a.baselines).toHaveBeenLastCalledWith(7));
  });

  it("has no axe violations", async () => {
    const { container } = render(<BaselinesPanel api={api()} />);
    await screen.findAllByText(/9 h 38 m ahead/);
    const axe = (await import("axe-core")).default;
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations.map((v) => `${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
  });
});
