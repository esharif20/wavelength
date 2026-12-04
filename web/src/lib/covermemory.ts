// Cover v4, the bar #7: memory. The CV lines the owner swapped into a letter (and kept) are remembered on this device
// and sent with the next first draft, so the next letter leads with what the owner chose before. Only bullet ids are
// kept: never letter text, never a company fact. Undoing a swap takes it back out.
import type { PlanPara } from "./cover";

const KEY = "wl.cover.memory";
const MAX = 20;
const SEND = 5;

type Memory = Record<string, { n: number; at: number }>;

function read(): Memory {
  try {
    const m = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    return m && typeof m === "object" && !Array.isArray(m) ? m : {};
  } catch { return {}; }
}

function write(m: Memory) {
  const top = Object.entries(m).sort((a, b) => b[1].at - a[1].at).slice(0, MAX);
  try { localStorage.setItem(KEY, JSON.stringify(Object.fromEntries(top))); } catch { /* storage full or off: no memory */ }
}

/** A swap to `evidence` ("bullet:<id>") was put in. Facts are not remembered: they belong to one company. */
export function remember(evidence: string) {
  const id = /^bullet:(.{1,64})$/.exec(evidence)?.[1];
  if (!id) return;
  const m = read();
  m[id] = { n: (m[id]?.n ?? 0) + 1, at: Date.now() };
  write(m);
}

/** The swap was undone. */
export function forget(evidence: string) {
  const id = /^bullet:(.{1,64})$/.exec(evidence)?.[1];
  if (!id) return;
  const m = read();
  if (!m[id]) return;
  if (m[id].n <= 1) delete m[id]; else m[id] = { ...m[id], n: m[id].n - 1 };
  write(m);
}

// Cover v4 D1: the outline the owner settled on for a job, sent with that job's first draft (this tab only).
const plans = new Map<string, PlanPara[]>();
export function setPlan(eventId: string, plan: PlanPara[] | null) { if (plan?.length) plans.set(eventId, plan); else plans.delete(eventId); }
export function planFor(eventId: string): PlanPara[] | undefined { return plans.get(eventId); }

/** The bullet ids to send with a first draft: most chosen first, then most recent. */
export function preferred(): string[] {
  return Object.entries(read()).sort((a, b) => b[1].n - a[1].n || b[1].at - a[1].at).slice(0, SEND).map(([id]) => id);
}
