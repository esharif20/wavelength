// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/attention-knobs.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: the knob's circle and the layer the links are drawn in come from the
// writer (`mainCircle`, `toLayer`: the links are inside the cover page, not on the body); the page scroll is the
// cached one; a selection made with Alt held is left to the cover's emphasis boxes; the line height and stroke width
// are read once; jsdom (no Highlight API) paints nothing; `dispose`. Constants, gestures and sounds are upstream's.
import type { Point } from "./point"
import { startAttention, type AttentionBox, type AttentionGeneration, type AttentionSource, type Lead } from "./attention"
import { pageScroll } from "./boxes"
import { makeDraggable } from "./drag"
import { distance, linkBetween, pathOf } from "./links"
import { wordSpans, type Span } from "./segments"
import { sounds } from "./sounds"
import { domPointAt, textOffsetOf } from "./textoffsets"

const KEYWORD_HIGHLIGHT = "attention-word"
/** The keyword of the box under the pointer or being dragged, set apart since it is what a drag moves. */
const ACTIVE_KEYWORD_HIGHLIGHT = "attention-word-active"
/** Must match the `::highlight(attention-shade-N)` rules in spaceship.css. */
const SHADE_LEVELS = 5
/**
 * Cover feel 2 B (owner: "it doesn't do the highlighting like Spaceship"): the look-ahead's phrases, shown on their own
 * once the prefetch made at rest comes back, lighter than boxes the owner made. They do not steer until taken (a
 * double click takes them, as it takes the prefetch).
 */
const AUTO_SHADE = "attention-auto"
const AUTO_KEYWORD = "attention-word-auto"

type Circle = { center: Point; radius: number }

type AttentionKnobsOptions = {
  source: AttentionSource
  textElement: HTMLElement
  /** The main knob's circle (page px). */
  mainCircle: () => Circle
  /** Page point to the links layer's own coordinates. */
  toLayer: (p: Point) => Point
  /** Draws a line from each keyword's underline to the knob. */
  linkPath: SVGPathElement
  /** Draws the link of the box under the pointer or being dragged, instead of `linkPath`. */
  activeLinkPath: SVGPathElement
  isPastEnd: (point: Point) => boolean
  /** Called when the user changes the boxes or the text drops some; may fire in quick succession while dragging. Not called by `expand`, which the caller can await. */
  onChange: () => void
  /** Called with the text span of the box under the pointer (or being dragged) whenever it changes, or with undefined once there is none. */
  onHover: (phrase: Span | undefined) => void
  /** Called after the boxes are repainted, including while `expand` adds them. */
  onPaint?: () => void
  /** Cover feel 2 D: a selection made a box: its phrase's span in the text and the selection's viewport box. */
  onSelectBox?: (phrase: Span, rect: DOMRect) => void
  /** Cover feel 2 B: draws the automatic boxes' links to the knob, fainter than `linkPath`. */
  autoLinkPath?: SVGPathElement
}

const hasHighlights = () => typeof CSS !== "undefined" && "highlights" in CSS && typeof Highlight === "function"

/**
 * Attention knobs are shaded boxes of words: generated around keywords by expanding, or made from a text selection.
 * Dragging a box moves its keyword to the word under the pointer; double clicking a box deletes it.
 * `text` must equal the element's text with line breaks as spaces, so offsets match the DOM text, which may be split across child elements.
 */
