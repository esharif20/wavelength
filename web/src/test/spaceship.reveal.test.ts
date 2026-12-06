// Cover feel B (brief cover-feel-1206) and 2 C: a stored letter waits at its start for the owner, who writes it on
// (a drag, or ▶ Write at stream pace with the word ticks) with no model call; dragging back rewinds, and a letter seen
// today shows whole.
// jsdom lays nothing out: the writer reads 8 px a character, a 640 px column and 22 px lines (spaceship.writer.test).
import { afterEach, describe, expect, it, vi } from "vitest"
import { createWriter, REVEAL_WPS, WRITE_HINT, WRITE_HINT_KEY } from "../lib/spaceship/writer"
import { sounds } from "../lib/spaceship/sounds"
import { markSeen, seenToday } from "../components/cover/SpaceshipWriter"
import type { TextSource } from "../lib/spaceship/textstream"

const LETTER = "I build route planners for a small courier firm. Last year I moved our depot scheduler onto queues. It cut missed pickups by a fifth. I would bring that care to your team."
const WORDS = LETTER.split(" ").length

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

function source() {
  const calls: string[] = []
  const s: TextSource = { async *complete(prefix) { calls.push(prefix); yield " More." } }
  return { calls, source: s }
}
const shownWords = (w: { knobOffset(): number; text(): string }) => w.text().slice(0, w.knobOffset()).split(/\s+/).filter(Boolean).length

describe("cover feel B: a stored letter written on from the knob", () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks() })

  it("waits at the letter's start: nothing plays until the owner does, with a first-time hint", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "requestAnimationFrame", "cancelAnimationFrame", "performance"] })
    localStorage.clear()
    const { el, handle } = mount()
    const { calls, source: s } = source()
    const w = createWriter(el, { source: s, dimensions: [], initial: LETTER, reveal: true })
    expect(w.text()).toBe(LETTER)
    await vi.advanceTimersByTimeAsync(2000)
    expect(shownWords(w)).toBe(0)
    expect(document.querySelector(".sp-writehint")?.textContent).toBe(WRITE_HINT)
    expect(handle.hasAttribute("data-writehint")).toBe(true)
    expect(calls).toEqual([])
    w.dispose()
  })

  it("▶ Write plays it on at stream pace with word ticks, asking nothing; again pauses; the hint goes for good", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "requestAnimationFrame", "cancelAnimationFrame", "performance"] })
    localStorage.clear()
    const tick = vi.spyOn(sounds, "word")
    const { el, handle } = mount()
    const { calls, source: s } = source()
    const w = createWriter(el, { source: s, dimensions: [], initial: LETTER, reveal: true })
    w.play()
    expect(document.querySelector(".sp-writehint")).toBeNull()
    expect(localStorage.getItem(WRITE_HINT_KEY)).toBe("1")
    await vi.advanceTimersByTimeAsync(200)
    const early = shownWords(w)
    // 50 words a second: about 10 words in 200 ms (frames land on 16 ms steps).
    expect(early).toBeGreaterThanOrEqual(REVEAL_WPS * 0.15)
    expect(early).toBeLessThan(WORDS)
    expect(tick).toHaveBeenCalled()
    w.play()
    await vi.advanceTimersByTimeAsync(500)
    const paused = shownWords(w)
    expect(paused).toBeLessThan(WORDS)
    await vi.advanceTimersByTimeAsync(500)
    expect(shownWords(w)).toBe(paused)
    // Space on the knob plays it again, to the end.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: " ", bubbles: true }))
    await vi.advanceTimersByTimeAsync(2000)
    expect(shownWords(w)).toBe(WORDS)
    expect(calls).toEqual([])
    w.dispose()
    // Opened again: no hint.
    const again = mount()
    const w2 = createWriter(again.el, { source: s, dimensions: [], initial: LETTER, reveal: true })
    expect(document.querySelector(".sp-writehint")).toBeNull()
    w2.dispose()
  })

  it("dragging forward shows the rest at once; dragging back rewinds and keeps the text, with no call on rest", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "requestAnimationFrame", "cancelAnimationFrame", "performance"] })
    const { el, handle } = mount()
    const { calls, source: s } = source()
    const w = createWriter(el, { source: s, dimensions: [], initial: LETTER, reveal: true })
    await vi.advanceTimersByTimeAsync(50)
    const press = (type: string, x: number, y: number) => handle.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, buttons: 1 }))
    press("pointerdown", 0, 11)
    press("pointermove", 640, 99)
    expect(shownWords(w)).toBe(WORDS)
    await vi.advanceTimersByTimeAsync(300)
    press("pointermove", 200, 11)
    expect(shownWords(w)).toBeLessThan(WORDS)
    expect(w.text()).toBe(LETTER)
    await vi.advanceTimersByTimeAsync(1000)
    expect(w.text()).toBe(LETTER)
    expect(calls).toEqual([])
    // Nothing plays by itself: the knob stays where the owner left it.
    expect(shownWords(w)).toBeLessThan(WORDS)
    w.dispose()
  })

  it("without reveal a stored letter shows whole, the knob at its end", () => {
    const { el } = mount()
    const w = createWriter(el, { source: source().source, dimensions: [], initial: LETTER })
    expect(shownWords(w)).toBe(WORDS)
    w.dispose()
  })

  it("a letter is seen for the rest of its day, and only with the same words", () => {
    localStorage.clear()
    const day = new Date("2026-12-06T10:00:00Z")
    expect(seenToday("cover-e1", LETTER, day)).toBe(false)
    markSeen("cover-e1", LETTER, day)
    expect(seenToday("cover-e1", LETTER, new Date("2026-12-06T23:00:00Z"))).toBe(true)
    expect(seenToday("cover-e1", LETTER + " Thanks.", day)).toBe(false)
    expect(seenToday("cover-e2", LETTER, day)).toBe(false)
    expect(seenToday("cover-e1", LETTER, new Date("2026-12-07T08:00:00Z"))).toBe(false)
  })
})
