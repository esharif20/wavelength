import { describe, expect, it } from "vitest";
import { createSampleStore } from "./jobstore";
import { basisOf, rerankHits, rerankInbox, rerankPool } from "./live";
import type { InboxItem } from "./jobtypes";

describe("live re-rank (JR-49)", () => {
  it("matches what the api returns after the weights are saved", async () => {
    const s = createSampleStore();
    const before = await s.inbox();
    const items = [...before.top, ...before.below.items].filter((x) => x.kind !== "hiring_soon");
    const basis = basisOf(before.spoke_ids, before.dots, items)!;
    expect(basis).not.toBeNull();
    const w = { ml_ai: 0.5, platform: -0.3, frontend: 0.4 };
    const local = rerankInbox(items, basis, w);
    await s.patchProfile({ weights: w });
    const after = await s.inbox();
    const server = [...after.top, ...after.below.items].filter((x) => x.kind !== "hiring_soon");
    const byId = new Map(server.map((x) => [x.event_id, x.score]));
    for (const it of local) expect(it.score).toBeCloseTo(byId.get(it.event_id)!, 5);
    // The order is the order by score.
    expect(local.map((x) => x.score)).toEqual([...local.map((x) => x.score)].sort((a, b) => b - a));
  });

  it("rescores search hits in place and moves the outcome across the bar", async () => {
    const s = createSampleStore();
    const r = await s.search({ text: "ml platform engineer", days: 7 });
    const basis = basisOf(r.spoke_ids, r.dots, r.results.filter((h) => h.outcome === "above_bar" || h.outcome === "below_bar"))!;
    const hits = rerankHits(r.results, basis, { ml_ai: -0.5, platform: -0.5 });
    // The query decides the order (hybrid search): a dial changes scores, not places.
    expect(hits.map((h) => h.event_id)).toEqual(r.results.map((h) => h.event_id));
    expect(hits.some((h, i) => h.score !== r.results[i].score)).toBe(true);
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
    const out = rerankInbox([bare, ...items.slice(1)], basis, { ml_ai: 0.5 });
    expect(out.find((x) => x.event_id === bare.event_id)!.score).toBe(0.123);
  });
});

import { keepEvidenceOrder } from "./live";
describe("keepEvidenceOrder (JR-67)", () => {
  it("keeps the first 100 sorted by evidence, and orders only the rest by the new score", () => {
    const sent = Array.from({ length: 103 }, (_, i) => ({ id: i, score: 0, evidence_score: 1 - i / 200 }));
    // A drag rescored everything, flipping the scores: the last items now score best.
    const rescored = sent.map((x) => ({ ...x, score: x.id }));
    const out = keepEvidenceOrder(sent, rescored);
    expect(out.slice(0, 100).map((x) => x.id)).toEqual(Array.from({ length: 100 }, (_, i) => i));
    expect(out.slice(100).map((x) => x.id)).toEqual([102, 101, 100]);
  });
  it("is a plain re-rank when the api sent no evidence", () => {
    const sent = [{ score: 1 }, { score: 2 }];
    expect(keepEvidenceOrder(sent, sent.map((x) => ({ score: x.score * -1 }))).map((x) => x.score)).toEqual([-1, -2]);
  });
});

