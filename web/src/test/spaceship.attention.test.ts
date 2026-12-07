// Spaceship parity §7 #4: attention boxes and the one `lookahead` call they share with the dimension menu.
import { describe, expect, it, vi } from "vitest"
import { coverageOf, runsAtLeast } from "../lib/spaceship/attentionknobs"
import { boxFromLine, completeSentences, createLookahead, dimensionOf, wordsOf } from "../lib/spaceship/lookahead"
import { createWriter } from "../lib/spaceship/writer"
import type { Steering, TextSource } from "../lib/spaceship/textstream"
import { simParity, type ParitySources } from "../lib/spaceship/parity"

const TEXT = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It"

describe("boxFromLine (upstream live-attention)", () => {
  it("maps a bracketed phrase onto the text's words, at its last occurrence", () => {
    const words = wordsOf(TEXT)
    expect(boxFromLine("moved our [ledger] onto", words)).toEqual({ keyword: words.indexOf("ledger"), before: 2, after: 1 })
    // Not verbatim: only the bracketed keyword is kept, as a one-word box.
    expect(boxFromLine("moved the [ledger] into", words)).toEqual({ keyword: words.indexOf("ledger"), before: 0, after: 0 })
    expect(boxFromLine("nothing [here] at all", words)).toBeUndefined()
    // No brackets: the last word is the keyword.
    expect(boxFromLine("a small bank", words)).toEqual({ keyword: words.indexOf("bank"), before: 2, after: 0 })
  })
})

describe("box shading (upstream attention-knobs)", () => {
  it("counts coverage per word and finds the runs at each level", () => {
    const coverage = coverageOf([{ keyword: 2, before: 1, after: 1 }, { keyword: 3, before: 1, after: 2 }, { keyword: 9, before: 0, after: 5 }], 10)
    expect(coverage).toEqual([0, 1, 2, 2, 1, 1, 0, 0, 0, 1])
    expect(runsAtLeast(coverage, 1)).toEqual([[1, 5], [9, 9]])
    expect(runsAtLeast(coverage, 2)).toEqual([[2, 3]])
    expect(runsAtLeast(coverage, 3)).toEqual([])
  })
})

describe("lookahead", () => {
  it("asks once per complete-sentence prefix and taken axes, for boxes and menu alike", async () => {
    const fetch = vi.fn(async (_t: string, _k: string[]) => ({ phrases: ["moved our [ledger] onto"], dims: [{ name: "warmth", options: ["reserved", "warm"] }, { name: "tone", options: ["formal", "plain"] }, { name: "focus", options: ["x"] }] }))
    let taken: string[] = []
    const la = createLookahead(fetch, () => taken)
    const boxes = async (t: string) => { const out = []; for await (const b of la.attention(t, new AbortController().signal)) out.push(b); return out }
    expect(await boxes(TEXT)).toHaveLength(1)
    expect(await boxes(TEXT + " cut")).toHaveLength(1) // same sentence at the knob: cached
    const dims = []
    for await (const d of la.dimensions({ text: TEXT + " cut settlement", leads: [], taken: [] }, new AbortController().signal)) dims.push(d)
    expect(fetch).toHaveBeenCalledTimes(1)
    // Cover feel 3 B: the look-ahead's dims lead; the catalogue fills the menu to 5.
    expect(dims.slice(0, 2)).toEqual([{ name: "warmth", kind: "scale", low: "reserved", high: "warm" }, { name: "tone", kind: "choice", options: ["formal", "plain"] }])
    expect(dims).toHaveLength(5)
    await boxes(TEXT + " cut settlement time. And")
    expect(fetch).toHaveBeenCalledTimes(2) // a new sentence
    taken = ["Warmth"]
    await boxes(TEXT + " cut settlement time. And")
    expect(fetch).toHaveBeenCalledTimes(3) // a new axis taken
    expect(fetch.mock.calls[2]![1]).toEqual(["warmth"])
  })

  it("keys on complete sentences only", () => {
    expect(completeSentences("One. Two! Three")).toBe("One. Two!")
    expect(completeSentences("No end yet")).toBe("")
    expect(dimensionOf({ name: "focus", options: ["only one"] })).toBeUndefined()
  })
})

describe("writer: a double click on the knob reveals the boxes, and they lead the next pass", () => {
  it("expands from the lookahead and regenerates past the knob with the leads", async () => {
    document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
      <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
      <div class="sp-cursor"></div><div class="sp-status"></div></div>`
    const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
    const handle = q<HTMLButtonElement>(".sp-main")
    const calls: Steering[] = []
    const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third."
    const source: TextSource = {
      async *complete(prefix, steering) {
        calls.push(steering)
        yield prefix ? " More." : LETTER
      },
    }
    const lookahead = vi.fn(async () => ({ phrases: ["moved our [ledger] onto"], dims: [] }))
    const parity: ParitySources = { ...simParity, lookahead }
    const w = createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle, futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
      { source, dimensions: [], parity })
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    // Knob into the second sentence, then a double click.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 6; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    handle.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }))
    await vi.waitFor(() => expect(calls).toHaveLength(2))
    expect(lookahead).toHaveBeenCalledTimes(1)
    expect(calls[1].leads).toEqual([{ before: "moved our ", keyword: "ledger", after: " onto" }])
    // A second double click collapses: the boxes go, and the steering is stale again.
    handle.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }))
    await vi.waitFor(() => expect(calls).toHaveLength(3))
    expect(calls[2].leads).toEqual([])
    w.dispose()
  })
})

// Cover live 4: with the knob at the end of a finished letter, a double click revealed the boxes (their links showed)
// but no pass follows there, so the status line never counted them ("box N" stayed absent).
describe("writer: boxes revealed at the end of a finished letter are counted", () => {
  it("shows box N in the status line though no pass follows", async () => {
    document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
      <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
      <div class="sp-cursor"></div><div class="sp-status"></div></div>`
    const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
    const handle = q<HTMLButtonElement>(".sp-main")
    const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third."
    const prefixes: string[] = []
    const source: TextSource = { async *complete(prefix) { prefixes.push(prefix); if (!prefix) yield LETTER } }
    const lookahead = vi.fn(async () => ({ phrases: ["moved our [ledger] onto"], dims: [] }))
    const w = createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle, futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
      { source, dimensions: [], parity: { ...simParity, lookahead } })
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    await vi.waitFor(() => expect(handle.hasAttribute("data-generating")).toBe(false))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    const asked = prefixes.length
    handle.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }))
    await vi.waitFor(() => expect(q('.sp-status [data-field="boxes"] b').textContent).toBe("1"))
    expect(prefixes.length).toBe(asked)
    w.dispose()
  })
})
