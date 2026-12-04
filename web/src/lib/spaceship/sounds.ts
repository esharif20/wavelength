// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/sound/sounds.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. The writer's sounds, every voice as Spaceship chose it. Changes: each sound
// records its cue name (tests read lib/sound/engine `heard`), and the box sounds wait for the focus boxes.
import { cue, panAt, play, prewarm, startBed, type Sound, type Voice } from "../sound/engine"

/**
 * The text app's sounds, as chosen on extra/soundboard.html. Every function takes the page x the sound comes from, for stereo pan.
 * The hand clicks (filtered-noise transients); the model speaks in FM blips; a settled state ends on a plain sine. Pitches share one E-major pentatonic scale.
 * Text generation itself is silent: it starts and stops too often to be worth hearing.
 */

/** Must match `--pin` in the page styles: a pinned knob's travel to the margin, after which its sound lands. */
const PIN_TRAVEL_SECONDS = 0.6
/**
 * Words the knob reveals or removes tick one by one, like the detents of a ratchet: ticks fall `WORD_GAP_MS` apart, closing up to
 * `MIN_WORD_GAP_MS` when a long stride would otherwise run behind the hand, never closer, so each tick stays distinct. The queue never runs
 * more than `MAX_WORD_LAG_MS` behind the hand: a long stride plays at most seven, and a move that finds the queue full replaces what is not yet heard.
 */
const WORD_GAP_MS = 30
const MIN_WORD_GAP_MS = 25
const MAX_WORD_LAG_MS = 160
/** Boxes revealed together still sound one after another, this far apart. */
const CASCADE_GAP_MS = 45
const PENTATONIC = [1, 9 / 8, 5 / 4, 3 / 2, 5 / 3]

/** note(0) = E4, note(5) = E5, note(10) = E6, note(15) = E7. */
const note = (degree: number) => 329.63 * 2 ** Math.floor(degree / 5) * PENTATONIC[((degree % 5) + 5) % 5]
const click = (f: number, gain: number, more: Partial<Voice> = {}): Voice => ({ filter: "bandpass", f, q: 3, decay: 0.005, gain, ...more })
const at = (x: number, voices: Voice[]) => play(voices.map((voice) => ({ pan: panAt(x), ...voice })))
/** The hold sweep's voices: soft pips climbing over `seconds`, then a thump and a click as the fan menu opens. */
const holdSweepVoices = (seconds: number): Voice[] => [
  ...[5, 7, 8, 9, 10].map((degree, i): Voice => ({
    f: note(degree),
    attack: 0.003,
    decay: 0.02,
    gain: 0.015 + i * 0.008,
    wet: 0.15,
    delay: seconds * 0.88 * Math.sqrt(i / 5),
  })),
  { f: 110, to: 60, glide: 0.05, attack: 0.003, decay: 0.06, gain: 0.2, wet: 0.2, delay: seconds },
  click(1800, 0.08, { decay: 0.004, wet: 0.2, delay: seconds }),
]
// The hold sweep starts inside a press: its voices are built ahead (after the first gesture), not in that frame.
prewarm(holdSweepVoices(1))
const latch = (x: number, first: number, second: number, gains: [number, number]) => at(x, [click(first, gains[0]), click(second, gains[1], { delay: 0.012 })])

/** All 0 to 1, but `x`, the page x. */
export type DragBed = { move(position: number, strength: number, speed: number, x: number): void; stop(): void }

/** When the next word tick may sound; and the batches queued, with when each tick sounds, which give way when a new move finds no room. */
let nextWordAt = -Infinity
let wordTicks: { sound: Sound; times: number[] }[] = []
let cascadeAt = -Infinity

