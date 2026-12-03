// Adapted from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/layout.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: Spaceship lays lines out with @chenglou/pretext; here a small
// greedy wrap does the same job (`prepare`, `layoutNextLine`, same contract) with widths from a measure function,
// and it keeps hard line breaks, since a cover letter has paragraphs. `layoutLines` is Spaceship's, unchanged.
import type { Caret } from "./caret"

/** Pretext fits a line within `maxWidth` plus a small engine tolerance; kept so a line that fills the column exactly still fits. */
const FIT_TOLERANCE_PX = 1 / 64

export type Prepared = { text: string; widthOf: (s: string) => number }
export type Line = { text: string; width: number; end: number }

/** `widthOf` measures a run of text in the column's font (a canvas context's measureText, cached by the caller). */
export function prepare(text: string, widthOf: (s: string) => number): Prepared {
  return { text, widthOf }
}

/**
 * The next line from `cursor` (an index into the text) that fits `maxWidth`: whole words, spaces between them kept,
 * none at either end. A word too long for any line is placed alone and overflows, as pretext does; a newline ends
 * the line (and is used up), so a blank line in the text is an empty line here. Undefined past the end.
 */
export function layoutNextLine({ text, widthOf }: Prepared, maxWidth: number, cursor = 0): Line | undefined {
  let i = cursor
  while (text[i] === " " || text[i] === "\t") i++
  if (i >= text.length) return
  if (text[i] === "\n") return { text: "", width: 0, end: i + 1 }
  let line = ""
  let end = i
  const word = /[^\s]+/y
  for (;;) {
    word.lastIndex = i
    const m = word.exec(text)
    if (!m) break
    const gap = text.slice(end, i)
    const next = line ? line + gap.replace(/[\n\t]/g, " ") + m[0] : m[0]
    if (line && widthOf(next) > maxWidth + FIT_TOLERANCE_PX) break
    line = next
    end = i + m[0].length
    i = end
    while (text[i] === " " || text[i] === "\t") i++
    if (text[i] === "\n") return { text: line, width: widthOf(line), end: i + 1 }
    if (i >= text.length) break
  }
  return { text: line, width: widthOf(line), end }
}

export function layoutLines(layout: Prepared, caret: Caret, fullWidth: number) {
  const lines: string[] = []
  let cursor
  for (let i = 0; i <= caret.line; i++) {
    const width = i === caret.line ? caret.x : fullWidth
    const line = layoutNextLine(layout, width, cursor)
    if (!line || line.width > width + FIT_TOLERANCE_PX) break
    lines.push(line.text)
    cursor = line.end
  }
  return lines
}
