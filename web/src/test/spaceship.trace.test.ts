// Cover feel 3 E (owner: "the IDE thing where you highlight things and see they're contributing"): each sentence a
// steered pass writes is traced to the leads and vectors it answers to, from links scores (no model call) and the
// realisation p, while the pass streams.
import { afterEach, describe, expect, it, vi } from "vitest"
import { sourceOf, sourcesOf, TRACE_MIN } from "../lib/spaceship/trace"
import { createWriter } from "../lib/spaceship/writer"
import { simParity, type ParitySources } from "../lib/spaceship/parity"
import type { TextSource } from "../lib/spaceship/textstream"

describe("a sentence's sources", () => {
  it("the best lead or vector at TRACE_MIN or more, best first, at most 2", () => {
    expect(sourcesOf([0.2, 0.7, 0.5], [0.6])).toEqual([
      { kind: "lead", index: 1, score: 0.7 },
      { kind: "vector", index: 0, score: 0.6 },
    ])
    expect(sourceOf([0.1, 0.2], [undefined])).toBeUndefined()
    expect(sourcesOf([TRACE_MIN], [])).toHaveLength(1)
  })

  it("a vector the owner set comes before a lead at the same score", () => {
    expect(sourceOf([0.8], [0.8])).toEqual({ kind: "vector", index: 0, score: 0.8 })
  })
})

function mount() {
  document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
    <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
    <div class="sp-cursor"></div><div class="sp-status"></div></div>`
  const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
  const handle = q<HTMLButtonElement>(".sp-main")
  return {
    handle,
    el: { root: q<HTMLElement>(".sp-root"), text: q<HTMLElement>(".sp-text"), handle, futureLinks: q<SVGPathElement>(".fl"), tunedLink: q<SVGPathElement>(".tl"),
      hud: q<SVGGElement>(".hud"), knobLayer: q<HTMLElement>(".sp-layer"), template: q<HTMLTemplateElement>("template"), cursor: q<HTMLElement>(".sp-cursor"), status: q<HTMLElement>(".sp-status") },
  }
}

describe("the writer traces a steered pass as it streams", () => {
  afterEach(() => vi.useRealTimers())

  it("each finished sentence of the pass is scored once against the leads, and named to the lead it answers to", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third."
    const source: TextSource = {
      async *complete(prefix, _s, signal) {
        const text = prefix ? " the cloud. I would run your payment rails with the same care. I enjoy small teams." : LETTER
        for (const w of text.match(/\s*\S+/g)!) { if (signal.aborted) return; await Promise.resolve(); yield w }
      },
    }
    // links: the lead phrase "payment rails" scores high against the sentence that names payments, low otherwise.
    const influence = vi.fn<ParitySources["influence"]>(async function* (phrases, focus) {
      for (let i = 0; i < phrases.length; i++) yield { index: i, strength: /payment/.test(focus.text) && /payment/.test(phrases[i]) ? 0.8 : 0.1 }
    })
    const traces: { sentence: string; sources: { kind: string; index: number }[] }[] = []
    const w = createWriter(el, { source, dimensions: [], parity: { ...simParity, influence }, onTrace: (t) => traces.push(t) })
    w.start()
    await vi.advanceTimersByTimeAsync(200)
    const key = (k: string) => handle.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true }))
    key("End")
    for (let i = 0; i < 8; i++) key("ArrowLeft")
    await vi.advanceTimersByTimeAsync(200)
    w.addAdLead("payment rails")
    await vi.advanceTimersByTimeAsync(2000)
    expect(w.text()).toMatch(/I enjoy small teams\.$/)
    const bySentence = Object.fromEntries(traces.map((t) => [t.sentence, t.sources]))
    expect(bySentence["I would run your payment rails with the same care."]).toEqual([{ kind: "lead", index: 0, score: 0.8 }])
    expect(bySentence["I enjoy small teams."]).toEqual([])
    // Only the pass's own sentences: the kept ones before the knob are not traced again.
    expect(bySentence["I build payment systems at a small bank."]).toBeUndefined()
    // One links call per finished sentence of the pass (the one it joined mid-way read from its start), never per token.
    // (The rail scores the letter's own sentences too: those calls send the letter, not the leads.)
    const calls = influence.mock.calls.filter(([phrases]) => phrases.join() === "payment rails.")
    expect(calls.map(([p, f]) => [p, f.text])).toEqual([
      [["payment rails."], "Last year I moved our ledger onto the cloud."],
      [["payment rails."], "I would run your payment rails with the same care."],
      [["payment rails."], "I enjoy small teams."],
    ])
    w.dispose()
  })
})
