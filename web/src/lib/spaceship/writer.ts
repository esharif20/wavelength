// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/main.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Spaceship's page wiring as a function over the cover writer's elements.
// Changes: everything is created inside `root` and placed relative to it (Spaceship places on the body); the text is
// a cover letter, so it is finite: a finished generation completes it and the buffer is no longer topped up, rather
// than kept 300 words ahead; no attention boxes, keyword relevance or left rail yet; the future knobs offer the
// writer's tone dimensions; claim-check marks are drawn on the shown text; keyboard scrubbing on the main knob; and
// `dispose`. The rest (rest and dwell timing, the discard on a drag back, top-up retries, pull steering, word ticks)
// is Spaceship's, line for line where it could be.
import { caretAt, isAhead, pointAt, type Caret, type TextMetrics } from "./caret"
import type { Dimension } from "./dimension"
import { makeDraggable } from "./drag"
import { createFutureKnobs } from "./futureknobs"
import { onPressAndHold } from "./hold"
import { layoutLines, layoutNextLine, prepare, type Prepared } from "./layout"
import { box, clearBoxes } from "./boxes"
import { centeredAt, type Point } from "./point"
import { createPointer, type Aim, type PointerTarget, type SelectionPreview, type Zone } from "./pointer"
import { wordSpans, type Span } from "./segments"
import { showStatus } from "./statusline"
import { storyLayoutOf, type StoryLayout } from "./storylayout"
import { domPointAt, textOffsetOf } from "./textoffsets"
import { createTextStream, type GenerationOutcome, type Steering, type TextSource } from "./textstream"
import { countWords, firstWords } from "./words"
import { sounds } from "./sounds"
import type { Sound } from "../sound/engine"

const DWELL_MS = 100
/** A top-up that adds no words (the source failed or said nothing) is retried after this long, doubling each time up to `MAX_RETRY_MS`. */
const RETRY_MS = 1000
const MAX_RETRY_MS = 16000
/** Double click and hold: the second press, if it starts within `DOUBLE_PRESS_MS` of the first and is held still, opens the fan menu after 100 ms plus this sweep (500 ms in all). */
const HOLD_MS = 400
const DOUBLE_PRESS_MS = 400
/** Drag speed, in px per ms, at which the word tick is softest. */
const DRAG_SPEED_FULL = 1.2
/** Spaceship's knob meter is full at 300 words past the knob; a letter is shorter, so it is full at a letter's length. */
const BUFFER_WORDS = 300

export type WriterElements = {
  root: HTMLElement
  text: HTMLElement
  handle: HTMLButtonElement
  futureLinks: SVGPathElement
  tunedLink: SVGPathElement
  hud: SVGGElement
  knobLayer: HTMLElement
  template: HTMLTemplateElement
  cursor: HTMLElement
  status: HTMLElement
  /** Wavelength's: the fact-check reader's layer (focus boxes around checked sentences), inside `root`. */
  boxes?: HTMLElement
}

export type WriterOptions = {
  source: TextSource
  dimensions: Dimension[]
  /** Text already written (a saved note): shown in full, with the knob at its end, and complete. */
  initial?: string
  /** The text changed (the whole letter as generated, and how many of its words are shown). */
  onText?(full: string, shown: number): void
  /** Sentence spans (in the full text) to mark as unsupported by the claim check. */
  unsupported?: () => Span[]
  /** Sentence spans the claim check found support for. */
  backed?: () => Span[]
  calls?: () => string | undefined
}

