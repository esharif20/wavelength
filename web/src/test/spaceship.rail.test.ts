// Spaceship parity §7 #5: the left rail, its connections to the sentence at the knob, and keyword relevance.
import { describe, expect, it, vi } from "vitest"
import { createLeftRail, litOf, withContrast } from "../lib/spaceship/leftrail"
import { createWriter } from "../lib/spaceship/writer"
import { simParity, type ParitySources } from "../lib/spaceship/parity"
import type { TextSource } from "../lib/spaceship/textstream"

describe("rail meters (upstream left-rail)", () => {
  it("lights 1 to 10 cells, and none for an unscored line", () => {
    expect(litOf(undefined)).toBe(0)
    expect(litOf(0)).toBe(1)
    expect(litOf(0.5)).toBe(6)
    expect(litOf(1)).toBe(10)
  })

  it("stretches a wide range through an s-curve, and leaves a narrow one unstretched", () => {
    const [a, b, c] = withContrast([0.2, 0.5, 0.8])
    expect(a).toBe(0)
    expect(c).toBe(1)
    expect(b).toBeCloseTo(0.5)
    const narrow = withContrast([0.5, 0.55])
    expect(narrow[0]).toBeCloseTo(0.5)
    expect(narrow[1]).toBeGreaterThan(0.55)
  })
})

describe("rail meters step only while they have somewhere to go", () => {
  // Cover feel 3 (make test-web, 9 uncaught errors): a row sent back to the segment it shows stayed in the moving
  // set, and its next step read the cell before the first, undefined at 0 lit. Upstream has the same step.
  it("a meter set back to what it shows before a step does not step", () => {
    const frames: FrameRequestCallback[] = []
    const raf = vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => frames.push(cb))
    const el = document.createElement("div")
    const rail = createLeftRail(el, () => 22)
    const lines = [{ start: 0, end: 10 }, { start: 11, end: 20 }]
    const scored = { kind: "tip" as const, focus: { start: 11, end: 20 }, strengths: [{ span: { start: 0, end: 10 }, strength: 0.2 }, { span: { start: 11, end: 20 }, strength: 0.9 }] }
    try {
      rail.show({ lines, boxes: [] })
      rail.show({ lines, boxes: [], connection: scored })
      rail.show({ lines, boxes: [] })
      expect(() => { for (let t = 1000; frames.length; t += 50) frames.shift()!(t) }).not.toThrow()
      expect(el.querySelectorAll(".meter i[data-on]")).toHaveLength(0)
    } finally {
      raf.mockRestore()
    }
  })
})

describe("writer: the rail lights with no gesture once a sentence follows the knob", () => {
  it("scores the sentences before the knob against the next one, 400 ms after the text holds", async () => {
    document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
      <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
      <div class="sp-cursor"></div><div class="sp-status"></div></div>`
    const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
    const handle = q<HTMLButtonElement>(".sp-main")
    const LETTER = "I build payment systems. I moved our ledger onto streams. It cut settlement time by a third. I would like to talk."
    const source: TextSource = { async *complete() { yield LETTER } }
    const asked: { sentences: string[]; focus: string }[] = []
    const influence: ParitySources["influence"] = async function* (sentences, focus) {
      asked.push({ sentences, focus: focus.text })
      for (const index of sentences.keys()) yield { index, strength: index / Math.max(1, sentences.length - 1) }
    }
    const w = createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle, futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
      { source, dimensions: [], parity: { ...simParity, influence } })
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    // The knob after the second sentence: the third is complete and follows it.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }))
    for (let i = 0; i < 10; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true }))
    await vi.waitFor(() => expect(asked.length).toBeGreaterThan(0), { timeout: 2000 })
    expect(asked.at(-1)).toEqual({ sentences: ["I build payment systems.", "I moved our ledger onto streams."], focus: "It cut settlement time by a third." })
    const rail = document.querySelector(".sp-rail")!
    await vi.waitFor(() => expect(rail.querySelectorAll(".row").length).toBeGreaterThan(0))
    await vi.waitFor(() => expect(rail.getAttribute("data-focus")).toBe("tip"))
    w.dispose()
    expect(document.querySelector(".sp-rail")).toBeNull()
  })
})
