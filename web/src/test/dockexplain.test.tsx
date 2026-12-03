import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { RouteDock } from "../components/jobs/RouteDock";
import { createSampleStore } from "../lib/jobstore";
import type { InboxItem } from "../lib/jobtypes";

const items = async () => { const i = await createSampleStore().inbox(); return [...i.top, ...i.below.items].filter((x) => x.kind !== "hiring_soon"); };

describe("RouteDock (JR-57)", () => {
  it("says a first-fill job has no live route, shows the latest live delivery, and never prints 0.00 s", async () => {
    const [live] = await items();
    const fill = { ...live, event_id: "fill-1", replayed: true, route: { ...(live as unknown as { route: object }).route, calls: [] } } as unknown as InboxItem;
    render(<RouteDock it={fill} latest={live} />);
    expect(screen.getByRole("note")).toHaveTextContent("Matched from the archive when you uploaded your CV, so it has no live route; here is the latest live delivery");
    expect(screen.getByRole("img", { name: /^Route of / })).toBeInTheDocument();
    expect(screen.queryByText(/0\.00 s/)).toBeNull();
  });
  it("says so when there is no live delivery to show", async () => {
    const [live] = await items();
    const fill = { ...live, replayed: true, route: { ...(live as unknown as { route: object }).route, calls: [] } } as unknown as InboxItem;
    render(<RouteDock it={fill} latest={null} idle={<p>counters</p>} />);
    expect(screen.getByRole("note")).toHaveTextContent("No live delivery has arrived yet");
    expect(screen.getByText(/Your next live match will draw its route here/)).toBeInTheDocument();
    expect(screen.queryByRole("img")).toBeNull();
    expect(screen.getByText("counters")).toBeInTheDocument();
  });
});

import userEvent from "@testing-library/user-event";
import { vi } from "vitest";
import { FirstRun } from "../components/jobs/FirstRun";

describe("FirstRun (JR-57)", () => {
  it("opens the tab each hint names and stays dismissed", async () => {
    localStorage.clear();
    const open = vi.fn();
    const u = userEvent.setup();
    const { unmount } = render(<FirstRun canTailor onOpen={open} />);
    await u.click(screen.getByRole("button", { name: /add a spoke/ }));
    await u.click(screen.getByRole("button", { name: /open Tailor/ }));
    await u.click(screen.getByRole("button", { name: /Cover: write or copy/ }));
    expect(open.mock.calls.map((c) => c[0])).toEqual(["dials", "tailor", "cover"]);
    await u.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("region", { name: "First run" })).toBeNull();
    unmount();
    render(<FirstRun canTailor onOpen={open} />);
    expect(screen.queryByRole("region", { name: "First run" })).toBeNull();
  });
});

import { span, timelineOf } from "../lib/funnel";
describe("timelineOf (JR-65)", () => {
  it("says posted, reached you, and how long before another place saw it", async () => {
    const [live] = await items();
    const t = { ...live, event: { ...live.event, source: "ashby", published_at: "2026-12-03T14:31:00Z" }, hops: { ...live.hops, delivered: "2026-12-03T14:36:00Z" }, sightings: { lead_s: 10800 } } as unknown as InboxItem;
    const s = timelineOf(t).join(" → ");
    expect(s).toMatch(/on Ashby → reached you \d\d:\d\d \(5 min\) → 3 h before LinkedIn$/);
    expect(span(20000)).toBe("under a minute");
  });
});

import { screen as scr } from "@testing-library/react";
describe("sample evidence (JR-67)", () => {
  it("sends the three strongest CV bullets, ids that exist in the profile", async () => {
    const s = createSampleStore();
    const i = await s.inbox();
    const ids = new Set((await s.getProfile()).bullets.map((b) => b.id));
    const it = i.top[0];
    expect(it.evidence).toHaveLength(3);
    expect(it.evidence!.every((e) => ids.has(e.bullet_id))).toBe(true);
    expect(scr).toBeTruthy();
  });
});
