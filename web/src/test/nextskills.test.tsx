import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextSkills } from "../components/whatif/NextSkills";
import { createSampleStore } from "../lib/jobstore";
import type { MarketNext } from "../lib/jobtypes";

const job = (id: string, before: number, after: number) => ({ event_id: id, title: `Graduate Engineer ${id}`, company: "Acme", before, after });
const data: MarketNext = {
  threshold: 0.62, jobs: 40, above: 8, near_miss: 6, margin: 0.08,
  skills: [
    { skill: "Kubernetes", asked: 5, lifted: 4, dropped: 0, best_score: 0.3, examples: [job("a", 0.6, 0.64), job("b", 0.59, 0.63), job("c", 0.58, 0.62)], gained: [job("a", 0.6, 0.64), job("b", 0.59, 0.63), job("c", 0.58, 0.62), job("d", 0.57, 0.62)] },
    { skill: "Terraform", asked: 2, lifted: 1, dropped: 1, best_score: 0.2, examples: [job("e", 0.6, 0.63)], gained: [job("e", 0.6, 0.63)] },
  ],
};

describe("What to learn next", () => {
  it("lists skills with counts and examples, and opens the what-if inline", async () => {
    render(<NextSkills load={() => Promise.resolve(data)} />);
    const list = await screen.findByRole("list", { name: /Skills to add/ });
    const rows = within(list).getAllByRole("button");
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain("Kubernetes");
    expect(rows[0].textContent).toContain("Graduate Engineer a at Acme");
    expect(rows[1].textContent).toContain("1 job now over it would drop under");
    expect(screen.getByText(/40 jobs from the last 30 days/)).toBeTruthy();
    // The top skill opens by default: its preview lists every gained job.
    expect(rows[0].getAttribute("aria-expanded")).toBe("true");
    expect(within(screen.getByRole("table", { name: /naming Kubernetes/ })).getAllByRole("row")).toHaveLength(5);
    await userEvent.click(rows[1]);
    expect(rows[1].getAttribute("aria-expanded")).toBe("true");
    expect(screen.queryByRole("table", { name: /naming Kubernetes/ })).toBeNull();
    expect(screen.getByRole("table", { name: /naming Terraform/ })).toBeTruthy();
  });

  it("says why when nothing sits under the bar", async () => {
    render(<NextSkills load={() => Promise.resolve({ ...data, near_miss: 0, skills: [] })} />);
    expect(await screen.findByText(/No jobs sit just under your bar/)).toBeTruthy();
  });

  it("shows the error", async () => {
    render(<NextSkills load={() => Promise.reject(new Error("embedder down"))} />);
    expect((await screen.findByRole("alert")).textContent).toContain("embedder down");
  });

  it("the sample store answers in the api's shape", async () => {
    const s = createSampleStore();
    const r = await s.marketNext();
    expect(r.threshold).toBeGreaterThan(0);
    for (const k of r.skills) {
      expect(k.examples.length).toBeLessThanOrEqual(3);
      expect(k.lifted).toBe(k.gained.length);
    }
  });

  it("starts folded inside the Market dock", async () => {
    render(<NextSkills load={() => Promise.resolve(data)} bare />);
    const list = await screen.findByRole("list", { name: /Skills to add/ });
    expect(within(list).getAllByRole("button")[0].getAttribute("aria-expanded")).toBe("false");
    expect(screen.getByRole("heading", { name: "What to learn or put on your CV next" })).toBeTruthy();
  });

  it("has no axe violations", async () => {
    const axe = (await import("axe-core")).default;
    const { container } = render(<NextSkills load={() => Promise.resolve(data)} />);
    await screen.findByRole("list", { name: /Skills to add/ });
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations).toEqual([]);
  });
});
