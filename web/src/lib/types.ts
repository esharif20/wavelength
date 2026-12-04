// Shapes mirror the contract in .tsf/plan.md (api REST + Firestore). Keep field names identical.

export interface Concept {
  id: string;
  name: string;
  description: string;
  max_weight: number;
}

export type Weights = Record<string, number>;

export interface Subscription {
  id: string;
  owner_uid: string;
  text: string;
  threshold: number;
  weights: Weights;
  index_version: number;
  created_at: string;
  updated_at: string;
}

export interface RouteCall {
  worker: string;
  shards: number[];
  status: "ok" | "timeout" | "unavailable" | "hedged" | "failover";
  latency_us: number;
}

export interface Route {
  mode: string;
  shards: number[];
  calls: RouteCall[];
  degraded: boolean;
}

export interface Hops {
  published?: string;
  embedded?: string;
  routed?: string;
  matched?: string;
  delivered?: string;
}

export interface Delivery {
  id: string;
  sub_id: string;
  owner_uid: string;
  event_id: string;
  event: { title: string; url: string; source: string; published_at: string };
  score: number;
  threshold: number;
  /** "base" plus one entry per Concept id. They add exactly to score. */
  contributions: Record<string, number>;
  route: Route;
  hops: Hops;
  index_version: number;
  feedback?: 1 | -1 | 0 | null;
  sandbox?: boolean;
  /** Client only: route and hop timings are sample values, not measured (demo mode). */
  sample?: boolean;
}

export interface ReplayMatch {
  event: { title: string; url: string; source: string; published_at: string };
  score: number;
  contributions: Record<string, number>;
}

export type LabMode = "sharded" | "exact" | "broadcast" | "nearest-k" | "bounded";
export type FaultKind = "delay" | "unavailable" | "none";
export type Faults = Record<string, { kind: FaultKind; delay_ms?: number }>;

export interface RunConfig {
  mode: LabMode;
  k?: number;
  rate_per_s: number;
  count: number;
  faults?: Faults;
}

export interface RunResults {
  events: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  msgs_per_event: number;
  recall_vs_exact: number;
  throughput_per_s: number;
  degraded_events: number;
  per_hop_ms?: Record<string, number>;
}

export interface Run {
  id: string;
  config: RunConfig;
  status: "pending" | "running" | "done";
  started_at?: string;
  finished_at?: string;
  results?: RunResults;
}

export interface ApiError {
  code: "not_found" | "forbidden" | "unauthenticated" | "invalid" | "rate_limited" | "stale_index" | "bad_label" | "too_many_spokes" | "letters" | "steer_off" | "fast_spent" | "budget_exhausted" | "model_unavailable";
  message: string;
}
