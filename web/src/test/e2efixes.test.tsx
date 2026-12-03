import { describe, expect, it } from "vitest";
import { normActivity, normInbox, normProfile, normSearch } from "../lib/jobsapi";
import { TECH_DIALS, partName } from "../lib/jobtypes";
import type { Inbox, InboxItem, Profile, SearchResult } from "../lib/jobtypes";
import techJson from "../../../radars/tech.json";
import { createSampleStore } from "../lib/jobstore";

describe("F1: dial ids are the api's (radars/tech.json)", () => {
  it("the web's tech dials use exactly the radar's ids", () => {
    const ids = (techJson as unknown as { concepts?: { id: string }[] }).concepts?.map((c) => c.id);
    expect(TECH_DIALS.map((d) => d.id)).toEqual(ids);
    expect(partName("platform")).toBe("Infra and platform");
    expect(partName("ml_ai")).toBe("ML and AI");
  });
  it("maps an owner's saved legacy ids once, keeping a newer value if both exist", () => {
    const p = normProfile({ weights: { infra: 0.2, ml: -0.1, startup: 0.3 }, bullets: [], skills: [], locations: [] } as unknown as Profile);
    expect(p.weights).toEqual({ platform: 0.2, ml_ai: -0.1, startup: 0.3 });
    expect(normProfile({ weights: { infra: 0.2, platform: 0.4 }, bullets: [], skills: [], locations: [] } as unknown as Profile).weights).toEqual({ platform: 0.4 });
  });
  it("the sample store speaks the api's ids too", async () => {
    const s = createSampleStore();
    const i = await s.inbox();
    expect(i.spoke_ids).toEqual(expect.arrayContaining(["platform", "ml_ai"]));
    expect(i.spoke_ids).not.toContain("infra");
  });
});

describe("F3: event.company is a string from the api", () => {
  const ev = { title: "T", company: "Wise", source: "workable", published_at: "2026-12-01T10:00:00Z" };
  it("normInbox, normSearch and normActivity give the views {id, name} for a string, and keep an object", () => {
    const item = { event_id: "a", contributions: {}, event: ev, score: 1, threshold: 0.5 } as unknown as InboxItem;
    const inb = normInbox({ top: [item], below: { count: 0, items: [] } } as unknown as Inbox);
    expect(inb.top[0].event.company).toEqual({ id: "", name: "Wise" });
    const obj = normInbox({ top: [{ ...item, event: { ...ev, company: { id: "c1", name: "Monzo" } } }], below: { count: 0, items: [] } } as unknown as Inbox);
    expect(obj.top[0].event.company).toEqual({ id: "c1", name: "Monzo" });
    const s = normSearch({ results: [{ event_id: "h", title: "T", company: "Cleo" }] } as unknown as SearchResult);
    expect(s.results[0].company).toEqual({ id: "", name: "Cleo" });
    const a = normActivity({ events: [{ event_id: "e", title: "T", company: "Peak AI" }], sources: [] } as never);
    expect(a.events[0].company).toEqual({ id: "", name: "Peak AI" });
  });
});

describe("JR-60 shapes", () => {
  it("reads eligibility from verdict on inbox items, and fills facts the api leaves out", async () => {
    const { normInbox, normFacts } = await import("../lib/jobsapi");
    const base = (await createSampleStore().inbox()).top[0];
    const el = { band: "blocked", blocker: { kind: "years", value: "5", essential: true, quote: "5 years", status: "unmet" } } as const;
    const out = normInbox({ top: [{ ...base, eligibility: undefined, verdict: { eligibility: el } }], below: { count: 0, items: [] }, older: { count: 0, items: [] } } as never);
    expect(out.top[0].eligibility?.band).toBe("blocked");
    expect(normFacts({ degree_level: "phd" })).toMatchObject({ degree_level: "phd", right_to_work: null, years_experience: null, needs_sponsorship: null });
  });
});

describe("e2e-live copy (#3 #11 #18 #22)", () => {
  it("an undated job has no posted time and no age in its story", async () => {
    const { timelineOf } = await import("../lib/funnel");
    const base = (await createSampleStore().inbox()).top[0];
    for (const published_at of ["0001-01-01T00:00:00Z", "", "date unknown"]) {
      const t = timelineOf({ ...base, event: { ...base.event, published_at }, hops: { delivered: new Date().toISOString() } } as never);
      expect(t.join(" ")).not.toMatch(/Posted|\d{4,} h/);
      expect(t.join(" ")).toMatch(/reached you/);
      expect(t.join(" ")).not.toMatch(/\(.* h\)/);
    }
  });
  it("rule names read as words and counts get thousands separators", async () => {
    const { ruleName } = await import("../lib/funnel");
    const { num } = await import("../lib/jobs");
    expect(ruleName("JUNK_TITLE")).toBe("junk title");
    expect(ruleName("role_type")).toBe("role type");
    expect(num(12331)).toBe("12,331");
  });
});
