// Wavelength's, after Spaceship's live-attention.ts and live-dimension.ts (github.com/chuanqisun/spaceship, MIT,
// see web/NOTICE): upstream asks two calls on every dwell; the cover asks one `lookahead` call (the key phrases and
// the menu of 5 dimensions together, spaceship-parity §5 step 3), keyed by the complete sentences before the knob and
// the axes taken, so a new word inside the same sentence asks nothing. `boxFromLine` and `wordsOf` are upstream's.
import type { AttentionBox, AttentionSource } from "./attention"
import type { Dimension, DimensionSource } from "./dimension"
import { wordSpans } from "./segments"

export type LookaheadDim = { name: string; options: string[]; source?: "job" | "catalogue" }
export type LookaheadResult = { phrases: string[]; dims: LookaheadDim[] }
export type LookaheadFetch = (text: string, taken: string[], signal: AbortSignal, reveal?: boolean) => Promise<LookaheadResult>
/** Scores each phrase (0 to 1) by how strongly it connects to `focus` (the cover's /cover/links: bge, unmetered). */
export type PhraseScorer = (phrases: string[], focus: string, signal: AbortSignal) => Promise<number[]>
export type LookaheadFallback = {
  /** The job's own axes (from /cover/axes, already read for the page): first in the menu. */
  jobDims?: () => LookaheadDim[]
  /** Scores candidate phrases for the automatic boxes when the look-ahead is refused or not back yet. */
  links?: PhraseScorer
}

const MAX_BOXES = 3
const MENU_SIZE = 5
const CACHE_SIZE = 50
/** Phrases kept for a refused reveal: a few answers' worth (each sends at most 3). */
const RECENT_PHRASES = 12
/** The letter catalogue's two-pole axes (spaceship-parity brief override 2); tone, focus and emphasis are choices. */
const SCALES = new Set(["warmth", "confidence", "specificity", "pace", "formality", "enthusiasm"])

/**
 * Cover feel 3 B: the tailor's catalogue (services/tailor/parity.py CATALOGUE) less focus and emphasis, which need
 * the model. The fan always offers these and the job's axes; the look-ahead only reorders or enriches them, so a refused
 * look-ahead (the owner's live account, 2026-12-06: every call 429) no longer leaves "No options yet".
 */
export const CATALOGUE_DIMS: LookaheadDim[] = [
  { name: "tone", options: ["formal", "friendly", "plain", "upbeat"], source: "catalogue" },
  { name: "warmth", options: ["reserved", "warm"], source: "catalogue" },
  { name: "confidence", options: ["modest", "assured"], source: "catalogue" },
  { name: "specificity", options: ["general", "specific"], source: "catalogue" },
  { name: "pace", options: ["brisk", "measured"], source: "catalogue" },
  { name: "formality", options: ["casual", "formal"], source: "catalogue" },
  { name: "enthusiasm", options: ["restrained", "eager"], source: "catalogue" },
]
/** Automatic boxes wait this long for the look-ahead, then come from links. */
export const BOXES_FALLBACK_MS = 1500
/** A menu that waits on the look-ahead longer than this shows the menu it already has. */
export const MENU_FALLBACK_MS = 400

/** As the tailor's job_axes: "emphasis" offers the requirement themes a CV line evidences, "company" the researched facts. */
export function jobDimsOf(axes: { label: string; source: string; evidence: unknown[] }[]): LookaheadDim[] {
  const out: LookaheadDim[] = []
  for (const [name, source] of [["emphasis", "requirement"], ["company", "research"]] as const) {
    const options: string[] = []
    for (const a of axes) {
      const label = a.label.replace(/\s+/g, " ").trim().slice(0, 32)
      if (a.source === source && a.evidence.length && label && !options.includes(label)) options.push(label)
    }
    if (options.length >= 2) out.push({ name, options: options.slice(0, 5), source: "job" })
  }
  return out
}

/** The menu without a look-ahead (or around one): the look-ahead's dims first, the job's axes, then the catalogue. */
export function menuOf(got: LookaheadDim[], jobDims: LookaheadDim[], taken: string[]): Dimension[] {
  const lower = new Set(taken.map((n) => n.toLowerCase()))
  const all = [...got.filter((d) => d.source === "job"), ...jobDims, ...got.filter((d) => d.source !== "job"), ...CATALOGUE_DIMS]
  const out: Dimension[] = []
  for (const d of all) {
    const dim = dimensionOf(d)
    if (!dim || lower.has(dim.name.toLowerCase())) continue
    lower.add(dim.name.toLowerCase())
    out.push(dim)
    if (out.length >= MENU_SIZE) break
  }
  return out
}

