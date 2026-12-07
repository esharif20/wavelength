// Wavelength's: where the cover writer's Spaceship-parity calls come from. Live, they are the tailor's four routes
// (the server holds the keys, as upstream's live-mode.ts holds them in the browser); in sample mode they are random,
// like upstream's simulated-*.ts, with upstream's latencies. Each call is counted by mode (spaceship-parity §7 #8).
import type { CoverEvidence, CoverParityApi } from "../jobsapi"
import type { InfluenceSource } from "./influence"
import type { RelevanceSource } from "./keywordrelevance"
import { leadPhrase } from "./steerwire"
import type { LookaheadFetch, LookaheadResult } from "./lookahead"
import { REALIZED_CONFIDENCE, type RealizeSource } from "./realization"
import type { WireControl } from "./steerwire"
import { wordSpans } from "./segments"

/** A control in words, "name: value (strength)", as the knobs track it, back to the contract's fields. */
export function wireControlOf(line: string): WireControl {
  const m = line.match(/^(.*?):\s*(.*?)\s*\((slight|moderate|strong)\)$/)
  if (!m) return { dimension: line.split(":")[0].trim().slice(0, 32), value: line.split(":").slice(1).join(":").trim().slice(0, 32), strength: "moderate" }
  return { dimension: m[1].trim().slice(0, 32), value: m[2].slice(0, 32), strength: m[3] as WireControl["strength"] }
}

export type Sentence = { i: number; text: string }
/** Cover release 2 W1: the job's top requirements as labels, and how surely each sentence shows each one. */
export type ReqScores = { reqs: string[]; hits: { req: number; i: number; p: number }[] }
export type ReqSource = (sentences: Sentence[], signal: AbortSignal) => Promise<ReqScores>

export type ParitySources = {
  lookahead: LookaheadFetch
  influence: InfluenceSource
  relevance: RelevanceSource
  realize: RealizeSource
  /** W1: requirement scores for sentences (a realize call with no controls and `reqs`). */
  reqs?: ReqSource
  /** W2: the CV bullet each scored sentence draws on, by the sentence's text; filled by every realize answer. */
  evidence?: Map<string, CoverEvidence>
  /** Requirement scores that came back on a control realize call (it asks `reqs` too: one call, I2). */
  onReqs?: Set<(scores: ReqScores, sentences: Sentence[]) => void>
}

const MAX_EVIDENCE = 200
function keep(evidence: Map<string, CoverEvidence>, sentences: Sentence[], hits: { i: number; evidence?: CoverEvidence }[]) {
  const textOf = new Map(sentences.map(({ i, text }) => [i, text]))
  for (const { i, evidence: e } of hits) {
    const text = textOf.get(i)
    if (!e || !text) continue
    evidence.set(text.trim(), e)
    if (evidence.size > MAX_EVIDENCE) evidence.delete(evidence.keys().next().value!)
  }
}

/** Calls made, by mode, since the page opened (read by qa/spaceship-ours.mjs for the cost tally). */
export const parityCalls: Record<string, number> = {}
function count(mode: string) {
  parityCalls[mode] = (parityCalls[mode] ?? 0) + 1
  if (typeof window !== "undefined") (window as unknown as { __spParity?: Record<string, number> }).__spParity = parityCalls
}

/**
 * The tailor's cap on a letter's text (cover.MAX_PREFIX, characters). A longer letter was refused (422) on every
 * look-ahead, so the menu came up empty once a letter passed it (live e2e, release 2).
 */
export const MAX_TEXT = 4000

/** The end of a letter within MAX_TEXT, from a word's start: what comes next is read from what is nearest. */
export function tailOf(text: string, max = MAX_TEXT) {
  if (text.length <= max) return text
  const cut = text.slice(text.length - max)
  const space = cut.search(/\s/)
  return space >= 0 ? cut.slice(space + 1) : cut
}

/** The last sentences whose joined text fits MAX_TEXT, and how many were left off the front (links count from 0). */
export function lastSentences(sentences: string[], max = MAX_TEXT) {
  let from = sentences.length, size = -1 // joined by single spaces: n sentences take n - 1
  while (from > 0 && size + 1 + sentences[from - 1].length <= max) size += 1 + sentences[--from].length
  return { from, kept: sentences.slice(from) }
}

export function liveParity(api: CoverParityApi, eventId: string): ParitySources {
  const evidence = new Map<string, CoverEvidence>()
  const onReqs = new Set<(scores: ReqScores, sentences: Sentence[]) => void>()
  return {
    evidence,
    onReqs,
    lookahead: (text, taken, _signal, reveal) => (count("lookahead"), api.lookahead(eventId, tailOf(text), taken, reveal)),
    // The server splits `text` into complete sentences as ours are split: `i` counts them from the start.
    influence: async function* (sentences, focus) {
      count("links")
      const { from, kept } = lastSentences(sentences)
      const scores = await api.links(eventId, kept.join(" "), { kind: focus.kind === "next sentence" ? "tip" : "box", text: focus.text })
      for (const { i, s } of scores) if (i >= 0 && i < kept.length) yield { index: from + i, strength: s }
    },
    relevance: async function* ({ story, tip, leads }) {
      count("relevance")
      const scores = await api.relevance(eventId, tailOf(story), tip, leads.map(leadPhrase))
      for (const [index, relevance] of scores.entries()) if (index < leads.length) yield { index, relevance }
    },
    realize: async (controls, sentences) => {
      count("realize")
      const got = await api.realize(eventId, controls.map(wireControlOf), sentences, true)
      keep(evidence, sentences, [...got.hits, ...(got.req_hits ?? [])])
      if (got.reqs) for (const f of onReqs) f({ reqs: got.reqs, hits: got.req_hits ?? [] }, sentences)
      return got.hits.map(({ control, i, p }) => ({ control, i, p }))
    },
    reqs: async (sentences) => {
      count("realize")
      const got = await api.realize(eventId, [], sentences, true)
      keep(evidence, sentences, got.req_hits ?? [])
      return { reqs: got.reqs ?? [], hits: (got.req_hits ?? []).map(({ req, i, p }) => ({ req, i, p })) }
    },
  }
}

