import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { createRealizationTracker, REALIZED_CONFIDENCE, type RealizeHit, type RealizeSource, type Tracking } from "./realization"
import { storyLayoutOf } from "./storylayout"

const TEXT = "I build payment systems in Go. My service reconciled card payments. I would welcome a chat."
const track = (control: string, origin = 0): Tracking => ({ control, origin, controller: new AbortController() })
const story = (text = TEXT) => storyLayoutOf([text], text)

describe("createRealizationTracker", () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  const answering = (p: number) => vi.fn<RealizeSource>(async (controls, sentences) => controls.flatMap((_, control): RealizeHit[] => sentences.map(({ i }) => ({ control, i, p }))))

  it("asks every tracked control about every new complete sentence in one call, at most once per 300 ms", async () => {
    const source = answering(0.9)
    const onScore = vi.fn()
    const t = createRealizationTracker(source, onScore)
    const a = track("tone: warm (strong)"), b = track("pace: brisk (slight)")
    t.score([a, b], story())
    t.score([a, b], story())
    expect(source).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(299)
    expect(source).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(source).toHaveBeenCalledTimes(1)
    const [controls, sentences] = source.mock.calls[0]
    expect(controls).toEqual(["tone: warm (strong)", "pace: brisk (slight)"])
    expect(sentences.map((s) => s.i)).toEqual([0, 1, 2]) // the last ends in a full stop, so it is complete
    expect(onScore).toHaveBeenCalledTimes(1)
  })

  it("caches by control and sentence: only new sentences are asked about", async () => {
    const source = answering(0.5)
    const t = createRealizationTracker(source, () => {})
    const a = track("tone: warm (strong)")
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    expect(source).toHaveBeenCalledTimes(1)
    t.score([a], story(TEXT + " It was fun."))
    await vi.advanceTimersByTimeAsync(300)
    expect(source).toHaveBeenCalledTimes(2)
    expect(source.mock.calls[1][1]).toEqual([{ i: 3, text: "It was fun." }])
    // a second control asks again for the sentences it has not scored
    const b = track("pace: brisk (slight)")
    t.score([a, b], story(TEXT + " It was fun."))
    await vi.advanceTimersByTimeAsync(300)
    expect(source.mock.calls[2][0]).toEqual(["pace: brisk (slight)"])
  })

  it("leaves out a sentence still being written and sentences before the origin", async () => {
    const source = answering(0.5)
    const t = createRealizationTracker(source, () => {})
    const text = "One is here. Two is here. Three is being wri"
    t.score([track("tone: warm (strong)", text.indexOf("Two"))], story(text))
    await vi.advanceTimersByTimeAsync(300)
    expect(source.mock.calls[0][1].map((s) => s.i)).toEqual([1])
  })

  it("pins a sentence at 0.7 or more under the knob (the cover's threshold), and not below", async () => {
    const hits = new Map([["I build payment systems in Go.", 0.7], ["My service reconciled card payments.", 0.69]])
    const source: RealizeSource = async (_, sentences) => sentences.map(({ i, text }) => ({ control: 0, i, p: hits.get(text) ?? 0 }))
    const t = createRealizationTracker(source, () => {})
    const a = track("tone: warm (strong)")
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    expect(t.confidenceOf(a.control, "I build payment systems in Go.")! >= REALIZED_CONFIDENCE).toBe(true)
    expect(t.confidenceOf(a.control, "My service reconciled card payments.")! >= REALIZED_CONFIDENCE).toBe(false)
    const first = storyLayoutOf(["I build payment systems in Go."], TEXT)
    expect(t.realizedUnderKnob(a, first)).toMatchObject({ confidence: 0.7, best: true })
    expect(t.realizedUnderKnob({ ...a, origin: 5 }, first)).toBeUndefined() // the sentence starts before the origin
  })

  it("drops the answers of an aborted tracking and does not report them", async () => {
    const source = answering(0.9)
    const onScore = vi.fn()
    const t = createRealizationTracker(source, onScore)
    const a = track("tone: warm (strong)")
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    expect(onScore).toHaveBeenCalledTimes(1)
    const b = track("pace: brisk (slight)")
    t.score([b], story())
    b.controller.abort()
    await vi.advanceTimersByTimeAsync(300)
    expect(source).toHaveBeenCalledTimes(1) // aborted before the tick: nothing asked
    expect(t.confidenceOf(b.control, "I build payment systems in Go.")).toBeUndefined()
  })

  it("keeps going after a failed call", async () => {
    const err = vi.spyOn(console, "error").mockImplementation(() => {})
    const source = vi.fn<RealizeSource>(async () => { throw new Error("down") })
    const t = createRealizationTracker(source, () => {})
    const a = track("tone: warm (strong)")
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    expect(err).toHaveBeenCalledTimes(1)
    t.score([a], story())
    await vi.advanceTimersByTimeAsync(300)
    expect(source).toHaveBeenCalledTimes(2) // the failed sentences are asked again
    err.mockRestore()
  })

  it("aborts a request in flight once every tracking in it is aborted, and drops its answer", async () => {
    let signal!: AbortSignal
    let answer!: (h: RealizeHit[]) => void
    const source = vi.fn<RealizeSource>((_c, _s, s) => { signal = s; return new Promise((r) => (answer = r)) })
    const onScore = vi.fn()
    const t = createRealizationTracker(source, onScore)
    const a = track("tone: warm (strong)"), b = track("pace: brisk (slight)")
    t.score([a, b], story())
    await vi.advanceTimersByTimeAsync(300)
    a.controller.abort()
    expect(signal.aborted).toBe(false) // b still wants it
    b.controller.abort()
    expect(signal.aborted).toBe(true)
    answer([{ control: 0, i: 0, p: 0.9 }])
    await vi.advanceTimersByTimeAsync(0)
    expect(onScore).not.toHaveBeenCalled()
    expect(t.confidenceOf(a.control, "I build payment systems in Go.")).toBeUndefined()
  })

  it("dispose cancels a pending tick", async () => {
    const source = answering(0.9)
    const t = createRealizationTracker(source, () => {})
    t.score([track("tone: warm (strong)")], story())
    t.dispose()
    await vi.advanceTimersByTimeAsync(1000)
    expect(source).not.toHaveBeenCalled()
  })
})