const raw = {
  /** The pointer enters the main knob. */
  knobHover: (x: number) => at(x, [{ filter: "highpass", f: 6500, q: 0.7, decay: 0.008, gain: 0.1 }]),
  knobGrab: (x: number) => latch(x, 2200, 3200, [0.35, 0.25]),
  knobRelease: (x: number) => latch(x, 3200, 2200, [0.25, 0.3]),

  /** The dragged caret crosses `count` words: forward reveals them, back removes them, one tick each. The most frequent sound, so the quietest; softer the faster the drag. */
  word(direction: number, count: number, speed: number, x: number) {
    const now = performance.now()
    let start = Math.max(now, nextWordAt)
    // The latest move matters most: when the queue has no room for it, the backlog not yet heard gives way,
    // and the new ticks follow the last one heard no closer than any two ticks, so none fuse into one click.
    if (start - now > MAX_WORD_LAG_MS - MIN_WORD_GAP_MS) {
      const heard = wordTicks.flatMap(({ times }) => times.filter((time) => time <= now))
      wordTicks.forEach(({ sound }) => sound.stop())
      wordTicks = []
      start = Math.max(now, ...heard.map((time) => time + MIN_WORD_GAP_MS))
    }
    wordTicks = wordTicks.filter(({ times }) => times.at(-1)! > now)
    const room = now + MAX_WORD_LAG_MS - start
    const gap = Math.max(MIN_WORD_GAP_MS, Math.min(WORD_GAP_MS, room / count))
    const ticks = Math.min(count, Math.floor(room / gap) + 1)
    const tick: Voice = { filter: "bandpass", f: direction > 0 ? 2400 : 1800, q: 2, decay: 0.003, gain: 0.1 * (1 - 0.3 * clamp01(speed)) }
    const times = Array.from({ length: ticks }, (_, i) => start + i * gap)
    wordTicks.push({
      sound: at(
        x,
        times.map((time) => ({ ...tick, delay: (time - now) / 1000 })),
      ),
      times,
    })
    nextWordAt = start + ticks * gap
  },

  /** The hold sweep, lasting `seconds`: soft pips climbing, then a thump when it completes and the fan menu opens. Stop it if the hold is cancelled. */
  holdSweep: (x: number, seconds: number): Sound => at(x, holdSweepVoices(seconds)),

  /** A dashed future knob appears; `remove` mirrors it. */
  spawn: (x: number) =>
    at(x, [
      { filter: "highpass", f: 5000, decay: 0.006, gain: 0.18 },
      { filter: "highpass", f: 5000, decay: 0.006, gain: 0.18, delay: 0.045 },
      { f: note(12), decay: 0.03, gain: 0.05, delay: 0.045 },
    ]),

  /** Every deletion: a box, a future knob, a pinned knob undone. */
  remove: (x: number) =>
    at(x, [
      { filter: "highpass", f: 5000, decay: 0.006, gain: 0.18 },
      { filter: "highpass", f: 3500, decay: 0.006, gain: 0.12, delay: 0.04 },
    ]),

  /** The `index`th box of an expansion arrives; each sounds a step higher. */
  boxRevealed(index: number, x: number) {
    const now = performance.now()
    cascadeAt = Math.max(now, cascadeAt + CASCADE_GAP_MS)
    at(x, [{ f: note(8 + Math.min(index, 5) * 2), decay: 0.03, gain: 0.07, delay: (cascadeAt - now) / 1000 }])
  },

  /** Every box and future knob detached at once. */
  collapse: (x: number) =>
    at(
      x,
      [12, 9, 5].map((degree, i) => ({ f: note(degree), decay: 0.03, gain: 0.07, delay: i * 0.035 })),
    ),

  /** Holds while a future knob waits for its menu; stop it when the menu arrives. */
  menuLoading: (x: number): Sound => at(x, [{ f: 1320, lfoRate: 14, lfoDepth: 180, attack: 0.02, hold: 10, decay: 0.05, gain: 0.02 }]),
  menuReady: (x: number) => at(x, [{ f: note(15), index: 2, decay: 0.06, gain: 0.07 }]),
  menuFailed: (x: number) =>
    at(x, [
      { f: 196, wave: "square", decay: 0.05, gain: 0.025 },
      { f: 196, wave: "square", decay: 0.05, gain: 0.025, delay: 0.08 },
    ]),

  /** While choosing, the knob enters another dimension's sector; each sector has its own pitch. */
  candidate: (index: number, x: number) => at(x, [click(2400, 0.12, { decay: 0.003 }), { f: note(5 + index * 2), decay: 0.02, gain: 0.06 }]),
  /** The knob is carried through the gate and takes the dimension. */
  take: (x: number) =>
    at(x, [
      click(1800, 0.3),
      click(3000, 0.2, { delay: 0.01 }),
      { f: note(10), decay: 0.04, gain: 0.08, delay: 0.015 },
      { f: note(14), decay: 0.08, gain: 0.07, delay: 0.05 },
    ]),
  /** Tuning a scale, the knob crosses one of the rim's graduations: the pitch rises across the fan, major ones louder with a click. */
  graduation(fraction: number, isMajor: boolean, x: number) {
    const voices: Voice[] = [{ f: 330 * 2 ** (fraction * 2), decay: 0.012, gain: isMajor ? 0.07 : 0.03 }]
    if (isMajor) voices.push(click(2400, 0.2))
    at(x, voices)
  },
  /** Tuning a choice, the knob enters another option's sector. */
  sector: (index: number, x: number) => at(x, [click(1800, 0.3), { f: note(5 + index * 3), decay: 0.04, gain: 0.07 }]),
  /** The knob crosses a step of strength, `step` of `steps`; louder the stronger, with a body at full strength. */
  ruler(step: number, steps: number, x: number) {
    const voices: Voice[] = [click(2000, 0.06 + (step / steps) * 0.3, { decay: 0.004 })]
    if (step === steps) voices.push({ f: 110, decay: 0.04, gain: 0.25 })
    at(x, voices)
  },
  /** Clicks for as long as a future knob is dragged: faster the stronger, higher further across the fan, louder the faster it moves. */
  bed(position: number, strength: number, x: number): DragBed {
    const bed = startBed({ position, strength, speed: 0, pan: panAt(x) })
    return { move: (position, strength, speed, x) => bed.set({ position, strength, speed, pan: panAt(x) }), stop: bed.stop }
  },
  /** A tuned knob is dropped and the model starts measuring it: the hand hands off. */
  handOff: (x: number) => at(x, [click(3000, 0.2), click(2000, 0.25, { delay: 0.012 }), { f: note(10), index: 1.2, decay: 0.04, gain: 0.06, delay: 0.04 }]),
  /** A realization score arrives; the pitch is the score. */
  realized: (confidence: number, x: number) => at(x, [{ f: note(5 + Math.round(confidence * 10)), index: 1.2, decay: 0.04, gain: 0.06 }]),
  /** A realized knob lands in its margin pin: two notes resolving upward. */
  pin: (x: number) =>
    at(x, [
      { f: note(13), attack: 0.003, decay: 0.1, gain: 0.06, delay: PIN_TRAVEL_SECONDS },
      { f: note(15), attack: 0.003, decay: 0.3, gain: 0.07, delay: PIN_TRAVEL_SECONDS + 0.07 },
    ]),

  boxHover: (x: number) => at(x, [{ filter: "highpass", f: 7000, q: 0.7, decay: 0.006, gain: 0.08 }]),
  boxGrab: (x: number) => latch(x, 2000, 2800, [0.3, 0.2]),
  /** A dragged box's keyword moves to another word. */
  boxHop: (x: number) => at(x, [click(2800, 0.25, { decay: 0.004 })]),
  boxDrop: (x: number) => latch(x, 2800, 2000, [0.2, 0.25]),
  /** A text selection becomes a box. */
  boxCreate: (x: number) =>
    at(x, [click(2400, 0.2), { f: note(10), decay: 0.03, gain: 0.07, delay: 0.01 }, { f: note(14), decay: 0.04, gain: 0.06, delay: 0.05 }]),

  // Cover v4 (owner 19:20Z, the Sound section): one short synthesised cue per cover action.
  /** A sentence locked: a low latch closing. */
  lock: (x: number) => at(x, [click(900, 0.12, { decay: 0.006 }), { f: note(2), decay: 0.05, gain: 0.05, delay: 0.02 }]),
  /** A lock opened: the latch, higher and lighter. */
  unlock: (x: number) => at(x, [click(1400, 0.08, { decay: 0.004 }), { f: note(7), decay: 0.04, gain: 0.04, delay: 0.02 }]),
  /** A change taken in (a lean, an aim, an ending): two notes up. */
  accept: (x: number) => at(x, [{ f: note(10), decay: 0.05, gain: 0.06 }, { f: note(12), decay: 0.12, gain: 0.06, delay: 0.06 }]),
  /** A change refused or undone: two notes down. */
  reject: (x: number) => at(x, [{ f: note(7), decay: 0.05, gain: 0.05 }, { f: note(4), decay: 0.1, gain: 0.05, delay: 0.06 }]),
  /** Flipping between in-place variants: one soft tick, pitched by the slot. */
  variantFlip: (slot: number, x: number) => at(x, [click(1600 + 200 * slot, 0.07, { decay: 0.004 })]),
  /** A span's evidence swapped in. */
  evidenceSwap: (x: number) => at(x, [click(2000, 0.08), { f: note(11), decay: 0.06, gain: 0.05, delay: 0.03 }]),
  /** A claim the check could not back. */
  claimFlagged: (x: number) => at(x, [{ wave: "square", f: 220, decay: 0.04, gain: 0.025 }]),
  /** A flagged claim now backed. */
  claimCleared: (x: number) => at(x, [{ f: note(13), decay: 0.06, gain: 0.04 }]),
  /** A rewrite finished landing in the letter. */
  rewriteLanded: (x: number) => at(x, [{ f: note(10), decay: 0.08, gain: 0.05 }, { f: note(15), decay: 0.2, gain: 0.045, delay: 0.08 }]),
  /** A limit reached (letters, or live rewrites paused). */
  limitReached: (x: number) => at(x, [{ wave: "square", f: 196, decay: 0.06, gain: 0.03 }, { wave: "square", f: 147, decay: 0.1, gain: 0.03, delay: 0.08 }]),
}

