import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FromLinkedIn, fromLinkedIn } from "../components/jobs/FromLinkedIn";
import type { InboxItem } from "../lib/jobtypes";

const item = (id: string, score: number): InboxItem =>
  ({
    id: `sub__${id}`, sub_id: "sub", event_id: id, score, threshold: 0.69, contributions: { cv: score }, below_bar: true,
    event: { title: `Graduate engineer ${id}`, url: `https://www.linkedin.com/jobs/view/${id}`, source: "linkedin_alert", published_at: "2026-12-03T08:00:00Z", company: { id: "acme", name: "Acme" } },
  }) as unknown as InboxItem;

const seven = ["a", "b", "c", "d", "e", "f", "g"].map((id, i) => item(id, 0.3 + i * 0.05));

describe("From LinkedIn group", () => {
  it("ranks by score, shows five and folds the rest", async () => {
    const picked: string[] = [];
    render(<FromLinkedIn items={fromLinkedIn({ from_linkedin: { count: 7, items: seven } })} onSelect={(id) => picked.push(id)} />);
    const list = screen.getByRole("list", { name: "From LinkedIn" });
    const rows = within(list).getAllByRole("button");
    expect(rows).toHaveLength(5);
    expect(rows[0].textContent).toContain("Graduate engineer g");
    expect(rows[0].textContent).toContain("below the bar 0.69");
    const more = screen.getByRole("button", { name: "+2 more" });
    expect(more.getAttribute("aria-expanded")).toBe("false");
    await userEvent.click(more);
    expect(within(list).getAllByRole("button")).toHaveLength(7);
    await userEvent.click(within(list).getAllByRole("button")[6]);
    expect(picked).toEqual(["a"]);
  });

  it("draws nothing when the api sends no group", () => {
    const { container } = render(<FromLinkedIn items={fromLinkedIn({ top: [] })} onSelect={() => {}} />);
    expect(container.innerHTML).toBe("");
  });

  it("has no axe violations", async () => {
    const axe = (await import("axe-core")).default;
    const { container } = render(<FromLinkedIn items={seven} current="c" onSelect={() => {}} />);
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations).toEqual([]);
  });
});
