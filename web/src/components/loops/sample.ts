import type { Loops } from "./types";

/** Made-up numbers for the sample profile, in the shape of GET /loops. */
export const SAMPLE_LOOPS: Loops = {
  days: 30,
  min_n: 5,
  first_to_know: { n: 14, counted: 12, had_first: 9, missed: 3, had_first_share: 0.75, lead_median_h: 9.6, backlog: 2, enough: true },
  right_for_you: { shown: 48, kept: 11, kept_share: 0.23, skips: 20, wrong_level: 3, wrong_level_share: 0.15, enough: true },
  never_invents: { versions: 3, refused: 0, sentences: 1, flagged: 0, enough: false },
};
