// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/status-line.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: the steering zone counts future knobs and the cover calls left
// today (no boxes or pins yet).
import type { StreamActivity } from "./textstream"

/** What the model is doing, and what the text holds and is steered by; `buffer` counts the generated words waiting past the knob. */
export type Status = StreamActivity & { words: number; buffer: number; steering: number; calls?: string }

/**
 * Writes `status` into `element` as three zones: what the model is doing, what the text holds, and what steers it.
 * Whether the model is streaming is marked on `element`, for the readings to show it. Model and text fields are labelled by a glyph that spells out its name on hover; a field not measured yet reads as a dash.
 */
const shown = new WeakMap<HTMLElement, string>()

export function showStatus(element: HTMLElement, { isGenerating, firstChunkMs, wordsPerSecond, words, buffer, steering, calls }: Status) {
  element.toggleAttribute("data-streaming", isGenerating)
  // Wavelength's: rebuilt only when a shown reading changes (it is called on every token and every knob move).
  const key = [wordsPerSecond === undefined ? "" : Math.round(wordsPerSecond), firstChunkMs === undefined ? "" : Math.round(firstChunkMs), words, buffer, steering, calls].join("|")
  if (shown.get(element) === key) return
  shown.set(element, key)
  element.replaceChildren(
    zone(
      field("rate", glyph("»", "rate"), wordsPerSecond === undefined ? undefined : `${Math.round(wordsPerSecond)}`, "w/s"),
      field("latency", glyph("▼", "latency to first chunk"), firstChunkMs === undefined ? undefined : `${Math.round(firstChunkMs)}`, "ms"),
    ),
    zone(field("words", glyph("¶", "words, + generated past the knob"), `${words}`, `+${buffer}`)),
    zone(field("steering", "steer", `${steering}`), field("calls", glyph("◷", "cover calls left today"), calls)),
  )
}

function zone(...fields: HTMLElement[]) {
  const span = document.createElement("span")
  span.className = "zone"
  span.append(...fields)
  return span
}

function field(name: string, label: string | Node, value?: string, suffix?: string) {
  const span = document.createElement("span")
  span.dataset.field = name
  const reading = Object.assign(document.createElement("b"), { textContent: value ?? "—" })
  if (value !== undefined && suffix) reading.append(Object.assign(document.createElement("small"), { textContent: suffix }))
  span.append(label, reading)
  return span
}

function glyph(symbol: string, name: string) {
  return Object.assign(document.createElement("abbr"), { textContent: symbol, title: name })
}
