// Wavelength's (not Spaceship's): element boxes read once per animation frame. Spaceship reads
// getBoundingClientRect wherever it needs one; on Wavelength's much larger page a read after a write forces a full
// layout, several times per pointer move at 6x CPU. The boxes read here are of things that do not move during a
// frame's events (the text column, the writer's layers, the tray), so a box from earlier in the frame is exact.
const cache = new Map<Element, DOMRect>()
let scheduled = false

export function box(el: Element): DOMRect {
  let r = cache.get(el)
  if (!r) {
    r = el.getBoundingClientRect()
    cache.set(el, r)
    if (!scheduled) {
      scheduled = true
      requestAnimationFrame(clearBoxes)
    }
  }
  return r
}

/** Forget every box (a scroll or a resize moved them). */
export function clearBoxes() {
  cache.clear()
  scheduled = false
}

if (typeof addEventListener === "function") {
  addEventListener("scroll", clearBoxes, { capture: true, passive: true })
  addEventListener("resize", clearBoxes, { passive: true })
}