// Lag trace (.tsf/review/lag.md): the api picks today's list from top and below together (dated postings first, then
// score, cut at the daily cap) and only then orders it by evidence. Re-ranking each part on its own left jobs that
// crossed the cut where they were, so the api's reply, ~3.6 s after release, reshuffled the list.
describe("rerankPool: the api's own split, in the browser", () => {
  const basis = { ids: ["a"], sub: { bb: 1, bd: [0], dd: [[1]] } };
  const job = (id: string, eb: number, ed: number, o: { dated?: boolean; evidence?: number } = {}) => ({
    event_id: id, kind: "job", score: eb, threshold: 0.5, contributions: { base: eb }, ...(o.evidence !== undefined ? { evidence_score: o.evidence } : {}),
    event: { title: id, url: "", source: "", published_at: o.dated === false ? "" : "2026-12-02T09:00:00Z", company: { name: "Co" } },
    dots: { eb, ed: [ed] },
  }) as unknown as InboxItem;
  const dated = (it: InboxItem) => it.event.published_at !== "";

  it("moves a job across the cut when the drag lifts it past the last of today's list", () => {
    const top = [job("t1", 0.8, 0), job("t2", 0.7, 0)];
    const below = [job("b1", 0.6, 1)]; // a lot of "a" in it
    const same = rerankPool(top, below, basis, {}, dated);
    expect(same.top.map((x) => x.event_id)).toEqual(["t1", "t2"]);
    const r = rerankPool(top, below, basis, { a: 0.5 }, dated);
    expect(r.top.map((x) => x.event_id)).toEqual(["b1", "t1"]);
    expect(r.below.map((x) => x.event_id)).toEqual(["t2"]);
  });

  it("keeps dated postings ahead of undated ones, as the api does", () => {
    const top = [job("d1", 0.5, 0), job("u1", 0.9, 0, { dated: false })];
    const r = rerankPool(top, [job("d2", 0.4, 0)], basis, { a: 0.1 }, dated);
    expect(r.top.map((x) => x.event_id)).toEqual(["d1", "d2"]);
    expect(r.below.map((x) => x.event_id)).toEqual(["u1"]);
  });

  it("orders today's list by evidence after the cut, so a drag changes who is in it, not the evidence order", () => {
    const top = [job("t1", 0.8, 0, { evidence: 0.2 }), job("t2", 0.7, 0, { evidence: 0.9 })];
    const below = [job("b1", 0.6, 1, { evidence: 0.5 })];
    const r = rerankPool(top, below, basis, { a: 0.5 }, dated);
    expect(r.top.map((x) => x.event_id)).toEqual(["b1", "t1"]);
    const r2 = rerankPool(top, below, basis, { a: 0.5 }, dated);
    expect(r2.top.map((x) => x.event_id)).toEqual(r.top.map((x) => x.event_id));
    const r3 = rerankPool(top, [], basis, {}, dated);
    expect(r3.top.map((x) => x.event_id)).toEqual(["t2", "t1"]);
  });
});

describe("rerankPool at a dragged Stretch (exact, lib/rescore rebase)", () => {
  // Spoke "own" is the owner's own interest: additive, scaled by (1+stretch). The dots were made at stretch 0.
  const basis = { ids: ["own"], sub: { bb: 1, bd: [0], dd: [[0]], add: [true] }, mix: { stretch: 0 } };
  const job = (id: string, eb: number, ed: number) => ({ event_id: id, kind: "job", score: eb + 0.5 * ed, threshold: 0.5, contributions: { base: eb, own: 0.5 * ed }, dots: { eb, ed: [ed] }, event: { published_at: "2026-12-03T00:00:00Z" } }) as unknown as InboxItem;
  it("moves a job its own spoke favours up as Stretch rises, and is a no-op at the saved Stretch", () => {
    const top = [job("plain", 0.7, 0), job("mine", 0.5, 0.3)];
    const at = (s?: number) => rerankPool(top, [], basis, { own: 0.5 }, () => true, s).top.map((x) => `${x.event_id}:${x.score.toFixed(3)}`);
    expect(at()).toEqual(["plain:0.700", "mine:0.650"]);
    expect(at(0)).toEqual(at());
    // At stretch 1 the own part doubles: 0.5 + 0.5·0.3·2 = 0.8.
    expect(at(1)).toEqual(["mine:0.800", "plain:0.700"]);
  });
});