export function createAttentionKnobs({ source, textElement, mainCircle, toLayer, linkPath, activeLinkPath, isPastEnd, onChange, onHover, onPaint, autoLinkPath, onSelectBox }: AttentionKnobsOptions) {
  let lineHeight = 0
  let strokeWidth = -1
  /** Later boxes are on top, so they are grabbed first. */
  let boxes: AttentionBox[] = []
  let grabbed: AttentionBox | undefined
  /** The box under the pointer or being dragged. */
  let active: AttentionBox | undefined
  let text = ""
  let words: Span[] = []
  let wordRects: DOMRect[] | undefined
  let prefetched: AttentionGeneration | undefined
  let shown: AttentionGeneration | undefined
  /** Cover feel 2 B: the prefetch's boxes, shown lightly while the text they were made for is the text. */
  let auto: AttentionBox[] = []
  /** The text a collapse cleared the automatic boxes on: they stay off until the text changes. */
  let autoOff: string | undefined
  /** The pointer's latest page x over the text, where box sounds come from. */
  let pointerX = 0
  const listeners = new AbortController()
  const signal = listeners.signal

  makeDraggable(textElement, { onStart: grab, onDrag: moveGrabbed, onDrop: dropGrabbed })
  textElement.addEventListener("mousedown", (event) => {
    if (boxAt(pointOf(event)) !== -1) event.preventDefault()
  }, { signal })
  textElement.addEventListener("pointermove", (event) => {
    pointerX = event.pageX
    const index = boxAt(pointOf(event))
    textElement.style.cursor = index === -1 ? "" : "grab"
    hover(grabbed ?? boxes[index])
  }, { signal })
  textElement.addEventListener("pointerleave", () => hover(grabbed), { signal })
  textElement.addEventListener("dblclick", (event) => {
    if (deleteBox(boxAt(pointOf(event)))) sounds.remove(event.pageX)
  }, { signal })
  document.addEventListener("pointerup", boxSelection, { signal })

  return {
    update,
    prefetch,
    expand,
    collapse,
    leads,
    spans,
    autoLeads,
    autoSpans,
    /** Repaints the links only (the knob moved, the text did not). */
    relink: paintFocus,
    isExpanded: () => boxes.length > 0 || shown !== undefined,
    /** Cover feel 2 B: how many automatic boxes are shown. */
    autoCount: () => auto.length,
    isDragging: () => grabbed !== undefined,
    /** Whether the page point is on a box, which a press there would drag. */
    isOverBox: (point: Point) => boxAt(point) !== -1,
    dispose() {
      listeners.abort()
      prefetched?.abort()
      shown?.abort()
    },
  }

  /** Repaints even when `nextText` is unchanged, because the main knob may have moved. */
  function update(nextText: string) {
    if (nextText !== text) {
      text = nextText
      words = wordSpans(text)
      wordRects = undefined
      const kept = boxes.filter(({ keyword }) => keyword < words.length)
      const isDropped = kept.length < boxes.length
      boxes = kept
      auto = []
      discardPrefetched()
      if (isDropped) onChange()
    }
    paint()
  }

  function leads(): Lead[] {
    return leadsOf(boxes)
  }

  /** The automatic boxes shown (not under an owner's box), as leads: the rail ranks and scores them too (G3). */
  function autoLeads(): Lead[] {
    return leadsOf(autoShownBoxes())
  }

  function autoSpans(): BoxSpans[] {
    return spansOf(autoShownBoxes())
  }

  function autoShownBoxes() {
    return auto.filter((box) => box.keyword < words.length && !boxes.some((b) => b.keyword === box.keyword))
  }

  function leadsOf(list: AttentionBox[]): Lead[] {
    return list.map((box) => {
      const [first, last] = spanOf(box, words.length)
      const keyword = words[box.keyword]
      return {
        before: text.slice(words[first].start, keyword.start),
        keyword: text.slice(keyword.start, keyword.end),
        after: text.slice(keyword.end, words[last].end),
      }
    })
  }

  /** Each box's phrase and keyword as spans of the text, and whether it is under the pointer or dragged; in the order of `leads`. */
  function spans(): BoxSpans[] {
    return spansOf(boxes)
  }

  function spansOf(list: AttentionBox[]): BoxSpans[] {
    return list.map((box) => {
      const [first, last] = spanOf(box, words.length)
      return { phrase: { start: words[first].start, end: words[last].end }, keyword: words[box.keyword], isActive: box === active }
    })
  }

  function prefetch() {
    if (words.length && prefetched?.text !== text) {
      prefetched = startAttention(source, text)
      void showAuto(prefetched)
    }
  }

  /** Shades the prefetch's boxes as they come back (it buffers, so a later expand replays the same ones). */
  async function showAuto(generation: AttentionGeneration) {
    if (autoOff === generation.text) return
    for await (const box of generation) {
      if (prefetched !== generation || generation.text !== text) return
      if (box.keyword >= words.length || boxes.some((b) => b.keyword === box.keyword)) continue
      auto = [...auto.filter((b) => b.keyword !== box.keyword), { ...box }]
      paint()
    }
  }

  /** Generates boxes, adding each as it arrives. */
  async function expand() {
    if (!words.length) return
    // No prefetch for this text: a fresh call, marked as the owner's reveal (live priority at the tailor).
    const generation = takePrefetched() ?? startAttention(source, text, { reveal: true })
    shown = generation
    auto = []
    let revealed = 0
    for await (const box of generation) {
      if (shown !== generation) return
      if (box.keyword >= words.length) continue
      addBox({ ...box })
      sounds.boxRevealed(revealed++, rectX(rangeOf(box.keyword, box.keyword)))
    }
    if (shown === generation) shown = undefined
  }

  /** Removes all boxes, including those still arriving. */
  function collapse() {
    shown?.abort()
    shown = undefined
    const hadBoxes = boxes.length > 0
    boxes = []
    auto = []
    autoOff = text
    discardPrefetched()
    paint()
    if (hadBoxes) onChange()
  }

  function takePrefetched() {
    const generation = prefetched
    prefetched = undefined
    if (generation?.text === text) return generation
    generation?.abort()
  }

  function discardPrefetched() {
    prefetched?.abort()
    prefetched = undefined
  }

  function boxSelection({ pageX, altKey }: PointerEvent) {
    // Alt+select is the cover's emphasis box; a plain selection is upstream's attention box.
    if (altKey) return
    const selection = getSelection()
    if (!selection?.rangeCount || selection.isCollapsed || !textElement.contains(selection.anchorNode)) return

    const range = selection.getRangeAt(0)
    const start = textOffsetOf(textElement, range.startContainer, range.startOffset)
    const end = textOffsetOf(textElement, range.endContainer, range.endOffset)
    const first = words.findIndex((word) => word.end > start)
    let last = -1
    for (let i = words.length - 1; i >= 0; i--) if (words[i].start < end) { last = i; break }
    if (first === -1 || last < first) return

    const keyword = Math.floor((first + last) / 2)
    const rect = typeof range.getBoundingClientRect === "function" ? range.getBoundingClientRect() : new DOMRect()
    selection.removeAllRanges()
    addBox({ keyword, before: keyword - first, after: last - keyword })
    sounds.boxCreate(pageX)
    onChange()
    onSelectBox?.({ start: words[first].start, end: words[last].end }, rect)
  }

  /** Adds `box` on top, replacing boxes on the same keyword. */
  function addBox(box: AttentionBox) {
    boxes = [...boxes.filter((other) => other !== box && other.keyword !== box.keyword), box]
    auto = auto.filter((other) => other.keyword !== box.keyword)
    paint()
  }

  /** Returns whether there was a box to delete. */
  function deleteBox(index: number) {
    if (index === -1) return false
    boxes.splice(index, 1)
    paint()
    onChange()
    return true
  }

  function grab(point: Point) {
    const index = boxAt(point)
    if (index === -1) return false
    grabbed = boxes.splice(index, 1)[0]
    boxes.push(grabbed)
    sounds.boxGrab(point.x)
    return true
  }

  function moveGrabbed(point: Point) {
    const word = wordNear(point)
    if (!grabbed || word === undefined || word === grabbed.keyword) return
    grabbed.keyword = word
    sounds.boxHop(point.x)
    paint()
    onChange()
  }

  function dropGrabbed() {
    if (grabbed) {
      addBox(grabbed)
      sounds.boxDrop(pointerX)
    }
    grabbed = undefined
  }

  function hover(box: AttentionBox | undefined) {
    if (box !== active) {
      if (box && !grabbed) sounds.boxHover(pointerX)
      active = box
      paintFocus()
    }
    if (!box) return onHover(undefined)
    const [first, last] = spanOf(box, words.length)
    onHover({ start: words[first].start, end: words[last].end })
  }

  /** Index of the topmost box containing `point` (-1 if none), treating the full line height as part of the box so lines leave no gaps. */
  function boxAt({ x, y }: Point) {
    if (!words.length || !boxes.length || typeof Range.prototype.getClientRects !== "function") return -1
    lineHeight ||= parseFloat(getComputedStyle(textElement).lineHeight) || 22
    for (let i = boxes.length - 1; i >= 0; i--) {
      const hit = [...rangeOf(...spanOf(boxes[i], words.length)).getClientRects()].some((rect) => {
        const { left, right, top, height } = pageRect(rect)
        return x >= left && x <= right && Math.abs(y - (top + height / 2)) <= lineHeight / 2
      })
      if (hit) return i
    }
    return -1
  }

  function paint() {
    if (!hasHighlights()) return onPaint?.()
    const coverage = coverageOf(boxes, words.length)
    for (let level = 1; level <= SHADE_LEVELS; level++) {
      const ranges = runsAtLeast(coverage, level).map(([first, last]) => rangeOf(first, last))
      CSS.highlights.set(`attention-shade-${level}`, new Highlight(...ranges))
    }
    // Automatic boxes are one light shade under the owner's (no stacking), never over a word an owner's box covers.
    const own = new Set(boxes.flatMap((box) => { const [a, b] = spanOf(box, words.length); return Array.from({ length: b - a + 1 }, (_, i) => a + i) }))
    const autoRanges = auto.flatMap((box) => {
      const [a, b] = spanOf(box, words.length)
      return Array.from({ length: b - a + 1 }, (_, i) => a + i).some((w) => own.has(w)) ? [] : [rangeOf(a, b)]
    })
    CSS.highlights.set(AUTO_SHADE, new Highlight(...autoRanges))
    paintFocus()
    onPaint?.()
  }

  /** Underlines each keyword and links it to the knob, the active box's apart from the others. */
  function paintFocus() {
    if (!hasHighlights()) return
    const isActive = (box: AttentionBox) => box === active && boxes.includes(box)
    const keywords = (shown: AttentionBox[]) => new Highlight(...shown.map(({ keyword }) => rangeOf(keyword, keyword)))
    const others = boxes.filter((box) => !isActive(box))
    const focused = boxes.filter(isActive)
    CSS.highlights.set(KEYWORD_HIGHLIGHT, keywords(others))
    CSS.highlights.set(ACTIVE_KEYWORD_HIGHLIGHT, keywords(focused))
    const autoShown = auto.filter((box) => !boxes.some((b) => b.keyword === box.keyword))
    CSS.highlights.set(AUTO_KEYWORD, keywords(autoShown))
    autoLinkPath?.setAttribute("d", linksOf(autoShown))
    linkPath.setAttribute("d", linksOf(others))
    activeLinkPath.setAttribute("d", linksOf(focused))
  }

  /** Links each keyword's underline end closer to the knob. */
  function linksOf(linked: AttentionBox[]) {
    if (!linked.length) return ""
    const main = mainCircle()
    const nearerEnd = (ends: Point[]) => ends.reduce((nearer, end) => (distance(end, main.center) < distance(nearer, main.center) ? end : nearer))
    return pathOf(linked.map(({ keyword }) => {
      const seg = linkBetween({ center: nearerEnd(underlineOf(keyword)), radius: 0 }, main)
      return seg && ([toLayer(seg[0]), toLayer(seg[1])] as [Point, Point])
    }))
  }

  /** Underline ends of `word`, assuming `text-underline-position: under` puts it at the bottom of the text box. */
  function underlineOf(word: number): [Point, Point] {
    const { left, right, bottom } = pageRect(rangeOf(word, word).getBoundingClientRect())
    if (strokeWidth < 0) strokeWidth = parseFloat(getComputedStyle(linkPath).strokeWidth) || 1
    const y = bottom - strokeWidth / 2
    return [
      { x: left, y },
      { x: right, y },
    ]
  }

  function wordNear(point: Point) {
    if (!words.length || isPastEnd(point)) return
    wordRects ??= words.map((_, index) => pageRect(rangeOf(index, index).getBoundingClientRect()))
    return nearestIndex(wordRects, point)
  }

  function rangeOf(firstWord: number, lastWord: number) {
    const range = document.createRange()
    range.setStart(...domPointAt(textElement, words[firstWord].start))
    range.setEnd(...domPointAt(textElement, words[lastWord].end))
    return range
  }

  function rectX(range: Range) {
    return typeof range.getBoundingClientRect === "function" ? pageRect(range.getBoundingClientRect()).x : 0
  }
}

