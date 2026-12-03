// "How picky" as a rank (lane jobs' calibrated bars): the bar is the k-th best score of the profile's month.
// GET /profile pick_k: 0 or missing = the default 60, -1 = a manual bar (threshold set by hand), else 1..500.

export const PICK_DEFAULT = 60, PICK_MAX = 500, PICK_MANUAL = -1;

/** The profile's k, with 0 or missing read as the default. Manual stays -1. */
export const pickOf = (k: number | undefined): number => (!k ? PICK_DEFAULT : k);

/** The dial runs Broad (0) to Picky (1) on a log scale, so 1..10 a month gets as much travel as 100..500. */
export const kToDial = (k: number): number => 1 - Math.log(Math.max(1, Math.min(PICK_MAX, k))) / Math.log(PICK_MAX);
export const dialToK = (v: number): number => Math.max(1, Math.min(PICK_MAX, Math.round(Math.exp((1 - v) * Math.log(PICK_MAX)))));

/** k a month as a daily rate: "about 2 a day", "about 1 every 3 days". */
export function perDay(k: number): string {
  const n = k / 30;
  if (n >= 10) return `about ${Math.round(n)} a day`;
  if (n >= 1) return `about ${+n.toFixed(1)} a day`;
  const every = Math.round(30 / k);
  return every <= 1 ? "about 1 a day" : `about 1 every ${every} days`;
}
