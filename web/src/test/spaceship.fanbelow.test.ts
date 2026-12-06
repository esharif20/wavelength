// Cover feel 2 A: the fan's readout names a pole and a strength, the middle of a scale is neutral, and the fan below
// the letter draws no backdrop and stays under the knob's line.
import { describe, expect, it } from "vitest"
import { poleOf, NEUTRAL, type Dimension } from "../lib/spaceship/dimension"
import { hudNodesOf, SWING_RADIANS } from "../lib/spaceship/futurehud"

const confidence: Dimension = { name: "confidence", kind: "scale", low: "modest", high: "assured" }
const tone: Dimension = { name: "tone", kind: "choice", options: ["warm", "plain", "brisk"] }

describe("poleOf", () => {
  it("names the nearer end of a scale and nothing in the middle fifth", () => {
    expect(poleOf({ dimension: confidence, position: 0.05 })).toBe("modest")
    expect(poleOf({ dimension: confidence, position: 0.3 })).toBe("modest")
    expect(poleOf({ dimension: confidence, position: 0.5 })).toBeUndefined()
    expect(poleOf({ dimension: confidence, position: 0.7 })).toBe("assured")
    expect(poleOf({ dimension: confidence, position: 1 })).toBe("assured")
    expect(NEUTRAL).toBe("neutral")
  })
  it("names a choice's option", () => {
    expect(poleOf({ dimension: tone, position: 0.9 })).toBe("brisk")
  })
})

describe("hudNodesOf below the letter", () => {
  const base = {
    center: { x: 400, y: 200 },
    rimRadius: 214,
    axis: 0,
    view: { phase: "tuning" as const, dimension: confidence, swing: 0 },
    readout: [{ text: "confidence:" }, { text: "neutral" }],
    knob: { swing: 0, distance: 120, radius: 7 },
  }
  it("draws a backdrop by default and none with backdrop: false", () => {
    expect(hudNodesOf(base).some((n) => n.dataset.role === "backdrop")).toBe(true)
    expect(hudNodesOf({ ...base, backdrop: false }).some((n) => n.dataset.role === "backdrop")).toBe(false)
  })
  it("puts every label, numeral and the readout below the knob's line when the axis points down", () => {
    const lineBottom = base.center.y + 14
    for (const swing of [-SWING_RADIANS, 0, SWING_RADIANS]) {
      const nodes = hudNodesOf({ ...base, backdrop: false, view: { ...base.view, swing }, knob: { ...base.knob, swing } })
      for (const n of nodes.filter((n) => n.tagName === "text")) expect(Number(n.getAttribute("y"))).toBeGreaterThan(lineBottom)
    }
  })
})
