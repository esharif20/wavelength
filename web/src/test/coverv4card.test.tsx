// Cover v4 D1: the Jobs-page Cover card previews the outline a job with no letter would be written from.
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const api = {
  tailoring: async () => ({ cover: null }),
  coverOutline: vi.fn(async () => ({ outline: [{ requirement: "Go services", bullets: [{ bullet_id: "b1", text: "Built a Go job scheduler." }], fact: -1 }], facts: [] })),
};
vi.mock("../components/jobs/JobRadar", () => ({ useJobs: () => ({ api, sample: false }) }));

describe("cover v4 D1: the Cover card", () => {
  it("on hover, a job with no letter shows each paragraph's requirement and CV line, read once per page", async () => {
    const { CoverCard } = await import("../components/jobs/CoverCard");
    const job = { title: "Engineer", company: { name: "Fernhill" } } as never;
    const { unmount } = render(<CoverCard eventId="ev-card" job={job} onOpen={() => {}} />);
    await screen.findByText(/Not written yet/);
    expect(api.coverOutline).not.toHaveBeenCalled(); // a look sends nothing
    fireEvent.pointerEnter(screen.getByRole("button", { name: "Open the cover note" }));
    const plan = await screen.findByLabelText("Outline");
    expect(within(plan).getByText("Go services")).toBeInTheDocument();
    expect(plan.textContent).toContain("Built a Go job scheduler.");
    unmount();
    render(<CoverCard eventId="ev-card" job={job} onOpen={() => {}} />);
    await screen.findByLabelText("Outline");
    expect(api.coverOutline).toHaveBeenCalledTimes(1);
  });
});