function delay(ms: number, signal?: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const t = setTimeout(resolve, ms)
    signal?.addEventListener("abort", () => { clearTimeout(t); reject(new DOMException("aborted", "AbortError")) }, { once: true })
  })
}

/** A number in [0, 1) fixed by `text` (FNV-1a). */
function seeded(text: string) {
  let h = 2166136261
  for (let k = 0; k < text.length; k++) h = Math.imul(h ^ text.charCodeAt(k), 16777619) >>> 0
  return h / 2 ** 32
}

const randomInt = (min: number, max: number) => min + Math.floor(Math.random() * (max - min + 1))

/** Sample mode's menu: the letter catalogue with fictional focus and emphasis options. */
const SIM_DIMS: { name: string; options: string[]; source?: "job" | "catalogue" }[] = [
  // W4: two axes from the ad's evidenced themes, as the server sends them: first, tagged "job".
  { name: "emphasis", options: ["feature stores", "model serving", "Kubernetes"], source: "job" },
  { name: "company", options: ["the open-source tool", "the data team"], source: "job" },
  { name: "tone", options: ["formal", "friendly", "plain", "upbeat"] },
  { name: "warmth", options: ["reserved", "warm"] },
  { name: "focus", options: ["the ledger work", "the data team", "the open-source tool"] },
  { name: "confidence", options: ["modest", "assured"] },
  { name: "specificity", options: ["general", "specific"] },
  { name: "pace", options: ["brisk", "measured"] },
  { name: "formality", options: ["casual", "formal"] },
  { name: "enthusiasm", options: ["restrained", "eager"] },
]

/** Sample mode's job: fictional requirements, the last two seldom or never shown (so the count is not always full). */
const SIM_REQS = ["Python", "Feature stores", "Kubernetes", "Model serving", "Mentoring", "Rust"]
const SIM_REACH = [1, 1, 0.95, 0.9, 0.7, 0.3]
/** Fictional CV bullets the sample's sentences draw on. */
const SIM_BULLETS = [
  { bullet_id: "s1", text: "Built a self-hosted feature store in Go and PostgreSQL serving 40 models over gRPC." },
  { bullet_id: "s2", text: "Trained a PyTorch classifier that triages support tickets at 91% accuracy." },
  { bullet_id: "s3", text: "Ran the team's Kubernetes clusters in production for two years." },
  { bullet_id: "s4", text: "Wrote PostgreSQL migrations and query tuning that cut report time by half." },
]
const simEvidence = new Map<string, CoverEvidence>()
const simBullet = (text: string) => SIM_BULLETS[[...text].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7) % SIM_BULLETS.length]

export const simParity: ParitySources = {
  evidence: simEvidence,
  onReqs: new Set(),
  /** W1 in sample mode: 300 ms, a random score per requirement and sentence, capped by how often the CV shows it. */
  async reqs(sentences, signal) {
    count("realize")
    await delay(300, signal)
    keep(simEvidence, sentences, sentences.map(({ i, text }) => ({ i, evidence: simBullet(text) })))
    return { reqs: SIM_REQS, hits: SIM_REQS.flatMap((_, req) => sentences.map(({ i }) => ({ req, i, p: Math.random() * SIM_REACH[req] }))) }
  },
  /** simulated-attention.ts (3 to 5 boxes, 3 words each side) and simulated-dimension.ts (150 ms, the first 5 free). */
  async lookahead(text, taken, _signal, reveal): Promise<LookaheadResult> {
    count("lookahead")
    await delay(150)
    // QA: window.__spSim429 = true refuses a reveal's call as the tailor does once the fast share is spent.
    if (reveal && typeof window !== "undefined" && (window as unknown as { __spSim429?: boolean }).__spSim429)
      throw Object.assign(new Error("the fast model's share for today is spent"), { status: 429, code: "fast_unavailable" })
    const words = wordSpans(text)
    const picks = new Set<number>()
    const want = Math.min(words.length, randomInt(3, 5))
    while (picks.size < want) picks.add(randomInt(0, words.length - 1))
    const phrases = [...picks].map((k) => {
      const from = Math.max(0, k - 3), to = Math.min(words.length - 1, k + 3)
      return words.slice(from, to + 1).map((w, j) => (from + j === k ? `[${text.slice(w.start, w.end)}]` : text.slice(w.start, w.end))).join(" ")
    })
    const free = SIM_DIMS.filter((d) => !taken.includes(d.name))
    return { phrases, dims: (free.length ? free : SIM_DIMS).slice(0, 5).map((d) => ({ ...d, source: d.source ?? "catalogue" as const })) }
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
  /**
   * After simulated-realization.ts (300 ms, a confidence per control and sentence), but seeded from the sentence and the
   * control rather than random, and always at REALIZED_CONFIDENCE or more: the cover-feel QA's "a realised vector tints
   * its sentence" failed on runs where no sentence happened to clear it.
   */
  async realize(controls, sentences, signal) {
    count("realize")
    await delay(300, signal)
    keep(simEvidence, sentences, sentences.map(({ i, text }) => ({ i, evidence: simBullet(text) })))
    return controls.flatMap((c, control) => sentences.map(({ i, text }) => ({ control, i, p: REALIZED_CONFIDENCE + (1 - REALIZED_CONFIDENCE) * seeded(`${c}\u0000${text}`) })))
  },
}
