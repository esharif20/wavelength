import type { FaultKind, Faults, LabMode, RunConfig } from "./types";

export const MODES: { id: LabMode; label: string; note: string }[] = [
  { id: "sharded", label: "Sharded (default)", note: "One replica per shard, failover and hedging." },
  { id: "exact", label: "Exact", note: "Single process, ground truth." },
  { id: "broadcast", label: "Broadcast", note: "Every worker, every shard it holds." },
  { id: "nearest-k", label: "Nearest-k", note: "Lossy semantic routing. A measured negative result." },
  { id: "bounded", label: "Bounded", note: "Lossless semantic bound. Measured to skip nothing on real embeddings." },
];
export const WORKERS = ["matcher-0", "matcher-1", "matcher-2"] as const;

export interface LabForm {
  mode: LabMode;
  k: number;
  rate_per_s: number;
  count: number;
  faults: Record<string, { kind: FaultKind; delay_ms: number }>;
}

export const defaultForm = (): LabForm => ({
  mode: "sharded", k: 2, rate_per_s: 5, count: 50,
  faults: Object.fromEntries(WORKERS.map((w) => [w, { kind: "none" as FaultKind, delay_ms: 100 }])),
});

export function validate(f: LabForm): string | null {
  if (!(f.rate_per_s > 0 && f.rate_per_s <= 200)) return "Rate must be between 1 and 200 events per second.";
  if (!Number.isInteger(f.count) || f.count < 1 || f.count > 5000) return "Count must be a whole number from 1 to 5000.";
  if ((f.mode === "nearest-k" || f.mode === "bounded") && !(Number.isInteger(f.k) && f.k >= 1 && f.k <= 16)) return "k must be a whole number from 1 to 16 (P = 16).";
  return null;
}

/** Request body for POST /lab/runs. k only for the modes that read it; faults only if one is set. */
export function toRunConfig(f: LabForm): RunConfig {
  const faults: Faults = {};
  for (const [w, v] of Object.entries(f.faults)) {
    if (v.kind === "none") continue;
    faults[w] = v.kind === "delay" ? { kind: "delay", delay_ms: v.delay_ms } : { kind: v.kind };
  }
  return {
    mode: f.mode,
    ...(f.mode === "nearest-k" || f.mode === "bounded" ? { k: f.k } : {}),
    rate_per_s: f.rate_per_s,
    count: f.count,
    ...(Object.keys(faults).length ? { faults } : {}),
  };
}
