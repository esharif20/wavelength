import type { Weights } from "./types";

/** Weight-independent dot products for one Subscription (b) and its Concepts (d_i), in `ids` order. A job profile's dots
 *  also carry each dial's archive median (mu) and spread (sigma) of e.d_i, its gain and kappa: then the score is additive
 *  (radar v2, services/api/internal/steer Score). Without them it is the steered-vector maths the Research feed uses. */
export interface SubDots { bb: number; bd: number[]; dd: number[][]; add?: boolean[]; mu?: number[]; sigma?: number[]; gain?: number[]; kappa?: number }

const additive = (sub: SubDots) => (sub.sigma?.length ?? 0) > 0;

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
  const own = (i: number) => sub.add?.[i] === true;
  // Additive: the gain scales with e.d, so e.d over the gain is unchanged and the dial's term scales by k.
  const s = additive(sub) ? { ...sub, gain: sub.gain?.map((g, i) => (own(i) ? g * k : g)) } : sub;
  return [s, { ...ev, ed: ev.ed.map((x, i) => (own(i) ? x * k : x)) }];
}

/**
 * Exact score of an Event against the steered Subscription vector s = (b + Σ wᵢdᵢ)/|b + Σ wᵢdᵢ|, from dot
 * products only (plan "Steering maths"). Contributions are base = e·b/Z and wᵢ(e·dᵢ)/Z, so they add to the score.
 */
export function rescore(ids: string[], sub: SubDots, ev: EventDots, w: Weights) {
  const wv = ids.map((id) => w[id] ?? 0);
  if (additive(sub)) {
    // score = cos(e, b) + kappa * sum w_i * g_i * max(0, (e.d_i / g_i - mu_i) / sigma_i): a dial lifts only jobs on its
    // concept side, so raising one never lowers another dial's jobs.
    const contributions: Record<string, number> = { base: ev.eb / Math.sqrt(Math.max(sub.bb, 1e-12)) };
    let score = contributions.base;
    ids.forEach((id, i) => {
      const sg = sub.sigma?.[i] ?? 0;
      if (!wv[i] || !sg) return;
      const g = sub.gain?.[i] ?? 1;
      contributions[id] = (sub.kappa ?? 0) * wv[i] * g * Math.max(0, ((ev.ed?.[i] ?? 0) / g - (sub.mu?.[i] ?? 0)) / sg);
      score += contributions[id];
    });
    return { score, contributions };
  }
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
