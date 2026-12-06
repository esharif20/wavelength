import { patchChildren } from "./patch"
// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/future-knobs.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: boxes from known points rather than layout reads (mainCircle, size);
// two kinds of knob share the fan: a "vector" knob is upstream's (its menu comes from `source`, preloaded, with the
// loading and ready sounds), a "spoke" knob offers the cover's own spokes at once and a choice is applied by
// `onChoose` (the knob goes); knobs live in `layer`, not the body; `dispose`, `addTuned` and a keyboard handler added.
import type { Point } from "./point"
import type { Lead } from "./attention"
import { strengthLevelOf, optionIndexAt, valueOf, type Control, type Dimension, type DimensionSource } from "./dimension"
import { makeDraggable } from "./drag"
import { axisFor, visibleViewport } from "./fanaxis"
import { GRADUATIONS, hudNodesOf, NUMBERED_EVERY, RULER_STEPS, STRENGTH_RANGE_PX, SWING_RADIANS, type ReadoutPart } from "./futurehud"
import { linkBetween, pathOf } from "./links"
import { sounds, type DragBed } from "./sounds"
import type { Sound } from "../sound/engine"
import { pageScroll } from "./boxes"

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
  /** What `source` is asked about (the text shown and the boxes' leads). */
  context?: () => { text: string; leads: Lead[] }
  /** Cover v6: the fan's spoke to mark as the one to try first (an index into the menu), if any. */
  best?: () => number | undefined
  /** Cover v6: the candidate under the pointer while choosing changed (undefined: none), for a live preview. */
  onCandidate?: (dimension: Dimension | undefined) => void
  /** Cover v6: a dimension was carried through the gate. Return true when it was applied at once: the knob goes. */
  onChoose?: (dimension: Dimension) => boolean
  /** Called when what the knobs steer changes: a knob's setting (its value in words and strength level). */
  onChange: () => void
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
export function createFutureKnobs({ template, layer, linkPath, tunedLinkPath, hud, dimensions: dimensionsOf, source, context, best, onCandidate, onChoose, onChange, toLayer, mainCircle }: FutureKnobsOptions) {
  let knobSize = 0
  let knobs: FutureKnob[] = []
  let axis = 0
  let preloaded: Menu | undefined

  return {
    spawn, addTuned, clear, preload, count: () => knobs.length, controls, layout,
    dispose: () => { knobs.forEach(dispose); preloaded?.controller.abort() },
    /** Cover v6: the menu changed (spokes arrived for an open fan): a spoke knob still choosing offers the new one. */
    refresh() {
      const all = typeof dimensionsOf === "function" ? dimensionsOf() : dimensionsOf
      for (const k of knobs) if (!k.dimension && k.kind === "spoke") { k.menu = all; k.candidate = undefined; updateCandidate(k) }
      layout()
    },
    /** Each knob's viewport box, from where it was put (no layout read). */
    rects: () => knobs.map(({ point, size }) => new DOMRect(point.x - pageScroll().x - size / 2, point.y - pageScroll().y - size / 2, size, size)),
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
    const menu = await dimensions
    if (knob.controller.signal.aborted) return
    const wasLoading = stopLoadingSound(knob)
    if (!menu) {
      sounds.menuFailed(knob.point.x)
      return remove(knob, { silent: true })
    }
    if (wasLoading) sounds.menuReady(knob.point.x)
    knob.menu = menu
    updateCandidate(knob)
    layout()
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
        knob.isDragging = true
        knob.sound.hasMoved = false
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
    element.addEventListener("pointerenter", () => ((knob.isHovered = true), layout()))
    element.addEventListener("pointerleave", () => ((knob.isHovered = false), layout()))
    element.addEventListener("keydown", (event) => key(knob, event))
    element.addEventListener("focus", () => ((knob.isHovered = true), layout()))
    element.addEventListener("blur", () => ((knob.isHovered = false), layout()))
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
    const shown = tuned ?? knobs.find((knob) => knob.isHovered)
    if (!tuned) updateAxis()
    let readout: ReadoutPart[] = []
    for (const knob of knobs) {
      const text = show(knob)
      if (knob === shown) readout = text
      knob.label.hidden = knob === shown
      knob.element.toggleAttribute("data-dimmed", tuned !== undefined && knob !== tuned)
    }
    for (const knob of knobs) placeOnPage(knob, main.center)
    const at = (p: Point) => toLayer(p)
    const linksOf = (linked: FutureKnob[]) =>
      pathOf(linked.map((knob) => linkBetween({ center: at(main.center), radius: main.radius }, { center: at(knob.point), radius: knob.size / 2 })))
    linkPath.setAttribute("d", linksOf(knobs.filter((knob) => knob !== tuned)))
    linkPath.toggleAttribute("data-dimmed", tuned !== undefined)
    tunedLinkPath.setAttribute("d", linksOf(tuned ? [tuned] : []))
    tunedLinkPath.toggleAttribute("data-choosing", tuned !== undefined && !tuned.dimension)
    patchChildren(hud,
      (shown
        ? hudNodesOf({
            center: at(main.center),
            rimRadius: shown.dimension ? rimRadiusOf(shown, main.radius) : minDistanceOf(shown, main.radius) + MENU_GATE_PX,
            axis,
            view: viewOf(shown),
            readout,
            knob: { ...shown.place, radius: shown.size / 2 },
          })
        : []),
    )
  }

  function controls(): Control[] {
    return knobs.flatMap((knob) => (knob.dimension ? [{ dimension: knob.dimension, position: positionOf(knob), strength: strengthOf(knob) }] : []))
  }

  function takenOf() {
    return knobs.flatMap((knob) => (knob.dimension ? [knob.dimension] : []))
  }

  function updateAxis() {
    const first = knobs[0]
    if (!first) return
    const main = mainCircle()
    axis = axisFor(main.center, rimRadiusOf(first, main.radius), visibleViewport())
  }

  function remove(knob: FutureKnob, { silent = false } = {}) {
    if (!knobs.includes(knob)) return
    if (!silent) sounds.remove(knob.point.x)
    dispose(knob)
    knobs = knobs.filter((other) => other !== knob)
    layout()
    if (isSteering(knob)) onChange()
  }

  function dispose(knob: FutureKnob) {
    knob.element.remove()
    knob.controller.abort()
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
    layout()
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
  function placeOnPage(knob: FutureKnob, origin: Point) {
    const size = knob.size
    const { x, y } = toLayer(knob.point)
    knob.element.style.translate = `${x - size / 2}px ${y - size / 2}px`
    knob.element.dataset.side = knob.point.x < origin.x ? "left" : "right"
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
    const percent = `${Math.round(strength * 100)}%`
    element.style.setProperty("--fill", `${strength}`)
    labelWith(knob.label, `${dimension.name}: ${value}`)
    element.setAttribute("aria-label", `future knob, ${dimension.name}: ${value}, ${strengthLevelOf(strength)} influence. Left and right arrows change the value, up and down the strength, Delete removes it`)
    return [{ text: `${dimension.name}:`, tone: "dim" }, { text: value, tone: "live" }, { text: percent }]
  }

  function viewOf(knob: FutureKnob) {
    if (knob.dimension) return { phase: "tuning" as const, dimension: knob.dimension, swing: clampedSwingOf(knob) }
    const top = knob.kind === "spoke" ? best?.() : undefined
    const menu = knob.menu ?? []
    const candidate = knob.candidate !== undefined && !isStatus(menu[knob.candidate]) ? knob.candidate : undefined
    return { phase: "choosing" as const, names: menu.map(({ name }) => name), candidate, ...(top !== undefined ? { best: top } : {}) }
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
  return knob.dimension !== undefined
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
