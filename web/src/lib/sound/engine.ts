// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/sound/engine.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: storage key, sound on unless switched off (owner's call),
// a listener set for the toggle, and a test hook that records cues instead of
// needing an AudioContext.
/**
 * Short synthesized sounds on native Web Audio nodes. The nodes render on the audio thread; the page only builds a handful per sound
 * and disconnects them when they end, so sound costs the main thread microseconds per event.
 */

import { pageScroll } from "../spaceship/boxes";
const MASTER_VOLUME = 0.7
/** Beyond this many sounding voices new ones are dropped, so a burst of events cannot pile up work. */
const MAX_VOICES = 48
/** Pan never reaches a hard side. */
const PAN_WIDTH = 0.85
/** A small dark room: decaying noise whose highs die faster than its lows. */
const REVERB_SECONDS = 0.9
const NOISE_SECONDS = 2
const SILENCE = 1e-4
/** Time constant of the fade when a sound is cut short. */
const CUT_SECONDS = 0.012
const STORAGE_KEY = "wl-sound"
/** The bed's clicks are scheduled this far ahead on the audio clock, topped up every tick, so main-thread stalls do not make them stutter. */
const BED_LOOKAHEAD_SECONDS = 0.1
const BED_TICK_MS = 25
/** The bed counts the pointer as resting once its speed has not been updated for this long. */
const BED_SPEED_HOLD_MS = 90

/**
 * One sound: a tone (FM when `index` is set), or filtered white noise when `filter` is set.
 * Times are in seconds from now. The level rises linearly over `attack`, stays for `hold`, then falls exponentially to silence over `decay`.
 */
export type Voice = {
  /** Oscillator frequency, or the noise filter's frequency. */
  f: number
  /** Glides `f` exponentially to this over `glide`, by default the whole voice. */
  to?: number
  glide?: number
  wave?: "sine" | "triangle" | "square"
  filter?: "bandpass" | "lowpass" | "highpass"
  q?: number
  /** FM: a modulator at `f * ratio` with a peak deviation of `index * f * ratio`, decaying to a tenth over the voice. */
  ratio?: number
  index?: number
  /** Square-wave vibrato of ±`lfoDepth` Hz at `lfoRate` Hz. */
  lfoRate?: number
  lfoDepth?: number
  delay?: number
  attack?: number
  hold?: number
  decay: number
  gain: number
  /** -1 left to 1 right. */
  pan?: number
  /** Share sent to the reverb, 0 to 1. */
  wet?: number
}

/** A sound that can be cut short, e.g. a hold sweep the pointer abandons. */
export type Sound = { stop(): void }

/** A continuous click train while a future knob is dragged: its rate follows `strength`, its pitch `position`, its level `speed`; all 0 to 1. */
export type BedState = { position: number; strength: number; speed: number; pan: number }
export type Bed = { set(state: BedState): void; stop(): void }


type Graph = { context: AudioContext; master: GainNode; reverb: ConvolverNode; noise: AudioBuffer }

const SILENT: Sound = { stop() {} }
let graph: Graph | undefined
let isOn = readOn()
const listeners = new Set<(on: boolean) => void>()
/** Names of the cues asked for while sound is on, newest last: tests read it instead of an AudioContext. */
export const heard: string[] = []

function readOn() {
  try { return localStorage.getItem(STORAGE_KEY) !== "off" } catch { return true }
}
/** Set from a user gesture until the context resumes, so the sound that gesture triggers is not lost. */
let isUnlocking = false
let voiceCount = 0

/** Builds the audio graph, suspended until the first pointer or key press, as browsers only let a gesture start audio. */
export function startSound() {
  if (graph || building || typeof AudioContext === "undefined") return
  building = true
  for (const type of ["pointerdown", "keydown"]) addEventListener(type, unlock, { capture: true })
  // In idle time, in two steps: making the context and the reverb took about 290 ms at 6x CPU inside the frame that
  // mounted the Cover writer (cover first-screen trace). No sound can play before a gesture anyway.
  whenIdle(() => {
    graph = createGraph()
    whenIdle(() => { if (graph) graph.reverb.buffer = roomOf(graph.context) })
    if (wantsUnlock) unlock()
  })
}
let building = false
// The context itself is the costly part (about 250 ms at 6x CPU, one task): made in idle time after the page's first
// gesture (picking a job, say), so it is ready before the writer opens rather than built while it plays.
if (typeof window !== "undefined" && typeof AudioContext !== "undefined") {
  const early = () => {
    for (const type of ["pointerdown", "keydown"]) removeEventListener(type, early, true)
    if (isOn) startSound()
  }
  for (const type of ["pointerdown", "keydown"]) addEventListener(type, early, true)
}
/** A gesture came before the graph was made: resume it once it is (the page's user activation is sticky). */
let wantsUnlock = false

