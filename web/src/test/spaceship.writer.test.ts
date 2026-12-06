// Gesture 1 at Spaceship parity (spaceship-parity §7 #2): a drag back past the rest discards the text past the knob,
// and the next 100 ms rest writes it again, once, from the knob. jsdom lays nothing out: the writer reads 8 px a
// character, a 640 px column and 22 px lines from the page origin.
import { afterEach, describe, expect, it, vi } from "vitest"
import { createWriter } from "../lib/spaceship/writer"
import type { Steering, TextSource } from "../lib/spaceship/textstream"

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

/** A source that streams `LETTER` (or a numbered continuation after a prefix), word by word, and records each call. */
function fakeSource() {
  const calls: { prefix: string; steering: Steering }[] = []
  const source: TextSource = {
    async *complete(prefix, steering, signal) {
      calls.push({ prefix, steering })
      const text = prefix ? ` Fresh ending number ${calls.length}.` : LETTER
      for (const w of text.match(/\s*\S+/g)!) {
        if (signal.aborted) return
        await Promise.resolve()
        yield w
      }
    },
  }
  return { calls, source }
}

const flush = async () => { for (let i = 0; i < 80; i++) await Promise.resolve() }

describe("Spaceship gesture 1: drag back and rest", () => {
  afterEach(() => vi.useRealTimers())

  it("discards past the knob on a drag back, then writes again once per rest, from the knob", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    const { calls, source } = fakeSource()
    const w = createWriter(el, { source, dimensions: [] })
    w.start()
    await flush()
    await vi.advanceTimersByTimeAsync(50)
    await flush()
    expect(calls).toHaveLength(1)
    // Knob to the end, and rest there: the rest is now the whole letter.
    const press = (type: string, x: number, y: number) => handle.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, buttons: 1 }))
    press("pointerdown", 0, 11)
    press("pointermove", 640, 33)
    await vi.advanceTimersByTimeAsync(150)
    const full = w.text()
    expect(full).toBe(LETTER)
    // Drag back into the third sentence: the text past the knob goes at once, before any rest.
    press("pointermove", 600, 11)
    const kept = w.text()
    expect(kept.length).toBeLessThan(full.length)
    expect(full.startsWith(kept)).toBe(true)
    expect(calls).toHaveLength(1)
    // Further back on the way: nothing asked until the knob rests.
    press("pointermove", 480, 11)
    await vi.advanceTimersByTimeAsync(50)
    expect(calls).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(100)
    await flush()
    expect(calls).toHaveLength(2)
    expect(calls[1].prefix).toBe(w.text().slice(0, calls[1].prefix.length))
    // 480 px is 60 characters: the knob rests after "moved", past the first sentence.
    expect(calls[1].prefix).toBe("I build payment systems at a small bank. Last year I moved")
    await vi.advanceTimersByTimeAsync(500)
    await flush()
    expect(calls).toHaveLength(2)
    expect(w.text()).toMatch(/Fresh ending number 2\.$/)
    w.dispose()
  })

  it("never discards the first sentence: dragging to the start sends no empty prefix", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    const { calls, source } = fakeSource()
    const w = createWriter(el, { source, dimensions: [] })
    w.start()
    await flush()
    await vi.advanceTimersByTimeAsync(50)
    await flush()
    const press = (type: string, x: number, y: number) => handle.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, buttons: 1 }))
    press("pointerdown", 0, 11)
    press("pointermove", 640, 33)
    await vi.advanceTimersByTimeAsync(150)
    press("pointermove", 0, 11)
    expect(w.text()).toBe("I build payment systems at a small bank.")
    await vi.advanceTimersByTimeAsync(200)
    await flush()
    expect(calls).toHaveLength(2)
    expect(calls[1].prefix).toBe("I build payment systems at a small bank.")
    w.dispose()
  })

  it("keyboard reading does not discard; W and V are not keys (cover feel 3: the controls are upstream's)", async () => {
    vi.useFakeTimers()
    const { el, handle } = mount()
    const { calls, source } = fakeSource()
    const w = createWriter(el, { source, dimensions: [] })
    w.start()
    await flush()
    await vi.advanceTimersByTimeAsync(50)
    await flush()
    const key = (k: string) => handle.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true }))
    key("End")
    await vi.advanceTimersByTimeAsync(150)
    for (let i = 0; i < 5; i++) key("ArrowLeft")
    await vi.advanceTimersByTimeAsync(300)
    expect(w.text()).toBe(LETTER)
    expect(calls).toHaveLength(1)
    key("w")
    key("v")
    await flush()
    await vi.advanceTimersByTimeAsync(300)
    expect(calls).toHaveLength(1)
    expect(w.text()).toBe(LETTER)
    w.dispose()
  })
})