// Radar v2 in the browser: additive dots (mu, sigma), reserved slots, hysteresis and the bar.
describe("rerankPool with additive dials (radar v2)", () => {
  // Two dials, unit spread and zero median: a dial's term is 0.05·w·max(0, e.d).
  const basis = { ids: ["ml_ai", "frontend"], sub: { bb: 1, bd: [0, 0], dd: [[1, -0.6], [-0.6, 1]], mu: [0, 0], sigma: [1, 1], gain: [1, 1], kappa: 0.05 } };
  const job = (id: string, eb: number, ml: number, fe: number) => ({
    event_id: id, kind: "job", score: eb, threshold: 0.6, contributions: { cv: eb },
    event: { title: id, url: "", source: "", published_at: "2026-12-02T09:00:00Z", company: { name: "Co" } },
    dots: { eb, ed: [ml, fe] },
  }) as unknown as InboxItem;
  const dated = () => true;

  it("the owner's case: Frontend 0 to 0.6 keeps the ML Graduate job picked", () => {
    const ml = job("ml-grad", 0.66, 1.2, -0.3);
    const fes = Array.from({ length: 6 }, (_, i) => job(`fe${i}`, 0.67, -0.3, 1.5));
    const top = [ml, ...fes.slice(0, 3)];
    const below = fes.slice(3);
    const before = rerankPool(top, below, basis, { ml_ai: 0.6 }, dated, undefined, { bar: 0.6 });
    expect(before.top.map((x) => x.event_id)).toContain("ml-grad");
    const after = rerankPool(before.top, before.below, basis, { ml_ai: 0.6, frontend: 0.6 }, dated, undefined, { bar: 0.6 });
    expect(after.top.map((x) => x.event_id)).toContain("ml-grad");
    // Additive: Frontend did not take from the ML job's score.
    expect(after.top.find((x) => x.event_id === "ml-grad")!.score).toBeCloseTo(before.top.find((x) => x.event_id === "ml-grad")!.score, 12);
  });

  it("holds a pick unless a challenger beats it by the margin", () => {
    const top = [job("a", 0.70, 0, 0), job("inc", 0.65, 0, 0)];
    const below = [job("ch", 0.66, 0, 0)];
    expect(rerankPool(top, below, basis, {}, dated, undefined, { bar: 0.6 }).top.map((x) => x.event_id)).toEqual(["a", "inc"]);
    const beaten = [job("ch", 0.68, 0, 0)];
    expect(rerankPool(top, beaten, basis, {}, dated, undefined, { bar: 0.6 }).top.map((x) => x.event_id)).toEqual(["a", "ch"]);
  });

  it("moves a job the dials sink under the bar to 'under', and back when they lift it", () => {
    const top = [job("a", 0.70, 0, 0), job("fe", 0.62, 0, 1)];
    const below = [job("b", 0.64, 0, 0)];
    const sunk = rerankPool(top, below, basis, { frontend: -0.6 }, dated, undefined, { bar: 0.6 });
    expect(sunk.under.map((x) => x.event_id)).toEqual(["fe"]);
    expect(sunk.top.map((x) => x.event_id)).toEqual(["a", "b"]);
    const lifted = rerankPool(sunk.top, sunk.below, basis, { frontend: 0 }, dated, undefined, { bar: 0.6, under: sunk.under });
    expect(lifted.under).toEqual([]);
    expect([...lifted.top, ...lifted.below].map((x) => x.event_id).sort()).toEqual(["a", "b", "fe"]);
  });
});

describe("dialLift: the explain pill (radar v2)", () => {
  it("names the dial that added most, skips the CV parts and tiny terms", async () => {
    const { dialLift } = await import("./live");
    expect(dialLift({ cv: 0.7, ml_ai: 0.03, frontend: 0.01 })).toEqual({ id: "ml_ai", name: "ML", value: 0.03 });
    expect(dialLift({ cv: 0.7, "own:robotics-software": 0.02 })?.name).toBe("robotics software");
    expect(dialLift({ cv: 0.9, base: 0.1, ml_ai: 0.004 })).toBeNull();
    expect(dialLift({ cv: 0.7, frontend: -0.03 })).toBeNull();
  });
});
