import { describe, expect, it, beforeAll } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { FitMap } from "./FitMap";
import type { InboxItem } from "../../lib/jobtypes";

// Owner feedback on "Why it fits": met first, the unmet folded ("N not met"), one requirement at a time
// on hover or focus, and long requirements cut to two lines with a way to read the rest.
const LONG = "Experience designing, building and operating large-scale distributed data pipelines across multiple cloud providers with strong observability, on-call ownership and cost controls";
const item = {
  event_id: "e1", kind: "job", score: 0.7, threshold: 0.5, contributions: {},
  event: { title: "Engineer", url: "", source: "", published_at: "", company: { name: "Co" } },
  requirement_fit: [
    { requirement: "Kubernetes", bullet_id: "b1", score: 0.4 },
    { requirement: "Python", bullet_id: "b2", score: 0.9 },
    { requirement: LONG, bullet_id: "b1", score: 0.7 },
    { requirement: "Rust", bullet_id: "b2", score: 0.2 },
  ],
} as unknown as InboxItem;
const bullets = [{ id: "b1", section: "Work", text: "Ran the data platform" }, { id: "b2", section: "Work", text: "Wrote Python services" }];

beforeAll(() => {
  // jsdom has no layout: a requirement's text overflows two lines when it is longer than 80 characters.
  Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get(this: HTMLElement) { return this.dataset.reqText !== undefined && (this.textContent ?? "").length > 80 ? 72 : 20; } });
  Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 40; } });
});

const reqs = () => within(screen.getByRole("list", { name: "Requirements" })).getAllByRole("listitem");
const names = () => reqs().map((li) => li.querySelector("[data-req-text]")!.textContent);

describe("FitMap", () => {
  it("lists met requirements first, strongest first, and folds the unmet behind 'N not met'", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    expect(names()).toEqual(["Python", LONG]);
    const fold = screen.getByRole("button", { name: "2 not met" });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(fold);
    expect(names()).toEqual(["Python", LONG, "Kubernetes", "Rust"]);
    expect(screen.getByRole("button", { name: "Hide 2 not met" })).toHaveAttribute("aria-expanded", "true");
  });

  it("on hover or keyboard focus, only that requirement's link and bullet are lit", () => {
    const { container } = render(<FitMap it={item} bullets={bullets} market={null} />);
    const python = reqs()[0];
    expect(python).toHaveAttribute("tabindex", "0");
    fireEvent.focus(python);
    const lit = [...container.querySelectorAll("svg.fit-lines g")].map((g) => g.getAttribute("data-on"));
    expect(lit).toEqual(["true", "false"]);
    expect(container.querySelector('[data-bullet="b2"]')).toHaveClass("is-on");
    expect(container.querySelector('[data-bullet="b1"]')).not.toHaveClass("is-on");
    fireEvent.blur(python);
    expect([...container.querySelectorAll("svg.fit-lines g")].every((g) => g.getAttribute("data-on") === "true")).toBe(true);
    fireEvent.mouseEnter(reqs()[1]);
    expect([...container.querySelectorAll("svg.fit-lines g")].map((g) => g.getAttribute("data-on"))).toEqual(["false", "true"]);
  });

  it("cuts a long requirement to two lines with More, and only where it overflows", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    const more = within(reqs()[1]).getByRole("button", { name: "More" });
    expect(reqs()[1].querySelector("[data-req-text]")).toHaveClass("clamp-2");
    expect(within(reqs()[0]).queryByRole("button", { name: "More" })).toBeNull();
    fireEvent.click(more);
    expect(reqs()[1].querySelector("[data-req-text]")).not.toHaveClass("clamp-2");
    expect(within(reqs()[1]).getByRole("button", { name: "Less" })).toHaveAttribute("aria-expanded", "true");
  });
});

describe("FitMap: plain words", () => {
  it("says Strong, Partial or Weak, with the number only in a tooltip and for screen readers", () => {
    render(<FitMap it={{ ...item, requirement_fit: [{ requirement: "Python", bullet_id: "b2", score: 0.9 }, { requirement: "Go", bullet_id: "b1", score: 0.5 }, { requirement: "Rust", bullet_id: "b2", score: 0.2 }] } as InboxItem} bullets={bullets} market={null} />);
    expect(screen.getByText(/requirements have a strong match in your CV/)).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/fit 0\.6 or more/);
    const gaps = screen.getByRole("region", { name: "Not covered by your CV" });
    expect(within(gaps).getByText("Partial")).toHaveAttribute("title", "Best bullet's fit: 0.50");
    expect(within(gaps).getByText("Weak")).toBeInTheDocument();
    expect(within(gaps).getByText("Weak").querySelector(".sr-only")).toHaveTextContent("fit, 0.20");
  });
});
