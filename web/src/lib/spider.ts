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

/** JR-68c: the editor's alternative per rung, keyed `${bullet_id}:${step}`; absent = the rung's first (its best fit). */
export type Alts = Record<string, number>;
export const altKey = (id: string, k: number) => `${id}:${k}`;

/** The rung as shown: its chosen alternative when one is picked, else the rung itself. No network. */
export function rungAt(b: TailoredBullet, k: number, alts: Alts): TailoredBullet["ladder"][number] {
  const r = b.ladder[k];
  const opts = r?.alternatives ?? [];
  const j = alts[altKey(b.bullet_id, k)] ?? 0;
  return j > 0 && j < opts.length ? opts[j] : r;
}

/** Cycles a rung's alternatives by `by` (wrapping), or returns `alts` unchanged when the rung has fewer than two. */
export function cycleAlt(b: TailoredBullet, k: number, alts: Alts, by: number): Alts {
  const n = b.ladder[k]?.alternatives?.length ?? 0;
  if (n < 2) return alts;
  const key = altKey(b.bullet_id, k);
  return { ...alts, [key]: (((alts[key] ?? 0) + by) % n + n) % n };
}

/** The render request's `alts`: for each bullet with a chosen step, which alternative (only non-first ones are sent). */
export function altsFor(choices: Record<string, number>, alts: Alts): Record<string, number> {
  const out: Record<string, number> = {};
  for (const [id, k] of Object.entries(choices)) if ((alts[altKey(id, k)] ?? 0) > 0) out[id] = alts[altKey(id, k)];
  return out;
}

type Rung = TailoredBullet["ladder"][number];
const passes = (r: Rung | undefined) => !!r && r.guard.ok && r.guard.claim_ok;

/**
 * e2e-live #8: a refused rung holds only the original text, which read as "the job end is your original".
 * Show the nearest lower rung that passed every check instead (rung 0, your own wording, always does),
 * and hand back the refused rung so the editor can say what was refused and why.
 */
export function shownRung(b: TailoredBullet, k: number): { at: number; refused: Rung | null } {
  if (k <= 0 || passes(b.ladder[k])) return { at: k, refused: null };
  let i = k - 1;
  while (i > 0 && !passes(b.ladder[i])) i--;
  return { at: i, refused: b.ladder[k] };
}

/** Why a rung was refused, in a few plain words. */
export function refusedWhy(g: Rung["guard"]): string {
  const said = g.unsupported ?? [];
  if (said.length) return `it adds ${said.map((x) => `“${x}”`).join(", ")}`;
  if (!g.ok && g.new_tokens.length) return `it adds ${g.new_tokens.join(", ")}, which isn't in your CV`;
  if (g.reasons?.includes("over_budget")) return "it runs past the bullet's line budget";
  return "it claims more than your bullet";
}
