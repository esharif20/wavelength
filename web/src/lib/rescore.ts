import type { Weights } from "./types";

/** Weight-independent dot products for one Subscription (b) and its Concepts (d_i), in `ids` order. */
export interface SubDots { bb: number; bd: number[]; dd: number[][] }
/** Per Event: e.b and e.d_i. */
export interface EventDots { eb: number; ed: number[] }

/**
 * Exact score of an Event against the steered Subscription vector s = (b + Σ wᵢdᵢ)/|b + Σ wᵢdᵢ|, from dot
 * products only (plan "Steering maths"). Contributions are base = e·b/Z and wᵢ(e·dᵢ)/Z, so they add to the score.
 */
export function rescore(ids: string[], sub: SubDots, ev: EventDots, w: Weights) {
  const wv = ids.map((id) => w[id] ?? 0);
  let z2 = sub.bb;
  for (let i = 0; i < wv.length; i++) {
    z2 += 2 * wv[i] * (sub.bd?.[i] ?? 0);
    for (let j = 0; j < wv.length; j++) z2 += wv[i] * wv[j] * (sub.dd?.[i]?.[j] ?? 0);
  }
  const z = Math.sqrt(Math.max(z2, 1e-12));
  const contributions: Record<string, number> = { base: ev.eb / z };
  let score = contributions.base;
  ids.forEach((id, i) => {
    if (!wv[i]) return;
    contributions[id] = (wv[i] * (ev.ed?.[i] ?? 0)) / z;
    score += contributions[id];
  });
  return { score, contributions };
}
