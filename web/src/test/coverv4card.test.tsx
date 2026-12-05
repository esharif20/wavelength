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

describe("live 2026-12-04: a slow outline never leaves the stage blank", () => {
  it("says it is reading, then opens the writer without it", async () => {
    const { CoverNote, OUTLINE_WAIT_MS } = await import("../components/jobs/CoverNote");
    api.tailoring = async () => ({ cover: null });
    (api as Record<string, unknown>).coverWarm = async () => {};
    (api as Record<string, unknown>).cover = async function* () { /* nothing written */ };
    const slow = vi.fn(() => new Promise(() => {}));
    (api as Record<string, unknown>).coverOutline = slow;
    render(<CoverNote eventId="ev-slow" title="Engineer" />);
    expect(await screen.findByText("Reading this job's requirements…")).toBeInTheDocument();
    await screen.findByRole("button", { name: /^Drag to read the letter/ }, { timeout: OUTLINE_WAIT_MS + 3000 });
    expect(screen.queryByText("Reading this job's requirements…")).toBeNull();
  }, 15000);
});

describe("cover v6: the outline is part of Plan", () => {
  it("on the Letter view the first open is the writer, with no outline asked for", async () => {
    localStorage.removeItem("wl.cover.view");
    const { CoverNote } = await import("../components/jobs/CoverNote");
    api.tailoring = async () => ({ cover: null });
    (api as Record<string, unknown>).coverWarm = async () => {};
    (api as Record<string, unknown>).cover = async function* () { /* nothing written */ };
    const outline = vi.fn(async () => ({ outline: [], facts: [] }));
    (api as Record<string, unknown>).coverOutline = outline;
    render(<CoverNote eventId="ev-letter" title="Engineer" />);
    await screen.findByRole("button", { name: /^Drag to read the letter/ });
    expect(screen.queryByText("Reading this job's requirements…")).toBeNull();
    expect(outline).not.toHaveBeenCalled();
  });
});
