// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/left-rail.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: only the meter math is kept (litOf, withContrast, sCurve), as
// pure functions over a list of scores; the DOM rail itself is a React component (cover/FocusRail.tsx), and the
// one-segment-per-step animation is dropped (it cost frames at 6x CPU).

/** Each meter has this many steps of strength. */
export const SEGMENTS = 10;
/** Closer scores are too likely noise to stretch apart. */
const MIN_STRETCHED_RANGE = 0.1;
const CONTRAST = 2.5;

/** A scored row lights at least one segment, so the weakest still reads as measured, unlike a row nothing scored. */
export function litOf(strength: number | undefined) {
  return strength === undefined ? 0 : 1 + Math.round(strength * (SEGMENTS - 1));
}

/** Stretches the scores to fill 0 to 1, then pushes them toward the ends, so the strongest and weakest stand apart even
 *  when bge scores them closely. */
export function withContrast(strengths: number[]) {
  if (!strengths.length) return [];
  const min = Math.min(...strengths);
  const range = Math.max(...strengths) - min;
  return strengths.map((s) => sCurve(range > MIN_STRETCHED_RANGE ? (s - min) / range : Math.min(1, Math.max(0, s))));
}

function sCurve(x: number) {
  return x ** CONTRAST / (x ** CONTRAST + (1 - x) ** CONTRAST);
}
