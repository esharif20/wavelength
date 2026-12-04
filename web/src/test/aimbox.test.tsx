import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AimBox } from "../components/jobs/AimBox";
import type { AimProposal } from "../lib/jobtypes";

const proposal: AimProposal = {
  chips: [
    { label: "AI engineering", text: "AI engineering", tier: "open", weight: 0.25, preview: { count: 41, titles: ["AI Engineer", "ML Engineer", "Applied AI"] } },
    { label: "FDE", text: "forward deployed engineer", tier: "maybe", weight: 0.15, preview: { count: 9, titles: ["Forward Deployed Engineer"] } },
    { label: "low-level", text: "low-level", tier: "open", weight: 0.25, preview: { count: 1, titles: ["Kernel Engineer"] },
      expansion: { label: "low-level", text: "systems programming, embedded, compilers", preview: { count: 14, titles: ["Embedded Engineer"] } } },
    { label: "robotics", text: "robotics", tier: "open", weight: 0.25, preview: { count: 3, titles: [] }, blocked: "Remove one to add this" },
    { label: "compilers", text: "compilers", tier: "open", weight: 0.25, preview: { count: 5, titles: [] }, exists: true },
  ],
  role_types: [{ type: "graduate", on: false }, { type: "junior", on: true }],
  notes: ["senior: there is no role type for it"],
};

function setup() {
  const propose = vi.fn(async () => proposal);
  const onAdd = vi.fn(async () => {});
  const onAllow = vi.fn(async () => {});
  render(<AimBox propose={propose} onAdd={onAdd} onAllowRole={onAllow} allowed={["junior"]} />);
  return { propose, onAdd, onAllow, u: userEvent.setup() };
}

describe("AimBox: a sentence proposes, nothing saves until confirmed", () => {
  it("proposes chips with tier, preview and role types, and saves nothing on its own", async () => {
    const { propose, onAdd, onAllow, u } = setup();
    await u.type(screen.getByRole("textbox", { name: "Open to" }), "AI engineering, maybe FDE, grad roles");
    await u.click(screen.getByRole("button", { name: "Propose" }));
    // The request starts after the click's paint (the click itself only marks the box busy).
    await waitFor(() => expect(propose).toHaveBeenCalledWith("AI engineering, maybe FDE, grad roles"));
    const list = await screen.findByRole("list", { name: "Proposed interests" });
    const ai = within(list).getByRole("listitem", { name: "AI engineering" });
    expect(within(ai).getByRole("button", { name: "Open to" })).toHaveAttribute("aria-pressed", "true");
    expect(ai).toHaveTextContent("41 jobs over your bar: AI Engineer · ML Engineer · Applied AI");
    expect(within(list).getByRole("listitem", { name: "FDE" })).toHaveTextContent("reads as forward deployed engineer");
    expect(screen.getByText("senior: there is no role type for it")).toBeInTheDocument();
    expect(onAdd).not.toHaveBeenCalled();
    expect(onAllow).not.toHaveBeenCalled();
  });

  // The click only marks the box busy: focus stays on Propose (disabling it moved focus to the page, a restyle in the
  // click's frame), and a second click while busy sends nothing.
  it("keeps focus on Propose while busy and sends one request", async () => {
    let answer!: (p: AimProposal) => void;
    const propose = vi.fn(() => new Promise<AimProposal>((r) => { answer = r; }));
    render(<AimBox propose={propose} onAdd={vi.fn()} onAllowRole={vi.fn()} allowed={[]} />);
    const u = userEvent.setup();
    await u.type(screen.getByRole("textbox", { name: "Open to" }), "AI engineering");
    const btn = screen.getByRole("button", { name: "Propose" });
    await u.click(btn);
    expect(btn).toHaveFocus();
    expect(btn).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("textbox", { name: "Open to" })).toHaveAttribute("readonly");
    await u.click(btn);
    await waitFor(() => expect(propose).toHaveBeenCalledTimes(1));
    answer(proposal);
    await waitFor(() => expect(btn).not.toHaveAttribute("aria-disabled"));
    expect(propose).toHaveBeenCalledTimes(1);
  });

  it("adds a chip at the tier the owner picked, the widened text when chosen, and role types one by one", async () => {
    const { onAdd, onAllow, u } = setup();
    await u.type(screen.getByRole("textbox", { name: "Open to" }), "x");
    await u.click(screen.getByRole("button", { name: "Propose" }));
    const list = await screen.findByRole("list", { name: "Proposed interests" });
    const ai = within(list).getByRole("listitem", { name: "AI engineering" });
    await u.click(within(ai).getByRole("button", { name: "Primary" }));
    await u.click(within(ai).getByRole("button", { name: "Add AI engineering" }));
    expect(onAdd).toHaveBeenCalledWith("AI engineering", "AI engineering", 0.35);
    expect(await within(ai).findByText("Added")).toBeInTheDocument();
    const low = within(list).getByRole("listitem", { name: "low-level" });
    expect(low).toHaveTextContent("Few jobs");
    await u.click(within(low).getByRole("button", { name: /Widen/ }));
    expect(low).toHaveTextContent("14 jobs over your bar");
    await u.click(within(low).getByRole("button", { name: "Add low-level" }));
    expect(onAdd).toHaveBeenLastCalledWith("low-level", "systems programming, embedded, compilers", 0.25);
    const rob = within(list).getByRole("listitem", { name: "robotics" });
    expect(rob).toHaveTextContent("Remove one to add this");
    expect(within(rob).queryByRole("button", { name: "Add robotics" })).toBeNull();
    expect(within(list).getByRole("listitem", { name: "compilers" })).toHaveTextContent("Already added");
    const roles = screen.getByRole("group", { name: "Proposed role types" });
    expect(roles).toHaveTextContent("Junior already allowed");
    await u.click(within(roles).getByRole("button", { name: "Allow Graduate" }));
    expect(onAllow).toHaveBeenCalledWith("graduate");
  });
});