export function createWriter(el: WriterElements, opts: WriterOptions) {
  const { root, text: element, handle } = el
  const style = getComputedStyle(element)
  /** Measures runs of text in the column's font, as Spaceship's measure canvas does (words cached). */
  // jsdom (tests) has no canvas: there every character is 8 px wide.
  const measure = /jsdom/i.test(navigator.userAgent) ? null : document.createElement("canvas").getContext("2d")
  if (measure) measure.font = style.font
  const isJsdom = /jsdom/i.test(navigator.userAgent)
  /** The column's width: jsdom lays nothing out, so there it is 80 characters. */
  const columnWidth = () => box(element).width || (isJsdom ? 640 : 0)
  /** jsdom has no styles: a missing length is 0, a missing line height 22 px. */
  const px = (v: string) => parseFloat(v) || 0
  const lineHeightOf = () => parseFloat(style.lineHeight) || 22
  const widths = new Map<string, number>()
  const widthOf = (s: string) => {
    let w = widths.get(s)
    if (w === undefined) {
      w = measure ? measure.measureText(s).width : s.length * 8
      if (widths.size > 4000) widths.clear()
      widths.set(s, w)
    }
    return w
  }

  let caret: Caret = { line: 0, x: 0 }
  /** Where the main knob is (page point): kept from the point it was moved to, so reading it costs no layout. */
  let mainAt: Point = { x: 0, y: 0 }
  const KNOB_PX = handle.offsetWidth || 14
  const mainCircle = () => ({ center: mainAt, radius: KNOB_PX / 2 })
  let shownText = ""
  let story: StoryLayout = { content: "", text: "", combined: "", sentences: [] }
  let shownCount: number | undefined
  let restCount = 0
  let restTimer: number | undefined
  let isRegenerationHeld = false
  let dwellTimer: number | undefined
  let topUpTimer: number | undefined
  let retryAt = 0
  let retryMs = RETRY_MS
  let isFutureStale = false
  /** The letter ended on its own: nothing more is generated until something past the knob is discarded. */
  let isComplete = false
  let prepared: { text: string; layout: Prepared } | undefined
  let holdSound: Sound | undefined
  let didHold = false
  let lastDrag: { point: Point; at: number } | undefined
  let disposed = false
  /** Lines in the whole letter, for the page's height (sizePage). */
  let pageLines = -1
  /** The fact-check reader's pending frame (drawBoxes). */
  let boxFrame = 0
  /** The knob is moving: the boxes wait for it to rest. */
  let boxesHeld = false

  const stream = createTextStream(opts.source, render)
  const futureKnobs = createFutureKnobs({
    template: el.template,
    layer: el.knobLayer,
    mainKnob: handle,
    linkPath: el.futureLinks,
    tunedLinkPath: el.tunedLink,
    hud: el.hud,
    dimensions: opts.dimensions,
    onChange: invalidateFuture,
    toLayer,
    mainCircle,
  })

  const listeners = new AbortController()
  const on = <K extends keyof HTMLElementEventMap>(target: HTMLElement, type: K, f: (e: HTMLElementEventMap[K]) => void) =>
    target.addEventListener(type, f, { signal: listeners.signal })

  // A quick double click detaches every future knob; one whose second press was held opened the fan menu instead.
  on(handle, "dblclick", () => (didHold ? (didHold = false) : detachAll()))
  on(handle, "pointerenter", ({ buttons, pageX }) => buttons || sounds.knobHover(pageX))
  on(handle, "pointerdown", ({ pageX }) => {
    didHold = false
    sounds.knobGrab(pageX)
  })
  on(handle, "keydown", keyScrub)
  onPressAndHold(
    handle,
    HOLD_MS,
    ({ pageX, pageY, pointerId }) => {
      didHold = true
      futureKnobs.spawn({ x: pageX, y: pageY }, pointerId)
    },
    {
      onSweep: () => (holdSound = sounds.holdSweep(mainAt.x, HOLD_MS / 1000)),
      onSweepEnd: (completed) => completed || holdSound?.stop(),
      secondPressWithin: DOUBLE_PRESS_MS,
    },
  )
  // Dragging scrubs at once, forward or back.
  makeDraggable(handle, {
    onDrag: (point) => {
      handle.toggleAttribute("data-dragging", true)
      const before = shownCount
      moveTo(point)
      discardIfBehindRest()
      soundWordsCrossed(before, point)
    },
    onDrop: () => {
      if (handle.hasAttribute("data-dragging")) sounds.knobRelease(mainAt.x)
      handle.removeAttribute("data-dragging")
      lastDrag = undefined
    },
  })

  const pointer = createPointer({
    root,
    layer: el.cursor,
    targets: pointerTargets,
    isDragging: () => handle.hasAttribute("data-dragging") || root.querySelector(".future[data-dragging]") !== null,
    zoneAt,
    caretAt: caretBoxAt,
    selection: selectionPreview,
    aim: aimAt,
    pull: pullToward,
  })

  // The column changed width (a window resize, focus mode): boxes read before are stale, and the letter wraps to a
  // different number of lines, so the page is sized again before the knob is put back on its word.
  const resize = new ResizeObserver(() => {
    clearBoxes()
    if (prepared) {
      pageLines = -1
      sizePage(prepared.layout)
    }
    moveTo(pointAt(caret, metricsOf()))
    scheduleBoxes()
  })
  resize.observe(element)

  if (opts.initial) {
    // A saved letter: all of it shown, the knob at its end, nothing to generate.
    stream.restore(opts.initial)
    isComplete = true
    const end = caretAfterWords(countWords(opts.initial))
    if (end) caret = end
    restCount = countWords(opts.initial)
  }
  moveTo(pointAt(caret, metricsOf()))

  return {
    /** Something outside the knobs that steers changed (the base dials): the text past the knob is written again. */
    invalidate: invalidateFuture,
    /** The whole letter, as generated so far. */
    text: () => stream.text,
    /** Redraws the claim marks (new checks arrived). */
    mark: paintMarks,
    /** Adds a knob already tuned to `dimension`, midway at half strength, beside the main knob (the tray's buttons). */
    addKnob: (dimension: Dimension) => futureKnobs.addTuned(dimension)?.focus(),
    /** Starts the first draft. */
    start: () => topUp(),
    dispose() {
      disposed = true
      listeners.abort()
      pointer.dispose()
      resize.disconnect()
      futureKnobs.dispose()
      cancelAnimationFrame(boxFrame)
      stream.truncate(countWords(stream.text)) // aborts a running generation
      for (const t of [restTimer, dwellTimer, topUpTimer]) clearTimeout(t)
    },
  }

  /** The main knob's viewport box, from where it was put. */
  function mainRect() {
    return new DOMRect(mainAt.x - scrollX - KNOB_PX / 2, mainAt.y - scrollY - KNOB_PX / 2, KNOB_PX, KNOB_PX)
  }

  /** Page point to a point inside `root`, where the knobs and the links are placed. */
  function toLayer({ x, y }: Point): Point {
    const r = box(el.knobLayer)
    return { x: x - r.left - scrollX, y: y - r.top - scrollY }
  }

  /** The knob stops at the column's right edge, as no line reaches past it. */
  function moveTo({ x, y }: Point) {
    const { left } = box(element)
    const point = { x: Math.min(x, left + scrollX + px(style.paddingLeft) + columnWidth()), y }
    caret = caretAt(point, metricsOf())
    mainAt = point
    handle.style.translate = centeredAt(toLayer(point), KNOB_PX)
    // The fact-check boxes would trail a moving knob and cost a layout per word: hidden until it rests.
    if (!boxesHeld && el.boxes) { boxesHeld = true; el.boxes.style.visibility = "hidden" }
    render()
    restartRest()
  }

  /** The knob rests once it has not moved for `DWELL_MS`; the text past it is then generated again if a drag back discarded it. */
  function restartRest() {
    clearTimeout(restTimer)
    restTimer = window.setTimeout(() => {
      restCount = shownCount ?? 0
      isRegenerationHeld = false
      boxesHeld = false
      scheduleBoxes()
      if (isFutureStale) return regenerateFuture()
      topUp()
    }, DWELL_MS)
  }

  /** Dragging back far enough to hide the word the knob rested on means the reader wants another continuation, so the text past the knob is discarded at once. */
  function discardIfBehindRest() {
    const count = shownCount ?? 0
    if (count >= restCount) return
    stream.truncate(count)
    isComplete = false
    restCount = count
    isRegenerationHeld = true
  }

  function detachAll() {
    if (!futureKnobs.count()) return
    sounds.collapse(mainAt.x)
    futureKnobs.clear()
  }

  function render() {
    if (disposed) return
    const lines = layoutLines(prepareWords(), caret, columnWidth())
    const text = lines.join(" ")
    const count = countWords(text)

    if (count !== shownCount) restartDwell()
    shownCount = count
    scheduleTopUp()
    story = storyLayoutOf(lines, stream.text)
    if (element.textContent !== story.content) {
      element.textContent = story.content
      paintMarks()
    }
    shownText = text
    futureKnobs.layout()
    report()
    opts.onText?.(stream.text, count)
  }

  /** The text after the knob was steered by the previous future knobs, so it is regenerated once they settle. */
  function invalidateFuture() {
    isFutureStale = true
    restartDwell()
    report()
  }

  function report() {
    const activity = stream.activity()
    const buffer = Math.max(0, countWords(stream.text) - (shownCount ?? 0))
    handle.toggleAttribute("data-generating", activity.isGenerating)
    handle.style.setProperty("--buffer", `${isComplete && !activity.isGenerating ? 1 : Math.min(1, buffer / BUFFER_WORDS)}`)
    showStatus(el.status, { ...activity, words: shownCount ?? 0, buffer, steering: futureKnobs.controls().length, calls: opts.calls?.() })
  }

  function restartDwell() {
    clearTimeout(dwellTimer)
    dwellTimer = window.setTimeout(() => {
      if (isFutureStale) regenerateFuture()
      else topUp()
    }, DWELL_MS)
  }

  function regenerateFuture() {
    // Nothing written yet: the first draft is the owner's to start. The knob at the end of a finished letter has
    // nothing past it to steer: the change waits until the knob is dragged back.
    // (Not stale either: the first pass reads the steering as it is then.)
    if (!stream.text && !stream.activity().isGenerating) { isFutureStale = false; return }
    if (isComplete && (shownCount ?? 0) >= countWords(stream.text)) return
    isFutureStale = false
    restCount = shownCount ?? 0
    isComplete = false
    settle(stream.regenerate(shownCount ?? 0, "steering changed", steering()))
  }

  function steering(): Steering {
    return { controls: futureKnobs.controls() }
  }

  function scheduleTopUp() {
    topUpTimer ??= window.setTimeout(() => {
      topUpTimer = undefined
      topUp()
    })
  }

  function topUp() {
    if (disposed || isComplete || isRegenerationHeld || stream.activity().isGenerating || performance.now() < retryAt) return
    const words = countWords(stream.text)
    if (words - (shownCount ?? 0) >= BUFFER_WORDS) return
    settle(stream.generate("buffer low", steering()), words)
  }

  /** A generation that ends on its own completes the letter; one that added no words waits before trying again, longer each time. */
  function settle(run: Promise<GenerationOutcome>, wordsBefore = shownCount ?? 0) {
    run.then(
      (outcome) => {
        if (outcome !== "done") return
        if (countWords(stream.text) > wordsBefore) {
          retryMs = RETRY_MS
          retryAt = 0
          isComplete = true
          return render()
        }
        retryAt = performance.now() + retryMs
        window.setTimeout(scheduleTopUp, retryMs)
        retryMs = Math.min(retryMs * 2, MAX_RETRY_MS)
      },
      (error) => {
        console.error(error)
        retryAt = performance.now() + retryMs
        window.setTimeout(scheduleTopUp, retryMs)
        retryMs = Math.min(retryMs * 2, MAX_RETRY_MS)
        report()
      },
    )
  }

  function prepareWords() {
    const text = stream.text
    if (prepared?.text !== text) {
      prepared = { text, layout: prepare(text, widthOf) }
      sizePage(prepared.layout)
    }
    return prepared.layout
  }

  /**
   * Wavelength's, not Spaceship's: the page is as tall as the whole letter will be (every line generated so far,
   * plus room below), set only when the generated text changes. With its size fixed it is a layout boundary
   * (`contain: size layout` in the styles), so showing a word lays out the column, not the app around it.
   */
  function sizePage(layout: Prepared) {
    let lines = 0
    for (let cursor: number | undefined, line; (line = layoutNextLine(layout, columnWidth(), cursor)); cursor = line.end) lines++
    if (lines === pageLines) return
    pageLines = lines
    root.style.height = `${Math.max(460, px(style.paddingTop) * 2 + (lines + 8) * lineHeightOf())}px`
  }

  /** What the pointer frames as the hand nears it: the main knob (labelled with its word count) and each future knob. */
  function pointerTargets(): PointerTarget[] {
    return [
      { rects: [mainRect()], pad: 5, wake: handle, label: () => `<b>${shownCount ?? 0}</b> words` },
      ...futureKnobs.rects().map((r) => ({ rects: [r], pad: 5 })),
      ...[...(root.parentElement ?? root).querySelectorAll<HTMLElement>("[data-sp-tray]")].map((b) => ({ rects: [box(b)], pad: -1, isHotOnHover: true, wake: b })),
    ]
  }

  function clientRectsOf({ start, end }: Span) {
    const range = document.createRange()
    range.setStart(...domPointAt(element, start))
    range.setEnd(...domPointAt(element, end))
    return [...range.getClientRects()].filter(({ width }) => width > 0)
  }

  /** Knobs and controls have gestures of their own; past the main knob the page is where a press steers; before it, the shown text selects. */
  function zoneAt(target: Element, x: number, y: number): Zone {
    const point = { x: x + scrollX, y: y + scrollY }
    if (target.closest(".knob, button, a, select, input, [data-sp-tray]")) return "other"
    if (!target.closest(".sp-page")) return "other"
    if (isAhead(caretAt(point, metricsOf()), caret)) return "ahead"
    if (!target.closest(".sp-text")) return "other"
    return "text"
  }

  function caretBoxAt(x: number, y: number) {
    const position = caretPositionFromPoint(x, y)
    if (!position || !element.contains(position.offsetNode)) return
    return caretBoxOf(position.offsetNode, position.offset)
  }

  function caretBoxOf(node: Node, offset: number) {
    const range = document.createRange()
    range.setStart(node, offset)
    const rect = range.getClientRects()[0] ?? range.getBoundingClientRect()
    const { top } = box(element)
    const lineHeight = lineHeightOf()
    const textTop = top + px(style.paddingTop)
    const line = Math.floor((rect.top + rect.height / 2 - textTop) / lineHeight)
    return new DOMRect(rect.left, textTop + line * lineHeight, 0, lineHeight)
  }

  function selectionPreview(): SelectionPreview | undefined {
    const selection = getSelection()
    if (!selection?.rangeCount || selection.isCollapsed || !selection.anchorNode || !selection.focusNode || !element.contains(selection.anchorNode)) return
    const range = selection.getRangeAt(0)
    const start = textOffsetOf(element, range.startContainer, range.startOffset)
    const end = textOffsetOf(element, range.endContainer, range.endOffset)
    const words = wordSpans(shownText)
    const first = words.findIndex((word) => word.end > start)
    let last = -1
    for (let i = words.length - 1; i >= 0; i--) if (words[i].start < end) { last = i; break }
    return {
      anchor: caretBoxOf(selection.anchorNode, selection.anchorOffset),
      focus: caretBoxOf(selection.focusNode, selection.focusOffset),
      words: first === -1 || last < first ? [] : clientRectsOf({ start: words[first].start, end: words[last].end }),
    }
  }

  function aimAt(x: number, y: number): Aim {
    const width = columnWidth()
    const target = caretAt({ x: x + scrollX, y: y + scrollY }, metricsOf())
    const lines = layoutLines(prepareWords(), { line: target.line, x: Math.min(target.x, width) }, width)
    return {
      gap: countWords(lines.join(" ")) - (shownCount ?? 0),
      tip: tipRect(),
      knob: { x: mainAt.x - scrollX, y: mainAt.y - scrollY },
    }
  }

  function tipRect() {
    const caret = caretAfterWords(shownCount ?? 0)
    return caret && lastWordRect(layoutLines(prepareWords(), caret, columnWidth()))
  }

  function lastWordRect(lines: string[]) {
    let index = -1
    for (let i = lines.length - 1; i >= 0; i--) if (lines[i].trim()) { index = i; break }
    if (index === -1) return
    const line = lines[index].trimEnd()
    const word = line.slice(line.lastIndexOf(" ") + 1)
    const { left, top } = box(element)
    const lineHeight = lineHeightOf()
    const x = left + px(style.paddingLeft) + widthOf(line.slice(0, line.length - word.length))
    return new DOMRect(x, top + px(style.paddingTop) + index * lineHeight, widthOf(word), lineHeight)
  }

  /** Steering: moves the main knob `words` further along the reading order, as if dragged there, ticking once per word. */
  function pullToward(_x: number, _y: number, words: number) {
    const next = caretAfterWords((shownCount ?? 0) + words)
    if (!next) return
    const before = shownCount
    const point = pointAt(next, metricsOf())
    moveTo(point)
    soundWordsCrossed(before, point)
  }

  /** Keyboard scrubbing: arrows move a word, Home and End to the start and the end of what is written. */
  function keyScrub(event: KeyboardEvent) {
    const now = shownCount ?? 0
    const total = countWords(stream.text)
    const to = event.key === "ArrowRight" || event.key === "ArrowDown" ? now + 1 : event.key === "ArrowLeft" || event.key === "ArrowUp" ? now - 1 : event.key === "End" ? total : event.key === "Home" ? 0 : undefined
    if (to === undefined) return
    event.preventDefault()
    const next = to <= 0 ? { line: 0, x: 0 } : caretAfterWords(Math.min(total, to))
    if (!next) return
    const before = shownCount
    const point = pointAt(next, metricsOf())
    moveTo(point)
    discardIfBehindRest()
    soundWordsCrossed(before, point)
  }

  /** The caret that shows exactly `count` words, or undefined while the text holds fewer. */
  function caretAfterWords(count: number): Caret | undefined {
    const width = columnWidth()
    const layout = prepareWords()
    let cursor
    let seen = 0
    for (let line = 0; ; line++) {
      const next = layoutNextLine(layout, width, cursor)
      if (!next) return
      const words = countWords(next.text)
      if (seen + words >= count && (words > 0 || count === 0)) return { line, x: Math.min(width, widthOf(firstWords(next.text, count - seen)) + 1) }
      seen += words
      cursor = next.end
    }
  }

  /** Dashed underlines on the shown part of each sentence the claim check could not find support for (Highlight API). */
  function paintMarks() {
    const spans = opts.unsupported?.() ?? []
    if (typeof CSS === "undefined" || !("highlights" in CSS)) return
    const map = offsetMap(stream.text, element.textContent ?? "")
    const ranges = spans.flatMap(({ start, end }) => {
      const a = map(start), b = map(end)
      if (a === undefined || b === undefined || b <= a) return []
      const range = document.createRange()
      range.setStart(...domPointAt(element, a))
      range.setEnd(...domPointAt(element, b))
      return [range]
    })
    CSS.highlights.set("cover-unsupported", new Highlight(...ranges))
    scheduleBoxes()
  }

  /**
   * The fact-check reader, after Spaceship's focus boxes: each shown sentence the claim check has ruled on gets a box
   * around its lines, green when the CV or the ad backs it, red when not. Drawn once per frame at most, from pooled
   * boxes moved by transform in a contained layer, so a drag lays out nothing outside it.
   */
  function scheduleBoxes() {
    if (!el.boxes || boxFrame || disposed || boxesHeld) return
    boxFrame = requestAnimationFrame(drawBoxes)
  }
  function drawBoxes() {
    boxFrame = 0
    const layer = el.boxes
    // jsdom lays nothing out (no Range.getClientRects): no boxes there.
    if (!layer || disposed || boxesHeld || typeof Range.prototype.getClientRects !== "function") return
    layer.style.visibility = ""
    const map = offsetMap(stream.text, element.textContent ?? "")
    const origin = layer.getBoundingClientRect()
    const rects: { kind: string; r: DOMRect }[] = []
    for (const [kind, spans] of [["backed", opts.backed?.() ?? []], ["unbacked", opts.unsupported?.() ?? []]] as const) {
      for (const { start, end } of spans) {
        const a = map(start), b = map(end)
        if (a === undefined || b === undefined || b <= a) continue
        const range = document.createRange()
        range.setStart(...domPointAt(element, a))
        range.setEnd(...domPointAt(element, b))
        // One box per line the sentence is on (the range's rects, merged by line).
        const lines = new Map<number, DOMRect>()
        for (const r of range.getClientRects()) {
          if (!r.width) continue
          const key = Math.round(r.top)
          const had = lines.get(key)
          lines.set(key, had ? new DOMRect(Math.min(had.left, r.left), had.top, Math.max(had.right, r.right) - Math.min(had.left, r.left), had.height) : r)
        }
        for (const r of lines.values()) rects.push({ kind, r })
      }
    }
    while (layer.children.length < rects.length) layer.append(document.createElement("i"))
    ;[...layer.children].forEach((node, i) => {
      const box = node as HTMLElement
      const it = rects[i]
      if (!it) { box.hidden = true; return }
      box.hidden = false
      box.dataset.kind = it.kind
      box.style.transform = `translate(${it.r.left - origin.left - 3}px, ${it.r.top - origin.top - 1}px)`
      box.style.width = `${it.r.width + 6}px`
      box.style.height = `${it.r.height + 2}px`
    })
  }

  function soundWordsCrossed(before: number | undefined, point: Point) {
    const now = performance.now()
    const speed = lastDrag ? Math.hypot(point.x - lastDrag.point.x, point.y - lastDrag.point.y) / Math.max(1, now - lastDrag.at) / DRAG_SPEED_FULL : 0
    lastDrag = { point, at: now }
    if (before !== undefined && shownCount !== undefined && shownCount !== before)
      sounds.word(Math.sign(shownCount - before), Math.abs(shownCount - before), speed, point.x)
  }

  /** Read on every use, since the column moves with the page. */
  function metricsOf(): TextMetrics {
    const { left, top } = box(element)
    return { left: left + scrollX + px(style.paddingLeft), top: top + scrollY + px(style.paddingTop), lineHeight: lineHeightOf() }
  }
}

/** `caretPositionFromPoint` where the browser has it, else WebKit's `caretRangeFromPoint`. */
function caretPositionFromPoint(x: number, y: number): { offsetNode: Node; offset: number } | null {
  const d = document as Document & { caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null }
  if (d.caretPositionFromPoint) return d.caretPositionFromPoint(x, y)
  const r = document.caretRangeFromPoint?.(x, y)
  return r ? { offsetNode: r.startContainer, offset: r.startOffset } : null
}

/**
 * Maps an offset in the full text to the same character in the shown content (lines joined by newlines, where a
 * wrap turned spaces into one newline), by walking both and matching the characters that are not whitespace.
 * Undefined past what is shown.
 */
export function offsetMap(full: string, shown: string) {
  const at: number[] = []
  let j = 0
  for (let i = 0; i <= full.length; i++) {
    if (i < full.length && /\S/.test(full[i])) {
      while (j < shown.length && /\s/.test(shown[j])) j++
      if (j >= shown.length) break
      at[i] = j++
    } else at[i] = j
  }
  return (i: number) => at[i]
}
