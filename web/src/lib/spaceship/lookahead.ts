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

const MAX_BOXES = 3
const MENU_SIZE = 5
const CACHE_SIZE = 50
/** Phrases kept for a refused reveal: a few answers' worth (each sends at most 3). */
const RECENT_PHRASES = 12
/** The letter catalogue's two-pole axes (spaceship-parity brief override 2); tone, focus and emphasis are choices. */
const SCALES = new Set(["warmth", "confidence", "specificity", "pace", "formality", "enthusiasm"])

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
export function createLookahead(fetch: LookaheadFetch, taken: () => string[]) {
  const cache = new Map<string, Promise<LookaheadResult>>()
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
      if (cache.size >= CACHE_SIZE) cache.delete(cache.keys().next().value!)
      hit = fetch(text, names, new AbortController().signal, reveal)
      const call = hit
      inflight.add(call)
      call.then((r) => { recent = [...new Set([...r.phrases, ...recent])].slice(0, RECENT_PHRASES) }, () => {}).finally(() => inflight.delete(call))
      cache.set(key, hit)
      hit.catch(() => cache.delete(key))
    }
    return hit
  }

  const attention: AttentionSource = async function* (text, signal, options) {
    const got = await get(text, taken(), options?.reveal).catch(async () => {
      await Promise.allSettled([...inflight])
      return { phrases: recent, dims: [] }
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
    const got = await get(context.text, takenNames)
    if (signal.aborted) return
    const lower = new Set(takenNames.map((n) => n.toLowerCase()))
    let n = 0
    // W4: the ad's axes first (the server sends them first; kept first whatever the order).
    const dims = [...got.dims.filter((d) => d.source === "job"), ...got.dims.filter((d) => d.source !== "job")]
    for (const d of dims) {
      const dim = dimensionOf(d)
      if (!dim || lower.has(dim.name.toLowerCase())) continue
      yield dim
      if (++n >= MENU_SIZE) return
    }
  }

  return { get, attention, dimensions }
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