/** Cover v4: at most one of these cues per 60 ms (the Sound section), so a burst of events is one sound. */
const SPACED = new Set(["lock", "unlock", "accept", "reject", "variantFlip", "evidenceSwap", "claimFlagged", "claimCleared", "rewriteLanded", "limitReached"])
export const SOUND_GAP_MS = 60
let lastSpaced = -Infinity
const spaced = (name: string) => {
  if (!SPACED.has(name)) return true
  const now = performance.now()
  if (now - lastSpaced < SOUND_GAP_MS) return false
  lastSpaced = now
  return true
}

type Raw = typeof raw
/** Every sound names its cue first: off, it plays nothing (and returns a silent Sound or bed where one is expected). */
export const sounds = Object.fromEntries(
  Object.entries(raw).map(([name, f]) => [name, (...args: unknown[]) => (spaced(name) && cue(name) ? (f as (...a: unknown[]) => unknown)(...args) : SILENT_OF[name as keyof Raw])]),
) as Raw
const SILENT_SOUND: Sound = { stop() {} }
const SILENT_OF: Partial<Record<keyof Raw, unknown>> = { holdSweep: SILENT_SOUND, menuLoading: SILENT_SOUND, bed: { move() {}, stop() {} } }

function clamp01(value: number) {
  return Math.min(1, Math.max(0, value))
}