function whenIdle(run: () => void) {
  const idle = (globalThis as { requestIdleCallback?: (f: () => void, o?: { timeout: number }) => number }).requestIdleCallback
  if (idle) idle(run, { timeout: 1500 })
  else setTimeout(run, 50)
}

export const isSoundOn = () => isOn

/** Remembered across visits. Call from a user gesture, so turning sound on may start audio. */
export function setSoundOn(on: boolean) {
  isOn = on
  try { localStorage.setItem(STORAGE_KEY, on ? "on" : "off") } catch { /* private mode: on for this visit only */ }
  listeners.forEach((f) => f(on))
  if (on) unlock()
  else graph?.context.suspend()
}

export function onSoundChange(f: (on: boolean) => void) {
  listeners.add(f)
  return () => { listeners.delete(f) }
}

/** Records a cue by name when sound is on (whether or not audio has started yet). */
export function cue(name: string) {
  if (!isOn) return false
  heard.push(name)
  if (heard.length > 200) heard.splice(0, heard.length - 200)
  return true
}

/** Page x mapped to stereo position. */
export function panAt(pageX: number) {
  // The kept scroll offset: reading window.scrollX here, on every word tick, flushed layout.
  return innerWidth ? ((pageX - pageScroll().x) / innerWidth) * 2 - 1 : 0
}

export function play(voices: Voice[]): Sound {
  if (!isPlayable()) return SILENT
  const started = voices.flatMap((voice) => safely(() => start(voice)) ?? [])
  return { stop: () => started.forEach((sound) => safely(() => sound.stop())) }
}

/** Starts the click train; `set` it as the pointer moves. */
export function startBed(initial: BedState): Bed {
  if (!isPlayable()) return { set() {}, stop() {} }
  const { context } = graph!
  let state = initial
  let setAt = performance.now()
  let nextAt = context.currentTime
  const fill = () => {
    if (!isPlayable()) return
    const now = context.currentTime
    nextAt = Math.max(nextAt, now)
    const speed = performance.now() - setAt > BED_SPEED_HOLD_MS ? 0 : state.speed
    while (nextAt < now + BED_LOOKAHEAD_SECONDS) {
      safely(() =>
        start({ filter: "bandpass", f: 1200 + state.position * 2400, q: 3, decay: 0.003, gain: 0.05 + speed * 0.25, pan: state.pan, delay: nextAt - now }),
      )
      nextAt += 1 / (5 + state.strength * 25)
    }
  }
  fill()
  const timer = setInterval(fill, BED_TICK_MS)
  return {
    set(next) {
      state = next
      setAt = performance.now()
    },
    stop: () => clearInterval(timer),
  }
}

/** Sound is feedback, never control: a failure is logged and the interaction that triggered it carries on. */
function safely<T>(run: () => T): T | undefined {
  try {
    return run()
  } catch (error) {
    console.error(error)
  }
}

function isPlayable() {
  return graph !== undefined && isOn && (graph.context.state === "running" || isUnlocking) && voiceCount < MAX_VOICES
}

function unlock() {
  if (!graph) { wantsUnlock = true; return }
  if (!isOn || graph.context.state === "running") return
  isUnlocking = true
  graph.context.resume().finally(() => { isUnlocking = false; scheduleRefill() })
}

/** A voice's nodes, made and wired but not yet timed or started: the costly part, done ahead where it can be. */
type Built = {
  shape: string
  nodes: AudioNode[]
  sources: AudioScheduledSourceNode[]
  head: AudioNode
  shaper?: BiquadFilterNode
  carrier?: OscillatorNode
  modulator?: OscillatorNode
  depth?: GainNode
  lfo?: OscillatorNode
  lfoGain?: GainNode
  level: GainNode
  panner: StereoPannerNode
  send: GainNode
}

