import { afterEach, describe, expect, it, vi } from "vitest"
import { createPointer } from "./pointer"

// final-4 N1: the frame's hit-test cache was declared after the factory's return, so every frame with the hand over
// the writer threw a ReferenceError (temporal dead zone) and drew nothing.
describe("createPointer", () => {
  afterEach(() => vi.restoreAllMocks())
  it("draws a frame with the hand over the writer without throwing", () => {
    const root = document.createElement("div")
    const inner = document.createElement("p")
    const layer = document.createElement("div")
    root.append(inner)
    document.body.append(root, layer)
    const frames: FrameRequestCallback[] = []
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((f) => (frames.push(f), frames.length))
    Object.defineProperty(document, "elementFromPoint", { configurable: true, value: () => inner })
    const zoneAt = vi.fn(() => "other" as const)
    const p = createPointer({ root, layer, targets: () => [], isDragging: () => false, zoneAt, caretAt: () => undefined,
      selection: () => undefined, aim: () => undefined, pull: () => {} })
    inner.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 40, clientY: 30 }))
    expect(frames).toHaveLength(1)
    expect(() => frames[0](16)).not.toThrow()
    expect(zoneAt).toHaveBeenCalledWith(inner, 40, 30) // the hit test ran and found what is under the hand
    p.dispose()
  })

  // final-6 F5: above the knob, "76 words" covered the line being read; the main knob's chip goes where labelAt says.
  it("puts a target's label where labelAt says, not above the box", () => {
    const root = document.createElement("div")
    const inner = document.createElement("p")
    const layer = document.createElement("div")
    root.append(inner)
    document.body.append(root, layer)
    const frames: FrameRequestCallback[] = []
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((f) => (frames.push(f), frames.length))
    Object.defineProperty(document, "elementFromPoint", { configurable: true, value: () => inner })
    const target = { rects: [new DOMRect(30, 20, 20, 20)], pad: 5, label: () => "<b>76</b> words", labelAt: () => ({ x: 700, y: 21 }) }
    const p = createPointer({ root, layer, targets: () => [target], isDragging: () => false, zoneAt: () => "other" as const, caretAt: () => undefined,
      selection: () => undefined, aim: () => undefined, pull: () => {} })
    inner.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 40, clientY: 30 }))
    frames[0](16)
    const chip = layer.querySelector<HTMLElement>(".field-label")!
    expect(chip.textContent).toBe("76 words")
    expect(chip.style.translate).toBe("700px 21px")
    p.dispose()
  })

  // Owner 10:40: the crosshair showed on plain hovers. A press released on a chip (which stops its pointerup) left the
  // press on, and with a selection on the page every hover after drew the crosshair. It is for a held knob only.
  it("shows the crosshair only while the knob is held, never after a press released on a chip", () => {
    const root = document.createElement("div")
    const inner = document.createElement("p")
    const chip = document.createElement("button")
    chip.addEventListener("pointerup", (e) => e.stopPropagation())
    const layer = document.createElement("div")
    root.append(inner, chip)
    document.body.append(root, layer)
    const frames: FrameRequestCallback[] = []
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((f) => (frames.push(f), frames.length))
    Object.defineProperty(document, "elementFromPoint", { configurable: true, value: () => inner })
    let held = false
    const words = { anchor: new DOMRect(0, 0, 1, 10), focus: new DOMRect(20, 0, 1, 10), words: [new DOMRect(0, 0, 20, 10)] }
    const p = createPointer({ root, layer, targets: () => [], isDragging: () => held, zoneAt: () => "text" as const, caretAt: () => undefined,
      selection: () => words, aim: () => undefined, pull: () => {} })
    const frame = () => { while (frames.length) frames.shift()!(16) }
    chip.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, button: 0, clientX: 40, clientY: 30 }))
    chip.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 40, clientY: 30 }))
    inner.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 44, clientY: 32 }))
    frame()
    expect(layer.hasAttribute("data-held")).toBe(false)
    expect(layer.hasAttribute("data-live")).toBe(false) // the press ended, though the chip kept its pointerup
    held = true
    inner.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 48, clientY: 34 }))
    frame()
    expect(layer.hasAttribute("data-held")).toBe(true)
    p.dispose()
  })
})
