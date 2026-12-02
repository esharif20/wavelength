// Dev-only fixtures for visual QA. Not shipped: mock.html is not a build input.
import type { Concept, Delivery, Run, Subscription } from "../lib/types";

export const concepts: Concept[] = [
  ["practical", "Practical implementation"], ["systems", "Systems vs modelling"], ["expert", "Beginner vs expert"],
  ["substance", "Hype vs substance"], ["code", "Open-source code"], ["efficiency", "Hardware efficiency"],
  ["security", "Security"], ["frontier", "Research frontier"],
].map(([id, name]) => ({ id, name, description: "", max_weight: 0.6 }));

export const subscription: Subscription = {
  id: "sub1", owner_uid: "dev-user", text: "Efficient inference for small language models on commodity hardware",
  threshold: 0.62, weights: { practical: 0.3, security: -0.2, efficiency: 0.4 }, index_version: 12,
  created_at: "2026-12-02T10:00:00Z", updated_at: "2026-12-02T10:00:00Z",
};

const titles = [
  "Speculative decoding in practice: a 2.1x speedup on a laptop GPU",
  "llama.cpp b4321: faster Q4 kernels on Apple silicon",
  "Show HN: A 200-line KV-cache paging allocator",
  "Scaling laws for sparse mixture-of-experts at small budgets",
  "vLLM v0.7.0 release notes",
  "A theoretical bound on attention head redundancy",
];
const sources = ["arxiv", "github", "hn", "arxiv", "github", "arxiv"];

export const deliveries: Delivery[] = titles.map((title, i) => {
  const score = 0.78 - i * 0.025;
  const c = { practical: 0.09 - i * 0.01, efficiency: 0.12 - i * 0.01, security: -0.01 };
  const t0 = Date.parse("2026-12-02T12:00:00Z") + i * 60000;
  const iso = (ms: number) => new Date(t0 + ms).toISOString();
  return {
    id: `sub1__e${i}`, sub_id: "sub1", owner_uid: "dev-user", event_id: `e${i}`,
    event: { title, url: "https://example.org/" + i, source: sources[i], published_at: iso(-3600000) },
    score, threshold: 0.62,
    contributions: { base: score - (c.practical + c.efficiency + c.security), ...c },
    route: {
      mode: "sharded", shards: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11], degraded: false,
      calls: [
        { worker: "matcher-0", shards: [0, 1, 2, 3], status: "ok", latency_us: 4200 },
        { worker: "matcher-1", shards: [4, 5, 6, 7], status: i === 0 ? "hedged" : "ok", latency_us: i === 0 ? 61000 : 5100 },
        { worker: "matcher-2", shards: [8, 9, 10, 11], status: i === 2 ? "unavailable" : "ok", latency_us: 3900 },
      ],
    },
    hops: { published: iso(0), embedded: iso(85), routed: iso(i === 0 ? 3600 : 140), matched: iso(i === 0 ? 3670 : 205), delivered: iso(i === 0 ? 3740 : 270) },
    index_version: 12 - (i > 3 ? 1 : 0),
  };
});

const mk = (i: number, mode: Run["config"]["mode"], p95: number, recall: number, msgs: number, k?: number): Run => ({
  id: `run${i}`, status: "done", started_at: `2026-12-02T1${i}:00:00Z`,
  config: { mode, rate_per_s: 5, count: 200, ...(k ? { k } : {}) },
  results: { events: 200, p50_ms: p95 / 3, p95_ms: p95, p99_ms: p95 * 1.5, msgs_per_event: msgs, recall_vs_exact: recall, throughput_per_s: 4.8, degraded_events: 0 },
});
export const runs: Run[] = [
  mk(1, "exact", 40, 1, 1), mk(2, "sharded", 62, 1, 3), mk(3, "broadcast", 71, 1, 3),
  mk(4, "nearest-k", 38, 0.71, 2, 2), mk(5, "sharded", 140, 1, 4),
];
