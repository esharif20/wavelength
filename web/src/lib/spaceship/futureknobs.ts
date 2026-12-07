import { patchChildren } from "./patch"
// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/future-knobs.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: boxes from known points rather than layout reads (mainCircle, size);
// two kinds of knob share the fan: a "vector" knob is upstream's (its menu comes from `source`, preloaded, with the
// loading and ready sounds), a "spoke" knob offers the cover's own spokes at once and a choice is applied by
// `onChoose` (the knob goes); a vector knob tracks realisation, parks and pins as upstream's do (one batched
// realisation call for all knobs, see realization.ts); knobs live in `layer`, not the body; `dispose`, `addTuned` and a
// keyboard handler added.
import type { Point } from "./point"
import type { Lead } from "./attention"
import { strengthLevelOf, optionIndexAt, poleOf, NEUTRAL, valueOf, type Control, type Dimension, type DimensionSource } from "./dimension"
import { makeDraggable } from "./drag"
import { axisFor, visibleViewport } from "./fanaxis"
import { GRADUATIONS, hudNodesOf, NUMBERED_EVERY, RULER_STEPS, STRENGTH_RANGE_PX, SWING_RADIANS, type ReadoutPart } from "./futurehud"
import { clearOfText, textBoxes } from "./leaders"
import { linkBetween, pathOf, type Segment } from "./links"
import { sounds, type DragBed } from "./sounds"
import type { Sound } from "../sound/engine"
import { pageScroll } from "./boxes"
import { placeInRightMargin } from "./marginpins"
import { createRealizationTracker, REALIZED_CONFIDENCE, type RealizeSource, type Tracking } from "./realization"
import type { Span } from "./segments"
import { sentenceAt, type StoryLayout } from "./storylayout"
import type { Connection } from "./connections"
import { domPointAt } from "./textoffsets"

const PENDING_VALUE = "…"
/** Distances beyond touching the main knob: nearer than the dead zone no dimension is a candidate; at the gate the candidate is chosen. */
const MENU_DEAD_ZONE_PX = 24
const MENU_GATE_PX = 96
/** Drag speed, in px per ms, at which the drag's click train is loudest. */
const DRAG_SPEED_FULL = 1.2
/** At most this many graduation ticks per move, however far the knob jumps. */
const MAX_TICKS_PER_MOVE = 4
/** Both presses of a double click on a knob fall within this long, as does the release that completes it. */
const DOUBLE_CLICK_MS = 500
/** Keyboard tuning: one arrow press moves the value or the strength this far. */
const KEY_STEP = 0.05
/** A menu that arrives sooner than this was already on its way, so the knob neither sounds loading nor ready. */
const MENU_LOADING_GRACE_MS = 60
/**
 * Cover feel C (owner 2026-12-06: the fan sat on "Finding spokes…"): a vector knob waits at most this long for its
 * menu, then offers the last menu it had. Cover feel 3 B: the source always has a menu (the job's axes and the
 * catalogue), so there is no empty "No options yet" fan; a knob with nothing to offer (every axis taken) goes.
 */
export const MENU_WAIT_MS = 3000
/** A vector menu offers at most this many dimensions (the look-ahead's MENU_SIZE). */
const MENU_MAX = 5
/** Must match the `::highlight(pinned-sentence)` rule in spaceship.css. */
const PINNED_HIGHLIGHT = "pinned-sentence"
/**
 * Cover feel 2 B: each realised vector tints its sentence softly in its own colour, the one its pin wears
 * (`vector-tint-N` in spaceship.css). Up to three are parked at once upstream, so three colours.
 */
export const VECTOR_TINTS = 3

type FutureKnobsOptions = {
  template: HTMLTemplateElement
  /** Where knobs are added; positioned at the page's origin (knobs are placed in page coordinates). */
  layer: HTMLElement
  mainKnob: HTMLElement
  /** Draws each future knob's link, from the main knob's circumference to the knob's. */
  linkPath: SVGPathElement
  /** Draws the link of the knob being tuned, so the other links can dim. */
  tunedLinkPath: SVGPathElement
  /** Holds the rim and labels of the one knob being dragged or hovered. */
  hud: SVGGElement
  /** The spokes a new "spoke" knob may take, in fan order (cover v6: read at each spawn, as the spokes follow the knob). */
  dimensions: Dimension[] | (() => Dimension[])
  /** Upstream's menu for a "vector" knob: the dimensions offered for the text at the knob, most relevant first. */
  source?: DimensionSource
  /**
   * Cover live 4: the job's axes, put first in every vector menu when it is shown. A menu fetched before they were
   * known (the fan opened before /cover/axes answered) still leads with them, and `refresh` redraws an open one.
   */
  lead?: () => Dimension[]
  /** What `source` is asked about (the text shown and the boxes' leads). */
  context?: () => { text: string; leads: Lead[] }
  /** Upstream's realisation: whether sentences deliver a dropped vector knob's control. With it, knobs track, park and pin. */
  realization?: RealizeSource
  /** The text column (pinned knobs sit in the margin beside it) and its right edge, page x. */
  textElement?: HTMLElement
  columnRight?: () => number
  /** The main knob is being dragged (a scrub): parking, the gutter and label sides wait until it is let go. */
  isScrubbing?: () => boolean
  /** Page boxes a dropped knob and its label must keep clear of (the rows under the letter): one over them parks. */
  avoid?: () => { left: number; right: number; top: number; bottom: number }[]
  /** Requirement pins (W1) placed in the same gutter, under the vector pins. */
  extraPins?: () => { sentence: Span; element: HTMLElement; labelElement: HTMLElement }[]
  /** A pinned knob is pointed at or focused (W2: its CV bullet shows), or left; and pressed. */
  onPinHover?: (sentence: Span | undefined, element: HTMLElement) => void
  onPinPick?: (sentence: Span) => void
  /** The panel's page x extent: labels and pins are kept inside it (a left label clipped at its edge, final-5). */
  bounds?: () => { left: number; right: number }
  /** Cover v6: the fan's spoke to mark as the one to try first (an index into the menu), if any. */
  best?: () => number | undefined
  /** Cover v6: the candidate under the pointer while choosing changed (undefined: none), for a live preview. */
  onCandidate?: (dimension: Dimension | undefined) => void
  /** Cover v6: a dimension was carried through the gate. Return true when it was applied at once: the knob goes. */
  onChoose?: (dimension: Dimension) => boolean
  /** Called when what the knobs steer changes: a knob's setting (its value in words and strength level). */
  onChange: () => void
  /**
   * Cover feel 2 A (owner: the fan opened over the letter): the fan always opens straight down into the room under the
   * knob's line, with no page-coloured backdrop, and `onFan` says when one opens or closes so the page can make room.
   */
  below?: boolean
  /**
   * Cover feel 2 D: a dropped vector is pointed at or focused (its realisation per shown sentence, from the scores
   * already made: no call), or left (undefined). The rail shows it in place of the next sentence's connection.
   */
  onVectorHover?: (connection: Connection | undefined) => void
  /**
   * Cover feel 2 (Lead review): a knob pinned. Its sentence already delivers it, so the text past the main knob, which
   * that steer wrote, is not written again (an unsteered rewrite threw the steer and its changed words away). Without
   * it, a pin is reported as a change, as upstream does.
   */
  onPinned?: () => void
  onFan?: (open: boolean) => void
  /** Page point to page-layer point (the layer may not sit at the page's origin). */
  toLayer: (p: Point) => Point
  /** The main knob's circle in page coordinates, known without a layout read. */
  mainCircle: () => { center: Point; radius: number }
}

