// Cover v3 C2+C3: the letter steers on the job's axes. PullBars name them (gaps are shown, never dials); nothing is
// asked while a bar or handle moves; a commit leans the axis's paragraph on the fast model, puts it in (kept with no
// model call), measures again and shows the change; the margin previews only the top axis; Undo and refusals.
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { CoverAxes, Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role at Example Co.\n\nIn my last role I ran a fleet of Go services.\n\nI would like to bring that to Example Co.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const axis = (para_value: number) => ({ id: 0, label: "Go services", source: "requirement", value: para_value / 3, headroom: 1 - para_value / 3,
  para: 1, para_value, evidence: [{ bullet_id: "b1", text: "Built a Go job scheduler." }] });
const READ = (pv: number): CoverAxes => ({ axes: [axis(pv)], gaps: [{ id: 3, label: "Japanese" }], dead_band: 0.05 });

function setup(refuse?: string) {
  const leans: { before: string; para: string; after: string; axis: number; pull: number }[] = [];
  const kept: string[] = [];
  let reads = 0;
  const axes = vi.fn(async () => READ(reads++ === 0 ? 0.3 : 0.5));
  const lean = vi.fn(async (_d: Dials, before: string, para: string, after: string, ax: number, pull: number) => {
    leans.push({ before, para, after, axis: ax, pull });
    return refuse ? { refused: refuse } : { text: "In my last role I ran a fleet of Go services, and built a Go job scheduler." };
  });
  // eslint-disable-next-line require-yield
  const write = async function* () { throw new Error("no write in this test"); };
  render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} axes={axes} lean={lean} keep={async (t) => { kept.push(t); }} />);
  return { leans, kept, lean, axes };
}
const text = () => screen.getByTestId("cover-text").textContent!.replace(/\s+/g, " ");

describe("Cover v3 C2+C3 axes", () => {
  it("names the job's axes and gaps; moving a bar asks nothing; Enter leans its paragraph, keeps it and shows the measured change", async () => {
    const u = userEvent.setup();
    const { leans, kept, lean } = setup();
    const panel = await screen.findByRole("region", { name: "Steer this letter" });
    // Cover v4 D2: a card per requirement (in the letter, with its CV line), gaps named and never steered.
    const card = await within(panel).findByRole("article", { name: "Go services" });
    expect(within(card).getByText("In your letter")).toBeInTheDocument();
    expect(within(card).getByText("from your CV: Built a Go job scheduler.")).toBeInTheDocument();
    const gap = within(panel).getByRole("article", { name: "Japanese" });
    expect(within(gap).getByText("Not in your CV")).toBeInTheDocument();
    expect(within(gap).queryByRole("button")).toBeNull();
    expect(lean).not.toHaveBeenCalled();
    await u.click(within(card).getByRole("button", { name: "More" }));
    await waitFor(() => expect(lean).toHaveBeenCalledTimes(1));
    expect(leans[0]).toEqual({ before: "I am applying for the Platform role at Example Co.\n\n", para: "In my last role I ran a fleet of Go services.",
      after: "\n\nI would like to bring that to Example Co.", axis: 0, pull: 0.5 });
    await waitFor(() => expect(text()).toMatch(/built a Go job scheduler\. I would like to bring that to Example Co\./));
    expect(kept.at(-1)).toBe("I am applying for the Platform role at Example Co.\n\nIn my last role I ran a fleet of Go services, and built a Go job scheduler.\n\nI would like to bring that to Example Co.");
    // Measured again: the paragraph moved +0.20 along the axis (beyond the dead band).
    await waitFor(() => expect(within(panel).getByText("+0.20")).toBeInTheDocument());
    expect(document.querySelector(".sp-ghost ins")?.textContent).toMatch(/built/);
    // Esc undoes.
    await u.keyboard("{Escape}");
    await waitFor(() => expect(text()).toMatch(/In my last role I ran a fleet of Go services\. I would like/));
    expect(kept.at(-1)).toBe(LETTER);
  });

  it("the margin previews the top axis on hover (one call) and a press puts it in from the cache", async () => {
    const u = userEvent.setup();
    const { lean } = setup();
    const toward = await screen.findByRole("button", { name: "Lean paragraph 2 toward Go services" });
    expect(screen.queryByRole("button", { name: /Lean paragraph 1 / })).toBeNull();
    await u.hover(toward);
    await waitFor(() => expect(document.querySelector(".sp-ghost")).toHaveAttribute("data-state", "preview"), { timeout: 2000 });
    expect(lean).toHaveBeenCalledTimes(1);
    await u.click(toward);
    await waitFor(() => expect(text()).toMatch(/built a Go job scheduler/));
    expect(lean).toHaveBeenCalledTimes(1);
    await act(async () => {});
  });

  it("a refused lean is a ghost with its reason and changes nothing", async () => {
    const u = userEvent.setup();
    setup("nothing here to lean away from");
    const away = await screen.findByRole("button", { name: "Lean paragraph 2 away from Go services" });
    await u.click(away);
    await waitFor(() => expect(document.querySelector(".sp-ghost")).toHaveTextContent("Not rewritten: nothing here to lean away from."));
    expect(text()).toMatch(/In my last role I ran a fleet of Go services\. I would like/);
  });

  it("QA 15:30: the axes show while the letter is still being written, not only once it is done", async () => {
    const axes = vi.fn(async () => READ(0.3));
    const words = "I am applying for the Platform role at Example Co. In my last role I ran a fleet of Go services for card payments. ".split(" ");
    const write = async function* () {
      for (const w of words) { yield { type: "token" as const, text: w + " " }; await new Promise((r) => setTimeout(r, 5)); }
      await new Promise(() => {}); // still writing
    };
    render(<SpaceshipWriter write={write} base={BASE} axes={axes} lean={async () => ({})} />);
    const panel = await screen.findByRole("region", { name: "Steer this letter" });
    expect(await within(panel).findByRole("article", { name: "Go services" }, { timeout: 4000 })).toBeInTheDocument();
    expect(axes).toHaveBeenCalled();
  });

  it("QA 15:30: a failed axes call says so, opens Style, and Retry reads them", async () => {
    const u = userEvent.setup();
    let fail = true;
    const axes = vi.fn(async () => { if (fail) throw new Error("503"); return READ(0.3); });
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} axes={axes} lean={async () => ({})} onBase={() => {}} />);
    const panel = await screen.findByRole("region", { name: "Steer this letter" });
    expect(await within(panel).findByRole("alert")).toHaveTextContent(/Couldn't read this job's themes/);
    await waitFor(() => expect(within(panel).getByRole("button", { name: "Style" })).toHaveAttribute("aria-expanded", "true"));
    expect(within(panel).getByRole("slider", { name: "Tone" })).toBeInTheDocument();
    fail = false;
    await u.click(within(panel).getByRole("button", { name: "Retry" }));
    // Cover v4: a retry waits out the 3 s floor between readings.
    expect(await within(panel).findByRole("article", { name: "Go services" }, { timeout: 6000 })).toBeInTheDocument();
    expect(within(panel).queryByRole("alert")).toBeNull();
  });
});
