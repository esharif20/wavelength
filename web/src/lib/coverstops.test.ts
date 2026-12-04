import { describe, expect, it } from "vitest"
import { nextStop, snapDials } from "./cover"

// The same stops as services/tailor/cover.py snap (tests/test_prewrite.py pins the edges there).
describe("cover stops", () => {
  it("snaps tone to its three bands and length to tenths", () => {
    expect(snapDials({ warmth: 0.33, technical: 0.67, length: 0.44 })).toEqual({ warmth: 0.17, technical: 0.83, length: 0.4 })
    expect(snapDials({ warmth: 0.34, technical: 0.66, length: 0.45 })).toEqual({ warmth: 0.5, technical: 0.5, length: 0.5 })
  })
  it("names the next stop along a move, and none past the end", () => {
    const d = { warmth: 0.5, technical: 0.2, length: 0.5 }
    expect(nextStop(d, "warmth", 1)).toEqual({ warmth: 0.83, technical: 0.17, length: 0.5 })
    expect(nextStop(d, "technical", -1)).toBeNull()
    expect(nextStop(d, "length", -1)).toEqual({ warmth: 0.5, technical: 0.17, length: 0.4 })
    expect(nextStop({ ...d, length: 1 }, "length", 1)).toBeNull()
  })
})
