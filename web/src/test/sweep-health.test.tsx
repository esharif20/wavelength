import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Sweep } from "../components/jobs/SearchView";
import type { Activity, SourceSweep } from "../lib/jobtypes";

// Sweep only needs the jobs context for the api and the sample flag.
vi.mock("../components/jobs/JobRadar", () => ({ useJobs: () => ({ api: {}, sample: true }) }));

const now = Date.now();
const today = new Date(now).toISOString().slice(0, 10);
const yesterday = new Date(now - 86400e3).toISOString().slice(0, 10);
const base = { last_check: new Date(now - 60e3).toISOString(), outcome: "unchanged" as const, published: 0, next_due: new Date(now + 600e3).toISOString() };
const src = (o: Partial<SourceSweep> & { id: string }): SourceSweep => ({ ...base, ...o });

function show(sources: SourceSweep[]) {
  const activity = { state: "ready", data: { events: [], sources } as Activity } as never;
  render(<Sweep activity={activity} reload={() => {}} />);
  return screen.getByRole("region", { name: "Sweep" });
}

describe("Sweep health", () => {
  it("counts today's opened and closed, ignores other days, and counts open breakers", () => {
    const sweep = show([
      src({ id: "greenhouse:a", day: today, day_opened: 3, day_closed: 1 }),
      src({ id: "lever:b", day: yesterday, day_opened: 40, day_closed: 20 }),
      src({ id: "ashby:c", day: today, day_opened: 2, day_closed: 4, breaker: "open", breaker_until: new Date(now + 3600e3).toISOString(), error: "http 503" }),
      src({ id: "workable:d", breaker: "open", breaker_until: new Date(now - 60e3).toISOString() }),
    ]);
    const dl = within(sweep).getByLabelText("Today's sweep");
    const val = (k: string) => within(dl).getByText(k).nextElementSibling!.textContent;
    expect(val("New today")).toBe("5");
    expect(val("Closed today")).toBe("5");
    // Open and half open both count: neither source is polled normally yet.
    expect(val("Open breakers")).toBe("2");
  });

  it("shows breaker open with the error as title, and half open after breaker_until", () => {
    const sweep = show([
      src({ id: "ashby:c", outcome: "error", breaker: "open", breaker_until: new Date(now + 3600e3).toISOString(), error: "http 503" }),
      src({ id: "workable:d", breaker: "open", breaker_until: new Date(now - 60e3).toISOString() }),
      src({ id: "lever:e", outcome: "error", error: "timeout" }),
    ]);
    const open = within(sweep).getByText("breaker open");
    expect(open).toHaveClass("text-fault");
    expect(open).toHaveAttribute("title", "http 503");
    expect(within(sweep).getByText("breaker half open")).toBeInTheDocument();
    // A source without a breaker keeps its own outcome.
    expect(within(sweep).getByText("error")).toHaveAttribute("title", "timeout");
  });
});
