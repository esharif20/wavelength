// QA fixes (.tsf/briefs/qa-fixes.md): the cover tools a first-time reader could not find, in plain words.
import { render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { CoverAxes } from "../components/cover/CoverAxes";
import type { CoverAxes as Axes, Dials } from "../lib/cover";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const LETTER = "Opening line here.\n\nI built Go services. I ran billing at Google.\n\nClosing line.";
const saved = async function* () { /* a saved letter: nothing written */ };

/** The knob into "I ran billing at Google." (the toolbar acts on the sentence at the knob). */
async function knobInSecond() {
  const u = (await import("@testing-library/user-event")).default.setup();
  const knob = await screen.findByRole("button", { name: /^Drag to read the letter/ });
  knob.focus();
  await u.keyboard("{End}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
  return u;
}

beforeEach(() => { localStorage.clear(); localStorage.setItem("wl.cover.view", "plan"); }); // these test the Plan view (cover v6)

describe("QA fixes 1, cover feel 3: the sentence tools are in the toolbar", () => {
  it("Lock, Swap evidence and Versions act on the sentence at the knob; none has a key", async () => {
    const alts = vi.fn(async () => ({ alts: ["I ran billing at Google. I built Go services."] }));
    const aim = vi.fn(async () => ({ text: "I moved billing to queues." }));
    const axes = vi.fn(async (): Promise<Axes> => ({ axes: [{ id: 0, label: "Billing", source: "requirement", value: 0.2, headroom: 0.8, para: 1, para_value: 0.3,
      evidence: [{ bullet_id: "b7", text: "Moved billing to queues." }] }], gaps: [], dead_band: 0.05 }));
    render(<SpaceshipWriter write={saved} base={BASE} initial={LETTER} alts={alts} aim={aim} axes={axes} keep={async () => {}} filename="tools-test" />);
    const u = await knobInSecond();
    const tools = await screen.findByRole("toolbar", { name: "Sentence tools" });
    // L is no longer a key: the sentence stays unlocked.
    await u.keyboard("l");
    expect(within(tools).getByRole("button", { name: "Lock" })).toHaveAttribute("aria-pressed", "false");
    expect(within(tools).getByRole("button", { name: "Swap evidence" })).toBeEnabled();
    expect(within(tools).getByRole("button", { name: "Versions" })).toBeEnabled();
    await u.click(within(tools).getByRole("button", { name: "Lock" }));
    expect(within(tools).getByRole("button", { name: "Unlock" })).toHaveAttribute("aria-pressed", "true");
    expect(JSON.parse(localStorage.getItem("wl.cover.locks.tools-test") ?? "[]")).toEqual(["I ran billing at Google."]);
    // A locked sentence cannot be swapped; unlocked again it can.
    expect(within(tools).getByRole("button", { name: "Swap evidence" })).toBeDisabled();
    await u.click(within(tools).getByRole("button", { name: "Unlock" }));
    await u.click(within(tools).getByRole("button", { name: "Swap evidence" }));
    const list = await screen.findByRole("list", { name: "Evidence to use instead" });
    await waitFor(() => expect(within(list).getByRole("button", { name: /Moved billing to queues/ })).toHaveFocus());
    await u.click(within(tools).getByRole("button", { name: "Versions" }));
    expect(await screen.findByText("Version 1 of 1")).toBeInTheDocument();
    expect(alts).toHaveBeenCalledTimes(1);
  });

  it("names the tools once on a first visit; dismissed, the tip stays gone", async () => {
    const { unmount } = render(<SpaceshipWriter write={saved} base={BASE} initial={LETTER} filename="hint-test" />);
    const tip = await screen.findByRole("note");
    expect(tip).toHaveTextContent("Lock, Swap evidence and Versions in the toolbar act on the sentence at the knob, or the one you select.");
    const u = (await import("@testing-library/user-event")).default.setup();
    await u.click(within(tip).getByRole("button", { name: "Dismiss the tip" }));
    expect(screen.queryByRole("note")).toBeNull();
    unmount();
    render(<SpaceshipWriter write={saved} base={BASE} initial={LETTER} filename="hint-test" />);
    await screen.findByRole("button", { name: /^Drag to read the letter/ });
    expect(screen.queryByRole("note")).toBeNull();
  });

});

describe("QA fixes 4: plain meanings", () => {
  it("a flagged claim is named under the letter, and the link picks it", async () => {
    const checks = [{ supported: true, unsupported: [] }, { supported: true, unsupported: [] }, { supported: false, unsupported: ["Google"] }, { supported: true, unsupported: [] }];
    render(<SpaceshipWriter write={saved} base={BASE} initial={LETTER} initialChecks={checks} filename="flag-test" />);
    const link = await screen.findByRole("button", { name: "1 claim to check" });
    expect(link).toHaveAttribute("title", expect.stringContaining("Google"));
    const u = (await import("@testing-library/user-event")).default.setup();
    await u.click(link);
    const pick = await screen.findByRole("region", { name: "Selected sentence" });
    expect(within(pick).getByText("I ran billing at Google.")).toBeInTheDocument();
  });

  it("requirement cards read In your letter, In your CV not used yet, Not in your CV", () => {
    const data: Axes = { dead_band: 0.05, gaps: [{ id: 9, label: "Japanese" }], axes: [
      { id: 0, label: "Go", source: "requirement", value: 0.4, headroom: 0.6, para: 1, para_value: 0.4, evidence: [{ bullet_id: "b1", text: "Built Go services." }] },
      { id: 1, label: "Queues", source: "requirement", value: 0, headroom: 1, para: 1, para_value: 0, evidence: [{ bullet_id: "b2", text: "Ran queues." }] }] };
    render(<CoverAxes data={data} requested={{}} deltas={{}} busy={null} base={BASE} onLean={() => {}} onHover={() => {}} />);
    expect(within(screen.getByRole("article", { name: "Go" })).getByText("In your letter")).toBeInTheDocument();
    expect(within(screen.getByRole("article", { name: "Queues" })).getByText("In your CV, not used yet")).toBeInTheDocument();
    expect(within(screen.getByRole("article", { name: "Japanese" })).getByText("Not in your CV")).toBeInTheDocument();
  });
});

describe("QA fixes 2: the outline says what it is for", () => {
  it("has a one-line intro, No fact, a drag handle and labelled icon buttons", async () => {
    const { OutlinePanel } = await import("../components/cover/OutlinePanel");
    render(<OutlinePanel outline={{ facts: ["A fact."], outline: [
      { requirement: "Go", bullets: [{ bullet_id: "b1", text: "Built Go." }], fact: -1 },
      { requirement: "Queues", bullets: [{ bullet_id: "b2", text: "Ran queues." }], fact: -1 }] }} onWrite={() => {}} />);
    expect(screen.getByText(/^Your letter's plan: each paragraph answers one requirement with one CV line/)).toBeInTheDocument();
    const first = screen.getByRole("article", { name: "Paragraph 2: Go" });
    expect(within(first).getByRole("combobox", { name: "Company fact" })).toHaveDisplayValue("No fact");
    expect(within(first).getByTitle("Drag to reorder")).toHaveAttribute("draggable", "true");
    expect(within(first).getByRole("button", { name: "Move paragraph 2 down" })).toHaveAttribute("title", "Move down");
    expect(within(first).getByRole("button", { name: "Remove paragraph 2" })).toHaveAttribute("title", "Remove this paragraph");
    expect(screen.queryByRole("button", { name: "Up" })).toBeNull();
  });
});
