// Spaceship S4 ("add a dial" ranked by measured effect): for each dial, push its weight up and down from where it
// was saved and count how many of the top 10 slots change, with the inbox's own ranking (rerankPool) over the
// dots the api already sent. No model call and no request beyond the inbox. The idea is Spaceship's
// "most consequential first" menu (src/text/live-dimension.ts), measured here rather than asked of a model.
import { postedKnown } from "./jobs";
import { rerankPool, type Basis } from "./live";
import type { InboxItem } from "./jobtypes";
import type { Weights } from "./types";

/** How far a dial is pushed each way to measure it: about half its usable range. */
export const PUSH = 0.3;
export interface EffectInput { top: InboxItem[]; below: InboxItem[]; basis: Basis; weights: Weights; candidates: { id: string; max: number }[] }
/** `moved`: top-10 slots holding a different job after the push; `dir`: the push (up 1, down -1) that moved more. */
export interface DialEffect { id: string; moved: number; dir: 1 | -1 }

const dated = (it: InboxItem) => postedKnown(it.event?.published_at);

/** The top 10 event ids at `w` (today's list in its own order, then the rest), as the inbox would show them. */
export function topTen(x: EffectInput, w: Weights = x.weights): string[] {
  const r = rerankPool(x.top, x.below, x.basis, w, dated);
  return [...r.top, ...r.below].slice(0, 10).map((it) => it.event_id);
}

/** One dial's effect. */
export function effectOf(x: EffectInput, base: string[], c: { id: string; max: number }): DialEffect {
  const now = x.weights[c.id] ?? 0;
  let best: DialEffect = { id: c.id, moved: 0, dir: 1 };
  for (const dir of [1, -1] as const) {
    const v = Math.max(-c.max, Math.min(c.max, now + dir * PUSH));
    if (Math.abs(v - now) < 1e-9) continue;
    const got = topTen(x, { ...x.weights, [c.id]: v });
    const moved = got.reduce((n, id, i) => n + Number(id !== base[i]), 0) + Math.max(0, base.length - got.length);
    if (moved > best.moved) best = { id: c.id, moved, dir };
  }
  return best;
}

const rank = (list: DialEffect[]) => [...list].sort((a, b) => b.moved - a.moved);

/** All dials at once (tests, small lists). */
export function measureDialEffects(x: EffectInput): DialEffect[] {
  const base = topTen(x);
  return rank(x.candidates.map((c) => effectOf(x, base, c)));
}

/**
 * The same in idle time, one dial per slice and at most `budgetMs` of work per idle callback, so opening the menu never
 * holds a frame. Returns a cancel function; `onDone` gets the ranked list.
 */
export function measureWhenIdle(x: EffectInput, onDone: (r: DialEffect[]) => void, budgetMs = 8): () => void {
  type Idle = (cb: (d: { timeRemaining(): number }) => void) => number;
  const idle: Idle = (globalThis as { requestIdleCallback?: Idle }).requestIdleCallback
    ?? ((cb) => globalThis.setTimeout(() => cb({ timeRemaining: () => budgetMs }), 1) as unknown as number);
  const cancelIdle = (globalThis as { cancelIdleCallback?: (h: number) => void }).cancelIdleCallback ?? ((h: number) => globalThis.clearTimeout(h));
  let base: string[] | null = null, i = 0, handle = 0, stopped = false;
  const out: DialEffect[] = [];
  const work = (d: { timeRemaining(): number }) => {
    if (stopped) return;
    const t0 = performance.now();
    const left = () => Math.min(d.timeRemaining(), budgetMs - (performance.now() - t0));
    if (!base) base = topTen(x);
    while (i < x.candidates.length && left() > 1) out.push(effectOf(x, base, x.candidates[i++]));
    if (i < x.candidates.length) handle = idle(work);
    else onDone(rank(out));
  };
  handle = idle(work);
  return () => { stopped = true; cancelIdle(handle); };
}
