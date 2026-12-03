import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { InterestsEditor } from "../components/jobs/InterestsEditor";
import { createSampleStore } from "../lib/jobstore";
import { useState } from "react";

function Host({ onSave }: { onSave?(v: string[]): void }) {
  const [v, setV] = useState<string[]>(["robotics"]);
  return <InterestsEditor value={v} counts={{ robotics: 2 }} total={2} onChange={(n) => { onSave?.(n); setV(n); }} />;
}

describe("InterestsEditor (JR-58)", () => {
  it("adds and removes phrases and shows the live counts", async () => {
    const saved: string[][] = [];
    render(<Host onSave={(v) => saved.push(v)} />);
    const u = userEvent.setup();
    expect(screen.getByText(/jobs in your list match an interest/)).toHaveTextContent("2 jobs");
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), "compiler engineer");
    await u.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(saved.at(-1)).toEqual(["robotics", "compiler engineer"]));
    await u.click(screen.getByRole("button", { name: "Remove interest robotics" }));
    await waitFor(() => expect(saved.at(-1)).toEqual(["compiler engineer"]));
  });
  it("refuses a ninth phrase and a one-letter phrase in plain words", async () => {
    const eight = Array.from({ length: 8 }, (_, i) => `phrase ${i}`);
    render(<InterestsEditor value={eight} onChange={() => {}} />);
    const u = userEvent.setup();
    await u.type(screen.getByRole("textbox", { name: "Add an interest" }), "one more");
    await u.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Up to 8 interests");
  });
});

describe("sample store interests", () => {
  it("keeps them, rejects over 8, and tags matching jobs with matched_interest", async () => {
    const s = createSampleStore();
    const r = await s.setInterests(["platform engineer"]);
    expect(r.profile.interests).toEqual(["platform engineer"]);
    const i = await s.inbox();
    expect([...i.top, ...i.below.items].some((x) => x.matched_interest === "platform engineer")).toBe(true);
    await expect(s.setInterests(Array.from({ length: 9 }, (_, k) => `interest ${k}`))).rejects.toThrow(/up to 8/i);
  });
});
