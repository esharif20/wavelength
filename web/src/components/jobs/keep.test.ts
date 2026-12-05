import { describe, expect, it } from "vitest";
import type { Application, Inbox, InboxItem } from "../../lib/jobtypes";
import { withApplication } from "./keep";

const item = (id: string, state?: string) => ({ event_id: id, kind: "job", score: 0.5, threshold: 0.4, contributions: {},
  event: { title: id, url: "", source: "", published_at: "" }, ...(state ? { application: { state, updated_at: "" } } : {}) } as unknown as InboxItem);
const kept = { state: "shortlist", updated_at: "2026-12-05T09:00:00Z" } as Application;

// Polish 1: Write note on an unkept pasted job kept it on the server, but the stage read the job from a list the keep
// never patched, so it still said "This job isn't kept yet" and the writer never opened.
describe("withApplication", () => {
  it("marks a pasted job (shown only from its application) as kept", () => {
    const data: Inbox = { top: [item("a")], below: { count: 0, items: [] } };
    const r = withApplication(data, [item("pasted", "new")], "pasted", kept);
    expect(r.forced[0].application?.state).toBe("shortlist");
  });

  it("marks a job under the bar or older as kept", () => {
    const data: Inbox = { top: [], below: { count: 0, items: [] }, under_bar: { count: 1, items: [item("u")] }, older: { count: 1, items: [item("o")] } };
    expect(withApplication(data, [], "u", kept).data.under_bar?.items[0].application?.state).toBe("shortlist");
    expect(withApplication(data, [], "o", kept).data.older?.items[0].application?.state).toBe("shortlist");
  });

  it("marks a listed job as kept and leaves the others", () => {
    const data: Inbox = { top: [item("a"), item("b")], below: { count: 1, items: [item("c")] } };
    const r = withApplication(data, [], "b", kept).data;
    expect(r.top.map((x) => x.application?.state)).toEqual([undefined, "shortlist"]);
    expect(r.below.items[0].application).toBeUndefined();
  });
});
