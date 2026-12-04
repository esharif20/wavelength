// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/status-line.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: the steering zone counts future knobs and the cover calls left
// today (no boxes or pins yet).
import type { StreamActivity } from "./textstream"

/** What the model is doing, and what the text holds and is steered by; `buffer` counts the generated words waiting past the knob. */
export type Status = StreamActivity & { words: number; buffer: number; steering: number; calls?: string }

/**
 * Writes `status` into `element` as two readable figures, the letter's words and today's cover calls left (final-5 R5:
 * the tray read "»21w/s ▼54ms ¶76+0 steer 0 ◷14/16"). Rate, first-word latency, words written ahead of the knob and
 * the steering count are behind a "?" (its title, and its label for screen readers). Whether the model is streaming
 * is marked on `element`, for the figures to show it.
 */
const shown = new WeakMap<HTMLElement, string>()

export function showStatus(element: HTMLElement, { isGenerating, firstChunkMs, wordsPerSecond, words, buffer, steering, calls }: Status) {
  element.toggleAttribute("data-streaming", isGenerating)
  // Wavelength's: rebuilt only when a shown reading changes (it is called on every token and every knob move).
  const key = [wordsPerSecond === undefined ? "" : Math.round(wordsPerSecond), firstChunkMs === undefined ? "" : Math.round(firstChunkMs), words, buffer, steering, calls].join("|")
  if (shown.get(element) === key) return
  shown.set(element, key)
  const [left, limit] = (calls ?? "").split("/")
  const more = [
    `Writing speed: ${wordsPerSecond === undefined ? "not measured yet" : `${Math.round(wordsPerSecond)} words a second`}`,
    `First words after: ${firstChunkMs === undefined ? "not measured yet" : `${Math.round(firstChunkMs)} ms`}`,
    `Written ahead of the knob: ${buffer} ${buffer === 1 ? "word" : "words"}`,
    `Dials steering it: ${steering}`,
  ].join("\n")
  const help = Object.assign(document.createElement("abbr"), { textContent: "?", title: more, tabIndex: 0, className: "sp-more" })
  help.setAttribute("aria-label", more.replaceAll("\n", ". "))
  element.replaceChildren(
    field("words", `${words}`, words === 1 ? " word" : " words"),
    ...(calls ? [field("calls", left && limit ? `${left} of ${limit}` : calls, " letters left today")] : []),
    help,
  )
}

function field(name: string, value: string, suffix: string) {
  const span = document.createElement("span")
  span.dataset.field = name
  const reading = Object.assign(document.createElement("b"), { textContent: value })
  reading.append(Object.assign(document.createElement("small"), { textContent: suffix }))
  span.append(reading)
  return span
}
