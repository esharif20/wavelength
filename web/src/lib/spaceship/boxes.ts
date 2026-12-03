// Wavelength's (not Spaceship's): element boxes, read once and kept until something moves them. Spaceship reads
// getBoundingClientRect wherever it needs one; on Wavelength's much larger page a read after a write forces a full
// layout, several times per frame at 6x CPU. The boxes kept here (the text column, the writer's layers, the tray)
// move only when the page scrolls, the window resizes or a watched element (the writer, its section, the document)
// changes size, and each of those clears them.
const cache = new Map<Element, DOMRect>()

export function box(el: Element): DOMRect {
  let r = cache.get(el)
  if (!r) {
    r = el.getBoundingClientRect()
    cache.set(el, r)
  }
  return r
}

/** Forget every box (something moved them). */
export function clearBoxes() {
  cache.clear()
  scrolled = null
}

/**
 * The page's scroll offset, kept from the last scroll event: reading window.scrollX flushes layout in Chrome, and the
 * knobs convert page points on every pointer move.
 */
let scrolled: { x: number; y: number } | null = null
export function pageScroll(): { x: number; y: number } {
  return (scrolled ??= { x: scrollX, y: scrollY })
}

const watched = typeof ResizeObserver === "function" ? new ResizeObserver(clearBoxes) : null

/** Clears the boxes whenever `el` changes size (returns the unwatch). */
export function watchBoxes(el: Element | null): () => void {
  if (!el || !watched) return () => {}
  watched.observe(el)
  return () => watched.unobserve(el)
}

if (typeof addEventListener === "function") {
  addEventListener("scroll", clearBoxes, { capture: true, passive: true })
  addEventListener("resize", clearBoxes, { passive: true })
}
