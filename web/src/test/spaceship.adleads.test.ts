// Cover feel 2 D: a phrase selected in the job ad leads the next pass (source ad, at most 5 leads in all), and hovering
// a dropped vector turns the rail to that vector's realisation of each sentence (no call).
import { beforeAll, describe, expect, it, vi } from "vitest"
import { createWriter, MAX_LEADS } from "../lib/spaceship/writer"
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

describe("cover feel 2 D", () => {
  it("an ad phrase leads the next pass as source ad; at most 5 leads go; removed, it leads no more", async () => {
    const { w, handle, calls } = mount()
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 7; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    expect(w.addAdLead("  on-call   rota for payments ")).toBe(true)
    expect(w.addAdLead("on-call rota for payments")).toBe(false) // already there
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(1), { timeout: 3000 })
    const leads = calls.at(-1)!.leads
    expect(leads).toContainEqual({ before: "", keyword: "on-call rota for payments", after: "", source: "ad" })
    // A CV evidence line leads as source cv.
    expect(w.addAdLead("Ran Kubernetes clusters", "cv")).toBe(true)
    const k = calls.length
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(k), { timeout: 3000 })
    expect(calls.at(-1)!.leads).toContainEqual({ before: "", keyword: "Ran Kubernetes clusters", after: "", source: "cv" })
    w.removeAdLead("Ran Kubernetes clusters")
    for (const p of ["a", "b", "c", "d", "e", "f"]) w.addAdLead(`phrase ${p}`)
    const n = calls.length
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(n), { timeout: 3000 })
    const capped = calls.at(-1)!.leads
    expect(capped.length).toBe(MAX_LEADS)
    expect(capped.map((l) => l.keyword)).toEqual(["phrase b", "phrase c", "phrase d", "phrase e", "phrase f"])
    w.removeAdLead("phrase b")
    const m = calls.length
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(m), { timeout: 3000 })
    expect(calls.at(-1)!.leads.map((l) => l.keyword)).not.toContain("phrase b")
    w.dispose()
  })

  it("hovering a dropped vector focuses the rail on it; leaving gives the next sentence back", async () => {
    const realize = vi.fn(async (controls: string[], sentences: { i: number; text: string }[]) =>
      controls.flatMap((_, control) => sentences.map(({ i }) => ({ control, i, p: 0.4 }))))
    const { w, handle } = mount(realize)
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 7; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    ev(handle, "pointerdown", 0, 0, 1000)
    ev(handle, "pointerup", 0, 0, 1050)
    ev(handle, "pointerdown", 0, 0, 1200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future:not([data-loading])")).not.toBeNull(), { timeout: 2000 })
    const future = document.querySelector<HTMLElement>(".knob.future")!
    for (let d = 10; d <= 200; d += 10) { ev(future, "pointermove", 0, d); await wait(1) }
    future.dispatchEvent(new Event("lostpointercapture"))
    await vi.waitFor(() => expect(realize).toHaveBeenCalled(), { timeout: 3000 })
    const rail = document.querySelector<HTMLElement>(".sp-rail")!
    future.dispatchEvent(new Event("pointerenter"))
    await vi.waitFor(() => expect(rail.dataset.focus).toBe("vector"))
    expect(realize).toHaveBeenCalledTimes(1)
    future.dispatchEvent(new Event("pointerleave"))
    await vi.waitFor(() => expect(rail.dataset.focus).not.toBe("vector"))
    expect(realize).toHaveBeenCalledTimes(1)
    w.dispose()
  })

  it("a pin never sets off a rewrite: no pass follows it, and the steered text past the knob stays", async () => {
    const realize = vi.fn(async (controls: string[], sentences: { i: number; text: string }[]) =>
      controls.flatMap((_, control) => sentences.map(({ i }) => ({ control, i, p: 0.95 }))))
    const { w, handle, calls } = mount(realize)
    w.start()
    await vi.waitFor(() => expect(w.text()).toBe(LETTER))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 7; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    ev(handle, "pointerdown", 0, 0, 1000)
    ev(handle, "pointerup", 0, 0, 1050)
    ev(handle, "pointerdown", 0, 0, 1200)
    await vi.waitFor(() => expect(document.querySelector(".knob.future:not([data-loading])")).not.toBeNull(), { timeout: 2000 })
    const future = document.querySelector<HTMLElement>(".knob.future")!
    for (let d = 10; d <= 200; d += 10) { ev(future, "pointermove", 0, d); await wait(1) }
    future.dispatchEvent(new Event("lostpointercapture"))
    await vi.waitFor(() => expect(realize).toHaveBeenCalledTimes(1), { timeout: 3000 })
    // Read on a few words, into the steered sentence but short of its end: it pins there.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true }))
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    for (let i = 0; i < 1; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    await vi.waitFor(() => expect(future.hasAttribute("data-pinned")).toBe(true))
    const passes = calls.length, text = w.text()
    await wait(1500)
    expect(calls.length).toBe(passes)
    expect(w.text()).toBe(text)
    w.dispose()
  })
})

