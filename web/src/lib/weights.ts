import type { Concept, Weights } from "./types";

/** w_i is kept in [-max_weight_i, +max_weight_i]; the api would reject anything outside. */
export function clampWeight(c: Concept, w: number): number {
  const m = c.max_weight;
  return Math.max(-m, Math.min(m, w));
}

/** Round to 2 dp so keyboard steps and drags don't accumulate float noise in the PATCH body. */
export function roundWeight(w: number): number {
  return Math.round(w * 100) / 100;
}

/** Drop zero weights: an absent Concept and a zero weight are the same steered vector. */
export function compactWeights(w: Weights): Weights {
  return Object.fromEntries(Object.entries(w).filter(([, v]) => v !== 0));
}
