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
    render(<RouteDock it={fill} latest={null} />);
    expect(screen.getByRole("note")).toHaveTextContent("No live delivery has arrived yet");
    expect(screen.queryByRole("img")).toBeNull();
  });
});
