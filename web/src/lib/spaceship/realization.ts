// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/realization-tracker.ts and realization.ts),
// MIT License, Copyright (c) 2026 Sun. See web/NOTICE. Changed on purpose: the source is one injected async function
// that answers every tracked control for every new sentence in one batched request (POST /cover/realize) instead of
// one streamed request per control, so a tick costs one call however many knobs are tracked.
import type { Span } from "./segments"
import { isComplete, sentenceAt, sentenceUnderKnob, type StoryLayout } from "./storylayout"

const REQUEST_DELAY_MS = 300
/** Only this many sentences after a tracking's origin are scored, to keep requests small. */
const MAX_SENTENCES = 20
const MAX_CACHED = 1000
/**
 * A sentence delivers a control at this confidence or more (a knob pins). Upstream's 0.8 is for a story's vectors; a
 * letter's are subtler, and live they never reached it (max 0.79, 0.75, 0.60), so a cover knob never pinned.
 */
export const REALIZED_CONFIDENCE = 0.7

/** One answer of /cover/realize: how sure the scorer is (0 to 1) that sentence `i` delivers control `control`. */
export type RealizeHit = { control: number; i: number; p: number }

/**
 * Asks for every control against every sentence in one request. `controls` are the controls in words, `sentences` carry
 * their index `i` in the story's sentences; a hit's `control` indexes `controls`. Must stop once `signal` aborts.
 */
export type RealizeSource = (controls: string[], sentences: { i: number; text: string }[], signal: AbortSignal) => Promise<RealizeHit[]>

/** A control in words, e.g. "tone: warm (strong)", tracked in the sentences starting at or after `origin` in the combined text. */
export type Tracking = { control: string; origin: number; controller: AbortController }

/**
 * Scores the complete sentences after each tracking's origin, including those generated past the main knob, so the confidence under the knob is known as soon as it moves.
 * Scores are cached by control and sentence, so only new sentences are asked about. Aborting a tracking's controller drops its answers.
 */
export function createRealizationTracker(source: RealizeSource, onScore: () => void) {
  const confidences = new Map<string, number>()
  const asking = new Set<string>()
  let latest: { trackings: Tracking[]; story: StoryLayout } | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  return { score, realizedUnderKnob, confidenceOf, dispose }

  /** Requests at most once per `REQUEST_DELAY_MS`, for the latest text, so streaming and dragging still get scored as they go. */
  function score(trackings: Tracking[], story: StoryLayout) {
    latest = { trackings, story }
    timer ??= setTimeout(() => {
      timer = undefined
      if (latest) void request(latest.trackings, latest.story)
    }, REQUEST_DELAY_MS)
  }

  function dispose() {
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    latest = undefined
  }

  /** The confidence that `sentence` (its text) delivers `control`, once scored. */
  function confidenceOf(control: string, sentence: string) {
    return confidences.get(keyOf(control, sentence))
  }

  /**
   * The sentence the main knob is in and the confidence it delivers the control, once it is scored; `best` when it is
   * at REALIZED_CONFIDENCE or more and no other scored sentence since the tracking's origin scores higher (a knob
   * pins at most there: one pin per pass).
   */
  function realizedUnderKnob({ control, origin }: Tracking, story: StoryLayout): { sentence: Span; confidence: number; best: boolean } | undefined {
    const index = sentenceUnderKnob(story)
    const sentence = story.sentences[index]
    if (!sentence || sentence.start < origin || !isComplete(story, index)) return
    const confidence = confidences.get(keyOf(control, sentenceAt(story.combined, sentence)))
    if (confidence === undefined) return
    // Read every follow (each scrub frame): the scan is only needed where the knob could pin.
    if (confidence < REALIZED_CONFIDENCE) return { sentence, confidence, best: false }
    const first = story.sentences.findIndex(({ start }) => start >= origin)
    const best = story.sentences.slice(first, first + MAX_SENTENCES).every((other, n) =>
      !isComplete(story, first + n) || (confidences.get(keyOf(control, sentenceAt(story.combined, other))) ?? -1) <= confidence)
    return { sentence, confidence, best }
  }

  async function request(trackings: Tracking[], story: StoryLayout) {
    const { combined, sentences } = story
    // What each live tracking still needs: the indices of its complete sentences not yet scored or being asked.
    const needs = trackings.flatMap((tracking) => {
      const first = sentences.findIndex(({ start }) => start >= tracking.origin)
      if (tracking.controller.signal.aborted || first === -1) return []
      const wanted = sentences
        .slice(first, first + MAX_SENTENCES)
        .flatMap((sentence, n) => (isComplete(story, first + n) ? [{ index: first + n, text: sentenceAt(combined, sentence) }] : []))
        .filter(({ text }) => !confidences.has(keyOf(tracking.control, text)) && !asking.has(keyOf(tracking.control, text)))
      return wanted.length ? [{ tracking, wanted }] : []
    })
    if (!needs.length) return

    const controls = needs.map(({ tracking }) => tracking.control)
    const byIndex = new Map<number, string>()
    needs.forEach(({ wanted }) => wanted.forEach(({ index, text }) => byIndex.set(index, text)))
    const asked = needs.flatMap(({ tracking, wanted }) => wanted.map(({ text }) => keyOf(tracking.control, text)))
    asked.forEach((key) => asking.add(key))

    // One request serves every tracking in it; it stops only once all of them are aborted.
    const batch = new AbortController()
    const watch = () => needs.every(({ tracking }) => tracking.controller.signal.aborted) && batch.abort()
    needs.forEach(({ tracking }) => tracking.controller.signal.addEventListener("abort", watch, { once: true }))
    try {
      const hits = await source(controls, [...byIndex].map(([i, text]) => ({ i, text })), batch.signal)
      if (batch.signal.aborted) return
      let kept = false
      for (const { control, i, p } of hits) {
        const tracking = needs[control]?.tracking
        const text = byIndex.get(i)
        if (!tracking || text === undefined || tracking.controller.signal.aborted) continue
        remember(keyOf(tracking.control, text), p)
        kept = true
      }
      if (kept) onScore()
    } catch (error) {
      if (!batch.signal.aborted) console.error(error)
    } finally {
      asked.forEach((key) => asking.delete(key))
      needs.forEach(({ tracking }) => tracking.controller.signal.removeEventListener("abort", watch))
    }
  }

  function remember(key: string, confidence: number) {
    confidences.set(key, confidence)
    if (confidences.size > MAX_CACHED) confidences.delete(confidences.keys().next().value!)
  }
}

function keyOf(control: string, sentence: string) {
  return JSON.stringify([control, sentence])
}
