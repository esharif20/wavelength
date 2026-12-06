// Cover feel 3 E (the live path's missing ghost, Lead 2026-12-06): on the live path a steer sends several /stream
// passes, each replacing the one before while it streams. Each new pass took its "before" from the text the previous
// pass had rewritten (and the changed words it found were dropped before they were shown), so a later pass writing
// the same words diffed to nothing and no changed word was underlined.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { createWriter } from "../lib/spaceship/writer"
import type { TextSource } from "../lib/spaceship/textstream"

const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third. I would bring that care to your team."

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
const flush = async () => { for (let i = 0; i < 80; i++) await Promise.resolve() }
const highlights = new Map<string, { size: number }>()
let stubbedRect = false

describe("cover feel 3 E: the steered pass's changed words on the live path", () => {
  beforeEach(() => {
    highlights.clear()
    vi.stubGlobal("CSS", { highlights, escape: (s: string) => s })
    vi.stubGlobal("Highlight", class { size: number; constructor(...r: unknown[]) { this.size = r.length } })
    // jsdom's Range has no boxes; the automatic boxes' underlines read one when the look-ahead answers.
    if (!Range.prototype.getBoundingClientRect) {
      Range.prototype.getBoundingClientRect = () => new DOMRect()
      stubbedRect = true
    }
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    if (stubbedRect) Reflect.deleteProperty(Range.prototype, "getBoundingClientRect")
    stubbedRect = false
  })

  it("a steer that sends a second pass after the first ended still underlines what the steer changed", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    let n = 0
    const source: TextSource = {
      async *complete(prefix, _steering, signal) {
        n += 1
        // Every steered pass writes the same ending (the steering is the same by the last pass).
        const text = prefix ? " A different ending for the same steer." : LETTER
        for (const w of text.match(/\s*\S+/g)!) {
          if (signal.aborted) return
          await Promise.resolve()
          yield w
        }
      },
    }
    const w = createWriter(el, { source, dimensions: [] })
    w.start()
    await vi.advanceTimersByTimeAsync(200)
    await flush()
    expect(w.text()).toBe(LETTER)
    const key = (k: string) => handle.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true }))
    key("End")
    for (let i = 0; i < 14; i++) key("ArrowLeft")
    await vi.advanceTimersByTimeAsync(200)
    // The steer: one pass, then a second once the first has ended, as the live path sends them.
    w.addAdLead("payment systems")
    await vi.advanceTimersByTimeAsync(400)
    await flush()
    expect(n).toBe(2)
    w.addAdLead("ledger")
    await vi.advanceTimersByTimeAsync(3000)
    await flush()
    expect(n).toBe(3)
    expect(w.text()).toMatch(/A different ending for the same steer\.$/)
    key("End")
    await vi.advanceTimersByTimeAsync(50)
    const underlined = [...highlights].filter(([k]) => k.startsWith("steer-ghost-")).reduce((a, [, h]) => a + h.size, 0)
    expect(underlined).toBeGreaterThan(0)
    w.dispose()
  })
})
