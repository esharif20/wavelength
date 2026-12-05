// One 0 to 100 match number for every score that has a bar: 60 is the bar itself, so 60 or more always means "clears
// your bar". The raw cosines differ per surface (a search query sits near 0.45, a job against a CV near 0.7), but each
// has its own bar, so the number reads the same everywhere.

/** The bar's place on the scale. */
export const FIT_BAR = 60;
/** How far above or below the bar a cosine must be to reach 100 or 0. */
export const FIT_SPAN = 0.2;

/** cos against bar as 0 to 100: bar is 60, bar + 0.2 is 100, bar - 0.2 is 0, clamped and rounded. */
export function fitScore(cos: number, bar: number): number {
  const d = cos - bar;
  const v = d >= 0 ? FIT_BAR + (d / FIT_SPAN) * (100 - FIT_BAR) : FIT_BAR + (d / FIT_SPAN) * FIT_BAR;
  return Math.round(Math.max(0, Math.min(100, v)));
}

/** A score against its bar in plain words. */
export function fitWords(cos: number, bar: number): string {
  const f = fitScore(cos, bar);
  if (f >= 80) return "Well above your bar";
  if (f >= FIT_BAR) return "Clears your bar";
  if (f >= 50) return "Just below your bar";
  return "Below your bar";
}
