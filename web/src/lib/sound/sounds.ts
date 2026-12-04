// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/sound/sounds.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. The voices and the word-tick queue are Spaceship's; the cue names
// are Wavelength's real events, each mapped to the Spaceship sound that means the same thing.
import { cue, panAt, play, type Sound, type Voice } from "./engine";

/** Word ticks: 30 ms apart, closing to 25 ms when a burst would lag the text, never more than 160 ms behind. */
const WORD_GAP_MS = 30;
const MIN_WORD_GAP_MS = 25;
const MAX_WORD_LAG_MS = 160;
const PENTATONIC = [1, 9 / 8, 5 / 4, 3 / 2, 5 / 3];

/** note(0) = E4, note(5) = E5, note(10) = E6, note(15) = E7. */
const note = (degree: number) => 329.63 * 2 ** Math.floor(degree / 5) * PENTATONIC[((degree % 5) + 5) % 5];
const click = (f: number, gain: number, more: Partial<Voice> = {}): Voice => ({ filter: "bandpass", f, q: 3, decay: 0.005, gain, ...more });
const at = (x: number, voices: Voice[]) => play(voices.map((voice) => ({ pan: panAt(x), ...voice })));
const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
/** The horizontal centre of an element, for stereo pan; the page centre when there is none. */
export const xOf = (el?: Element | null) => { const r = el?.getBoundingClientRect(); return r && r.width ? r.left + r.width / 2 + scrollX : innerWidth / 2 + scrollX; };

let nextWordAt = -Infinity;
let wordTicks: { sound: Sound; times: number[] }[] = [];

