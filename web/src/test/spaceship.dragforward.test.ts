// Cover feel 3 C (owner's live recording 2026-12-06): after dragging back to the first line, with the look-ahead
// refused, 25 s of forward drags and holds sent no /stream. Two empty passes (the repeat guard trimmed everything)
// had made the writer give up, and nothing but a further drag back asked again. A rest with no text past the knob is
// a new ask, as upstream's rest always is.
import { afterEach, describe, expect, it, vi } from "vitest"
import { createWriter } from "../lib/spaceship/writer"
import { simParity, type ParitySources } from "../lib/spaceship/parity"
import type { TextSource } from "../lib/spaceship/textstream"

const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third. I would bring that care to your team."

function mount() {
  document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
    <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
    <div class="sp-cursor"></div><div class="sp-status"></div></div>`
  const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
  const handle = q<HTMLButtonElement>(".sp-main")
  const captured = new Set<number>()
  handle.setPointerCapture = (id: number) => void captured.add(id)
  handle.hasPointerCapture = (id: number) => captured.has(id)
  handle.releasePointerCapture = (id: number) => void captured.delete(id)
  return {
    handle,
    el: { root: q<HTMLElement>(".sp-root"), text: q<HTMLElement>(".sp-text"), handle, futureLinks: q<SVGPathElement>(".fl"), tunedLink: q<SVGPathElement>(".tl"),
      hud: q<SVGGElement>(".hud"), knobLayer: q<HTMLElement>(".sp-layer"), template: q<HTMLTemplateElement>("template"), cursor: q<HTMLElement>(".sp-cursor"), status: q<HTMLElement>(".sp-status") },
  }
}
const flush = async () => { for (let i = 0; i < 80; i++) await Promise.resolve() }

describe("cover feel 3 C: dragging forward after a drag back writes", () => {
  afterEach(() => vi.useRealTimers())

  it("with the look-ahead refused and two empty passes, a forward drag's rest still sends a write and text appears", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    const prefixes: string[] = []
    // The first draft, then two passes the repeat guard trimmed to nothing, then a real continuation.
    const source: TextSource = {
      async *complete(prefix) {
        prefixes.push(prefix)
        const n = prefixes.length
        if (n === 1) { for (const w of LETTER.match(/\s*\S+/g)!) { await Promise.resolve(); yield w } }
        else if (n >= 4) { for (const w of " I moved our ledger onto streams.".match(/\s*\S+/g)!) { await Promise.resolve(); yield w } }
      },
    }
    const lookahead = vi.fn<ParitySources["lookahead"]>(async () => { throw Object.assign(new Error("429"), { status: 429 }) })
    const w = createWriter(el, { source, dimensions: [], parity: { ...simParity, lookahead } })
    w.start()
    await flush()
    await vi.advanceTimersByTimeAsync(50)
    await flush()
    const press = (type: string, x: number, y: number) => handle.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, buttons: 1 }))
    press("pointerdown", 0, 11)
    press("pointermove", 640, 33)
    await vi.advanceTimersByTimeAsync(150)
    // Back to the first line: the text past its first sentence goes; the rest asks, and the retry asks: both empty.
    press("pointermove", 0, 11)
    await vi.advanceTimersByTimeAsync(200)
    await flush()
    await vi.advanceTimersByTimeAsync(5000)
    await flush()
    expect(prefixes).toHaveLength(3)
    const before = w.text()
    expect(before).toBe("I build payment systems at a small bank.")
    // Forward along the line and rest: a write goes out from the knob and its text appears.
    press("pointermove", 200, 11)
    press("pointermove", 400, 11)
    await vi.advanceTimersByTimeAsync(150)
    await flush()
    await vi.advanceTimersByTimeAsync(100)
    await flush()
    expect(prefixes.length).toBeGreaterThanOrEqual(4)
    expect(prefixes[3]).toBe(before)
    expect(w.text()).toBe(before + " I moved our ledger onto streams.")
    w.dispose()
  })
})
