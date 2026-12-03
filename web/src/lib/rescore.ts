import type { Weights } from "./types";

/** Weight-independent dot products for one Subscription (b) and its Concepts (d_i), in `ids` order. */
export interface SubDots { bb: number; bd: number[]; dd: number[][]; add?: boolean[] }
/** Per Event: e.b and e.d_i; mix is [e.cv, e.target] when the profile blends a target role. */
export interface EventDots { eb: number; ed: number[]; mix?: [number, number] }
/**
 * A profile's CV and target parts (GET /inbox `mix`): its base is m/|m| with m = (1-s)cv + s.target.
 * bd_cv and bd_t are cv.d_i and target.d_i in `ids` order.
 */
export interface MixDots { stretch: number; cc: number; tt: number; ct: number; bd_cv: number[]; bd_t: number[] }

/**
 * The dots as they would be with the base blended at `stretch`, so a Stretch drag re-ranks live:
 * rescore(ids, ...rebase(sub, mix, ev, s), w). Mirrors services/api/internal/steer Rebase. Own spokes'
 * directions are set against the saved base, so their part is approximate until the save.
 */
export function rebase(sub: SubDots, mix: MixDots, ev: EventDots, stretch: number): [SubDots, EventDots] {
  const a = 1 - stretch, b = stretch;
  const n2 = a * a * mix.cc + b * b * mix.tt + 2 * a * b * mix.ct;
  const n = Math.sqrt(Math.max(n2, 1e-12));
  const bd = sub.bd.map((_, i) => (a * (mix.bd_cv[i] ?? 0) + b * (mix.bd_t[i] ?? 0)) / n);
  const eb = ev.mix ? (a * ev.mix[0] + b * ev.mix[1]) / n : ev.eb;
  return [{ ...sub, bb: n2 / (n * n), bd }, { ...ev, eb }];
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
