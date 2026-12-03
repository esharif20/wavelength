import type { TailoredBullet } from "./jobtypes";
import type { Weights } from "./types";

/** Same one-line estimate the tailor editor shows ("N lines, budget M"). */
export const linesOf = (s: string) => Math.ceil(s.length / 95);

/** The job's top requirements the spider draws, each a spoke named r0, r1, ... */
export const SPIDER_MAX = 8;
export const spokeId = (i: number) => `r${i}`;

/**
 * JR-47: pick one already-written ladder step per bullet from the spoke weights. No model call: a step's score is
 * the sum of the weights of the requirements it addresses (negative weights count as 0). Steps the truth guard
 * rejects, and steps over the bullet's line budget, are never picked. Ties go to the step closest to your own
 * wording, so a spider at rest changes nothing. Returns the editor's choices: a step number, or null for "keep my original".
 */
export function pickSteps(bullets: TailoredBullet[], w: Weights, spokes = SPIDER_MAX): Record<string, number | null> {
  const out: Record<string, number | null> = {};
  for (const b of bullets) {
    let best = 0, bestScore = 0;
    b.ladder.forEach((s, k) => {
      if (k === 0 || !s.guard.ok || !s.guard.claim_ok) return;
      if (b.lines_budget > 0 && linesOf(s.text) > b.lines_budget) return;
      const score = (s.addresses ?? []).reduce((sum, i) => sum + (i < spokes ? Math.max(0, w[spokeId(i)] ?? 0) : 0), 0);
      if (score > bestScore + 1e-9) { best = k; bestScore = score; }
    });
    out[b.bullet_id] = best > 0 ? best : null;
  }
  return out;
}
