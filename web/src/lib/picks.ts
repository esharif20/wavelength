// Radar v2 picks, services/api/internal/core/picks.go in the browser: each raised dial keeps its best job in a reserved
// slot and a pick holds its place unless a challenger beats it by PICK_MARGIN, so a dial drag never trades one dial's
// jobs for another's and a nudge does not re-draw the list. Must pick exactly as Go (fixtures/picks.json).
import type { Weights } from "./types";

/** How much a challenger must beat an incumbent pick by (core.PickMargin). */
export const PICK_MARGIN = 0.02;
/** How far under the bar the CV match alone may be for the dials to lift a job over it (core.DialDelta). */
export const DIAL_DELTA = 0.05;
const RESERVE_SHARE = 0.75;
const SLOT_STEP = 0.3;

/** One job a pick can go to: full score, CV match alone, dial terms by id, and tier (dated 1 before undated 0). */
export interface PickCand { id: string; score: number; cv: number; parts?: Record<string, number>; tier: number }

/** core.Above: the full score clears the bar and the CV match alone is within DIAL_DELTA of it. */
export const above = (score: number, cv: number, bar: number) => score >= bar && cv >= bar - DIAL_DELTA;

const byId = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

/** core.Reserved: the raised dials heaviest first and the slots each reserves in n picks: 1, plus 1 per SLOT_STEP of the
 *  dial's own weight, so raising one dial never takes another's slots until the reserved share runs out. */
export function reserved(n: number, w: Weights): [string[], number[]] {
  const ids = Object.keys(w).filter((id) => (w[id] ?? 0) > 0);
  ids.sort((a, b) => w[b] - w[a] || byId(a, b));
  let room = Math.floor(n * RESERVE_SHARE);
  if (n > 0 && room === 0) room = 1;
  const out: string[] = [], slots: number[] = [];
  for (const id of ids) {
    if (room === 0) break;
    const k = Math.min(1 + Math.floor(w[id] / SLOT_STEP + 1e-9), room);
    room -= k;
    out.push(id);
    slots.push(k);
  }
  return [out, slots];
}

/** core.SelectPicks: indexes of cs picked for n slots, in tier, score, id order. Every cs is above the bar. */
export function selectPicks(cs: PickCand[], n: number, w: Weights, prev: Set<string> = new Set()): number[] {
  if (n <= 0 || !cs.length) return [];
  const bonus = (i: number) => (prev.has(cs[i].id) ? PICK_MARGIN : 0);
  const better = (i: number, j: number, ki: number, kj: number) =>
    cs[i].tier !== cs[j].tier ? cs[i].tier > cs[j].tier : ki !== kj ? ki > kj : cs[i].id < cs[j].id;
  const taken = new Array<boolean>(cs.length).fill(false);
  const picks: number[] = [];
  const best = (key: (i: number) => number | null) => {
    let b = -1, bk = 0;
    for (let i = 0; i < cs.length; i++) {
      const k = key(i);
      if (taken[i] || k === null) continue;
      if (b < 0 || better(i, b, k, bk)) { b = i; bk = k; }
    }
    return b;
  };
  const [ids, slots] = reserved(n, w);
  ids.forEach((id, d) => {
    for (let s = 0; s < slots[d] && picks.length < n; s++) {
      const i = best((i) => { const p = cs[i].parts?.[id] ?? 0; return p > 0 ? cs[i].cv + p + bonus(i) : null; });
      if (i < 0) break;
      taken[i] = true;
      picks.push(i);
    }
  });
  while (picks.length < n) {
    const i = best((i) => cs[i].score + bonus(i));
    if (i < 0) break;
    taken[i] = true;
    picks.push(i);
  }
  return picks.sort((a, b) => (better(a, b, cs[a].score, cs[b].score) ? -1 : 1));
}
