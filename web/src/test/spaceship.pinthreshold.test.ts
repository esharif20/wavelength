// Release 2 (Lead, after the live e2e): a letter's vectors are subtler than a story's. Live realize scores for one
// tracked control were max 0.79, 0.75, 0.60 and 0.26, so at upstream's 0.8 a cover knob never pinned. At 0.7 it pins,
// and at most at the best-scored sentence since it was dropped (one pin per pass), never at a lesser one first.
import { describe, expect, it } from "vitest"
import { createRealizationTracker, REALIZED_CONFIDENCE, type RealizeSource } from "../lib/spaceship/realization"
import { storyLayoutOf } from "../lib/spaceship/storylayout"

const S = ["I wrote pytest suites for a rules engine.", "I cut p99 latency by 38% with a cache.", "I like small teams.", "I can start in January."]
const LETTER = S.join(" ")
/** The live numbers, by sentence. */
const LIVE = [0.75, 0.79, 0.6, 0.26]
/** The knob just past sentence n (its text shown up to there). */
const at = (n: number) => storyLayoutOf([S.slice(0, n + 1).join(" ")], LETTER)

async function scored(scores: number[]) {
  const source: RealizeSource = async (_c, sentences) => sentences.map(({ i }) => ({ control: 0, i, p: scores[i] }))
  let done!: () => void
  const ready = new Promise<void>((r) => (done = r))
  const tracker = createRealizationTracker(source, () => done())
  const tracking = { control: "tone: plain (moderate)", origin: 0, controller: new AbortController() }
  tracker.score([tracking], at(S.length - 1))
  await ready
  return (n: number) => tracker.realizedUnderKnob(tracking, at(n))
}

describe("cover knob pins", () => {
  it("pins at 0.7, which the live scores reach and upstream's 0.8 did not", () => {
    expect(REALIZED_CONFIDENCE).toBe(0.7)
    expect(Math.max(...LIVE)).toBeLessThan(0.8)
    expect(Math.max(...LIVE)).toBeGreaterThanOrEqual(REALIZED_CONFIDENCE)
  })

  it("only the best sentence of the pass pins: 0.79, not the 0.75 before it", async () => {
    const under = await scored(LIVE)
    const pins = S.map((_, n) => under(n)).map((r) => !!r && r.best && r.confidence >= REALIZED_CONFIDENCE)
    expect(pins).toEqual([false, true, false, false])
    expect(under(0)).toMatchObject({ confidence: 0.75, best: false })
  })

  it("a pass whose best is 0.60 pins nowhere", async () => {
    const under = await scored([0.6, 0.26, 0.5, 0.3])
    expect(S.map((_, n) => under(n)).filter((r) => r && r.best && r.confidence >= REALIZED_CONFIDENCE)).toEqual([])
  })
})
