import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SpokeChips } from "../components/jobs/SpokeChips";
import { createSampleStore } from "../lib/jobstore";
import { phraseConcepts } from "../lib/live";

const spoke = (l: string) => ({ id: `own:${l}`, label: l, created_at: "" });

describe("SpokeChips (JR-58: interests are own spokes)", () => {
  it("previews a typed phrase (count and titles) before adding, then adds and removes", async () => {
    const preview = vi.fn(async (l: string) => ({ count: 3, titles: ["A", "B", "C"].map((x) => `${x} ${l}`) }));
    const onAdd = vi.fn(async () => {}), onRemove = vi.fn(async () => {});
    render(<SpokeChips own={[spoke("robotics")]} preview={preview} onAdd={onAdd} onRemove={onRemove} />);
    const u = userEvent.setup();
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), "compilers");
    await waitFor(() => expect(screen.getByText(/jobs match:/)).toHaveTextContent("3 jobs match: A compilers · B compilers · C compilers"));
    expect(preview).toHaveBeenLastCalledWith("compilers");
    expect(preview.mock.calls.length).toBeLessThan(4);
    await u.click(screen.getByRole("button", { name: "Add" }));
    expect(onAdd).toHaveBeenCalledWith("compilers");
    await u.click(screen.getByRole("button", { name: "Remove interest robotics" }));
    expect(onRemove).toHaveBeenCalledWith("own:robotics");
  });
  it("refuses a ninth phrase in plain words", async () => {
    render(<SpokeChips own={Array.from({ length: 8 }, (_, i) => spoke(`phrase ${i}`))} preview={async () => ({ count: 0, titles: [] })} onAdd={async () => {}} onRemove={async () => {}} />);
    const u = userEvent.setup();
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), "one more");
    await u.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Up to 8 phrases");
  });
});

describe("SpokeChips suggestions and one-word warning", () => {
  it("offers the five starting phrases as one tap while there are none, and warns on one word", async () => {
    const onAdd = vi.fn(async () => {});
    render(<SpokeChips own={[]} preview={async () => ({ count: 0, titles: [] })} onAdd={onAdd} onRemove={async () => {}} />);
    const u = userEvent.setup();
    expect(screen.getAllByRole("button").filter((b) => b.closest("[aria-label=Suggested]"))).toHaveLength(5);
    await u.click(screen.getByRole("button", { name: "compiler engineer" }));
    expect(onAdd).toHaveBeenCalledWith("compiler engineer");
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), "robotics");
    expect(screen.getByRole("note")).toHaveTextContent("One word matches loosely, try 2 to 4 words.");
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), " software");
    expect(screen.queryByRole("note")).toBeNull();
  });
  it("hides Suggested once there is a phrase", () => {
    render(<SpokeChips own={[spoke("robotics")]} preview={async () => ({ count: 0, titles: [] })} onAdd={async () => {}} onRemove={async () => {}} />);
    expect(screen.queryByRole("group", { name: "Suggested" })).toBeNull();
  });
});

describe("phrases on the radar and in the sample store", () => {
  it("puts phrases first and folds the fixed dials away from three phrases up until Fine-tune", () => {
    const own = ["a1", "b2", "c3"].map(spoke);
    expect(phraseConcepts(own).map((c) => c.id)).toEqual(own.map((s) => s.id));
    expect(phraseConcepts(own, true).slice(0, 3).map((c) => c.id)).toEqual(own.map((s) => s.id));
    expect(phraseConcepts(own, true).length).toBeGreaterThan(3);
    expect(phraseConcepts([spoke("x1")]).length).toBeGreaterThan(1);
  });
  it("previews, caps at 8 spokes, and tags matching jobs with matched_interest", async () => {
    const s = createSampleStore();
    const pv = await s.previewSpoke("platform engineer");
    expect(pv.count).toBeGreaterThan(0);
    expect(pv.titles.length).toBeLessThanOrEqual(3);
    await s.addSpoke("platform engineer");
    const i = await s.inbox();
    expect([...i.top, ...i.below.items].some((x) => x.matched_spoke?.startsWith("own:platform"))).toBe(true);
    for (let k = 0; k < 7; k++) await s.addSpoke(`phrase ${k}`);
    await expect(s.addSpoke("one too many")).rejects.toThrow(/up to 8/i);
  });
});
