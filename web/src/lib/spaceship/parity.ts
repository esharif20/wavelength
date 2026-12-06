// Wavelength's: where the cover writer's Spaceship-parity calls come from. Live, they are the tailor's four routes
// (the server holds the keys, as upstream's live-mode.ts holds them in the browser); in sample mode they are random,
// like upstream's simulated-*.ts, with upstream's latencies. Each call is counted by mode (spaceship-parity §7 #8).
import type { CoverParityApi } from "../jobsapi"
import type { InfluenceSource } from "./influence"
import type { RelevanceSource } from "./keywordrelevance"
import { leadPhrase } from "./steerwire"
import type { LookaheadFetch, LookaheadResult } from "./lookahead"
import type { RealizeSource } from "./realization"
import type { WireControl } from "./steerwire"
import { wordSpans } from "./segments"

/** A control in words, "name: value (strength)", as the knobs track it, back to the contract's fields. */
export function wireControlOf(line: string): WireControl {
  const m = line.match(/^(.*?):\s*(.*?)\s*\((slight|moderate|strong)\)$/)
  if (!m) return { dimension: line.split(":")[0].trim().slice(0, 32), value: line.split(":").slice(1).join(":").trim().slice(0, 32), strength: "moderate" }
  return { dimension: m[1].trim().slice(0, 32), value: m[2].slice(0, 32), strength: m[3] as WireControl["strength"] }
}

export type ParitySources = {
  lookahead: LookaheadFetch
  influence: InfluenceSource
  relevance: RelevanceSource
  realize: RealizeSource
}

/** Calls made, by mode, since the page opened (read by qa/spaceship-ours.mjs for the cost tally). */
export const parityCalls: Record<string, number> = {}
function count(mode: string) {
  parityCalls[mode] = (parityCalls[mode] ?? 0) + 1
  if (typeof window !== "undefined") (window as unknown as { __spParity?: Record<string, number> }).__spParity = parityCalls
}

export function liveParity(api: CoverParityApi, eventId: string): ParitySources {
  return {
    lookahead: (text, taken) => (count("lookahead"), api.lookahead(eventId, text, taken)),
    // The server splits `text` into complete sentences as ours are split: `i` counts them from the start.
    influence: async function* (sentences, focus) {
      count("links")
      const scores = await api.links(eventId, sentences.join(" "), { kind: focus.kind === "next sentence" ? "tip" : "box", text: focus.text })
      for (const { i, s } of scores) if (i >= 0 && i < sentences.length) yield { index: i, strength: s }
    },
    relevance: async function* ({ story, tip, leads }) {
      count("relevance")
      const scores = await api.relevance(eventId, story, tip, leads.map(leadPhrase))
      for (const [index, relevance] of scores.entries()) if (index < leads.length) yield { index, relevance }
    },
    realize: (controls, sentences) => (count("realize"), api.realize(eventId, controls.map(wireControlOf), sentences)),
  }
}

function delay(ms: number, signal?: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const t = setTimeout(resolve, ms)
    signal?.addEventListener("abort", () => { clearTimeout(t); reject(new DOMException("aborted", "AbortError")) }, { once: true })
  })
}

const randomInt = (min: number, max: number) => min + Math.floor(Math.random() * (max - min + 1))

/** Sample mode's menu: the letter catalogue with fictional focus and emphasis options. */
const SIM_DIMS = [
  { name: "tone", options: ["formal", "friendly", "plain", "upbeat"] },
  { name: "warmth", options: ["reserved", "warm"] },
  { name: "focus", options: ["the ledger work", "the data team", "the open-source tool"] },
  { name: "confidence", options: ["modest", "assured"] },
  { name: "emphasis", options: ["reliability", "mentoring", "speed"] },
  { name: "specificity", options: ["general", "specific"] },
  { name: "pace", options: ["brisk", "measured"] },
  { name: "formality", options: ["casual", "formal"] },
  { name: "enthusiasm", options: ["restrained", "eager"] },
]

export const simParity: ParitySources = {
  /** simulated-attention.ts (3 to 5 boxes, 3 words each side) and simulated-dimension.ts (150 ms, the first 5 free). */
  async lookahead(text, taken): Promise<LookaheadResult> {
    count("lookahead")
    await delay(150)
    const words = wordSpans(text)
    const picks = new Set<number>()
    const want = Math.min(words.length, randomInt(3, 5))
    while (picks.size < want) picks.add(randomInt(0, words.length - 1))
    const phrases = [...picks].map((k) => {
      const from = Math.max(0, k - 3), to = Math.min(words.length - 1, k + 3)
      return words.slice(from, to + 1).map((w, j) => (from + j === k ? `[${text.slice(w.start, w.end)}]` : text.slice(w.start, w.end))).join(" ")
    })
    const free = SIM_DIMS.filter((d) => !taken.includes(d.name))
    return { phrases, dims: (free.length ? free : SIM_DIMS).slice(0, 5) }
  },
  /** simulated-influence.ts: 300 ms, a random strength per sentence. */
  async *influence(sentences, _focus, signal) {
    count("links")
    await delay(300, signal)
    for (const index of sentences.keys()) yield { index, strength: Math.random() }
  },
  /** simulated-relevance.ts: 600 ms, a random relevance per lead. */
  async *relevance({ leads }, signal) {
    count("relevance")
    await delay(600, signal)
    for (const index of leads.keys()) yield { index, relevance: Math.random() }
  },
  /** simulated-realization.ts: 300 ms, a random confidence per control and sentence. */
  async realize(controls, sentences, signal) {
    count("realize")
    await delay(300, signal)
    return controls.flatMap((_, control) => sentences.map(({ i }) => ({ control, i, p: Math.random() })))
  },
}
