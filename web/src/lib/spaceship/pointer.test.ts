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
})
