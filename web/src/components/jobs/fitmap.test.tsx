import { describe, expect, it } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { FitMap } from "./FitMap";
import type { InboxItem } from "../../lib/jobtypes";

// Jobs redesign (owner, 2026-12-04): each requirement is a numbered row with its CV evidence and one of three
// labelled states; the "not covered" list holds only Missing, never a Partial.
const LONG = "Experience designing, building and operating large-scale distributed data pipelines across multiple cloud providers with strong observability, on-call ownership and cost controls";
const item = {
  event_id: "e1", kind: "job", score: 0.7, threshold: 0.5, contributions: {},
  event: { title: "Engineer", url: "", source: "", published_at: "", company: { name: "Co" } },
  requirement_fit: [
    { requirement: "Kubernetes", bullet_id: "b1", score: 0.5 },
    { requirement: "Python", bullet_id: "b2", score: 0.9 },
    { requirement: LONG, bullet_id: "b1", score: 0.7 },
    { requirement: "Rust", bullet_id: "b9", score: 0.2 },
  ],
} as unknown as InboxItem;
const bullets = [{ id: "b1", section: "Work", text: "Ran the data platform" }, { id: "b2", section: "Work", text: "Wrote Python services" }];

const rows = () => within(screen.getByRole("list", { name: "Requirements" })).getAllByRole("listitem");
const text = (li: HTMLElement) => li.querySelector("[data-req-text]")!.textContent;

describe("FitMap", () => {
  it("numbers every requirement, met then partial then missing, strongest first, with its evidence", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    expect(rows().map(text)).toEqual(["Python", LONG, "Kubernetes", "Rust"]);
    expect(rows().map((li) => li.querySelector(".step-n")!.textContent)).toEqual(["1", "2", "3", "4"]);
    expect(rows()[0]).toHaveTextContent("Wrote Python services");
    expect(rows()[3]).toHaveTextContent("No bullet in your CV");
    expect(screen.getByText("2 of 4 met, 1 partly")).toBeInTheDocument();
  });

  it("labels the three states apart: Met, Partial, Missing", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    expect(rows().map((li) => li.dataset.state)).toEqual(["met", "met", "part", "miss"]);
    expect(within(rows()[2]).getByText("Partial")).toHaveAttribute("title", "Best bullet's fit: 0.50");
    expect(within(rows()[3]).getByText("Missing")).toBeInTheDocument();
  });

  it("never lists a partial requirement as not covered", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    const gaps = screen.getByRole("region", { name: "Not covered by your CV" });
    expect(within(gaps).getByText("Rust")).toBeInTheDocument();
    expect(within(gaps).queryByText("Kubernetes")).toBeNull();
    expect(within(gaps).queryByText(/Partial/)).toBeNull();
    expect(within(gaps).getByText("Missing").querySelector(".sr-only")).toHaveTextContent("fit 0.20");
  });

  it("names a bullet shown above by its row instead of repeating it, and calls a missing row's bullet the nearest", () => {
    render(<FitMap it={{ ...item, requirement_fit: [...item.requirement_fit!, { requirement: "Terraform", bullet_id: "b2", score: 0.3 }] } as InboxItem} bullets={bullets} market={null} />);
    expect(rows()[2]).toHaveTextContent("the same bullet as row 2");
    expect(rows()[2]).not.toHaveTextContent("Ran the data platform");
    expect(rows()[3]).toHaveTextContent("Nearest: the same bullet as row 1");
  });

  it("cuts a long requirement to two lines with More", () => {
    render(<FitMap it={item} bullets={bullets} market={null} />);
    const more = within(rows()[1]).getByRole("button", { name: "More" });
    expect(rows()[1].querySelector("[data-req-text]")).toHaveClass("clamp-2");
    expect(within(rows()[0]).queryByRole("button", { name: "More" })).toBeNull();
    fireEvent.click(more);
    expect(rows()[1].querySelector("[data-req-text]")).not.toHaveClass("clamp-2");
    expect(within(rows()[1]).getByRole("button", { name: "Less" })).toHaveAttribute("aria-expanded", "true");
  });
});