/** Where a knob was last dragged to relative to the fan: `swing` is its angle from the axis and sets the value, `distance` from the main knob sets the strength. */
type Place = { swing: number; distance: number }

type Menu = { key: string; controller: AbortController; dimensions: Promise<Dimension[] | undefined> }

type Kind = "vector" | "spoke"

type FutureKnob = {
  kind: Kind
  element: HTMLElement
  label: HTMLElement
  /** Where the knob stays on the page, whatever the main knob does afterwards. */
  point: Point
  place: Place
  /** Offered while choosing; undefined until loaded. */
  menu?: Dimension[]
  controller: AbortController
  candidate?: number
  progress: number
  dimension?: Dimension
  setting?: string
  isDragging: boolean
  isHovered: boolean
  sound: KnobSound
  /** The knob's width, read once when it is added. */
  size: number
  /** Set once a tuned knob is dropped, until it is dragged again or pins. */
  tracking?: Tracking
  /** How surely the sentence under the main knob delivers the knob's control, once scored. */
  confidence?: number
  /** The sentence that delivered the control: the knob sits in the margin beside it, labelled, and no longer steers. */
  pinned?: Span
  /** The label's width, measured once per label text (a layout read per knob per frame would cost the scrub). */
  labelWidth?: { text: string; width: number }
  /** The control as last tracked: the key its realisation scores are kept under. */
  control?: string
  /** The realisation last shown on the label, in percent (cover feel 3 E: it ticks when it rises). */
  tickedAt?: number
  /** Cover feel 2 B: the colour slot its sentence is tinted in once pinned. */
  tint?: number
  /** Set once the text grows over the dropped knob: it waits in the right gutter, level with this page y, still steering and linked, until it pins. */
  parkedAt?: number
}

type KnobSound = {
  /** Starts the loading sound unless the menu arrives first. */
  loadingTimer?: number
  loading?: Sound
  bed?: DragBed
  hasMoved: boolean
  lastDrag?: { point: Point; at: number }
  marks?: { graduation: number; option: number; step: number }
}

/**
 * Future knobs are draggable dials linked to the main knob; each tunes one dimension of the upcoming text.
 * A new knob first offers a menu of dimensions, one sector of the fan each, and carrying the knob through the gate chooses the one in its direction.
 * Then the knob's swing around the main knob picks the value and its distance sets the strength, until it is dropped: it stays there on the page and keeps its setting when the main knob moves.
 * Double clicking a knob or dropping it onto the main knob deletes it.
 */