export const sounds = {
  /** `count` streamed words landed (Spaceship's word tick). The most frequent sound, so the quietest. */
  words(count: number, x: number) {
    if (count <= 0 || !cue("words")) return;
    const now = performance.now();
    let start = Math.max(now, nextWordAt);
    // When the queue has no room, the backlog not yet heard gives way to the newest words.
    if (start - now > MAX_WORD_LAG_MS - MIN_WORD_GAP_MS) {
      const heardTimes = wordTicks.flatMap(({ times }) => times.filter((t) => t <= now));
      wordTicks.forEach(({ sound }) => sound.stop());
      wordTicks = [];
      start = Math.max(now, ...heardTimes.map((t) => t + MIN_WORD_GAP_MS));
    }
    wordTicks = wordTicks.filter(({ times }) => times[times.length - 1] > now);
    const room = now + MAX_WORD_LAG_MS - start;
    const gap = Math.max(MIN_WORD_GAP_MS, Math.min(WORD_GAP_MS, room / count));
    const ticks = Math.min(count, Math.floor(room / gap) + 1);
    const tick: Voice = { filter: "bandpass", f: 2400, q: 2, decay: 0.003, gain: 0.1 };
    const times = Array.from({ length: ticks }, (_, i) => start + i * gap);
    wordTicks.push({ sound: at(x, times.map((t) => ({ ...tick, delay: (t - now) / 1000 }))), times });
    nextWordAt = start + ticks * gap;
  },

  /** The tailor slider crosses a ladder step, `step` of `steps` (Spaceship's ruler): louder toward the job. */
  step(step: number, steps: number, x: number) {
    if (!cue("step")) return;
    const voices: Voice[] = [click(2000, 0.06 + (step / steps) * 0.3, { decay: 0.004 })];
    if (step === steps) voices.push({ f: 110, decay: 0.04, gain: 0.25 });
    at(x, voices);
  },

  /** A ladder finished writing (Spaceship's pin: two notes resolving upward). */
  ladderReady(x: number) {
    if (!cue("ladderReady")) return;
    at(x, [
      { f: note(13), attack: 0.003, decay: 0.1, gain: 0.06 },
      { f: note(15), attack: 0.003, decay: 0.3, gain: 0.07, delay: 0.07 },
    ]);
  },

  /** A rewrite the guard rejects (Spaceship's failed menu: two low square blips). */
  rejected(x: number) {
    if (!cue("rejected")) return;
    at(x, [
      { f: 196, wave: "square", decay: 0.05, gain: 0.025 },
      { f: 196, wave: "square", decay: 0.05, gain: 0.025, delay: 0.08 },
    ]);
  },

  /** A job arrives in the inbox; the pitch is its score (Spaceship's realized score). */
  jobArrived(score: number, x: number) {
    if (!cue("jobArrived")) return;
    at(x, [{ f: note(5 + Math.round(clamp01(score) * 10)), index: 1.2, decay: 0.04, gain: 0.06 }]);
  },

  /** A tab or stage switched (Spaceship's menu sector): pitch by the tab's index. */
  sector(index: number, x: number) {
    if (!cue("sector")) return;
    at(x, [click(1400 + index * 260, 0.08, { decay: 0.006 })]);
  },

  /** Something opened or added (a dial, the writer): a short rising pair. */
  spawn(x: number) {
    if (!cue("spawn")) return;
    at(x, [{ f: note(8), attack: 0.002, decay: 0.05, gain: 0.05 }, { f: note(10), attack: 0.002, decay: 0.08, gain: 0.05, delay: 0.04 }]);
  },

  /** Something removed or skipped: a short falling pair. */
  remove(x: number) {
    if (!cue("remove")) return;
    at(x, [{ f: note(8), attack: 0.002, decay: 0.05, gain: 0.045 }, { f: note(5), attack: 0.002, decay: 0.08, gain: 0.045, delay: 0.04 }]);
  },

  /** A handle is taken or let go (Spaceship's knob latch): softer on release. */
  latch(down: boolean, x: number) {
    if (!cue(down ? "grab" : "release")) return;
    at(x, [click(down ? 900 : 700, down ? 0.07 : 0.045, { decay: 0.004 })]);
  },

  /** A version accepted onto the CV (a lock): a bright rising fifth. */
  accept(x: number) {
    if (!cue("accept")) return;
    at(x, [{ f: note(10), attack: 0.002, decay: 0.06, gain: 0.05 }, { f: note(13), attack: 0.002, decay: 0.12, gain: 0.055, delay: 0.05 }]);
  },

  /** Your wording kept instead of the job's: a soft low knock. */
  reject(x: number) {
    if (!cue("reject")) return;
    at(x, [{ f: note(3), attack: 0.002, decay: 0.07, gain: 0.05 }, click(500, 0.04, { decay: 0.004 })]);
  },

  /** A decision undone or reset (the lock released): a falling pair, softer than accept. */
  unlock(x: number) {
    if (!cue("unlock")) return;
    at(x, [{ f: note(13), attack: 0.002, decay: 0.05, gain: 0.04 }, { f: note(10), attack: 0.002, decay: 0.08, gain: 0.04, delay: 0.04 }]);
  },

  /** Another wording of the same step (a variant flip): two quick clicks. */
  variant(x: number) {
    if (!cue("variant")) return;
    at(x, [click(1800, 0.06), click(2200, 0.05, { delay: 0.035 })]);
  },

  /** The evidence shown changed (a requirement lit or cleared its bullets): a single glassy ping. */
  evidence(on: boolean, x: number) {
    if (!cue("evidence")) return;
    at(x, [{ f: note(on ? 12 : 9), index: 0.8, attack: 0.002, decay: 0.09, gain: 0.045 }]);
  },

  /** A flagged claim cleared (the shown version passes again): one note up from the rejected blip. */
  cleared(x: number) {
    if (!cue("cleared")) return;
    at(x, [{ f: 294, wave: "triangle", decay: 0.06, gain: 0.04 }]);
  },

  /** A rewrite landed while the ladder is written: a quiet high tick. */
  landed(x: number) {
    if (!cue("landed")) return;
    at(x, [{ f: note(11), attack: 0.002, decay: 0.05, gain: 0.04 }]);
  },

  /** A limit reached (the end of a bar, a page overflowing): a low muted thud. */
  limit(x: number) {
    if (!cue("limit")) return;
    at(x, [{ f: 98, decay: 0.06, gain: 0.22 }, click(300, 0.04, { decay: 0.004 })]);
  },
};
