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
})
