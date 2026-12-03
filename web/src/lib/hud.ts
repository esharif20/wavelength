// Adapted from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/future-hud.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: the knob's radial graduations (GRADUATIONS, NUMBERED_EVERY,
// numeralOf) are laid along a straight track as fractions 0..1 instead of angles on a fan; no SVG is built here.

/** Minor marks across the whole track. */
export const GRADUATIONS = 40;
/** Every tenth mark is major and carries a numeral. */
export const NUMBERED_EVERY = 10;

/** A value as Spaceship prints it: two decimals, no leading zero (".63"), "1.0" at one, "0" at zero. */
export function numeralOf(v: number) {
  if (v >= 1) return "1.0";
  if (Math.abs(v) < 0.005) return "0";
  return v.toFixed(2).replace(/^(-?)0(?=\.)/, "$1");
}

/** Each graduation's place along the track (0..1); majors carry the numeral of the value there. */
export function graduationsOf(min: number, max: number): { at: number; major: boolean; label?: string }[] {
  return Array.from({ length: GRADUATIONS + 1 }, (_, i) => {
    const at = i / GRADUATIONS, major = i % NUMBERED_EVERY === 0;
    return { at, major, ...(major ? { label: numeralOf(min + at * (max - min)) } : {}) };
  });
}

/** Which major section (0..GRADUATIONS/NUMBERED_EVERY) a fraction of the track is in, for the major-tick sound. */
export const majorOf = (at: number) => Math.floor(Math.min(1, Math.max(0, at)) * (GRADUATIONS / NUMBERED_EVERY) + 1e-9);
