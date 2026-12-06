// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/status-line.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: the words and the cover calls left today in words, the readings
// behind a "?"; upstream's box, steer and pin zone is shown once any of them is above 0.
import type { StreamActivity } from "./textstream"

/** What the model is doing, and what the text holds and is steered by; `buffer` counts the generated words waiting past the knob. */
export type Status = StreamActivity & { words: number; buffer: number; steering: number; boxes?: number; pinned?: number; calls?: string
  /** The whole letter's words and its length target and cap (lane clen: the letter is finite). */
  length?: { total: number; target: number; cap: number } }

/** Where the letter is against its length: near (90% of the target), full (at the target) or at the cap. */
export function lengthState(l: Status["length"]): "near" | "full" | "cap" | undefined {
  if (!l) return
  if (l.total >= l.cap) return "cap"
  if (l.total >= l.target) return "full"
  if (l.total >= 0.9 * l.target) return "near"
}

/**
 * Writes `status` into `element` as two readable figures, the letter's words and today's cover calls left (final-5 R5:
 * the tray read "»21w/s ▼54ms ¶76+0 steer 0 ◷14/16"). Rate, first-word latency, words written ahead of the knob and
 * the steering count are behind a "?" (its title, and its label for screen readers). Whether the model is streaming
 * is marked on `element`, for the figures to show it.
 */
const shown = new WeakMap<HTMLElement, string>()

export function showStatus(element: HTMLElement, { isGenerating, firstChunkMs, wordsPerSecond, words, buffer, steering, boxes = 0, pinned = 0, calls, length }: Status) {
  element.toggleAttribute("data-streaming", isGenerating)
  // Wavelength's: rebuilt only when a shown reading changes (it is called on every token and every knob move).
  const state = lengthState(length)
  const key = [wordsPerSecond === undefined ? "" : Math.round(wordsPerSecond), firstChunkMs === undefined ? "" : Math.round(firstChunkMs), words, buffer, steering, boxes, pinned, calls, state, length?.target].join("|")
  if (shown.get(element) === key) return
  shown.set(element, key)
  const [left, limit] = (calls ?? "").split("/")
  const more = [
    `Writing speed: ${wordsPerSecond === undefined ? "not measured yet" : `${Math.round(wordsPerSecond)} words a second`}`,
    `First words after: ${firstChunkMs === undefined ? "not measured yet" : `${Math.round(firstChunkMs)} ms`}`,
    `Written ahead of the knob: ${buffer} ${buffer === 1 ? "word" : "words"}`,
    `Dials steering it: ${steering}`,
    ...(length ? [`Letter length: ${length.total} of about ${length.target} words${state === "full" || state === "cap" ? " (written to its length: drag back to rewrite)" : ""}`] : []),
  ].join("\n")
  const help = Object.assign(document.createElement("abbr"), { textContent: "?", title: more, tabIndex: 0, className: "sp-more" })
  help.setAttribute("aria-label", more.replaceAll("\n", ". "))
  const count = field("words", `${words}`, words === 1 ? " word" : " words")
  if (state && length) {
    count.dataset.length = state
    count.title = `${length.total} of about ${length.target} words`
  }
  element.replaceChildren(
    count,
    ...(calls ? [field("calls", left && limit ? `${left} of ${limit}` : calls, " letters left today")] : []),
    ...(boxes || steering || pinned ? [zone(tag("boxes", "box", boxes), tag("steering", "steer", steering), tag("pinned", "pin", pinned))] : []),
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

/** Upstream's "box 2 steer 1 pin 0" zone. */
function zone(...fields: HTMLElement[]) {
  const span = document.createElement("span")
  span.className = "zone"
  span.append(...fields)
  return span
}

function tag(name: string, label: string, value: number) {
  const span = document.createElement("span")
  span.dataset.field = name
  span.append(`${label} `, Object.assign(document.createElement("b"), { textContent: `${value}` }))
  return span
}
