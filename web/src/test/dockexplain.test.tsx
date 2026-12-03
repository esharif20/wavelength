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
