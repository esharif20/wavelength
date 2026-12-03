// placeInRightMargin is ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/margin-pins.ts),
// MIT License, Copyright (c) 2026 Sun. See web/NOTICE. Changes: positions are relative to the note's own box
// (a `top` per pin) rather than page points, the gutter width is passed in, and labels are not resized.
// The pin model below (pinsOf) is Wavelength's: requirement pins from the bge scores in the draws events.
import type { CoverState } from "./cover";

/** Space between stacked pins. */
const GAP_PX = 8;

/** A pin to place level with `anchor`: the top of its sentence, in the note's coordinates; `height` is the pin's own. */
export interface MarginPin { anchor: number; height: number }

/**
 * Stacks each pin level with its sentence, pushing later ones down so they never overlap. Returns each pin's top,
 * in the order given.
 */
export function placeInRightMargin(pins: MarginPin[]): number[] {
  const tops: number[] = [];
  let bottom = -Infinity;
  const order = pins.map((_, i) => i).sort((a, b) => pins[a].anchor - pins[b].anchor);
  for (const i of order) {
    const top = Math.max(pins[i].anchor, bottom + GAP_PX);
    bottom = top + pins[i].height;
    tops[i] = top;
  }
  return tops;
}

/** bge-small cosine at which a sentence counts as addressing a requirement (the draws threshold is 0.67 for a CV
 *  bullet, which restates more closely than a requirement is answered). */
export const PIN_MIN = 0.6;

/** open: no sentence addresses it yet. pending: a sentence does, its claim check not back. met: checked and supported.
 *  unsupported: the check could not find the claim in the CV or the ad. */
export type PinState = "open" | "pending" | "met" | "unsupported";
export interface Pin { req: number; text: string; state: PinState; sentence?: number; score?: number }

/** One pin per requirement, at the first shown sentence (before `scrubFrom`) that addresses it best. */
export function pinsOf(state: CoverState, scrubFrom: number | null): Pin[] {
  const reqs = state.requirements ?? [];
  return reqs.map((text, r) => {
    let best: { sentence: number; score: number } | undefined;
    for (const [k, d] of Object.entries(state.draws ?? {})) {
      const i = Number(k), s = d.reqs?.[r];
      if (s === undefined || s < PIN_MIN || (scrubFrom !== null && i >= scrubFrom)) continue;
      if (!best || s > best.score + 0.05 || (Math.abs(s - best.score) <= 0.05 && i < best.sentence)) best = { sentence: i, score: s };
    }
    if (!best) return { req: r, text, state: "open" };
    const checked = state.checked?.[best.sentence];
    const st: PinState = !checked ? "pending" : state.unsupported[best.sentence] ? "unsupported" : "met";
    return { req: r, text, state: st, sentence: best.sentence, score: best.score };
  });
}