export type BoxSpans = { phrase: Span; keyword: Span; isActive: boolean }

/** `[first, last]` words of `box`, clipped to the text. */
export function spanOf({ keyword, before, after }: AttentionBox, wordCount: number): [number, number] {
  return [Math.max(0, keyword - before), Math.min(wordCount - 1, keyword + after)]
}

/** Counts, per word, how many boxes include it. */
export function coverageOf(boxes: AttentionBox[], wordCount: number) {
  const coverage = new Array<number>(wordCount).fill(0)
  for (const box of boxes) {
    const [first, last] = spanOf(box, wordCount)
    for (let i = first; i <= last; i++) coverage[i]++
  }
  return coverage
}

/** Contiguous `[first, last]` word runs covered at least `level` times. */
export function runsAtLeast(coverage: number[], level: number) {
  const runs: [number, number][] = []
  coverage.forEach((count, i) => {
    if (count < level) return
    const run = runs.at(-1)
    if (run?.[1] === i - 1) run[1] = i
    else runs.push([i, i])
  })
  return runs
}

/** Prefers the nearest line, then the nearest word on that line, so gaps between lines and words still map to a word. */
function nearestIndex(rects: DOMRect[], point: Point) {
  const distance = (rect: DOMRect) => [gap(point.y, rect.top, rect.bottom), gap(point.x, rect.left, rect.right)]
  return rects.reduce((best, rect, i) => {
    const [dy, dx] = distance(rect)
    const [bestDy, bestDx] = distance(rects[best])
    return dy < bestDy || (dy === bestDy && dx < bestDx) ? i : best
  }, 0)
}

function gap(value: number, min: number, max: number) {
  return Math.max(min - value, 0, value - max)
}

function pointOf({ pageX, pageY }: MouseEvent): Point {
  return { x: pageX, y: pageY }
}

function pageRect({ x, y, width, height }: DOMRect) {
  const s = pageScroll()
  return new DOMRect(x + s.x, y + s.y, width, height)
}
