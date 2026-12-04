import { render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { JobsApi, CoverKit } from "../../lib/jobsapi";
import type { JobEvent } from "../../lib/jobtypes";
import { buildPacket, coverSpokes, DEFAULT_PROMPT, docCopyUrl, heldFacts, instructionBlock, letterHtml, sameDials, toneDials } from "./handoff";
import { DEFAULT_DIALS } from "../../lib/cover";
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

  // final-5: seven controls showed at once; now the two copies, one toggle for prompt and tone, and one to paste back.
  it("opens with four controls: the two copies, prompt and tone, and paste its letter", () => {
    render(<CoverHandoff api={fakeApi()} eventId="ev1" job={job} />);
    const section = screen.getByRole("region", { name: "Own model" });
    expect(within(section).getAllByRole("button").map((b) => b.textContent).filter((t) => t !== "?")).toEqual(["Copy for Claude", "Copy for ChatGPT", "Prompt and tone", "Paste its letter"]);
    expect(within(section).queryByRole("textbox")).toBeNull();
  });

  it("checks a pasted letter and lists the unsupported sentence", async () => {
    const u = userEvent.setup();
    render(<CoverHandoff api={fakeApi()} eventId="ev1" job={job} />);
    await u.click(screen.getByRole("button", { name: "Paste its letter" }));
    await u.type(screen.getByLabelText("Paste letter"), "I built a Go service. I led a team at Google.");
    await u.click(screen.getByRole("button", { name: "Check claims" }));
    expect(await screen.findByText("1 of 2 sentences are not backed by your CV or the ad:")).toBeInTheDocument();
    expect(screen.getByText("I led a team at Google.")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("link", { name: "Open template" })).toHaveAttribute("href", docCopyUrl("1AbCdEfGhIjKlMnOpQrStUvWxYz")));
  });

  it("saves the prompt, example and template", async () => {
    const u = userEvent.setup();
    const setCoverKit = vi.fn(async (k: CoverKit) => k);
    render(<CoverHandoff api={fakeApi({ setCoverKit })} eventId="ev1" job={job} />);
    await u.click(screen.getByRole("button", { name: "Prompt and tone" }));
    await u.click(await screen.findByRole("button", { name: "Edit prompt" }));
    await u.type(screen.getByLabelText("Example letter"), "Dear team,");
    await u.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByText("Saved.");
    expect(setCoverKit).toHaveBeenCalledWith({ prompt: "Write in my voice.", example: "Dear team,", doc_template: "1AbCdEfGhIjKlMnOpQrStUvWxYz" });
  });
});

describe("cover spider (JR-52)", () => {
  it("draws the requirements then the tone spokes", () => {
    expect(coverSpokes(job).map((c) => c.id)).toEqual(["r0", "r1", "technical", "warm", "concise"]);
  });

  it("rewrites only the instruction block, and leaves the prompt alone at rest", () => {
    expect(instructionBlock("Write in my voice.", {}, job)).toBe("Write in my voice.");
    const b = instructionBlock("Write in my voice.", { r1: 0.8, r0: 0.3, concise: 0.4, warm: -0.2 }, job);
    expect(b).toBe("Write in my voice.\n\nFor this job:\n- strongly emphasise: Kubernetes\n- emphasise: Go\n- Keep it formal.\n- Keep it short: two short paragraphs.");
    expect(buildPacket({ prompt: "Write in my voice.", example: "", cv: CV, job, weights: { r1: 0.8 } })).toContain("- strongly emphasise: Kubernetes");
  });

  it("maps tone spokes to the writer's dials; requirement spokes leave them as they are", () => {
    expect(sameDials(toneDials({ r0: 1, r1: -1 }), DEFAULT_DIALS)).toBe(true);
    expect(toneDials({ technical: 0.6, warm: -1, concise: 0.5 })).toEqual({ warmth: 0, technical: 0.8, length: 0.25 });
  });

  it("a keyboard step on a spoke updates the block live and reports the release, with no request", async () => {
    const u = userEvent.setup();
    const api = fakeApi();
    const check = vi.spyOn(api, "checkCover"), save = vi.spyOn(api, "setCoverKit"), cv = vi.spyOn(api, "cvSource");
    const released: unknown[] = [];
    render(<CoverHandoff api={api} eventId="ev1" job={job} onRelease={(w) => released.push(w)} />);
    await u.click(screen.getByRole("button", { name: "Prompt and tone" }));
    await screen.findByRole("button", { name: "Edit prompt" });
    await u.click(screen.getByRole("button", { name: "Tone spider" }));
    screen.getByRole("slider", { name: "Kubernetes" }).focus();
    await u.keyboard("{End}");
    expect(screen.getByTestId("instruction-block")).toHaveTextContent("strongly emphasise: Kubernetes");
    expect(released).toEqual([{ r1: 1 }]);
    expect(check).not.toHaveBeenCalled(); expect(save).not.toHaveBeenCalled(); expect(cv).not.toHaveBeenCalled();
  });
});
