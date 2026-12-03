import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Activity, ActivityEvent } from "../../lib/jobtypes";
import { IdleStage, FillCounts } from "./IdleStage";
import { cardsFor, hopCounts, hopOf, indexVersion, sweepText } from "./idle";

const NOW = Date.parse("2026-12-03T12:00:00Z");
const ev = (o: Partial<ActivityEvent>): ActivityEvent => ({ event_id: "e", title: "T", company: { id: "c", name: "C" }, url: "", score: 0.5, bar: 0.6, gap: -0.1, outcome: "below_bar", lifecycle: "opened", arrived_at: "2026-12-03T11:00:00Z", ...o });
const act = (events: ActivityEvent[], next_due = "2026-12-03T12:05:00Z"): Activity => ({ events, sources: [{ id: "s", last_check: "", outcome: "published", published: 2, next_due }] });

describe("status strip readings", () => {
  it("counts down to the next sweep, and says due or nothing instead of 0:00", () => {
    expect(sweepText(act([]), NOW)).toBe("5:00");
    expect(sweepText(act([], "2026-12-03T11:00:00Z"), NOW)).toBe("due");
    expect(sweepText(act([], "0001-01-01T00:00:00Z"), NOW)).toBeUndefined();
    expect(sweepText(null, NOW)).toBeUndefined();
  });
  it("finds an index version without a selected job", () => {
    const a = act([ev({ index_version: 7, arrived_at: "2026-12-03T10:00:00Z" }), ev({ index_version: 9 })]);
    expect(indexVersion(null, null, a)).toBe(9);
    expect(indexVersion(null, { index_version: 4 } as never, a)).toBe(4);
    expect(indexVersion(null, null, act([]))).toBeUndefined();
  });
});

describe("hop counters", () => {
  it("stops closed jobs at ingest and removed ones at the router", () => {
    const c = hopCounts(act([ev({ outcome: "delivered" }), ev({ outcome: "removed" }), ev({ outcome: "closed" }), ev({})]));
    expect(c).toMatchObject({ ingest: 4, embedded: 3, routed: 3, matched: 2, delivered: 1 });
    expect(hopOf({ at: "", topic: "router", text: "", kind: "removed" })).toBe("routed");
    expect(hopOf(undefined)).toBeNull();
  });
});

describe("callout cards", () => {
  it("uses the job's dial contributions when hovered, else the weights", () => {
    const it = { contributions: { cv: 0.4, ml_ai: 0.05, platform: -0.08, data: 0.01, security: 0 } } as never;
    expect(cardsFor(it, {}).map((c) => c.id)).toEqual(["platform", "ml_ai", "data"]);
    expect(cardsFor(null, { ml_ai: 0.3, platform: -0.1, data: 0 }).map((c) => c.body)).toEqual(["Dial +0.30", "Dial −0.10"]);
  });
});

describe("components", () => {
  it("draws the radar with real weights and says what to do", () => {
    render(<IdleStage weights={{ ml_ai: 0.3 }} hovered={null} onChange={() => {}} onCommit={() => {}} />);
    expect(screen.getByLabelText("Your dials")).toBeTruthy();
    expect(screen.getByText(/Select a job/)).toBeTruthy();
  });
  it("shows the fill counts", () => {
    render(<FillCounts fill={{ open: 120, passed_rules: 40, above_bar: 12, picked: 8 }} />);
    expect(screen.getByLabelText(/Filling your inbox/).textContent).toContain("120");
    expect(screen.getByText("Picked")).toBeTruthy();
  });
});

describe("F4: the fill counts do not cover the radar on a phone", () => {
  it("is one line above the radar (compact) when the stage is narrow, and a card when wide", () => {
    const orig = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "clientWidth");
    const set = (w: number) => Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, get: () => w });
    const fill = { open: 120, passed_rules: 40, above_bar: 12, picked: 8 };
    set(390);
    const { container, unmount } = render(<IdleStage weights={{}} hovered={null} fill={fill} onChange={() => {}} onCommit={() => {}} />);
    const strip = screen.getByRole("group", { name: /Filling your inbox/ });
    expect(strip.tagName).toBe("P");
    expect(strip.closest(".absolute")?.className).toContain("top-2");
    expect(container.querySelector(".top-14")).toBeNull();
    unmount();
    set(1000);
    const wide = render(<IdleStage weights={{}} hovered={null} fill={fill} onChange={() => {}} onCommit={() => {}} />);
    expect(wide.container.querySelector(".top-14")).not.toBeNull();
    if (orig) Object.defineProperty(HTMLElement.prototype, "clientWidth", orig); else delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth;
  });
});