export function createFutureKnobs({ template, layer, linkPath, tunedLinkPath, hud, dimensions: dimensionsOf, source, lead, context, realization, textElement, columnRight, bounds, avoid, isScrubbing, extraPins, onPinHover, onPinPick, best, onCandidate, onChoose, onChange, toLayer, mainCircle, below, onFan, onVectorHover, onPinned }: FutureKnobsOptions) {
  let knobSize = 0
  let fanOpen = false
  let knobs: FutureKnob[] = []
  let axis = 0
  let preloaded: Menu | undefined
  /** The last menu a vector knob got (MENU_WAIT_MS): offered when the next one is slow or fails. */
  let lastMenu: Dimension[] | undefined
  let story: StoryLayout = { content: "", text: "", combined: "", sentences: [] }
  const tracker = realization ? createRealizationTracker(realization, () => follow(story)) : undefined
  let hadPinned = false
  let hadTints = false

  return {
    spawn, addTuned, clear, preload, follow, count: () => knobs.length, controls, layout,
    /**
     * Cover feel 3 E: each tuned knob's realisation `p` for `sentence`, undefined until scored. A pinned knob counts
     * too: it pinned because it was realised. Same order as tunedElements().
     */
    confidencesFor: (sentence: string) => knobs.flatMap((knob) => (knob.dimension ? [knob.control && tracker ? tracker.confidenceOf(knob.control, sentence) : undefined] : [])),
    /** Cover feel 3 E: the tuned knobs' elements, in confidencesFor() order. */
    tunedElements: () => knobs.flatMap((knob) => (knob.dimension ? [knob.element] : [])),
    /** The page under the knobs scrolled by (dx, dy) (a scrolling ancestor, not the window): their points follow. */
    shift(dx: number, dy: number) {
      for (const knob of knobs) {
        knob.point = { x: knob.point.x + dx, y: knob.point.y + dy }
        if (knob.parkedAt !== undefined) knob.parkedAt += dy
      }
      layout()
    },
    pinnedCount: () => knobs.filter((knob) => knob.pinned).length,
    /** Knobs in the right gutter or on their way there (tracking, parked or pinned). */
    inGutter: () => knobs.some((knob) => knob.tracking || knob.pinned || knob.parkedAt !== undefined) || (extraPins?.().length ?? 0) > 0,
    dispose: () => { knobs.forEach(dispose); preloaded?.controller.abort(); tracker?.dispose() },
    /**
     * Cover v6: the menu changed (spokes arrived for an open fan): a spoke knob still choosing offers the new one.
     * Cover live 4: a vector knob still choosing puts the job's axes (`lead`) first, if they arrived after its menu.
     */
    refresh() {
      const all = typeof dimensionsOf === "function" ? dimensionsOf() : dimensionsOf
      for (const k of knobs) {
        if (k.dimension) continue
        if (k.kind === "spoke") { k.menu = all; k.candidate = undefined; updateCandidate(k); continue }
        if (!k.menu) continue
        const next = withLead(k.menu)
        if (next.map((d) => d.name).join("\u0000") === k.menu.map((d) => d.name).join("\u0000")) continue
        k.menu = next; k.candidate = undefined; updateCandidate(k)
      }
      layout()
    },
    /** Each knob's viewport box, from where it was put (no layout read). */
    rects: () => knobs.map(({ point, size }) => new DOMRect(point.x - pageScroll().x - size / 2, point.y - pageScroll().y - size / 2, size, size)),
  }

  /** Takes the text as the main knob or the generator changed it: updates each tracking knob's confidence, pins those realized, and removes pinned ones the main knob moved back past. */
  function follow(next: StoryLayout) {
    story = next
    if (!knobs.length || !tracker) return
    let hasPinned = false
    // Laid out only when a reading changed: the writer lays the knobs out when the main knob moves, and a second
    // layout per frame forced a second reflow during a scrub (6x-CPU trace, spaceship-parity §8).
    let changed = false
    const newlyPinned: FutureKnob[] = []
    for (const knob of [...knobs]) {
      if (knob.pinned && story.text.length < knob.pinned.start) { remove(knob); continue }
      if (!knob.tracking) continue
      const realized = tracker.realizedUnderKnob(knob.tracking, story)
      if (realized && realized.confidence !== knob.confidence) sounds.realized(realized.confidence, knob.point.x)
      if (realized?.confidence !== knob.confidence) changed = true
      knob.confidence = realized?.confidence
      if (realized?.best && realized.confidence >= REALIZED_CONFIDENCE) {
        pin(knob, realized.sentence)
        newlyPinned.push(knob)
        hasPinned = true
      }
    }
    tracker.score(knobs.flatMap((knob) => (knob.tracking ? [knob.tracking] : [])), story)
    if (changed || hasPinned) layout()
    else paintTints()
    for (const knob of newlyPinned) sounds.pin(knob.point.x)
    if (hasPinned) (onPinned ?? onChange)()
  }

  function startTracking(knob: FutureKnob) {
    stopTracking(knob)
    knob.control = controlOf(knob)
    knob.tracking = { control: knob.control, origin: story.text.length, controller: new AbortController() }
    follow(story)
    layout()
  }

  function stopTracking(knob: FutureKnob) {
    knob.tracking?.controller.abort()
    knob.tracking = undefined
    knob.confidence = undefined
  }

  /** The control in words as the server reads it back: "name: value (strength)". */
  function controlOf(knob: FutureKnob) {
    return `${knob.dimension!.name}: ${valueOf({ dimension: knob.dimension!, position: positionOf(knob) })} (${strengthLevelOf(strengthOf(knob))})`
  }

  function pin(knob: FutureKnob, sentence: Span) {
    const { confidence } = knob
    unpark(knob)
    stopTracking(knob)
    knob.confidence = confidence
    knob.pinned = sentence
    knob.element.toggleAttribute("data-pinned", true)
    const used = new Set(knobs.map((k) => k.tint))
    knob.tint = Array.from({ length: VECTOR_TINTS }, (_, i) => i).find((i) => !used.has(i)) ?? knobs.filter((k) => k.pinned).length % VECTOR_TINTS
    knob.element.dataset.tint = String(knob.tint)
  }

  /**
   * Tints each pinned knob's sentence in its colour. Ranges die when the text is written again, so this is set again
   * on each follow and layout while any knob is pinned (and once more to clear).
   */
  function paintTints() {
    if (!textElement || typeof CSS === "undefined" || !("highlights" in CSS) || typeof Range.prototype.getClientRects !== "function") return
    const pinned = knobs.filter((knob) => knob.pinned && knob.tint !== undefined)
    if (!pinned.length && !hadTints) return
    for (let i = 0; i < VECTOR_TINTS; i++) {
      const ranges = pinned.filter((knob) => knob.tint === i && knob.pinned!.start < story.text.length).map((knob) => rangeOf(knob.pinned!))
      CSS.highlights.set(`vector-tint-${i}`, new Highlight(...ranges))
    }
    hadTints = pinned.length > 0
  }

  /** Cover feel 2 D: the rail on a dropped vector: each shown sentence's realisation `p` for its control, as scored. */
  function focusRail(knob?: FutureKnob) {
    if (!onVectorHover) return
    if (!knob || !knob.control || !tracker || knob.isDragging) return onVectorHover(undefined)
    const shown = story.text.length
    const strengths = story.sentences.filter(({ start }) => start < shown).flatMap((span) => {
      const p = tracker.confidenceOf(knob.control!, sentenceAt(story.combined, span))
      return p === undefined ? [] : [{ span: { start: span.start, end: Math.min(span.end, shown) }, strength: p }]
    })
    onVectorHover({ kind: "vector", focus: knob.pinned ?? { start: 0, end: 0 }, strengths })
  }

  /** A dropped knob the text has grown over moves out of the way, into the right gutter, so it never hides the words; it keeps steering until it pins. */
  function parkCovered() {
    if (!knobs.some((knob) => knob.dimension && !knob.pinned && !knob.isDragging && knob.parkedAt === undefined)) return
    const text = textBox()
    if (!text) return
    const rows = avoid?.() ?? []
    for (const knob of knobs) {
      if (!knob.dimension || knob.pinned || knob.isDragging || knob.parkedAt !== undefined) continue
      const radius = knob.size / 2
      const { x, y } = knob.point
      // The knob with its label, on the side it shows: it must not lie over the letter, the notice or the versions
      // strip. Cover feel 3 D: the label counts against the letter too (at 13 s in the owner's recording a label
      // masked words in line 1 while its knob sat beside them).
      const reach = labelWidthOf(knob) + 8
      const left = knob.element.dataset.side === "left" ? x - radius - reach : x - radius
      const right = knob.element.dataset.side === "left" ? x + radius : x + radius + reach
      const overRow = rows.some((r) => right > r.left && left < r.right && y + Math.max(radius, 9) > r.top && y - Math.max(radius, 9) < r.bottom)
      const half = Math.max(radius, 9)
      if (overRow || (right > text.left && left < text.right && y + half > text.top && y - half < text.bottom)) {
        knob.parkedAt = y
        knob.element.toggleAttribute("data-parked", true)
      }
    }
  }

  function unpark(knob: FutureKnob) {
    knob.parkedAt = undefined
    knob.element.removeAttribute("data-parked")
  }

  /** The page box of the shown text, or undefined while there is none. */
  function textBox() {
    if (!textElement || typeof Range.prototype.getBoundingClientRect !== "function") return
    const range = document.createRange()
    range.selectNodeContents(textElement)
    const { left, right, top, bottom, width } = range.getBoundingClientRect()
    const s = pageScroll()
    return width ? { left: left + s.x, right: right + s.x, top: top + s.y, bottom: bottom + s.y } : undefined
  }

  /** Pinned knobs sit level with their sentence, parked ones level with where they were; both in the right gutter, stacked so none overlap. */
  function placeInGutter(edges?: { left: number; right: number }) {
    const placed = knobs.filter((knob) => knob.pinned || knob.parkedAt !== undefined)
    const extra = extraPins?.() ?? []
    if ((!placed.length && !extra.length) || !columnRight) return
    // One gutter for the vector pins and the requirement pins (W1), a vector pin above a requirement on the same line.
    type Item = { anchor: Point; element: HTMLElement; label: HTMLElement; size: number; rank: number; set: (point: Point) => void; point: Point }
    const items: Item[] = [
      ...placed.map((knob): Item => ({
        // Cover feel 3 D: a parked knob is stacked beside the main knob (upstream's labels sit by the knob), never
        // left level with where it was dropped, far from the text it steers.
        anchor: knob.pinned ? anchorOf(knob.pinned) : { x: knob.point.x, y: mainCircle().center.y }, element: knob.element, label: knob.label, size: knob.size, rank: 0,
        set: (point) => { knob.point = point; knob.element.dataset.side = "right" }, point: knob.point,
      })),
      ...extra.map((pin): Item => ({
        anchor: anchorOf(pin.sentence), element: pin.element, label: pin.labelElement, size: pin.element.offsetWidth || 12, rank: 1,
        set: (point) => {
          const { x, y } = toLayer(point)
          pin.element.style.translate = `${x - (pin.element.offsetWidth || 12) / 2}px ${y - (pin.element.offsetHeight || 12) / 2}px`
        },
        point: { x: 0, y: 0 },
      })),
    ]
    const points = placeInRightMargin(items, columnRight())
    points.forEach((point, i) => (items[i].point = point))
    // marginpins wraps labels to the page's width; the gutter ends at the panel's edge. Narrower labels wrap taller,
    // so the pins are stacked again with the heights they now have, by their sentence and kind.
    let bottom = -Infinity
    for (const item of [...items].sort((a, b) => a.anchor.y - b.anchor.y || a.rank - b.rank)) {
      if (edges) {
        const room = Math.max(48, edges.right - (item.point.x + item.size / 2) - 16)
        const max = parseFloat(item.label.style.maxWidth) || Infinity
        item.label.style.maxWidth = `${Math.min(max, room)}px`
      }
      const height = Math.max(item.size, item.label.offsetHeight)
      const y = Math.max(item.anchor.y, bottom + 8 + height / 2)
      bottom = y + height / 2
      item.set({ x: item.point.x, y })
    }
  }

  /** The page point of the sentence's first character. */
  function anchorOf(sentence: Span): Point {
    if (typeof Range.prototype.getClientRects !== "function") return { x: 0, y: 0 }
    const [first] = rangeOf({ start: sentence.start, end: sentence.start + 1 }).getClientRects()
    const s = pageScroll()
    return first ? { x: first.left + s.x, y: first.top + s.y + first.height / 2 } : { x: 0, y: 0 }
  }

  function rangeOf({ start, end }: Span) {
    const range = document.createRange()
    range.setStart(...domPointAt(textElement!, start))
    range.setEnd(...domPointAt(textElement!, Math.min(end, story.text.length)))
    return range
  }

  /** Starts fetching the menu a new vector knob would get, unless one for the current context is already on its way. */
  function preload() {
    if (!source) return
    const key = keyOf()
    if (preloaded?.key === key) return
    preloaded?.controller.abort()
    const menu = fetchMenu(key)
    preloaded = menu
    menu.dimensions.then((dimensions) => {
      if (!dimensions && preloaded === menu) preloaded = undefined
    })
  }

  function keyOf() {
    return JSON.stringify([context?.(), takenOf().map(({ name }) => name)])
  }

  function fetchMenu(key: string): Menu {
    const controller = new AbortController()
    return { key, controller, dimensions: loadMenu(controller.signal) }
  }

  /** Undefined when the source fails or offers nothing; nobody has to handle a rejection. */
  async function loadMenu(signal: AbortSignal) {
    if (!source) return
    try {
      const got: Dimension[] = []
      for await (const d of source({ text: "", leads: [], ...context?.(), taken: takenOf() }, signal)) got.push(d)
      if (signal.aborted || !got.length) return
      return got
    } catch {
      return
    }
  }

  async function receiveMenu(knob: FutureKnob, { dimensions }: Menu) {
    let timer = 0
    const late = new Promise<"late">((done) => { timer = window.setTimeout(() => done("late"), MENU_WAIT_MS) })
    // An answer after the wait is kept for the next knob.
    void dimensions.then((got) => { if (got) lastMenu = got })
    const got = await Promise.race([dimensions, late])
    clearTimeout(timer)
    if (knob.controller.signal.aborted) return
    const wasLoading = stopLoadingSound(knob)
    const menu = got !== "late" && got ? got : lastMenu
    if (!menu) {
      sounds.menuFailed(knob.point.x)
      return remove(knob)
    }
    if (wasLoading) sounds.menuReady(knob.point.x)
    knob.menu = withLead(menu)
    updateCandidate(knob)
    layout()
  }

  /**
   * The menu with the job's axes first: a job axis the look-ahead sent keeps its place (it is about the text at the
   * knob), then the job's own axes, then the rest; names taken or already offered are dropped.
   */
  function withLead(menu: Dimension[]) {
    const first = lead?.() ?? []
    if (!first.length) return menu
    const seen = new Set(takenOf().map(({ name }) => name.toLowerCase()))
    const out: Dimension[] = []
    for (const d of [...menu.filter((d) => d.source === "job"), ...first, ...menu.filter((d) => d.source !== "job")]) {
      const name = d.name.toLowerCase()
      if (seen.has(name)) continue
      seen.add(name)
      out.push(d)
    }
    return out.slice(0, Math.max(MENU_MAX, menu.length))
  }

  /** Returns whether the loading sound had started. */
  function stopLoadingSound({ sound }: FutureKnob) {
    clearTimeout(sound.loadingTimer)
    const { loading } = sound
    loading?.stop()
    sound.loading = sound.loadingTimer = undefined
    return loading !== undefined
  }

  /**
   * Adds a knob at `point` and hands it the pressed pointer, so it follows the pointer until release drops it. A
   * "vector" knob (the default with a `source`) waits for its menu; a "spoke" knob offers the cover's spokes at once.
   */
  function spawn(point: Point, pointerId?: number, kind: Kind = source ? "vector" : "spoke"): HTMLElement | undefined {
    let menu: Dimension[] | undefined
    let pending: Menu | undefined
    if (kind === "spoke") {
      const taken = new Set(takenOf().map(({ name }) => name))
      const all = typeof dimensionsOf === "function" ? dimensionsOf() : dimensionsOf
      menu = all.filter(({ name }) => !taken.has(name))
      if (!menu.length) { sounds.menuFailed(point.x); return }
    } else {
      const key = keyOf()
      if (preloaded?.key !== key) preloaded?.controller.abort()
      pending = preloaded?.key === key ? preloaded : fetchMenu(key)
      preloaded = undefined
    }

    // React renders a template's children into the element itself, not its content fragment.
    const element = (template.content.firstElementChild ?? template.firstElementChild)!.cloneNode(true) as HTMLElement
    const knob: FutureKnob = {
      kind,
      element,
      label: element.querySelector("span")!,
      point,
      place: { swing: 0, distance: 0 },
      menu,
      controller: pending?.controller ?? new AbortController(),
      progress: 0,
      isDragging: pointerId !== undefined,
      isHovered: false,
      sound: { hasMoved: true },
      size: 12,
    }
    layer.append(element)
    // Every knob is a clone of one template, so one measure serves all. Read on the next frame, when layout is clean:
    // reading it here, right after the append, forced a layout inside the spawn frame (cover-budget trace, 7.7 ms at 6x).
    knob.size = knobSize || 12
    if (!knobSize) requestAnimationFrame(() => {
      knobSize = element.offsetWidth || 12
      for (const k of knobs) k.size = knobSize
    })
    knobs.push(knob)
    makeDraggable(element, {
      onStart: () => {
        if (knob.pinned) return false
        unpark(knob)
        knob.isDragging = true
        knob.sound.hasMoved = false
        stopTracking(knob)
        startBed(knob)
        return true
      },
      onDrag: (point) => {
        knob.sound.hasMoved = true
        drag(knob, point)
      },
      onDrop: () => drop(knob),
    })
    onDoubleClick(element, () => remove(knob))
    element.addEventListener("pointerenter", () => ((knob.isHovered = true), knob.pinned && onPinHover?.(knob.pinned, element), focusRail(knob), layout()))
    element.addEventListener("pointerleave", () => ((knob.isHovered = false), knob.pinned && onPinHover?.(undefined, element), focusRail(), layout()))
    element.addEventListener("click", () => { if (knob.pinned) onPinPick?.(knob.pinned) })
    element.addEventListener("keydown", (event) => key(knob, event))
    element.addEventListener("focus", () => ((knob.isHovered = true), knob.pinned && onPinHover?.(knob.pinned, element), layout()))
    element.addEventListener("blur", () => ((knob.isHovered = false), knob.pinned && onPinHover?.(undefined, element), layout()))
    updateAxis()
    drag(knob, point)
    if (pointerId !== undefined) element.setPointerCapture(pointerId)
    sounds.spawn(point.x)
    startBed(knob)
    if (pending) {
      knob.sound.loadingTimer = window.setTimeout(() => (knob.sound.loading = sounds.menuLoading(knob.point.x)), MENU_LOADING_GRACE_MS)
      void receiveMenu(knob, pending)
    }
    return knob.element
  }

  /** A knob already tuned to `dimension`, midway at half strength, along the fan's axis (for a click or a key, not a drag). */
  function addTuned(dimension: Dimension): HTMLElement | undefined {
    if (takenOf().some(({ name }) => name === dimension.name)) return
    const main = mainCircle()
    const element = spawn({ x: main.center.x, y: main.center.y }, undefined, "spoke")
    const knob = knobs.find((k) => k.element === element)
    if (!knob) return
    choose(knob, dimension)
    const distance = minDistanceOf(knob, main.radius) + 0.5 * STRENGTH_RANGE_PX
    drag(knob, { x: main.center.x + Math.sin(axis) * distance, y: main.center.y + Math.cos(axis) * distance })
    drop(knob)
    return element
  }

  function clear() {
    const hadDimension = knobs.some(isSteering)
    knobs.forEach(dispose)
    knobs = []
    layout()
    if (hadDimension) onChange()
  }

  function layout() {
    const main = mainCircle()
    const tuned = knobs.find((knob) => knob.isDragging)
    const shown = tuned ?? knobs.find((knob) => knob.isHovered && !knob.pinned)
    if (!tuned) updateAxis()
    let readout: ReadoutPart[] = []
    for (const knob of knobs) {
      const text = show(knob)
      if (knob === shown) readout = text
      knob.label.hidden = knob === shown
      knob.element.toggleAttribute("data-dimmed", tuned !== undefined && knob !== tuned)
    }
    // During a scrub the text before the knob does not reflow, so parking and the gutter cannot change: their layout
    // reads, between this frame's writes, cost extra reflows (6x-CPU trace, p95 33 ms). Done once on release.
    const scrubbing = isScrubbing?.() ?? false
    const edges = scrubbing ? undefined : bounds?.()
    if (!scrubbing) {
      parkCovered()
      placeInGutter(edges)
    }
    for (const knob of knobs) placeOnPage(knob, main.center, edges)
    paintTints()
    const hoveredPins = knobs.flatMap((knob) => (knob.pinned && knob.isHovered && textElement ? [rangeOf(knob.pinned)] : []))
    if (hoveredPins.length || hadPinned) {
      if (typeof CSS !== "undefined" && "highlights" in CSS) CSS.highlights.set(PINNED_HIGHLIGHT, new Highlight(...hoveredPins))
      hadPinned = hoveredPins.length > 0
    }
    const at = (p: Point) => toLayer(p)
    // A leader to a label never crosses the text (leaders.ts); the fan's link while choosing follows the hand as upstream.
    const text = textBoxes(textElement)
    const linksOf = (linked: FutureKnob[], clear = true) =>
      pathOf(linked.map((knob) => {
        const seg = linkBetween({ center: main.center, radius: main.radius }, { center: knob.point, radius: knob.size / 2 })
        const shown = clear ? clearOfText(seg, text) : seg
        return shown && ([at(shown[0]), at(shown[1])] as Segment)
      }))
    linkPath.setAttribute("d", linksOf(knobs.filter((knob) => knob !== tuned && !knob.pinned)))
    linkPath.toggleAttribute("data-dimmed", tuned !== undefined)
    tunedLinkPath.setAttribute("d", linksOf(tuned ? [tuned] : [], !!tuned?.dimension))
    tunedLinkPath.toggleAttribute("data-choosing", tuned !== undefined && !tuned.dimension)
    // Cover feel C: while a fan is choosing, the requirement pins (and the map beside the letter, by CSS) step aside: they
    // sat under the fan's labels in the same gutter.
    layer.toggleAttribute("data-choosing", knobs.some((knob) => !knob.dimension))
    if (!!shown !== fanOpen) { fanOpen = !!shown; onFan?.(fanOpen) }
    const fit = edges && { left: at({ x: edges.left + 8, y: 0 }).x, right: at({ x: edges.right - 8, y: 0 }).x }
    patchChildren(hud,
      (shown
        ? hudNodesOf({
            center: at(main.center),
            rimRadius: shown.dimension ? rimRadiusOf(shown, main.radius) : minDistanceOf(shown, main.radius) + MENU_GATE_PX,
            axis,
            view: viewOf(shown),
            readout,
            // Below the letter the ruler follows the clamped direction: a knob dragged up must not draw over the lines read.
            knob: { ...shown.place, ...(below ? { swing: clampedSwingOf(shown) } : {}), radius: shown.size / 2 },
            ...(below ? { backdrop: false } : {}),
            ...(fit ? { bounds: fit } : {}),
          })
        : []),
    )
  }

  function controls(): Control[] {
    return knobs.flatMap((knob) => (knob.dimension && !knob.pinned ? [{ dimension: knob.dimension, position: positionOf(knob), strength: strengthOf(knob) }] : []))
  }

  function takenOf() {
    return knobs.flatMap((knob) => (knob.dimension && !knob.pinned ? [knob.dimension] : []))
  }

  function updateAxis() {
    const first = knobs.find((knob) => !knob.pinned)
    if (!first) return
    if (below) { axis = 0; return }
    const main = mainCircle()
    axis = axisFor(main.center, rimRadiusOf(first, main.radius), visibleViewport())
  }

  function remove(knob: FutureKnob, { silent = false } = {}) {
    if (!knobs.includes(knob)) return
    if (!silent) sounds.remove(knob.point.x)
    if (knob.isHovered) onVectorHover?.(undefined)
    dispose(knob)
    knobs = knobs.filter((other) => other !== knob)
    layout()
    if (isSteering(knob)) onChange()
  }

  function dispose(knob: FutureKnob) {
    knob.element.remove()
    knob.controller.abort()
    stopTracking(knob)
    stopLoadingSound(knob)
    knob.sound.bed?.stop()
  }

  /** Choosing is categorical, so it only ticks when the candidate changes; the click train that follows angle and distance starts once a dimension is taken. */
  function startBed(knob: FutureKnob) {
    if (!knob.dimension) return
    knob.sound.bed?.stop()
    knob.sound.lastDrag = undefined
    knob.sound.bed = sounds.bed(positionOf(knob), strengthOf(knob), knob.point.x)
  }

  function drag(knob: FutureKnob, point: Point) {
    const main = mainCircle()
    const dx = point.x - main.center.x
    const dy = point.y - main.center.y
    knob.point = point
    knob.place = { swing: wrapped(Math.atan2(dx, dy) - axis), distance: Math.hypot(dx, dy) }
    const candidate = knob.candidate
    updateCandidate(knob)
    if (!knob.dimension && knob.candidate !== undefined && knob.candidate !== candidate) sounds.candidate(knob.candidate, point.x)
    soundTuning(knob)
    layout()
    settle(knob)
  }

  /** Keyboard: left and right swing the value, up and down change the strength; Delete removes the knob. */
  function key(knob: FutureKnob, event: KeyboardEvent) {
    if (event.key === "Delete" || event.key === "Backspace") return event.preventDefault(), remove(knob)
    if (!knob.dimension) return
    const main = mainCircle()
    const min = minDistanceOf(knob, main.radius)
    let position = positionOf(knob), strength = strengthOf(knob)
    if (event.key === "ArrowRight") position += KEY_STEP
    else if (event.key === "ArrowLeft") position -= KEY_STEP
    else if (event.key === "ArrowUp") strength += KEY_STEP
    else if (event.key === "ArrowDown") strength -= KEY_STEP
    else return
    event.preventDefault()
    position = clamp01(position)
    strength = clamp01(strength)
    const swing = position * 2 * SWING_RADIANS - SWING_RADIANS
    const distance = min + strength * STRENGTH_RANGE_PX
    drag(knob, { x: main.center.x + Math.sin(axis + swing) * distance, y: main.center.y + Math.cos(axis + swing) * distance })
  }

  /** Ticks as a tuned knob crosses graduations, options or steps of strength, and feeds the drag's click train. */
  function soundTuning(knob: FutureKnob) {
    const { sound, dimension, point } = knob
    const now = performance.now()
    const { lastDrag } = sound
    const speed = lastDrag ? Math.hypot(point.x - lastDrag.point.x, point.y - lastDrag.point.y) / Math.max(1, now - lastDrag.at) / DRAG_SPEED_FULL : 0
    sound.lastDrag = { point, at: now }
    const position = positionOf(knob)
    const strength = strengthOf(knob)
    sound.bed?.move(position, strength, clamp01(speed), point.x)
    if (!dimension) return

    const marks = {
      graduation: Math.round(position * GRADUATIONS),
      option: dimension.kind === "choice" ? optionIndexAt(dimension.options.length, position) : 0,
      step: Math.min(RULER_STEPS, Math.floor(strength * RULER_STEPS)),
    }
    const previous = sound.marks
    sound.marks = marks
    if (!previous) return
    if (dimension.kind === "scale" && marks.graduation !== previous.graduation) {
      const direction = Math.sign(marks.graduation - previous.graduation)
      const crossed = Math.min(MAX_TICKS_PER_MOVE, Math.abs(marks.graduation - previous.graduation))
      for (let i = 1; i <= crossed; i++) {
        const graduation = previous.graduation + direction * i
        sounds.graduation(graduation / GRADUATIONS, graduation % NUMBERED_EVERY === 0, point.x)
      }
    }
    if (marks.option !== previous.option) sounds.sector(marks.option, point.x)
    if (marks.step !== previous.step) {
      const crossed = marks.step > previous.step ? marks.step : previous.step
      if (crossed > 0) sounds.ruler(crossed, RULER_STEPS, point.x)
    }
  }

  function drop(knob: FutureKnob) {
    knob.isDragging = false
    knob.sound.bed?.stop()
    knob.sound.bed = undefined
    if (!knobs.includes(knob)) return
    // Cover v6: a release on a previewed spoke takes it (the preview was already its text); a release on none restores.
    if (!knob.dimension && onChoose && knob.kind === "spoke" && knob.menu) {
      if (knob.candidate !== undefined) return choose(knob, knob.menu[knob.candidate])
      onCandidate?.(undefined)
      return remove(knob)
    }
    if (!knob.dimension || knob.place.distance < minDistanceOf(knob, mainCircle().radius)) return remove(knob)
    if (knob.sound.hasMoved) sounds.handOff(knob.point.x)
    if (tracker && knob.kind === "vector") startTracking(knob)
    else layout()
  }

  /** While choosing, the dimension in the knob's direction is the candidate, and carrying the knob through the gate chooses it. */
  function updateCandidate(knob: FutureKnob) {
    if (knob.dimension) return
    const beyondTouching = knob.place.distance - minDistanceOf(knob, mainCircle().radius)
    const was = knob.candidate
    const menu = knob.menu
    knob.candidate = menu && beyondTouching >= MENU_DEAD_ZONE_PX ? optionIndexAt(menu.length, positionOf(knob)) : undefined
    knob.progress = clamp01(beyondTouching / MENU_GATE_PX)
    if (knob.candidate !== was && knob.kind === "spoke") onCandidate?.(knob.candidate === undefined || !menu ? undefined : menu[knob.candidate])
    if (menu && knob.candidate !== undefined && beyondTouching >= MENU_GATE_PX) choose(knob, menu[knob.candidate])
  }

  function choose(knob: FutureKnob, dimension: Dimension) {
    if (isStatus(dimension)) return remove(knob, { silent: true })
    if (knob.kind === "spoke" && onChoose?.(dimension)) {
      sounds.take(knob.point.x)
      remove(knob, { silent: true })
      return
    }
    knob.dimension = dimension
    knob.candidate = undefined
    knob.sound.marks = undefined
    sounds.take(knob.point.x)
    if (knob.isDragging) startBed(knob)
    layout()
    settle(knob)
  }

  /** Reports a change only when what the text generator would see differs from the last report. */
  function settle(knob: FutureKnob) {
    const setting = knob.dimension && `${valueOf({ dimension: knob.dimension, position: positionOf(knob) })}|${strengthLevelOf(strengthOf(knob))}`
    if (setting === knob.setting) return
    knob.setting = setting
    onChange()
  }

  /** The label goes on the side away from the main knob, so it stays off the link. */
  function placeOnPage(knob: FutureKnob, origin: Point, edges?: { left: number; right: number }) {
    const size = knob.size
    const { x, y } = toLayer(knob.point)
    knob.element.style.translate = `${x - size / 2}px ${y - size / 2}px`
    if (knob.pinned || knob.parkedAt !== undefined) return
    let side = knob.point.x < origin.x ? "left" : "right"
    // The label goes to the side it fits on inside the panel.
    if (edges) {
      const width = labelWidthOf(knob) + size / 2 + 8
      if (side === "left" && knob.point.x - width < edges.left && knob.point.x + width <= edges.right) side = "right"
      else if (side === "right" && knob.point.x + width > edges.right && knob.point.x - width >= edges.left) side = "left"
    }
    knob.element.dataset.side = side
  }

  function labelWidthOf(knob: FutureKnob) {
    const text = knob.label.textContent ?? ""
    if (knob.labelWidth?.text === text) return knob.labelWidth.width
    // A hidden label measures 0: measured again next time rather than kept (it put a long label off the panel).
    const width = knob.label.offsetWidth
    if (width) knob.labelWidth = { text, width }
    return width || text.length * 8
  }

  /** Updates the knob's look and returns what its HUD readout shows. */
  function show(knob: FutureKnob): ReadoutPart[] {
    const { dimension, element } = knob
    element.toggleAttribute("data-dragging", knob.isDragging)
    element.toggleAttribute("data-tuned", dimension !== undefined)
    element.toggleAttribute("data-loading", !dimension && !knob.menu)
    if (!dimension) {
      element.style.setProperty("--fill", `${knob.progress}`)
      labelWith(knob.label, PENDING_VALUE)
      element.setAttribute("aria-label", `future knob, choosing a dimension, double click to delete`)
      // A status line ("Finding spokes…") is said once, by its label on the fan: no readout repeating it.
      if (!knob.menu) return [{ text: PENDING_VALUE, tone: "live" }]
      return knob.candidate === undefined || isStatus(knob.menu[knob.candidate]) ? [] : [{ text: previewOf(knob.menu[knob.candidate]) }]
    }
    const strength = strengthOf(knob)
    const value = valueOf({ dimension, position: positionOf(knob) })
    // Cover feel 2 A: the readout names the pole and the strength in words; the middle of a scale is neutral, with no
    // strength ("midway between modest and assured 100%" read as a contradiction).
    const pole = poleOf({ dimension, position: positionOf(knob) })
    const percent = `${Math.round(strength * 100)}%`
    const realized = knob.confidence === undefined ? "" : `${Math.round(knob.confidence * 100)}%${knob.pinned ? "" : " realized"}`
    // Cover feel 3 E: the label ticks as a pass's realisation comes in (a brief accent on the number that rose).
    const shownP = Math.round((knob.confidence ?? 0) * 100)
    if (shownP > (knob.tickedAt ?? 0)) {
      element.removeAttribute("data-tick")
      void element.offsetWidth
      element.toggleAttribute("data-tick", knob.tickedAt !== undefined)
    }
    knob.tickedAt = shownP
    const isRealizing = knob.tracking !== undefined || knob.pinned !== undefined
    element.style.setProperty("--fill", `${isRealizing ? (knob.confidence ?? 0) : strength}`)
    element.toggleAttribute("data-tracking", knob.tracking !== undefined)
    if (dimension.source === "job") element.dataset.source = "job"
    else delete element.dataset.source
    labelWith(knob.label, `${dimension.name}: ${pole ?? NEUTRAL}`, realized)
    const state = knob.pinned ? "realized and pinned beside its sentence" : `${strengthLevelOf(strength)} influence${realized && `, ${realized}`}`
    element.setAttribute("aria-label", `future knob, ${dimension.name}: ${value}, ${state}. Left and right arrows change the value, up and down the strength, Delete removes it`)
    if (pole === undefined) return [{ text: `${dimension.name}:`, tone: "dim" }, { text: NEUTRAL, tone: "live" }, ...(realized ? [{ text: `· ${realized}` }] : [])]
    const level = `${percent} · ${strengthLevelOf(strength)}`
    return [{ text: `${dimension.name}:`, tone: "dim" }, { text: pole, tone: "live" }, { text: realized ? `${level} · ${realized}` : level }]
  }

  function viewOf(knob: FutureKnob) {
    if (knob.dimension) return { phase: "tuning" as const, dimension: knob.dimension, swing: clampedSwingOf(knob) }
    const top = knob.kind === "spoke" ? best?.() : undefined
    const menu = knob.menu ?? []
    const candidate = knob.candidate !== undefined && !isStatus(menu[knob.candidate]) ? knob.candidate : undefined
    return { phase: "choosing" as const, names: menu.map(({ name }) => name), candidate, fromAd: menu.map((d) => d.source === "job"), ...(top !== undefined ? { best: top } : {}) }
  }

  function positionOf(knob: FutureKnob) {
    return clamp01((knob.place.swing + SWING_RADIANS) / (2 * SWING_RADIANS))
  }

  function strengthOf(knob: FutureKnob) {
    const min = minDistanceOf(knob, mainCircle().radius)
    return clamp01((knob.place.distance - min) / STRENGTH_RANGE_PX)
  }

  function clampedSwingOf(knob: FutureKnob) {
    return positionOf(knob) * 2 * SWING_RADIANS - SWING_RADIANS
  }
}

