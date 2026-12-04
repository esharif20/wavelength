import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CoverPreview, fitType, frameTail, frameText } from "./CoverPreview";

const tailoring = vi.fn();
vi.mock("../jobs/JobRadar", () => ({ useJobs: () => ({ api: { tailoring } }) }));
const job = { title: "Platform Engineer", url: "", source: "x", published_at: "", company: { id: "c", name: "Fictional Co" } };

describe("CoverPreview", () => {
  it("plays a saved letter's opening word by word, and opens the writer on click", async () => {
    tailoring.mockResolvedValue({ cover: { text: "I am applying for the Platform Engineer role at Fictional Co because I build Go services." } });
    const onOpen = vi.fn();
    render(<CoverPreview eventId="ev-saved" job={job} onOpen={onOpen} />);
    const button = await screen.findByRole("button", { name: "Open the cover note" });
    await vi.waitFor(() => expect(button).toHaveAttribute("data-saved"));
    await vi.waitFor(() => expect(button.textContent).toMatch(/I am/), { timeout: 3000 });
    expect(button.textContent).not.toMatch(/Go services/); // still playing
    await vi.waitFor(() => expect(button.textContent).toMatch(/Go services\.$/), { timeout: 5000 });
    await userEvent.setup().click(button);
    expect(onOpen).toHaveBeenCalledOnce();
  });
  // final-5 R2: with no saved letter the frame types itself word by word (writing on the first screen), from what the
  // page already has: one read of the saved tailoring, no model call.
  it("with no saved letter types the frame word by word and makes no model call", async () => {
    tailoring.mockClear();
    tailoring.mockResolvedValue({});
    render(<CoverPreview eventId="ev-none" job={job} onOpen={() => {}} />);
    const button = await screen.findByRole("button", { name: "Open the cover note" });
    await act(async () => { await Promise.resolve(); });
    await vi.waitFor(() => expect(button.textContent).toMatch(/\d{4}/), { timeout: 3000 }); // the date, first
    expect(button.textContent).not.toMatch(/Dear Hiring Manager/); // still typing
    await vi.waitFor(() => expect(button).toHaveTextContent("Dear Hiring Manager,"), { timeout: 8000 });
    expect(button).toHaveTextContent("Subject: Application for Platform Engineer");
    expect(button).not.toHaveAttribute("data-saved");
    expect(tailoring).toHaveBeenCalledTimes(1);
  }, 12000);
  // final-6 F2: the stage's small copy at 1024 was cut before the subject; it types from the subject on.
  it("frameTail: the subject and greeting only, no blank lines", () => {
    const t = frameTail(frameText(job as never, new Date(2026, 11, 4)));
    expect(t.split("\n")[0]).toMatch(/^Subject:/);
    expect(t.split("\n").at(-1)).toMatch(/^Dear /);
    expect(t).not.toMatch(/\n\n/);
  });

  // final-6 F2: type fitted to the box by counting (no layout): bigger in a tall box, never past 18 or under 14 px.
  it("fitType: the largest size at which the text fits, between 14 and 18 px", () => {
    const frame = "4 December 2026\n\nHiring Manager\nFerrous Labs\n\nSubject: Application for ML Platform Engineer\n\nDear Hiring Manager,";
    expect(fitType(frame, 340, 900)).toBe(18);
    expect(fitType(frame, 340, 120)).toBe(14);
    const mid = fitType(frame, 340, 250);
    expect(mid).toBeGreaterThan(14);
    expect(mid).toBeLessThan(18);
    // What it returns fits: lines at that size times 1.6 em stay in the box.
    const per = Math.floor(340 / (0.6 * mid));
    const lines = frame.split("\n").reduce((n, l) => n + Math.max(1, Math.ceil(l.length / per)), 0);
    expect(lines * 1.6 * mid).toBeLessThanOrEqual(250);
  });

  it("frameText: date, recipient, subject and greeting, no blank header lines", () => {
    const t = frameText(job as never, new Date(2026, 11, 4));
    expect(t.split("\n")[0]).toBe("4 December 2026");
    expect(t).toMatch(/Hiring Manager\nFictional Co\n\nSubject: Application for Platform Engineer\n\nDear Hiring Manager,$/);
  });
});
