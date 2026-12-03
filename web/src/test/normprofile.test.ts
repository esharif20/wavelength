import { describe, expect, it } from "vitest";
import { normProfile } from "../lib/jobsapi";
import type { Profile } from "../lib/jobtypes";

describe("normProfile", () => {
  it("turns the nulls of a half-read profile into empty lists", () => {
    // What the api sends for an upload that was cut off before it was read: status pending, nil slices.
    const raw = { radar_id: "tech", skills: null, locations: null, bullets: null, weights: null, status: "pending" } as unknown as Profile;
    const p = normProfile(raw);
    expect(p.skills).toEqual([]);
    expect(p.locations).toEqual([]);
    expect(p.bullets).toEqual([]);
    expect(p.weights).toEqual({});
    expect(p.status).toBe("pending");
  });
  it("leaves a full profile as it is", () => {
    const raw = { radar_id: "tech", skills: ["Go"], locations: ["London"], bullets: [{ id: "a", section: "x", text: "t" }], weights: { cv: 1 } } as unknown as Profile;
    expect(normProfile(raw)).toEqual(raw);
  });
});

import { normInbox } from "../lib/jobsapi";
import type { Inbox } from "../lib/jobtypes";

describe("normInbox", () => {
  it("lifts the flat state of an inbox item into application", () => {
    const raw = { top: [{ event_id: "a", state: "tailoring", skip_reason: null }, { event_id: "b", state: "skipped", skip_reason: "location" }], below: { count: 1, items: [{ event_id: "c", state: "new" }] } } as unknown as Inbox;
    const n = normInbox(raw);
    expect(n.top[0].application?.state).toBe("tailoring");
    expect(n.top[1].application).toMatchObject({ state: "skipped", skip_reason: "location" });
    expect(n.below.items[0].application?.state).toBe("new");
  });
  it("keeps an application the item already has, and survives null lists", () => {
    const app = { state: "ready" };
    const n = normInbox({ top: [{ event_id: "a", state: "new", application: app }], below: null } as unknown as Inbox);
    expect(n.top[0].application).toBe(app);
    expect(n.below).toEqual({ count: 0, items: [] });
  });
});

describe("normProfile nulls from Go (JR-49/51)", () => {
  it("turns null own_spokes and rule lists into empty lists", () => {
    const p = normProfile({ skills: null, locations: null, bullets: null, own_spokes: null, rules: { role_types: null, fields: null } } as never);
    expect(p.own_spokes).toEqual([]);
    expect(p.rules?.role_types).toEqual([]);
    expect(p.rules?.fields).toEqual([]);
  });
});
