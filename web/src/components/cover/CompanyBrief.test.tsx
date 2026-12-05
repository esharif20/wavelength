import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CompanyBrief } from "./CompanyBrief";

const src = [{ title: "ferrouslabs.com", url: "https://ferrouslabs.com/x" }];
const facts = [
  { section: "competitors", text: "Tecton is hosted only.", sources: src },
  { section: "work", text: "Runs a feature store.", sources: src },
  { text: "Old cached fact.", sources: src },
];

describe("CompanyBrief", () => {
  it("groups facts by section in order, with counts and source links; facts without a section are work", () => {
    render(<CompanyBrief facts={facts} canUse onUse={() => {}} />);
    const heads = screen.getAllByRole("button", { expanded: false }).map((b) => b.textContent);
    expect(heads).toEqual(["Work 2", "Competitors 1"]);
    expect(screen.getByRole("heading").textContent).toBe("Company brief · 3 facts in 2 sections");
  });
  it("opens a section and passes the fact's index in the full list to onUse", async () => {
    const onUse = vi.fn();
    render(<CompanyBrief facts={facts} canUse onUse={onUse} />);
    await userEvent.setup().click(screen.getByRole("button", { name: /Competitors/ }));
    expect(screen.getByRole("link", { name: "ferrouslabs.com" })).toHaveAttribute("href", "https://ferrouslabs.com/x");
    await userEvent.setup().click(screen.getByRole("button", { name: "Use in letter: Tecton is hosted only." }));
    expect(onUse).toHaveBeenCalledWith(0);
  });
  it("disables Use in letter until a sentence is picked", async () => {
    render(<CompanyBrief facts={facts} canUse={false} onUse={() => {}} />);
    await userEvent.setup().click(screen.getByRole("button", { name: /Work/ }));
    expect(screen.getByRole("button", { name: /Use in letter: Runs/ })).toBeDisabled();
  });
});