/**
 * Calls `onDouble` on a double click whose two presses both landed on `element`. A knob spawned by double clicking the main knob and holding
 * captures that pointer, so the gesture's own double click is delivered to it on release; that one must not delete it.
 */
function onDoubleClick(element: HTMLElement, onDouble: () => void) {
  let presses: number[] = []
  element.addEventListener("pointerdown", ({ timeStamp }) => (presses = [...presses.slice(-1), timeStamp]))
  element.addEventListener("dblclick", ({ timeStamp }) => {
    const [first, second] = presses
    if (presses.length === 2 && second - first <= DOUBLE_CLICK_MS && timeStamp - second <= DOUBLE_CLICK_MS) onDouble()
  })
}

function isSteering(knob: FutureKnob) {
  return knob.dimension !== undefined && !knob.pinned
}

/** A fan entry that only says something (finding, nothing to offer): a scale with no ends. Never drawn as picked. */
const isStatus = (d: Dimension | undefined) => !!d && d.kind === "scale" && !d.low && !d.high

function previewOf(dimension: Dimension) {
  const offer = dimension.kind === "scale" ? `${dimension.low} ↔ ${dimension.high}` : dimension.options.join(" · ")
  return `${dimension.name}: ${offer}`
}

/** Writes `text` into a knob's label, followed by `detail` set apart in a `<b>`. */
function labelWith(label: HTMLElement, text: string, detail = "") {
  const parts: (string | Node)[] = [text]
  if (detail) parts.push(" ", Object.assign(document.createElement("b"), { textContent: detail }))
  label.replaceChildren(...parts)
}

function rimRadiusOf(knob: Pick<FutureKnob, "size">, mainRadius: number) {
  return minDistanceOf(knob, mainRadius) + STRENGTH_RANGE_PX
}

function minDistanceOf({ size }: Pick<FutureKnob, "size">, mainRadius: number) {
  return mainRadius + size / 2
}

function wrapped(angle: number) {
  return Math.atan2(Math.sin(angle), Math.cos(angle))
}

function clamp01(value: number) {
  return Math.min(1, Math.max(0, value))
}
