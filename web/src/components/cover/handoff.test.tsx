import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { JobsApi, CoverKit } from "../../lib/jobsapi";
import type { JobEvent } from "../../lib/jobtypes";
import { buildPacket, DEFAULT_PROMPT, docCopyUrl, heldFacts, letterHtml } from "./handoff";
import { CoverHandoff } from "./CoverHandoff";

// Fictional job and CV only.
const job: JobEvent = {
  title: "Graduate Software Engineer", url: "https://jobs.example/1", source: "capture", published_at: "2026-12-01T00:00:00Z",
  company: { id: "fictional-co", name: "Fictional Co" }, location: { raw: "London" }, requirements: ["Go", "Kubernetes"],
  responsibilities: ["Run services"], skills: ["Go"], ats: { type: "greenhouse", slug: "fictionalco", job_id: "42" }, sponsor: true,
};
const CV = "\\begin{document}\\resumeItem{Built a Go service}\\end{document}";

describe("cover hand-off packet (JR-52)", () => {
  it("holds prompt, example, CV, job and what we hold, each fenced", () => {
    const p = buildPacket({ prompt: "Write in my voice.", example: "Dear team, I built a ledger.", cv: CV, job, held: heldFacts(job) });
    expect(p).toContain("## Instructions\nWrite in my voice.");
    expect(p).toContain("<example>\nDear team, I built a ledger.\n</example>");
    expect(p).toContain(`<cv>\n${CV}\n</cv>`);
    expect(p).toContain("Company: Fictional Co");
    expect(p).toContain("Requirements:\n- Go\n- Kubernetes");
    expect(p).toContain("- Hires through greenhouse (board fictionalco)");
    expect(p).toContain("- Listed as a visa sponsor");
  });

  it("falls back to the default prompt and leaves out an empty example", () => {
    const p = buildPacket({ prompt: " ", example: "", cv: CV, job });
    expect(p).toContain(DEFAULT_PROMPT);
    expect(p).not.toContain("<example>");
  });

  it("keeps paragraphs for Docs and escapes HTML", () => {
    expect(letterHtml("Dear <team>,\n\nFirst line\nsecond line\n\n\nThanks")).toBe("<p>Dear &lt;team&gt;,</p><p>First line<br>second line</p><p>Thanks</p>");
    expect(docCopyUrl("1AbCdEfGhIjKlMnOpQrStUvWxYz")).toBe("https://docs.google.com/document/d/1AbCdEfGhIjKlMnOpQrStUvWxYz/copy");
  });
});

function fakeApi(over: Partial<JobsApi> = {}) {
  let kit: CoverKit = { prompt: "Write in my voice.", example: "", doc_template: "1AbCdEfGhIjKlMnOpQrStUvWxYz" };
  return {
    coverKit: async () => kit,
    setCoverKit: async (k: CoverKit) => (kit = k),
    cvSource: async () => CV,
    checkCover: async (_id: string, text: string) => ({ checks: text.split(/(?<=\.)\s+/).map((t) => ({ text: t, supported: !t.includes("Google"), unsupported: t.includes("Google") ? ["Google"] : [] })) }),
    ...over,
  } as unknown as JobsApi;
}

describe("CoverHandoff (JR-52)", () => {
  it("copies a large packet and opens the model in a new tab", async () => {
    const u = userEvent.setup();
    const big = CV + "x".repeat(60_000); // a long CV source still goes in whole
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    render(<CoverHandoff api={fakeApi({ cvSource: async () => big })} eventId="ev1" job={job} />);
    await u.click(screen.getByRole("button", { name: "Copy for Claude" }));
    await screen.findByText(/Copied. Paste it into Claude/);
    expect(open).toHaveBeenCalledWith("https://claude.ai/new", "_blank", "noopener");
    const got = await navigator.clipboard.readText();
    expect(got.length).toBeGreaterThan(60_000);
    expect(got).toContain("Write in my voice.");
    open.mockRestore();
  });

  it("checks a pasted letter and lists the unsupported sentence", async () => {
    const u = userEvent.setup();
    render(<CoverHandoff api={fakeApi()} eventId="ev1" job={job} />);
    await u.type(screen.getByLabelText("Paste the finished letter"), "I built a Go service. I led a team at Google.");
    await u.click(screen.getByRole("button", { name: "Check claims" }));
    expect(await screen.findByText("1 of 2 sentences are not backed by your CV or the ad:")).toBeInTheDocument();
    expect(screen.getByText("I led a team at Google.")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("link", { name: "Open a copy of my template" })).toHaveAttribute("href", docCopyUrl("1AbCdEfGhIjKlMnOpQrStUvWxYz")));
  });

  it("saves the prompt, example and template", async () => {
    const u = userEvent.setup();
    const setCoverKit = vi.fn(async (k: CoverKit) => k);
    render(<CoverHandoff api={fakeApi({ setCoverKit })} eventId="ev1" job={job} />);
    await u.click(await screen.findByRole("button", { name: "Edit prompt" }));
    await u.type(screen.getByLabelText("Example letter (style only)"), "Dear team,");
    await u.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByText("Saved.");
    expect(setCoverKit).toHaveBeenCalledWith({ prompt: "Write in my voice.", example: "Dear team,", doc_template: "1AbCdEfGhIjKlMnOpQrStUvWxYz" });
  });
});