/** What a voice needs built: noise or a tone, with or without FM and vibrato (its numbers are set when it plays). */
const shapeOf = (voice: Voice) => (voice.filter ? "noise" : `tone${voice.index ? "+fm" : ""}${voice.lfoRate && voice.lfoDepth ? "+lfo" : ""}`)

function build(voice: Voice): Built {
  const { context, master, reverb, noise } = graph!
  const nodes: AudioNode[] = []
  const sources: AudioScheduledSourceNode[] = []
  const add = <T extends AudioNode>(node: T) => (nodes.push(node), node)
  const built: Partial<Built> = { shape: shapeOf(voice), nodes, sources }
  if (voice.filter) {
    const source = add(new AudioBufferSourceNode(context, { buffer: noise }))
    const shaper = add(new BiquadFilterNode(context))
    source.connect(shaper)
    sources.push(source)
    Object.assign(built, { shaper, head: shaper })
  } else {
    const carrier = add(new OscillatorNode(context))
    if (voice.index) {
      const modulator = add(new OscillatorNode(context))
      const depth = add(new GainNode(context))
      modulator.connect(depth).connect(carrier.frequency)
      sources.push(modulator)
      Object.assign(built, { modulator, depth })
    }
    if (voice.lfoRate && voice.lfoDepth) {
      const lfo = add(new OscillatorNode(context, { type: "square" }))
      const lfoGain = add(new GainNode(context))
      lfo.connect(lfoGain).connect(carrier.frequency)
      sources.push(lfo)
      Object.assign(built, { lfo, lfoGain })
    }
    sources.push(carrier)
    Object.assign(built, { carrier, head: carrier })
  }
  const level = add(new GainNode(context, { gain: 0 }))
  const panner = add(new StereoPannerNode(context))
  const send = add(new GainNode(context, { gain: 0 }))
  built.head!.connect(level).connect(panner).connect(master)
  panner.connect(send).connect(reverb)
  return Object.assign(built, { level, panner, send }) as Built
}

// Spare voices, by shape (lib/sound owner note: the hold sweep's seven voices were built inside the frame its hold
// began, about 6 ms of it at 6x CPU). `prewarm` says which a sound needs; they are built after the first gesture and
// again, in idle time, after each is used.
const wanted = new Map<string, number>()
const spares = new Map<string, Built[]>()
let refilling = 0

/** Keep built voices ready for `voices` (a sound that must start without building, such as the hold sweep). */
export function prewarm(voices: Voice[]) {
  const need = new Map<string, number>()
  for (const v of voices) need.set(shapeOf(v), (need.get(shapeOf(v)) ?? 0) + 1)
  for (const [shape, n] of need) wanted.set(shape, Math.max(wanted.get(shape) ?? 0, n))
  scheduleRefill()
}

function scheduleRefill() {
  if (refilling || !graph || graph.context.state !== "running") return
  refilling = 1
  whenIdle(refill)
}

function refill() {
  refilling = 0
  if (!graph) return
  for (const [shape, n] of wanted) {
    const have = spares.get(shape) ?? []
    spares.set(shape, have)
    const sample: Voice = shape === "noise" ? { filter: "bandpass", f: 1, decay: 0, gain: 0 }
      : { f: 1, decay: 0, gain: 0, ...(shape.includes("+fm") ? { index: 1 } : {}), ...(shape.includes("+lfo") ? { lfoRate: 1, lfoDepth: 1 } : {}) }
    while (have.length < n) {
      const b = safely(() => build(sample))
      if (!b) return
      have.push(b)
    }
  }
}

function start(voice: Voice): Sound | undefined {
  if (voiceCount >= MAX_VOICES) return
  const spare = spares.get(shapeOf(voice))?.pop()
  if (spare) scheduleRefill()
  return arm(spare ?? build(voice), voice)
}

