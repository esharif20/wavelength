import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PayLabel, payText } from "../components/jobs/Eligibility";

describe("payText", () => {
  it("shows a yearly range with one k", () => {
    expect(payText({ min: 32000, max: 38000, currency: "GBP", period: "year", layer: "stated_text" })).toBe("£32–38k");
  });
  it("keeps the stated period for hourly and daily pay", () => {
    expect(payText({ min: 15, max: 18, currency: "GBP", period: "hour", layer: "stated_structured" })).toBe("£15–18 an hour");
    expect(payText({ min: 450, max: 450, currency: "GBP", period: "day", layer: "stated_text" })).toBe("£450 a day");
  });
  it("reads one end as up to or from", () => {
    expect(payText({ max: 40000, currency: "GBP", layer: "stated_text" })).toBe("up to £40k");
    expect(payText({ min: 30000, currency: "GBP", layer: "stated_text" })).toBe("from £30k");
  });
  it("reads an older record's lone min as a single figure", () => {
    expect(payText({ min: 32000, currency: "GBP" })).toBe("£32k");
  });
  it("returns null with no figure", () => {
    expect(payText({ currency: "GBP" })).toBeNull();
    expect(payText(undefined)).toBeNull();
  });
});

describe("PayLabel", () => {
  it("marks an estimate with an est. badge and its basis", () => {
    render(<PayLabel pay={{ min: 28000, max: 34000, currency: "GBP", layer: "estimated", source: "knn", n: 12 }} />);
    const badge = screen.getByText("est.");
    expect(badge.parentElement?.textContent).toBe("~£28–34k est.");
    expect(badge.parentElement?.getAttribute("title")).toContain("12 similar postings");
  });
  it("shows stated pay without a badge", () => {
    render(<PayLabel pay={{ min: 32000, max: 38000, currency: "GBP", layer: "stated_text" }} />);
    expect(screen.getByText("£32–38k")).toBeTruthy();
    expect(screen.queryByText("est.")).toBeNull();
  });
});
