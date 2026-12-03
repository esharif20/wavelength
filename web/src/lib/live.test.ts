import { describe, expect, it } from "vitest";
import { createSampleStore } from "./jobstore";
import { basisOf, rerankHits, rerankInbox } from "./live";

describe("live re-rank (JR-49)", () => {
  it("matches what the api returns after the weights are saved", async () => {
    const s = createSampleStore();
    const before = await s.inbox();
    const items = [...before.top, ...before.below.items].filter((x) => x.kind !== "hiring_soon");
    const basis = basisOf(before.spoke_ids, before.dots, items)!;
    expect(basis).not.toBeNull();
    const w = { ml: 0.5, infra: -0.3, frontend: 0.4 };
    const local = rerankInbox(items, basis, w);
    await s.patchProfile({ weights: w });
    const after = await s.inbox();
    const server = [...after.top, ...after.below.items].filter((x) => x.kind !== "hiring_soon");
    const byId = new Map(server.map((x) => [x.event_id, x.score]));
    for (const it of local) expect(it.score).toBeCloseTo(byId.get(it.event_id)!, 5);
    // The order is the order by score.
    expect(local.map((x) => x.score)).toEqual([...local.map((x) => x.score)].sort((a, b) => b - a));
  });

  it("re-ranks search hits and moves the outcome across the bar", async () => {
    const s = createSampleStore();
    const r = await s.search({ text: "ml platform engineer", days: 7 });
    const basis = basisOf(r.spoke_ids, r.dots, r.results.filter((h) => h.outcome === "above_bar" || h.outcome === "below_bar"))!;
    const hits = rerankHits(r.results, basis, { ml: -0.5, infra: -0.5 });
    expect(hits.map((h) => h.score)).toEqual([...hits.map((h) => h.score)].sort((a, b) => b - a));
    for (const h of hits) if (h.outcome === "above_bar" || h.outcome === "below_bar") expect(h.outcome).toBe(h.gap >= 0 ? "above_bar" : "below_bar");
  });

  it("adds and removes an own spoke, which joins the order of every dot array", async () => {
    const s = createSampleStore();
    const { spoke } = await s.addSpoke("Robotics");
    expect(spoke.id).toBe("own:robotics");
    const inbox = await s.inbox();
    expect(inbox.spoke_ids).toContain("own:robotics");
    expect(inbox.top[0].dots!.ed).toHaveLength(inbox.spoke_ids!.length);
    expect((await s.getProfile()).own_spokes).toHaveLength(1);
    await expect(s.addSpoke("x")).rejects.toMatchObject({ code: "bad_label" });
    await s.removeSpoke(spoke.id);
    expect((await s.inbox()).spoke_ids).not.toContain("own:robotics");
  });
});

describe("items without a stored vector", () => {
  it("keep their server score", async () => {
    const s = createSampleStore();
    const inbox = await s.inbox();
    const items = [...inbox.top, ...inbox.below.items].filter((x) => x.kind !== "hiring_soon");
    const bare = { ...items[0], dots: undefined, score: 0.123 };
    const basis = basisOf(inbox.spoke_ids, inbox.dots, [bare, ...items.slice(1)])!;
    const out = rerankInbox([bare, ...items.slice(1)], basis, { ml: 0.5 });
    expect(out.find((x) => x.event_id === bare.event_id)!.score).toBe(0.123);
  });
});
