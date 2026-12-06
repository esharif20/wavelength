// Wavelength's (cover release 2 W1): requirement pins. The job's top requirements are scored against the letter's
// sentences (the tailor's realize route with `reqs`, one Decisions call per pass end); each requirement a shown
// sentence shows at REQ_CONFIDENCE or more is pinned in the right margin beside its best sentence, under the
// vector pins (futureknobs places both, so none overlap). Scores are kept by sentence text: a sentence scored once is
// never asked again, and scores that ride on a control's realize call count too.
import type { ReqScores, ReqSource, Sentence } from "./parity"
import type { Span } from "./segments"
import { isComplete, sentenceAt, type StoryLayout } from "./storylayout"

/** After a pass ends (the text holds this long), its new sentences are scored. */
const SCORE_DELAY_MS = 700
/**
 * A requirement is shown at this score or more. Its own threshold, not the vector knobs' REALIZED_CONFIDENCE: the
 * Decisions scores are on another scale, and "covers N of M" should not change with the knobs' threshold.
 */
export const REQ_CONFIDENCE = 0.8
/** The server's batch (parity.MAX_SENTENCES). */
const MAX_SENTENCES = 20
const MAX_SCORED = 400

export type ReqPin = { req: number; label: string; sentence: Span; text: string; p: number; element: HTMLButtonElement; labelElement: HTMLElement }

type Options = {
  source: ReqSource
  /** Scores that came back on a control realize call. */
  listen?: Set<(scores: ReqScores, sentences: Sentence[]) => void>
  layer: HTMLElement
  /** The pins or the count changed. */
  onChange: () => void
  /** A pin is pointed at or focused (W2: its CV bullet shows), or left. */
  onHover?: (pin: ReqPin | undefined) => void
  /** A pin is pressed (W2: its CV bullet becomes an attention box). */
  onPick?: (pin: ReqPin) => void
}

export function createReqPins({ source, listen, layer, onChange, onHover, onPick }: Options) {
  let labels: string[] = []
  /** By sentence text: each requirement's score. */
  const scored = new Map<string, number[]>()
  const asking = new Set<string>()
  let story: StoryLayout = { content: "", text: "", combined: "", sentences: [] }
  let timer: number | undefined
  let controller: AbortController | undefined
  const elements = new Map<number, { element: HTMLButtonElement; labelElement: HTMLElement }>()
  let pins: ReqPin[] = []
  let shownKey = ""

  const receive = (scores: ReqScores, sentences: Sentence[]) => {
    if (scores.reqs.length) labels = scores.reqs
    const textOf = new Map(sentences.map(({ i, text }) => [i, text.trim()]))
    for (const { text } of sentences) if (!scored.has(text.trim())) scored.set(text.trim(), [])
    for (const { req, i, p } of scores.hits) {
      const text = textOf.get(i)
      if (text !== undefined) scored.get(text)![req] = p
    }
    while (scored.size > MAX_SCORED) scored.delete(scored.keys().next().value!)
    refresh()
  }
  listen?.add(receive)

  /** The shown, complete sentences: the only ones a pin can sit beside. */
  function shownSentences(): (Sentence & { span: Span })[] {
    return story.sentences.flatMap((span, i) =>
      span.end <= story.text.length + 1 && isComplete(story, i) ? [{ i, text: sentenceAt(story.combined, span).trim(), span }] : [])
  }

  /** Takes the text after a pass or a knob move (never mid-stream): scores what is new once it holds. */
  function follow(next: StoryLayout) {
    story = next
    refresh()
    window.clearTimeout(timer)
    timer = window.setTimeout(ask, SCORE_DELAY_MS)
  }

  async function ask() {
    const todo = shownSentences().filter(({ text }) => text && !scored.has(text) && !asking.has(text)).slice(0, MAX_SENTENCES)
    if (!todo.length) return
    const batch = todo.map(({ i, text }) => ({ i, text }))
    batch.forEach(({ text }) => asking.add(text))
    controller = new AbortController()
    try {
      receive(await source(batch, controller.signal), batch)
    } catch {
      // A failed score asks again on the next pass end.
    } finally {
      batch.forEach(({ text }) => asking.delete(text))
    }
  }

  /** Each requirement's best shown sentence at REQ_CONFIDENCE or more. */
  function refresh() {
    const best = new Map<number, { span: Span; text: string; p: number }>()
    for (const { text, span } of shownSentences()) {
      const scores = scored.get(text)
      if (!scores) continue
      scores.forEach((p, req) => {
        if (p === undefined || p < REQ_CONFIDENCE || req >= labels.length) return
        const had = best.get(req)
        if (!had || p > had.p) best.set(req, { span, text, p })
      })
    }
    const key = [labels.join("|"), ...[...best].map(([r, b]) => `${r}@${b.span.start}`)].join(";")
    pins = [...best].sort((a, b) => a[0] - b[0]).map(([req, b]) => ({ req, label: labels[req], sentence: b.span, text: b.text, p: b.p, ...elementOf(req) }))
    for (const [req, { element }] of elements) if (!best.has(req)) { element.remove(); elements.delete(req) }
    for (const pin of pins) {
      pin.labelElement.textContent = pin.label
      pin.element.setAttribute("aria-label", `Requirement shown: ${pin.label}. Show the CV line behind it; press to lead the next pass with it`)
    }
    if (key !== shownKey) {
      shownKey = key
      onChange()
    }
  }

  function elementOf(req: number) {
    let got = elements.get(req)
    if (!got) {
      const element = Object.assign(document.createElement("button"), { type: "button", className: "req-pin" })
      element.dataset.side = "right"
      const labelElement = document.createElement("span")
      element.append(labelElement)
      const pinOf = () => pins.find((p) => p.req === req)
      element.addEventListener("pointerenter", () => onHover?.(pinOf()))
      element.addEventListener("focus", () => onHover?.(pinOf()))
      element.addEventListener("pointerleave", () => onHover?.(undefined))
      element.addEventListener("blur", () => onHover?.(undefined))
      element.addEventListener("click", () => { const p = pinOf(); if (p) onPick?.(p) })
      layer.append(element)
      got = { element, labelElement }
      elements.set(req, got)
    }
    return got
  }

  return {
    follow,
    pins: () => pins,
    /** "covers 4 of 6": requirements with a pin, of those scored. */
    covers: () => ({ covered: pins.length, total: labels.length, labels }),
    dispose() {
      window.clearTimeout(timer)
      controller?.abort()
      listen?.delete(receive)
      for (const { element } of elements.values()) element.remove()
      elements.clear()
    },
  }
}

/**
 * W2: a CV line as an attention box's lead: its longest word (the most particular, as a box's keyword is) with up to
 * four words either side, so the next pass is led by what the line says.
 */
export function leadOfLine(line: string): { before: string; keyword: string; after: string } | undefined {
  const words = [...line.matchAll(/[\p{L}\p{N}][\p{L}\p{N}'’-]*/gu)]
  if (!words.length) return
  let k = 0
  words.forEach((w, i) => { if (w[0].length > words[k][0].length) k = i })
  const at = words[k].index!
  const from = words[Math.max(0, k - 4)].index!
  const last = words[Math.min(words.length - 1, k + 4)]
  return { before: line.slice(from, at), keyword: words[k][0], after: line.slice(at + words[k][0].length, last.index! + last[0].length) }
}
