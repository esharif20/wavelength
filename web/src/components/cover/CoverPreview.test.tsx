import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CoverPreview } from "./CoverPreview";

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
  it("with no saved letter shows the frame and makes no model call", async () => {
    tailoring.mockResolvedValue({});
    render(<CoverPreview eventId="ev-none" job={job} onOpen={() => {}} />);
    const button = await screen.findByRole("button", { name: "Open the cover note" });
    await act(async () => { await Promise.resolve(); });
    expect(button).toHaveTextContent("Subject: Application for Platform Engineer");
    expect(button).toHaveTextContent("Dear Hiring Manager,");
    expect(button).not.toHaveAttribute("data-saved");
  });
});
