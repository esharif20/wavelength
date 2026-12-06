// Cover feel 3 (Lead, after landing E): no leader from the knob to a label crosses a word. In e-mid-stream-trace.png the
// leader to a parked "confidence: assured" ran along the knob's line through the words, reading as a strikethrough.
import { describe, expect, it } from "vitest"
import { clearOfText, crossesText, type Box } from "../lib/spaceship/leaders"
import type { Segment } from "../lib/spaceship/links"

/** Three 22 px lines of text, the knob's line (the last) ending at x 560. */
const LINES: Box[] = [
  { left: 300, top: 0, right: 860, bottom: 20 },
  { left: 300, top: 22, right: 860, bottom: 42 },
  { left: 300, top: 44, right: 560, bottom: 64 },
]

describe("leaders clear of the text", () => {
  it("a leader along the knob's line starts at the line's right end", () => {
    const along: Segment = [{ x: 420, y: 54 }, { x: 880, y: 54 }]
    expect(crossesText(along, LINES)).toBe(true)
    const shown = clearOfText(along, LINES)!
    expect(shown[0].x).toBeCloseTo(560)
    expect(shown[1]).toEqual({ x: 880, y: 54 })
    expect(crossesText(shown, LINES)).toBe(false)
  })

  it("a diagonal leader up to a label beside an earlier line starts past every line it would cross", () => {
    const up: Segment = [{ x: 420, y: 54 }, { x: 900, y: 10 }]
    const shown = clearOfText(up, LINES)!
    expect(crossesText(shown, LINES)).toBe(false)
    expect(shown[1]).toEqual({ x: 900, y: 10 })
  })

  it("leaves a leader that crosses no text as it is, and draws none whose label end is in the text", () => {
    const below: Segment = [{ x: 420, y: 70 }, { x: 880, y: 90 }]
    expect(clearOfText(below, LINES)).toEqual(below)
    expect(clearOfText([{ x: 420, y: 54 }, { x: 500, y: 30 }], LINES)).toBeUndefined()
    expect(clearOfText(undefined, LINES)).toBeUndefined()
  })

  it("no seeded random leader from the knob's line to the right gutter crosses a line once cleared", () => {
    // Seeded, so a failure replays.
    let seed = 7
    const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647
    for (let i = 0; i < 2000; i++) {
      const a = { x: 300 + random() * 260, y: 46 + random() * 16 }
      const b = { x: 870 + random() * 200, y: random() * 120 }
      const shown = clearOfText([a, b], LINES)
      if (shown) expect(crossesText(shown, LINES)).toBe(false)
    }
  })
})
