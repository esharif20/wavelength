import type { Weights } from "./types";

/** Weight-independent dot products for one Subscription (b) and its Concepts (d_i), in `ids` order. */
export interface SubDots { bb: number; bd: number[]; dd: number[][]; add?: boolean[] }
/** Per Event: e.b and e.d_i. */
export interface EventDots { eb: number; ed: number[] }
/**
 * The Stretch a profile's dots were made at (GET /inbox `mix`). Own interest spokes count w(1+stretch)
 * (services/api/internal/core OwnScale), already in their e.d_i.
 */
export interface MixDots { stretch: number }

/**
 * The dots as they would be at `stretch`, so a Stretch drag re-ranks live: rescore(ids, ...rebase(sub, mix, ev, s), w).
 * Each own spoke's e.d_i scales by (1+s)/(1+saved); own spokes are outside Z, so this is exact.
 * Mirrors services/api/internal/steer Rebase.
 */
export function rebase(sub: SubDots, mix: MixDots, ev: EventDots, stretch: number): [SubDots, EventDots] {
  const k = (1 + Math.max(stretch, 0)) / (1 + Math.max(mix.stretch, 0));
  return [sub, { ...ev, ed: ev.ed.map((x, i) => (sub.add?.[i] === true ? x * k : x)) }];
}

/**
 * Exact score of an Event against the steered Subscription vector s = (b + Σ wᵢdᵢ)/|b + Σ wᵢdᵢ|, from dot
 * products only (plan "Steering maths"). Contributions are base = e·b/Z and wᵢ(e·dᵢ)/Z, so they add to the score.
 */
export function rescore(ids: string[], sub: SubDots, ev: EventDots, w: Weights) {
  const wv = ids.map((id) => w[id] ?? 0);
  // Own interest spokes (sub.add) are added after the normalisation, so a job unrelated to them keeps its
  // score exactly (services/api/internal/steer Concept.Additive, e2e-live P0 #4).
  const add = (i: number) => sub.add?.[i] === true;
  let z2 = sub.bb;
  for (let i = 0; i < wv.length; i++) {
    if (add(i)) continue;
    z2 += 2 * wv[i] * (sub.bd?.[i] ?? 0);
    for (let j = 0; j < wv.length; j++) if (!add(j)) z2 += wv[i] * wv[j] * (sub.dd?.[i]?.[j] ?? 0);
  }
  const z = Math.sqrt(Math.max(z2, 1e-12));
  const contributions: Record<string, number> = { base: ev.eb / z };
  let score = contributions.base;
  ids.forEach((id, i) => {
    if (!wv[i]) return;
    contributions[id] = (wv[i] * (ev.ed?.[i] ?? 0)) / (add(i) ? 1 : z);
    score += contributions[id];
  });
  return { score, contributions };
}
