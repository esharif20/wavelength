import { describe, expect, it } from "vitest"
import { placeInRightMargin, type MarginPin } from "./marginpins"

function pin(y: number, size: number, labelHeight: number): MarginPin {
  const element = document.createElement("div")
  const label = document.createElement("div")
  Object.defineProperty(element, "offsetWidth", { value: size })
  Object.defineProperty(label, "offsetHeight", { value: labelHeight })
  return { anchor: { x: 100, y }, element, label }
}

describe("placeInRightMargin", () => {
  it("puts each knob in the gutter, level with its sentence, and wraps its label to the room", () => {
    Object.defineProperty(document.documentElement, "clientWidth", { configurable: true, value: 1000 })
    const [p] = [pin(200, 20, 10)]
    const [at] = placeInRightMargin([p], 700)
    expect(at).toEqual({ x: 700 + 8 + 10, y: 200 })
    expect(p.label.style.maxWidth).toBe(`${1000 - 700 - 20 - 32}px`)
  })

  it("stacks pins downward in anchor order so they never overlap, returning points in input order", () => {
    Object.defineProperty(document.documentElement, "clientWidth", { configurable: true, value: 1000 })
    const pins = [pin(110, 20, 40), pin(100, 20, 40), pin(400, 20, 10)]
    const pts = placeInRightMargin(pins, 700)
    expect(pts[1].y).toBe(100) // highest anchor first
    expect(pts[0].y).toBe(148) // below the first: its bottom 120 + gap 8 + half its height 20
    expect(pts[0].y).toBeGreaterThanOrEqual(pts[1].y + 40 + 8)
    expect(pts[2].y).toBe(400) // far enough away: level with its sentence
  })

  it("never gives a negative width when the gutter is narrower than the knob", () => {
    Object.defineProperty(document.documentElement, "clientWidth", { configurable: true, value: 710 })
    const p = pin(10, 20, 10)
    placeInRightMargin([p], 700)
    expect(p.label.style.maxWidth).toBe("0px")
  })
})
