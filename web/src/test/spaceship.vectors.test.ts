// Spaceship parity §7 #6: a double press and hold on the knob opens a future knob whose menu is the look-ahead's
// dimensions; carrying it through the gate chooses one, and its setting steers the next pass. Cover feel C: a single
// hold opens the same knob (the cover's spokes fan is retired), and its menu never waits past MENU_WAIT_MS.
import { beforeAll, describe, expect, it, vi } from "vitest"
import { createWriter } from "../lib/spaceship/writer"
import { MENU_WAIT_MS, NO_OPTIONS } from "../lib/spaceship/futureknobs"
import { simParity, type ParitySources } from "../lib/spaceship/parity"
import type { Steering, TextSource } from "../lib/spaceship/textstream"

beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>
  p.setPointerCapture ??= () => {}
  p.releasePointerCapture ??= () => {}
  p.hasPointerCapture = () => true
  ;(document as unknown as Record<string, unknown>).elementFromPoint ??= () => null
})

const LETTER = "I build payment systems at a small bank. Last year I moved our ledger onto streams. It cut settlement time by a third."

function mount(realize?: ParitySources["realize"], slow?: ParitySources["lookahead"]) {
  document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
    <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"><span></span></button></template></div>
    <div class="sp-cursor"></div><div class="sp-status"></div></div>`
  const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
  const handle = q<HTMLButtonElement>(".sp-main")
  const calls: Steering[] = []
  const source: TextSource = { async *complete(prefix, steering) { calls.push(steering); yield prefix ? " More." : LETTER } }
  const lookahead = vi.fn(slow ?? (async () => ({ phrases: [], dims: [{ name: "warmth", options: ["reserved", "warm"] }, { name: "tone", options: ["formal", "plain"] }] })))
  const parity: ParitySources = { ...simParity, lookahead, ...(realize ? { realize } : {}) }
  const w = createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle, futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
    { source, dimensions: [], parity })
  return { w, handle, calls, lookahead }
}

const ev = (el: Element, type: string, x: number, y: number, t?: number) => {
  const e = Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, clientX: x, clientY: y, buttons: 1 })
  if (t !== undefined) Object.defineProperty(e, "timeStamp", { value: t })
  return el.dispatchEvent(e)
}
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

describe("vectors", () => {
  it("double press and hold opens a vector knob from the look-ahead; its setting steers the next pass", async () => {
    const { w, handle, calls, lookahead } = mount()
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 6; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    const knobAt = { x: 0, y: 0 }
    // jsdom: the knob's centre is where the writer put it; a press at the same spot.
    ev(handle, "pointerdown", knobAt.x, knobAt.y, 1000)
    ev(handle, "pointerup", knobAt.x, knobAt.y, 1050)
    ev(handle, "pointerdown", knobAt.x, knobAt.y, 1200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future")).not.toBeNull(), { timeout: 2000 })
    expect(lookahead).toHaveBeenCalledTimes(1)
    const future = document.querySelector<HTMLElement>(".knob.future")!
    await vi.waitFor(() => expect(future.hasAttribute("data-loading")).toBe(false))
    // Out through the gate, then further for strength, then drop.
    const main = handle.style.translate
    expect(main).toBeTruthy()
    for (let d = 10; d <= 200; d += 10) { ev(future, "pointermove", knobAt.x, knobAt.y + d); await wait(1) }
    expect(future.hasAttribute("data-tuned")).toBe(true)
    future.dispatchEvent(new Event("lostpointercapture"))
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(1), { timeout: 2000 })
    const last = calls.at(-1)!
    expect(last.controls).toHaveLength(1)
    expect(["warmth", "tone"]).toContain(last.controls[0].dimension.name)
    w.dispose()
  })

  it("cover feel 3 A: a single press held still never opens the fan (a single press is a drag); a double press held does", async () => {
    const { w, handle, lookahead } = mount()
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    ev(handle, "pointerdown", 0, 0, 5000)
    await wait(900)
    expect(document.querySelector(".knob.future")).toBeNull()
    ev(handle, "pointerup", 0, 0, 5900)
    ev(handle, "pointerdown", 0, 0, 7000)
    ev(handle, "pointerup", 0, 0, 7080)
    ev(handle, "pointerdown", 0, 0, 7200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future")).not.toBeNull(), { timeout: 2000 })
    expect(lookahead).toHaveBeenCalled()
    w.dispose()
  })

  it("cover feel 3 A: the + vector chip opens the same fan without the gesture", async () => {
    const { w, lookahead } = mount()
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    const chip = document.querySelector<HTMLButtonElement>(".sp-vectorchip")!
    expect(chip.textContent).toBe("+ vector")
    expect(chip.hidden).toBe(false)
    ev(chip, "pointerdown", 700, 0)
    await vi.waitFor(() => expect(document.querySelector(".knob.future")).not.toBeNull(), { timeout: 2000 })
    expect(lookahead).toHaveBeenCalled()
    w.dispose()
  })

  it("cover feel 3 A: pressing the knob blocks page selection until release", () => {
    const { w, handle } = mount()
    const stage = document.querySelector(".sp-root")!
    ev(handle, "pointerdown", 0, 0, 100)
    expect(stage.hasAttribute("data-knob-down")).toBe(true)
    const start = new Event("selectstart", { bubbles: true, cancelable: true })
    document.querySelector(".sp-text")!.dispatchEvent(start)
    expect(start.defaultPrevented).toBe(true)
    ev(handle, "pointerup", 0, 0, 200)
    expect(stage.hasAttribute("data-knob-down")).toBe(false)
    w.dispose()
  })

  it("cover feel C: a look-ahead that never answers ends in 3 s on a plain 'No options yet', never a stuck fan", async () => {
    const { w, handle, lookahead } = mount(undefined, () => new Promise(() => {}))
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    ev(handle, "pointerdown", 0, 0, 5000)
    ev(handle, "pointerup", 0, 0, 5080)
    ev(handle, "pointerdown", 0, 0, 5200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future")).not.toBeNull(), { timeout: 2000 })
    expect(lookahead).toHaveBeenCalled()
    const future = document.querySelector<HTMLElement>(".knob.future")!
    expect(future.hasAttribute("data-loading")).toBe(true)
    await vi.waitFor(() => expect(future.hasAttribute("data-loading")).toBe(false), { timeout: MENU_WAIT_MS + 1000, interval: 100 })
    expect(document.querySelector(".hud")!.textContent).toContain(NO_OPTIONS)
    w.dispose()
  }, 8000)

  it("a dropped knob tracks; one batched realize per pass end; it pins beside the sentence and goes when the knob moves back", async () => {
    const realize = vi.fn(async (controls: string[], sentences: { i: number; text: string }[]) =>
      controls.flatMap((_, control) => sentences.map(({ i }) => ({ control, i, p: 0.95 }))))
    const { w, handle, calls } = mount(realize)
    const status = document.querySelector(".sp-status")!
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    // After "streams.": the steered pass starts a new sentence there, past the tracking's origin.
    for (let i = 0; i < 7; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    ev(handle, "pointerdown", 0, 0, 1000)
    ev(handle, "pointerup", 0, 0, 1050)
    ev(handle, "pointerdown", 0, 0, 1200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future:not([data-loading])")).not.toBeNull(), { timeout: 2000 })
    const future = document.querySelector<HTMLElement>(".knob.future")!
    for (let d = 10; d <= 200; d += 10) { ev(future, "pointermove", 0, d); await wait(1) }
    future.dispatchEvent(new Event("lostpointercapture"))
    expect(future.hasAttribute("data-tracking")).toBe(true)
    // The steered pass writes past the knob; its end asks once for every tracked control and new sentence.
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(1), { timeout: 2000 })
    await vi.waitFor(() => expect(realize).toHaveBeenCalledTimes(1), { timeout: 2000 })
    expect(realize.mock.calls[0][0][0]).toMatch(/^(warmth|tone): .+ \((slight|moderate|strong)\)$/)
    expect(realize.mock.calls[0][1].map((s) => s.text)).toContain("More.")
    // The knob reads on into the scored sentence: it pins, and stops steering.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    await vi.waitFor(() => expect(future.hasAttribute("data-pinned")).toBe(true))
    expect(future.textContent).toMatch(/95%/)
    expect(status.querySelector('[data-field="pinned"] b')!.textContent).toBe("1")
    await wait(400)
    expect(realize).toHaveBeenCalledTimes(1)
    // Back before its sentence: the pin goes.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }))
    await vi.waitFor(() => expect(document.querySelector(".knob.future")).toBeNull())
    w.dispose()
  })
})