const STOP = new Set("a an and are as at be been but by can for from had has have he her his i i'm i've in into is it its it's me my of on or our so than that the their them then there these they this those to was we were what when which while who will with would you your am also very more most just about over after before".split(" "))

/** Candidate box phrases from the last two complete sentences: runs of 1 to 3 words between stop words. */
export function candidatePhrases(text: string): string[] {
  const sentences = completeSentences(text).match(/[^.!?]+[.!?]+["')\]]*/g) ?? []
  const out: string[] = []
  for (const sentence of sentences.slice(-2)) {
    let run: string[] = []
    const flush = () => { while (run.length) { const p = run.slice(0, 3).join(" "); if (p.length >= 4 && !out.includes(p)) out.push(p); run = run.slice(3) } }
    for (const raw of sentence.split(/\s+/)) {
      const word = raw.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}%]+$/gu, "")
      if (!word || STOP.has(word.toLowerCase())) { flush(); continue }
      run.push(word)
      if (/[,;:]$/.test(raw)) flush()
    }
    flush()
  }
  return out.slice(0, 12)
}

/** Whether a look-ahead failed because it was refused (429: the fast share is spent or rate-limited). */
const isRefusal = (e: unknown) => (e as { status?: number } | null)?.status === 429

/** The complete sentences of `text`: what a lookahead is keyed on (an unfinished one is left out). */
export function completeSentences(text: string) {
  const m = text.match(/^[\s\S]*[.!?]["')\]]*(?=\s|$)/)
  return m ? m[0] : ""
}

export function dimensionOf({ name, options, source }: LookaheadDim): Dimension | undefined {
  if (options.length < 2) return
  const from = source ? { source } : {}
  // A job axis is the ad's themes to choose between, never a two-pole scale, whatever its name.
  if (source !== "job" && SCALES.has(name) && options.length === 2) return { name, ...from, kind: "scale", low: options[0], high: options[1] }
  return { name, ...from, kind: "choice", options: options.slice(0, 5) }
}

/**
 * One cached lookahead shared by the attention boxes and the future knobs' menu. A request is never aborted by a
 * reader going away (the boxes drop a prefetch whenever the text grows): another reader for the same key takes it.
 */
export function createLookahead(fetch: LookaheadFetch, taken: () => string[], fallback: LookaheadFallback = {}) {
  const cache = new Map<string, Promise<LookaheadResult>>()
  /**
   * Cover feel 3 B: after a 429 the look-ahead is not asked again for this letter until the page reloads (live, it
   * re-fired every 1 to 2 s, in pairs). A reveal (the owner asked) may still try once.
   */
  let refused = false
  let revealTried = false
  /**
   * Phrases that came back, newest first. A reveal whose own call fails (live: the fast model refused it, 429, while a
   * pass streamed) shows the newest of these still in the text, as upstream reveals what it prefetched. Older answers
   * are kept too: the newest one may be about text the knob has since been dragged back over.
   */
  let recent: string[] = []
  /** Calls not answered yet: a refusal comes back at once, often before the rest prefetch it should fall back to. */
  const inflight = new Set<Promise<LookaheadResult>>()

  /** `reveal` goes with a fresh call only: a cached answer costs nothing to show. */
  function get(text: string, takenNames: string[], reveal = false) {
    const names = [...takenNames].map((n) => n.toLowerCase()).sort()
    const key = `${completeSentences(text)}\u0000${names.join(",")}`
    let hit = cache.get(key)
    if (!hit) {
      if (refused && (!reveal || revealTried)) return Promise.reject(Object.assign(new Error("look-ahead refused"), { status: 429 }))
      if (refused) revealTried = true
      if (cache.size >= CACHE_SIZE) cache.delete(cache.keys().next().value!)
      hit = fetch(text, names, new AbortController().signal, reveal)
      const call = hit
      inflight.add(call)
      call.then((r) => { recent = [...new Set([...r.phrases, ...recent])].slice(0, RECENT_PHRASES) }, () => {}).finally(() => inflight.delete(call))
      cache.set(key, hit)
      // A refused key stays cached as refused: the same text is never asked twice.
      hit.catch((e) => { if (isRefusal(e)) refused = true; else cache.delete(key) })
    }
    return hit
  }

  /** Boxes without the look-ahead: the candidate phrases of the last 2 sentences with the highest links score. */
  async function linkedPhrases(text: string, signal: AbortSignal): Promise<string[]> {
    const phrases = candidatePhrases(text)
    const tip = (completeSentences(text).match(/[^.!?]+[.!?]+["')\]]*/g) ?? []).at(-1)?.trim()
    if (!fallback.links || !phrases.length || !tip) return []
    const scores = await fallback.links(phrases, tip, signal).catch(() => [] as number[])
    return phrases.map((p, i) => ({ p, s: scores[i] ?? 0 })).filter((x) => x.s > 0).sort((a, b) => b.s - a.s).map((x) => x.p)
  }

  const attention: AttentionSource = async function* (text, signal, options) {
    // Not back within BOXES_FALLBACK_MS counts as refused for this prefetch (the answer is still cached for the next).
    const late = new Promise<never>((_, fail) => setTimeout(() => fail(new Error("late")), BOXES_FALLBACK_MS))
    const got = await Promise.race([get(text, taken(), options?.reveal), late]).catch(async () => {
      // A refusal comes back at once, often before the prefetch it should fall back to: the recent answers still in
      // the text come first (no call). Cover feel 3 B: with none, phrases scored by links (bge, unmetered).
      await Promise.race([Promise.allSettled([...inflight]), new Promise((done) => setTimeout(done, BOXES_FALLBACK_MS))])
      const textWords = wordsOf(text)
      if (recent.some((line) => boxFromLine(line, textWords))) return { phrases: recent, dims: [] }
      return { phrases: await linkedPhrases(text, signal), dims: [] }
    })
    if (signal.aborted) return
    const textWords = wordsOf(text)
    const yielded = new Set<number>()
    for (const line of got.phrases) {
      const box = boxFromLine(line, textWords)
      if (!box || yielded.has(box.keyword)) continue
      yielded.add(box.keyword)
      yield box
      if (yielded.size >= MAX_BOXES) return
    }
  }

  const dimensions: DimensionSource = async function* (context, signal) {
    const takenNames = context.taken.map(({ name }) => name)
    const jobDims = fallback.jobDims?.() ?? []
    // The fan never waits on the look-ahead: past MENU_FALLBACK_MS, or on a refusal, it is the job's axes and the catalogue.
    const late = new Promise<undefined>((done) => setTimeout(() => done(undefined), MENU_FALLBACK_MS))
    const got = await Promise.race([get(context.text, takenNames).catch(() => undefined), late])
    if (signal.aborted) return
    yield* menuOf(got?.dims ?? [], jobDims, takenNames)
  }

  return { get, attention, dimensions, isRefused: () => refused }
}

/** Upstream's: a "before [keyword] after" line as a box over the text's words (the last place the phrase occurs). */
export function boxFromLine(line: string, textWords: string[]): AttentionBox | undefined {
  const open = line.indexOf("[")
  const close = line.indexOf("]", open)
  const hasBrackets = open !== -1 && close !== -1
  const phrase = wordsOf(line.replace(/[[\]]/g, ""))
  if (!phrase.length) return

  const keywordWords = hasBrackets ? wordsOf(line.slice(open + 1, close)) : []
  const offset = hasBrackets ? wordsOf(line.slice(0, open)).length : phrase.length - 1
  const keyword = hasBrackets ? keywordWords[0] : phrase[offset]

  const at = lastIndexOfSequence(textWords, phrase)
  if (at !== -1 && offset < phrase.length) return { keyword: at + offset, before: offset, after: phrase.length - 1 - offset }

  const keywordAt = hasBrackets && keyword ? textWords.lastIndexOf(keyword) : -1
  if (keywordAt !== -1) return { keyword: keywordAt, before: 0, after: 0 }
}

function lastIndexOfSequence(haystack: string[], needle: string[]) {
  for (let at = haystack.length - needle.length; at >= 0; at--) {
    if (needle.every((word, i) => haystack[at + i] === word)) return at
  }
  return -1
}

export function wordsOf(text: string) {
  const normalized = text.replaceAll("’", "'")
  return wordSpans(normalized).map(({ start, end }) => normalized.slice(start, end).toLowerCase())
}
