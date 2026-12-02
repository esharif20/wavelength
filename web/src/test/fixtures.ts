import type { Concept, Delivery, Subscription } from "../lib/types";

export const API = "http://localhost:8000";

export const concepts: Concept[] = [
  { id: "practical", name: "Practical implementation", description: "", max_weight: 0.6 },
  { id: "systems", name: "Systems", description: "", max_weight: 0.6 },
  { id: "security", name: "Security", description: "", max_weight: 0.5 },
  { id: "hype", name: "Hype vs substance", description: "", max_weight: 0.5 },
];

export const sub: Subscription = {
  id: "sub1", owner_uid: "dev-user", text: "efficient inference", threshold: 0.62,
  weights: {}, index_version: 3, created_at: "2026-12-02T10:00:00Z", updated_at: "2026-12-02T10:00:00Z",
};

export const delivery: Delivery = {
  id: "sub1__e1", sub_id: "sub1", owner_uid: "dev-user", event_id: "e1",
  event: { title: "Speculative decoding in practice", url: "https://example.org/a", source: "arxiv", published_at: "2026-12-01T09:00:00Z" },
  score: 0.71, threshold: 0.62,
  contributions: { base: 0.6, practical: 0.12, security: -0.01 },
  route: { mode: "sharded", shards: [0, 1, 2], degraded: false, calls: [
    { worker: "matcher-0", shards: [0, 1], status: "ok", latency_us: 4200 },
    { worker: "matcher-1", shards: [2], status: "hedged", latency_us: 61000 },
  ] },
  hops: {
    published: "2026-12-02T10:00:00.000Z", embedded: "2026-12-02T10:00:00.080Z",
    routed: "2026-12-02T10:00:03.580Z", matched: "2026-12-02T10:00:03.640Z", delivered: "2026-12-02T10:00:03.700Z",
  },
  index_version: 3,
};

/** A two-Concept demo export: b and d are orthonormal-ish so the scores are easy to check by hand. */
export const demo = {
  recorded_at: "2026-12-02T18:00:00Z", window_days: 7, concepts: concepts.slice(0, 2),
  subscription: { ...sub, id: "demo", owner_uid: "demo", text: "demo text", threshold: 0.6, weights: { practical: 0.2 } },
  dots: { bb: 1, bd: [0, 0], dd: [[1, 0], [0, 1]] },
  events: [
    { event_id: "d1", title: "Demo above", url: "u1", source: "arxiv", published_at: "2026-12-01T10:00:00Z", eb: 0.7, ed: [0.3, 0] },
    { event_id: "d2", title: "Demo below", url: "u2", source: "hn", published_at: "2026-12-01T11:00:00Z", eb: 0.4, ed: [-0.2, 0.1] },
  ],
};