function arm(built: Built, voice: Voice): Sound {
  const { context } = graph!
  const { f, to, filter, delay = 0, attack = filter ? 0.001 : 0.002, hold = 0, decay, gain, pan = 0, wet = 0 } = voice
  const t0 = context.currentTime + delay
  const end = t0 + attack + hold + decay
  const { nodes, sources, level } = built
  /** Where a noise voice starts reading the shared buffer, so repeated clicks do not sound identical. */
  const offset = Math.random() * (NOISE_SECONDS - 0.5)

  if (built.shaper) {
    const shaper = built.shaper
    shaper.type = filter!
    shaper.Q.value = voice.q ?? 2
    shaper.frequency.setValueAtTime(f, t0)
    if (to) shaper.frequency.exponentialRampToValueAtTime(to, t0 + (voice.glide ?? end - t0))
  } else {
    const carrier = built.carrier!
    carrier.type = voice.wave ?? "sine"
    carrier.frequency.setValueAtTime(f, t0)
    const glideEnd = t0 + (voice.glide ?? end - t0)
    if (to) carrier.frequency.exponentialRampToValueAtTime(to, glideEnd)
    if (built.modulator && built.depth && voice.index) {
      const ratio = voice.ratio ?? 3.01
      const deviation = voice.index * f * ratio
      built.modulator.frequency.setValueAtTime(f * ratio, t0)
      built.depth.gain.setValueAtTime(deviation, t0)
      built.depth.gain.exponentialRampToValueAtTime(deviation * 0.1 + 1, end)
      if (to) built.modulator.frequency.exponentialRampToValueAtTime(to * ratio, glideEnd)
    }
    if (built.lfo && built.lfoGain && voice.lfoRate && voice.lfoDepth) {
      built.lfo.frequency.value = voice.lfoRate
      built.lfoGain.gain.value = voice.lfoDepth
    }
  }

  level.gain.setValueAtTime(0, t0)
  level.gain.linearRampToValueAtTime(gain, t0 + attack)
  if (hold) level.gain.setValueAtTime(gain, t0 + attack + hold)
  level.gain.exponentialRampToValueAtTime(SILENCE, end)
  built.panner.pan.value = Math.max(-1, Math.min(1, pan)) * PAN_WIDTH
  built.send.gain.value = wet > 0 ? wet : 0

  for (const source of sources) {
    if (source instanceof AudioBufferSourceNode) source.start(t0, offset)
    else source.start(t0)
    source.stop(end + 0.02)
  }
  voiceCount++
  sources.at(-1)!.onended = () => {
    voiceCount--
    for (const node of nodes) node.disconnect()
  }

  return {
    stop() {
      const now = context.currentTime
      level.gain.cancelAndHoldAtTime(now)
      level.gain.setTargetAtTime(0, now, CUT_SECONDS)
      for (const source of sources) source.stop(Math.max(now, t0) + CUT_SECONDS * 6)
    },
  }
}

function createGraph(): Graph {
  const context = new AudioContext({ latencyHint: "interactive" })
  const master = new GainNode(context, { gain: MASTER_VOLUME })
  const limiter = new DynamicsCompressorNode(context, { threshold: -14, knee: 6, ratio: 6, attack: 0.001, release: 0.08 })
  const reverb = new ConvolverNode(context) // its room is set in a later idle step (startSound)
  master.connect(limiter).connect(context.destination)
  reverb.connect(master)
  return { context, master, reverb, noise: noiseOf(context) }
}

function noiseOf(context: AudioContext) {
  const buffer = context.createBuffer(1, context.sampleRate * NOISE_SECONDS, context.sampleRate)
  const samples = buffer.getChannelData(0)
  for (let i = 0; i < samples.length; i++) samples[i] = Math.random() * 2 - 1
  return buffer
}

function roomOf(context: AudioContext) {
  const length = Math.floor(context.sampleRate * REVERB_SECONDS)
  const buffer = context.createBuffer(2, length, context.sampleRate)
  for (let channel = 0; channel < 2; channel++) {
    const samples = buffer.getChannelData(channel)
    let smoothed = 0
    for (let i = 0; i < length; i++) {
      const progress = i / length
      smoothed += (Math.random() * 2 - 1 - smoothed) * (0.9 - 0.75 * progress)
      samples[i] = smoothed * (1 - progress) ** 3
    }
  }
  return buffer
}
