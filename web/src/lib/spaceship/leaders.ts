// Cover feel 3 (Lead, after landing E): a leader from the knob to a label (a parked or pinned vector, an ad chip)
// must never run across text. Parked labels sit level with the knob's line, so a straight leader read as a
// strikethrough of the words between the knob and the gutter. A leader now starts where it leaves the last text box it
// would cross, so one along the knob's line starts at the line's right end. The box keyword lines (upstream's
// contribution lines) end in the text on purpose and are not leaders.
import type { Point } from "./point"
import type { Segment } from "./links"

export type Box = { left: number; top: number; right: number; bottom: number }

/** How far, as a fraction of a to b, the segment is inside `box`: [enter, exit], or undefined if it misses it. */
function crossing(a: Point, b: Point, box: Box): [number, number] | undefined {
  let enter = 0
  let exit = 1
  const dx = b.x - a.x
  const dy = b.y - a.y
  // Liang-Barsky: clip the segment to each of the box's four sides in turn.
  for (const [p, q] of [[-dx, a.x - box.left], [dx, box.right - a.x], [-dy, a.y - box.top], [dy, box.bottom - a.y]] as const) {
    if (p === 0) {
      if (q < 0) return
      continue
    }
    const t = q / p
    if (p < 0) enter = Math.max(enter, t)
    else exit = Math.min(exit, t)
    if (enter > exit) return
  }
  // Touching an edge (a leader cleared to start exactly where it leaves a line) is not crossing.
  return exit - enter > 1e-6 ? [enter, exit] : undefined
}

/**
 * The part of the leader from `a` (the knob's side) to `b` (the label's) that crosses no box: it starts where it leaves
 * the last box it crosses. Undefined when the label end itself is in text (nothing of it can be drawn clear).
 */
export function clearOfText(segment: Segment | undefined, boxes: readonly Box[]): Segment | undefined {
  if (!segment) return
  const [a, b] = segment
  let from = 0
  for (const box of boxes) {
    const t = crossing(a, b, box)
    if (t) from = Math.max(from, t[1])
  }
  if (from === 0) return segment
  if (from >= 1 - 1e-6) return
  return [{ x: a.x + (b.x - a.x) * from, y: a.y + (b.y - a.y) * from }, b]
}

/** Whether any part of the segment is inside a box (for tests and the QA). */
export function crossesText(segment: Segment, boxes: readonly Box[]) {
  return boxes.some((box) => crossing(segment[0], segment[1], box) !== undefined)
}

const cache = new WeakMap<HTMLElement, { key: string; boxes: Box[] }>()

/**
 * The text's line boxes in page coordinates, one per line fragment, a pixel inside each edge (so a leader that only
 * touches a line's end does not count). Kept while the text and its place are the same.
 */
export function textBoxes(text: HTMLElement | undefined): Box[] {
  if (!text?.firstChild || typeof Range.prototype.getClientRects !== "function") return []
  const at = text.getBoundingClientRect()
  const key = `${text.textContent?.length}:${at.left + scrollX}:${at.top + scrollY}:${at.width}`
  const hit = cache.get(text)
  if (hit?.key === key) return hit.boxes
  const range = document.createRange()
  range.selectNodeContents(text)
  const boxes = [...range.getClientRects()]
    .filter((r) => r.width > 1 && r.height > 1)
    .map((r) => ({ left: r.left + scrollX + 1, top: r.top + scrollY + 1, right: r.right + scrollX - 1, bottom: r.bottom + scrollY - 1 }))
  cache.set(text, { key, boxes })
  return boxes
}
