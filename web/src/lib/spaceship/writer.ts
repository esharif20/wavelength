// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/main.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Spaceship's page wiring as a function over the cover writer's elements.
// Changes: everything is created inside `root` and placed relative to it (Spaceship places on the body); the text is
// a cover letter, so it is finite: a finished generation completes it and the buffer is no longer topped up, rather
// than kept 300 words ahead; a drag back never discards the first sentence or a locked one (an empty prefix would be
// a new, metered letter); claim-check marks are drawn on the shown text; keyboard scrubbing on the main knob reads
// only (W writes on from it); and `dispose`. The rest (rest and dwell timing, the discard on a drag back, top-up
// retries, pull steering, word ticks) is Spaceship's, line for line where it could be.
import { caretAt, isAhead, pointAt, type Caret, type TextMetrics } from "./caret"
import type { Control, Dimension } from "./dimension"
import { makeDraggable } from "./drag"
import { createAttentionKnobs } from "./attentionknobs"
import { createConnections, type Connection } from "./connections"
import { clearOfText, textBoxes } from "./leaders"
import { linkBetween, pathOf, type Segment } from "./links"
import { createKeywordRelevance } from "./keywordrelevance"
import { createLeftRail } from "./leftrail"
import { createFutureKnobs } from "./futureknobs"
import { createLookahead, dimensionOf, type LookaheadDim } from "./lookahead"
import { simParity, type ParitySources } from "./parity"
import "./spaceship.css"
import { onPressAndHold } from "./hold"
import { layoutLines, layoutNextLine, prepare, type Prepared } from "./layout"
import { box, clearBoxes, watchBoxes, pageScroll } from "./boxes"
import { centeredAt, type Point } from "./point"
import { createPointer, type Aim, type PointerTarget, type SelectionPreview, type Zone } from "./pointer"
import { wordSpans, type Span } from "./segments"
import { showStatus } from "./statusline"
import { sentenceAt, storyLayoutOf, type StoryLayout } from "./storylayout"
import { createReqPins, leadOfLine } from "./reqpins"
import type { Lead } from "./attention"
import { controlLine, steerWire } from "./steerwire"
import { sourcesOf, type TraceSource } from "./trace"
import { domPointAt, textOffsetOf } from "./textoffsets"
import type { LeadSource } from "./attention"
import { changedSpans } from "./worddiff"
import { createTextStream, type GenerationOutcome, type Steering, type TextSource } from "./textstream"
import { countWords, firstWords } from "./words"
import { sounds } from "./sounds"
import type { Variant } from "../cover"
import type { Sound } from "../sound/engine"

const DWELL_MS = 100
/** Cost (spaceship-parity §5 step 3): the look-ahead (boxes and menu) is asked once the knob has rested this long in a
 *  new sentence, not on every dwell; its cache is keyed by the complete sentences before the knob and the axes taken. */
const LOOKAHEAD_REST_MS = 600
/** The writer's model calls (passes, prewrites, look-ahead prefetches) in any second, at most (cost tally peak cap). */
const CALLS_PER_SECOND = 3
const ROWS_TTL_MS = 500
/** Between the rail and the text column. */
const RAIL_GAP_PX = 12
/** A top-up that adds no words (the source failed or said nothing) is retried after this long, doubling each time up to `MAX_RETRY_MS`. */
const RETRY_MS = 1000
const MAX_RETRY_MS = 16000
/** Failed passes in a row (not a 429: those are final at once) before the writer stops asking: each pass may have
 *  spent model calls (cover-spend: an endless 1 to 16 s loop). A new ask (a steer, a release) starts again. */
const MAX_FAILURES = 2
/** Double press and hold: the second press, held still, opens the fan menu after 100 ms plus this sweep (500 ms in all). */
const HOLD_MS = 400
/** The second press counts as a double press only within this long of the first (upstream main.ts). */
export const DOUBLE_PRESS_MS = 400
/** Room below the letter's last line for the playhead's chips (28 px tall, 6 px under the knob), past the spare line. */
const CHIP_ROOM_PX = 16
/** Horizontal travel per scrubber slot. */
const SLOT_PX = 56
/** Drag speed, in px per ms, at which the word tick is softest. */
const DRAG_SPEED_FULL = 1.2
/** Spaceship's knob meter is full at 300 words past the knob; a letter is shorter, so it is full at a letter's length. */
const BUFFER_WORDS = 300
/** Cover v4 A4: a pass with no new words for this long is stalled: it is ended and its half sentence taken out. */
export const STALL_MS = 20000

/** Autoplay's pace: a quick reader's (about 420 words a minute). */
export const AUTOPLAY_WPS = 7
/**
 * Cover feel B (owner 2026-12-06: a prewritten letter "to a user shouldn't seem like that"): a stored letter is written
 * on from the knob at upstream's simulated stream pace (40 to 60 words a second), with the word ticks, and no call.
 */
export const REVEAL_WPS = 50
/** The contract's limit on key phrases a pass carries (letter boxes, CV lines and ad phrases together). */
export const MAX_LEADS = 5
/** Cover feel 2 C: set once the owner has written a stored letter on (a drag forward or ▶ Write): no more hint. */
export const WRITE_HINT_KEY = "wl.cover.writehint"
export const WRITE_HINT = "Drag ⊙ to write · double-press and hold for a vector"
/** Cover feel 2 B: seconds a steered pass's changed words stay underlined, fading a step a second. */
export const GHOST_STEPS = 4
/** Cover feel 3 E: how long a new sentence's sources stay lit while a pass streams. */
export const TRACE_SHOW_MS = 1400
/** A vector's realisation for a new sentence is waited for this many times, this long each (the tracker batches at 300 ms). */
const TRACE_P_TRIES = 6
const TRACE_P_WAIT_MS = 250
/** Cover feel 2 A: the room under the knob a fan takes: its rim (200 px of strength past the knobs), labels and readout. */
export const FAN_ROOM_PX = 300
/** Cover feel 3 D: a released knob closer than this to the bottom of the view is scrolled up into it. */
export const KEEP_IN_VIEW_PX = 280
/** Set once the knob has nudged (localStorage). */
export const NUDGED_KEY = "wl.sp.nudged"
/** Cover v3 C: set on the first steer that did something (Write on, an ending taken, a dial knob); until then the
 *  playhead shows its looping ghost hint (no words). */
export const STEERED_KEY = "wl.sp.steered"

/** A paragraph shown in full: its span in the letter, its text, and where it sits inside the writer's root (px). */
export type Paragraph = { start: number; end: number; text: string; top: number; bottom: number }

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
  /** Wavelength's: the variant scrubber's panel, inside the knob layer. */
  scrub?: HTMLElement
  /**
   * Cover v3 C: the playhead's chips, inside the knob layer: buttons marked data-chip="endings" (other endings for its
   * sentence) and "clear" (drop the dial knobs).
   */
  chips?: HTMLElement
}

export type WriterOptions = {
  source: TextSource
  dimensions: Dimension[]
  /** Text already written (a saved note): shown in full, with the knob at its end, and complete. */
  initial?: string
  /**
   * With `initial`: the knob starts at the letter's start and the owner writes it on (cover feel 2 C: a drag forward,
   * or ▶ Write and Space to play it at REVEAL_WPS); nothing plays by itself.
   */
  reveal?: boolean
  /**
   * A new draft plays itself: the knob moves forward at reading speed as the words arrive, until the owner grabs it
   * or presses a key on it (final-3 F1: a fresh draft looked blank, the knob still at its start).
   */
  autoplay?: boolean
  /** The text changed (the whole letter as generated, and how many of its words are shown). */
  onText?(full: string, shown: number): void
  /** Sentence spans (in the full text) to mark as unsupported by the claim check. */
  unsupported?: () => Span[]
  /** Cover v6: the owner's word boxes (emphasis), as spans of the letter with a size of 1 to 3. */
  emphasised?: () => (Span & { size: number })[]
  /**
   * The bar #1, Lock: sentence spans (in the full text) no rewrite may touch. A rewrite past the knob that would reach
   * one writes on from after the last of them instead; the endings are not offered on a locked sentence.
   */
  locked?: () => Span[]
  /** Sentence spans the claim check found support for. */
  backed?: () => Span[]
  /** The scrubber: up to four endings for the sentence at the knob (`before` is the text up to it). */
  variants?: (before: string, ending: string, signal: AbortSignal) => Promise<{ variants: Variant[]; reason?: string }>
  /**
   * The steering moved (a future knob's setting changed): `kept` is the text the regeneration on rest will keep, so a
   * caller can pre-write that stop, and the next one along, before the knob rests (cover budget).
   */
  /** `take(n)` grants up to n prewrite calls now (fewer, or none, while the writer's calls fill the second). */
  onSteer?: (kept: () => string, controls: Control[], take: (n: number) => number) => void
  /** The writer stopped asking after MAX_FAILURES failed passes in a row: show the failure, wait for the owner. */
  onGiveUp?: (error: unknown) => void
  /**
   * Cover v4 A4: a pass ended (`ended`), failed or went quiet for STALL_MS (`stalled`) inside a sentence; the half
   * sentence was taken out, so the letter ends on a full one. The caller says so and offers to write on.
   */
  onStopped?: (why: "ended" | "failed" | "stalled") => void
  /** Cover v4 E3: the fast model's share for today is spent (the endings said so). */
  onFastSpent?: () => void
  /** A variant was taken: the sentence starting at or before `at` (a character offset) now ends with `variant`. */
  onVariant?: (at: number, variant: Variant) => void
  calls?: () => string | undefined
  /** Spaceship parity: where the look-ahead, links, relevance and realisation come from (sample mode: simulated). */
  parity?: ParitySources
  /** Cover feel 3 E: a sentence finished while a pass streamed, and the leads and vectors it answers to (best first). */
  onTrace?: (trace: { sentence: string; sources: TraceSource[] }) => void
  /** Cover feel 3 B: the job's axes as menu dims (from /cover/axes, no call): the fan offers them without a look-ahead. */
  jobDims?: () => LookaheadDim[]
  /**
   * Lane clen: the letter's length target and cap in words. At the target the letter has ended: it is not topped up
   * (a drag back, Write on or a steer still rewrites the text past the knob, and the tailor caps that pass).
   */
  length?: () => { target: number; cap: number } | undefined
  /** W1: the requirement pins changed: how many of the job's top requirements the letter shows, and their labels. */
  onCovers?: (covers: { covered: number; total: number; labels: string[] }) => void
  /** W3: a pass ended with new words: the letter it left, the boxes' keywords and the controls that led it. */
  onPass?: (pass: { text: string; leads: string[]; controls: string[] }) => void
  /**
   * Cover feel 2 D: a selection in the letter made an emphasis box: its words (`start`, `end` in the letter as shown)
   * and where it was on screen, so the caller can offer Rewrite beside it. A selection never rewrites by itself.
   */
  onSelect?: (selection: { text: string; start: number; end: number; rect: DOMRect }) => void
  /** Cover feel 2 D: the phrases from the job ad or the CV steering the letter changed (the caller shows them as chips). */
  onAdLeads?: (phrases: { phrase: string; source: Exclude<LeadSource, "letter"> }[]) => void
  /** Future knobs started or stopped using the right gutter (tracking, parked or pinned): an aside there yields it. */
  onGutter?: (busy: boolean) => void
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
  /**
   * The column's padding and line height, read once and again only when the column changes size (focus mode changes
   * the type): each read of a live computed style flushes style, and these are read on every pointer move.
   */
  let css: { padL: number; padT: number; lh: number } | null = null
  const cssOf = (): { padL: number; padT: number; lh: number } => (css ??= { padL: px(style.paddingLeft), padT: px(style.paddingTop), lh: parseFloat(style.lineHeight) || 22 })
  const lineHeightOf = () => cssOf().lh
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
  /** Words shown where the knob last rested, or where a drag back last discarded the text past it. */
  let restCount = 0
  let restTimer: number | undefined
  /** The knob was dragged by the owner since it last rested (its rest is then a new ask). */
  let movedByOwner = false
  let isRegenerationHeld = false
  let dwellTimer: number | undefined
  let topUpTimer: number | undefined
  let retryAt = 0
  let retryMs = RETRY_MS
  let failures = 0
  let isFutureStale = false
  /** The letter ended on its own: nothing more is generated until something past the knob is discarded. */
  let isComplete = false
  /**
   * Cover feel B: the letter on the page is the stored one, not yet written again. Dragging back over it rewinds
   * (the text past the knob is kept, as a reveal's is); only a steer or W writes from the knob, so opening a stored
   * letter costs no call however it is read.
   */
  let isStored = !!opts.initial
  let prepared: { text: string; layout: Prepared } | undefined
  let holdSound: Sound | undefined
  let lastDrag: { point: Point; at: number } | undefined
  let disposed = false
  /** Cover v4 E3: today's fast share is spent, so the endings are not offered until the page is opened again. */
  let endingsOff = false
  /** When the generated text last grew (the stall watch). */
  let grewAt = 0
  let grownTo = 0
  /** The page's height for the letter (sizePage), and how far down an open fan needs it (makeFanRoom), px. */
  let pageHeight = 0
  let fanFloor = 0
  /** Cover feel 3 D: room kept under a knob let go near the bottom of the view, so it can be scrolled up with its fan's room. */
  let viewFloor = 0
  /** Lines in the whole letter, for the page's height (sizePage). */
  let pageLines = -1
  /** The fact-check reader's pending frame (drawBoxes). */
  let boxFrame = 0
  /** The knob is moving: the boxes wait for it to rest. */
  let boxesHeld = false
  /** Where the main knob was when the future knobs were last laid out. */
  let laidAt: Point = { x: NaN, y: NaN }
  /** The scrubber, while open: the letter around the sentence at the knob, the endings, the chosen slot (0 = as is). */
  let scrub: { before: string; ending: string; rest: string; x0: number; list: Variant[] | null; index: number; ctrl: AbortController; keyboard: boolean; original: string; caret: typeof caret } | null = null

  /** Cover feel 2 B: the text a steered pass replaces (from `words` on), and the runs it changed, with when each was first shown. */
  let ghostBase: { words: number; tail: string } | undefined
  /** The base of the last steered pass that ended, while its changes past the knob may not be shown yet. */
  let lastGhostBase: { words: number; tail: string } | undefined
  /** Cover feel 2 C: ▶ Write is playing a stored letter on. */
  let playing = false
  let ghost: { start: number; end: number; seenAt?: number }[] = []
  let hadGhost = false
  let ghostTimer = 0
  /** Whether each claim highlight was last set with any ranges. */
  const hadMarks = { unsupported: true, focus: true }
  /** Set while showText swaps the text in: the move that follows draws it once. */
  let quiet = false
  /** When the writer's own model calls started in the last second: passes wait for room, optional calls take what is spare. */
  let callStarts: number[] = []
  function callsInSecond(now = performance.now()) {
    callStarts = callStarts.filter((t) => now - t < 1000)
    return callStarts.length
  }
  /** Grants up to `n` optional calls, keeping one slot of the second for the next pass. */
  function take(n: number) {
    const granted = Math.max(0, Math.min(n, CALLS_PER_SECOND - 1 - callsInSecond()))
    for (let k = 0; k < granted; k++) callStarts.push(performance.now())
    return granted
  }
  const stream = createTextStream({ ...(opts.source.expand ? { expand: (text: string) => opts.source.expand!(text) } : {}), complete: paced }, render)
  /** A pass waits while the second is full; one replaced while waiting sends nothing. */
  async function* paced(prefix: string, steering: Steering, signal: AbortSignal) {
    while (callsInSecond() >= CALLS_PER_SECOND) {
      const wait = callStarts[0] + 1000 - performance.now() + 1
      await new Promise<void>((done) => { const t = window.setTimeout(done, wait); signal.addEventListener("abort", () => { clearTimeout(t); done() }, { once: true }) })
      if (signal.aborted) return
    }
    callStarts.push(performance.now())
    yield* opts.source.complete(prefix, steering, signal)
  }
  const parity = opts.parity ?? simParity
  const svg = el.futureLinks.ownerSVGElement
  /** Upstream's #attention-links and #attention-active-link, made in the writer's links layer. */
  const pathIn = (cls: string) => {
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path")
    p.setAttribute("class", cls)
    svg?.prepend(p)
    return p
  }
  const attentionActiveLink = pathIn("sp-attention-active-link")
  const attentionAutoLinks = pathIn("sp-attention-auto-links")
  const adLeadLinks = pathIn("sp-adlead-links")
  const attentionLinks = pathIn("sp-attention-links")
  /** Cover feel 3 E: the lines from the knob to what a new sentence answers to, lit briefly. */
  const traceLinks = pathIn("sp-trace-links")
  const lookahead = createLookahead(parity.lookahead, () => futureKnobs.controls().map((c) => c.dimension.name), {
    jobDims: opts.jobDims,
    // Cover feel 3 B: boxes without the look-ahead come from links (bge, unmetered): each phrase scored against the
    // last sentence, phrases sent as sentences so the server scores one each.
    links: async (phrases, focus, signal) => {
      const scores = phrases.map(() => 0)
      for await (const { index, strength } of parity.influence(phrases.map((p) => `${p}.`), { kind: "next sentence", text: focus }, signal)) {
        if (index >= 0 && index < scores.length) scores[index] = strength
      }
      return scores
    },
  })
  const attention = createAttentionKnobs({
    source: lookahead.attention,
    textElement: element,
    mainCircle: () => mainCircle(),
    toLayer: (p) => toLayer(p),
    linkPath: attentionLinks,
    activeLinkPath: attentionActiveLink,
    isPastEnd: (point) => isAhead(caretAt(point, metricsOf()), caret),
    onChange: invalidateFuture,
    onHover: (phrase) => {
      connections.focusPhrase(phrase)
      refreshRail()
    },
    onPaint: () => refreshRail(),
    autoLinkPath: attentionAutoLinks,
    onSelectBox: (phrase, rect) => opts.onSelect?.({ text: shownText.slice(phrase.start, phrase.end), start: phrase.start, end: phrase.end, rect }),
  })
  /** Upstream's #rail: a ruler row per line beside the column, drawn once per frame (refreshRail). */
  const railElement = Object.assign(document.createElement("div"), { className: "sp-rail" })
  railElement.setAttribute("aria-hidden", "true")
  root.append(railElement)
  const rail = createLeftRail(railElement, () => lineHeightOf())
  const connections = createConnections({ source: parity.influence, onChange: () => refreshRail() })
  const relevance = createKeywordRelevance(parity.relevance, () => refreshRail())
  // Cover feel 3 G3: the automatic boxes are ranked and scored on the rail too, as upstream's (where every box is the
  // look-ahead's). Theirs are measured by links (bge, no model call) of the box phrase to the tip, so resting adds no
  // metered call; the owner's boxes keep the relevance call.
  const autoRelevance = createKeywordRelevance(async function* ({ tip, leads }, signal) {
    const phrases = leads.map((l) => `${[l.before, l.keyword, l.after].join("").replace(/[[\]]/g, "").trim().replace(/[.!?]+$/, "")}.`)
    for await (const { index, strength } of parity.influence(phrases, { kind: "next sentence", text: tip }, signal)) yield { index, relevance: strength }
  }, () => refreshRail())
  let railFrame = 0
  /** Whether future knobs are tracked, parked or pinned in the right gutter (the caller's aside yields it). */
  let inGutter = false
  /** How many sentences the realisation last saw, so a streamed pass is followed once per new sentence. */
  let followedSentences = 0
  let railWidth = 0
  let lookaheadTimer = 0
  /** Whether the current press opened the fan menu, so its double click does not also expand or collapse. */
  let didHold = false
  const futureKnobs = createFutureKnobs({
    template: el.template,
    layer: el.knobLayer,
    mainKnob: handle,
    linkPath: el.futureLinks,
    tunedLinkPath: el.tunedLink,
    hud: el.hud,
    dimensions: opts.dimensions,
    // Upstream's vectors: the menu is the look-ahead's dimensions for the text at the knob and the boxes' leads.
    ...(opts.dimensions.length ? {} : {
      source: lookahead.dimensions,
      // Cover live 4: the job's axes lead the fan whenever it is shown, whatever the menu was fetched with.
      lead: () => (opts.jobDims?.() ?? []).flatMap((d) => dimensionOf(d) ?? []),
      context: () => ({ text: shownText, leads: attention.leads() }),
      realization: parity.realize,
      textElement: element,
      columnRight: () => metricsOf().left + columnWidth(),
      // The frame (.sp) holds the letter and the aside that yields its room to pins.
      bounds: () => { const r = (root.closest(".sp") ?? root).getBoundingClientRect(); return { left: r.left + pageScroll().x, right: r.right + pageScroll().x } },
      extraPins: () => reqPins?.pins() ?? [],
      // The rows under the letter, by what they show (a row is as wide as the column; its words are not).
      avoid: () => rowsUnderLetter(),
      isScrubbing: () => handle.hasAttribute("data-dragging"),
      below: true,
      onFan: makeFanRoom,
      onVectorHover: (connection: Connection | undefined) => { vectorFocus = connection; refreshRail() },
      onPinned: () => { refreshRail(); report(); placeChips() },
      onPinHover: (sentence: Span | undefined, at: HTMLElement) => showEvidence(sentence && sentenceAt(story.combined, sentence), at),
      onPinPick: (sentence: Span) => leadWithEvidence(sentenceAt(story.combined, sentence)),
    }),
    onChange: invalidateFuture,
    toLayer,
    mainCircle,
  })

  // Cover release 2 W1: the job's requirements pinned beside the sentences that show them, in the same gutter.
  const reqPins = !opts.dimensions.length && parity.reqs ? createReqPins({
    source: parity.reqs,
    listen: parity.onReqs,
    layer: el.knobLayer,
    onChange: () => { futureKnobs.layout(); report(); opts.onCovers?.(reqPins!.covers()) },
    onHover: (pin) => showEvidence(pin?.text, pin?.element),
    onPick: (pin) => leadWithEvidence(pin.text),
  }) : undefined
  /**
   * The rows under the letter (notice, versions, claims line), by what they show: a row is as wide as the column,
   * its words are not. Not read while the knob is dragged (a read per scrub frame cost the 6x-CPU trace), and kept
   * for ROWS_TTL_MS otherwise.
   */
  let rows: { at: number; boxes: { left: number; right: number; top: number; bottom: number }[] } = { at: -Infinity, boxes: [] }
  function rowsUnderLetter() {
    if (handle.hasAttribute("data-dragging")) return []
    const now = performance.now()
    if (now - rows.at < ROWS_TTL_MS) return rows.boxes
    const s = pageScroll()
    rows = { at: now, boxes: [...(root.closest(".sp") ?? root).querySelectorAll(".sp-trimmed, .sp-versions, .sp-flagline")].flatMap((row) => {
      const range = document.createRange()
      range.selectNodeContents(row)
      return [...range.getClientRects()].filter((r) => r.width).map((r) => ({ left: r.left + s.x, right: r.right + s.x, top: r.top + s.y, bottom: r.bottom + s.y }))
    }) }
    return rows.boxes
  }
  // W2: a pin's CV line, shown beside it while it is pointed at or focused.
  const evidenceTip = Object.assign(document.createElement("div"), { className: "sp-evidence", hidden: true })
  evidenceTip.setAttribute("role", "tooltip")
  el.knobLayer.append(evidenceTip)
  /** W2: CV lines picked from pins, leading the next pass as attention boxes (after the boxes in the text). */
  let evidenceLeads: Lead[] = []
  /** Cover feel 2 D: phrases the owner selected in the job ad, leading the next pass as "emphasise" (newest last). */
  let adLeads: Lead[] = []
  /** Their chips' page points (read once per change, not per frame) for the lines to the knob. */
  let adChipAt: Point[] = []
  /** Cover feel 2 D: the hovered vector the rail shows instead of the next sentence's connection. */
  let vectorFocus: Connection | undefined

  function evidenceOf(sentence: string | undefined) {
    return sentence ? parity.evidence?.get(sentence.trim()) : undefined
  }

  function showEvidence(sentence: string | undefined, at: HTMLElement | undefined) {
    const e = evidenceOf(sentence)
    if (!e || !at) { evidenceTip.hidden = true; return }
    evidenceTip.replaceChildren(Object.assign(document.createElement("b"), { textContent: "From your CV " }), e.text)
    evidenceTip.hidden = false
    const r = at.getBoundingClientRect(), s = pageScroll()
    // Below the pin, or above it when it would run past the bottom of the view.
    const above = r.bottom + 6 + evidenceTip.offsetHeight > innerHeight
    const p = toLayer({ x: r.left + s.x, y: (above ? r.top - 6 - evidenceTip.offsetHeight : r.bottom + 6) + s.y })
    evidenceTip.style.translate = `${Math.round(p.x)}px ${Math.round(p.y)}px`
    at.setAttribute("aria-describedby", evidenceTipId)
  }
  const evidenceTipId = (evidenceTip.id = `sp-evidence-${Math.random().toString(36).slice(2, 8)}`)

  /** W2: the CV line behind a pin's sentence leads the next pass, as an attention box does. */
  function leadWithEvidence(sentence: string) {
    const e = evidenceOf(sentence)
    if (!e) return
    const lead = leadOfLine(e.text)
    if (!lead || evidenceLeads.some((l) => l.keyword === lead.keyword && l.before === lead.before)) return
    evidenceLeads = [...evidenceLeads, lead].slice(-3)
    sounds.pin(mainAt.x)
    invalidateFuture()
  }

  const listeners = new AbortController()
  const on = <K extends keyof HTMLElementEventMap>(target: HTMLElement, type: K, f: (e: HTMLElementEventMap[K]) => void) =>
    target.addEventListener(type, f, { signal: listeners.signal })

  // Cover v3 C: a double click no longer detaches the dial knobs (it began the hold too, so it fired by accident):
  // the "clear" chip does. A second press held still still opens the fan (onPressAndHold below).
  on(handle, "pointerenter", ({ buttons, pageX }) => buttons || sounds.knobHover(pageX))
  // Holding still no longer opens the endings (it collided with resting after a drag): the "endings" chip and V do.
  on(handle, "pointerdown", ({ pageX }) => { didHold = false; sounds.knobGrab(pageX) })
  // A quick double click expands or collapses; one whose second press was held opened the fan menu instead.
  on(handle, "dblclick", () => (didHold ? (didHold = false) : detachAllOrExpand()))
  on(handle, "pointermove", ({ pageX }) => { if (scrub) pickAt(pageX) })
  on(handle, "pointerup", () => {
    if (scrub && !scrub.keyboard) closeScrub(true)
  })
  on(handle, "pointercancel", () => scrub && closeScrub(false))
  on(handle, "keydown", (event) => {
    if (scrub) {
      // Owner 10:40: the endings are a list, top to bottom; the arrows move through it, each one shown in place.
      if (["ArrowRight", "ArrowLeft", "ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); setSlot(scrub.index + (event.key === "ArrowRight" || event.key === "ArrowDown" ? 1 : -1)) }
      else if (event.key === "Enter") { event.preventDefault(); closeScrub(true) }
      else if (event.key === "Escape") { event.preventDefault(); closeScrub(false) }
      return
    }
    if (event.key === " ") { event.preventDefault(); return togglePlay() }
    keyScrub(event)
  })
  // Cover v4: with no dimensions (the cover surface steers by the job's axes and Style) the dial-knob fan never opens.
  const holdSweep = {
    onSweep: () => (holdSound = sounds.holdSweep(mainAt.x, HOLD_MS / 1000)),
    onSweepEnd: (completed: boolean) => completed || holdSound?.stop(),
  }
  // Upstream: a double press, the second one held, opens a future knob (a vector: dimension, direction and strength).
  // Cover feel 3 A (owner 2026-12-06: "you naturally hold down… pressing it without meaning to"): a single press is a
  // drag, so a single press and pause must never open the fan (owner override: the gestures are upstream's exactly).
  onPressAndHold(
    handle,
    HOLD_MS,
    ({ pageX, pageY, pointerId }) => {
      didHold = true
      futureKnobs.spawn({ x: pageX, y: pageY }, pointerId, opts.dimensions.length ? "spoke" : "vector")
    },
    { ...holdSweep, secondPressWithin: DOUBLE_PRESS_MS },
  )
  // Cover feel 3 A: pressing or dragging the knob never selects page text (the owner's drag up selected the header
  // for 15 s, and a selection on the letter is an attention box). The stage takes no selection while the knob is down.
  const stage = (root.closest(".sp") ?? root) as HTMLElement
  let knobDown = false
  const knobUp = () => {
    if (!knobDown) return
    knobDown = false
    stage.removeAttribute("data-knob-down")
    // A selection that started from the knob anyway (a browser that ignores the guard) is dropped, never boxed.
    const sel = getSelection()
    if (sel && !sel.isCollapsed && (handle.contains(sel.anchorNode) || stage.contains(sel.anchorNode))) sel.removeAllRanges()
  }
  on(handle, "pointerdown", () => {
    knobDown = true
    stage.setAttribute("data-knob-down", "")
    getSelection()?.removeAllRanges()
  })
  for (const t of ["pointerup", "pointercancel", "lostpointercapture"] as const) on(handle, t, knobUp)
  document.addEventListener("selectstart", (e) => { if (knobDown) e.preventDefault() }, { signal: listeners.signal })
  // Dragging scrubs at once, forward or back.
  makeDraggable(handle, {
    onDrag: (point) => {
      if (scrub) return // scrubbing variants, not words
      handle.toggleAttribute("data-dragging", true)
      movedByOwner = true
      const before = shownCount
      endWriteHint()
      moveTo(point)
      discardIfBehindRest()
      soundWordsCrossed(before, point)
    },
    onDrop: () => {
      if (handle.hasAttribute("data-dragging")) sounds.knobRelease(mainAt.x)
      const wasScrubbing = handle.hasAttribute("data-dragging")
      handle.removeAttribute("data-dragging")
      lastDrag = undefined
      // What waited for the release: parking, the gutter, label sides.
      if (wasScrubbing) futureKnobs.layout()
      if (wasScrubbing) keepInView()
    },
  })

  const pointer = createPointer({
    root,
    layer: el.cursor,
    targets: pointerTargets,
    isDragging: () => handle.hasAttribute("data-dragging") || root.querySelector(".future[data-dragging]") !== null || attention.isDragging(),
    zoneAt,
    caretAt: caretBoxAt,
    selection: selectionPreview,
    aim: aimAt,
    pull: pullToward,
  })

  // Cover v3 C: the playhead's chips, one control per action.
  const chip = (name: string) => el.chips?.querySelector<HTMLButtonElement>(`[data-chip="${name}"]`) ?? null
  const chipEndings = chip("endings"), chipClear = chip("clear"), chipWrite = chip("write")
  // The page's drag and pull handlers sit on the root: a press on a chip is the chip's alone.
  for (const t of ["pointerdown", "pointermove", "pointerup"] as const) el.chips?.addEventListener(t, (e) => e.stopPropagation(), { signal: listeners.signal })
  chipEndings?.addEventListener("click", () => { if (scrub) return closeScrub(false); openScrub(mainAt.x, true); handle.focus({ preventScroll: true }) }, { signal: listeners.signal })
  for (const t of ["pointerdown", "pointermove", "pointerup"] as const) el.scrub?.addEventListener(t, (e) => { if (scrub?.keyboard) e.stopPropagation() }, { signal: listeners.signal })
  el.scrub?.addEventListener("keydown", (e) => { if (scrub && e.key === "Escape") { e.preventDefault(); closeScrub(false); handle.focus({ preventScroll: true }) } }, { signal: listeners.signal })
  chipClear?.addEventListener("click", () => { detachAll(); placeChips() }, { signal: listeners.signal })
  chipWrite?.addEventListener("click", () => togglePlay(), { signal: listeners.signal })
  let hinting = false
  try { hinting = !localStorage.getItem(STEERED_KEY) } catch { /* storage off: no hint */ }
  if (hinting) handle.setAttribute("data-hint", "")

  // The column changed width (a window resize, focus mode): boxes read before are stale, and the letter wraps to a
  // different number of lines, so the page is sized again before the knob is put back on its word.
  // Only a new width (or font) matters: the text grows a line at a time as the knob reveals it, and each line used to
  // re-break the whole letter mid-drag (cover-budget trace: about 200 ms of a drag's slow frames at 6x CPU).
  let seenWidth = -1, seenFont = ""
  const resize = new ResizeObserver((entries) => {
    const width = entries[entries.length - 1]?.contentRect.width ?? -1
    if (width === seenWidth && style.font === seenFont) return
    seenWidth = width
    seenFont = style.font
    clearBoxes()
    css = null
    if (measure) { measure.font = style.font; widths.clear() }
    if (prepared) {
      // Focus mode changes the type: the lines were broken with the old font's widths, so break them again.
      if (measure) prepared = { text: prepared.text, layout: prepare(prepared.text, widthOf) }
      pageLines = -1
      sizePage(prepared.layout)
    }
    moveTo(pointAt(caret, metricsOf()))
    scheduleBoxes()
  })
  resize.observe(element)
  // Boxes are kept until one of these changes size (or the page scrolls): the writer, its section, the document.
  const unwatch = [watchBoxes(root), watchBoxes(root.parentElement), watchBoxes(document.documentElement)]
  // The cover scrolls inside the stage, not the window: page points (the knob's, the future knobs') moved with the
  // letter, and a double press after a scroll spawned its knob past the menu's gate. They follow the caret again.
  let scrollFrame = 0
  addEventListener("scroll", (event) => {
    if (scrollFrame || !(event.target instanceof Node) || !event.target.contains(root)) return
    scrollFrame = requestAnimationFrame(() => {
      scrollFrame = 0
      if (disposed || shownCount === undefined) return
      const next = pointAt(caret, metricsOf())
      const dx = next.x - mainAt.x, dy = next.y - mainAt.y
      if (!dx && !dy) return
      mainAt = next
      laidAt = { ...next }
      futureKnobs.shift(dx, dy)
    })
  }, { capture: true, passive: true, signal: listeners.signal })

  if (opts.initial) {
    // A saved letter: all of it there, nothing to generate; the knob at its end, or at its start to write it on.
    stream.restore(opts.initial)
    isComplete = true
    const end = caretAfterWords(opts.reveal ? 0 : countWords(opts.initial))
    if (end) caret = end
  }
  moveTo(pointAt(caret, metricsOf()))

  // Autoplay (final-3 F1): one word at a time at reading speed, through the same path as the pull, with no sound. A
  // stored letter is the owner's to write on (cover feel 2 C, owner: "it starts writing straight away"): ▶ Write or
  // Space plays it at stream pace with the word ticks, and pressing again pauses.
  const revealing = !!opts.initial && opts.reveal === true
  let autoplay = opts.autoplay === true && !opts.initial
  let autoFrame = 0, autoLast = 0, autoCarry = 0, autoText = "", autoTotal = 0
  const stopAutoplay = () => {
    autoplay = false
    playing = false
    cancelAnimationFrame(autoFrame)
    autoFrame = 0
    autoLast = 0
    handle.removeAttribute("data-autoplay")
    placeChips()
  }
  // final-4 N10: the knob's gestures (drag, hold, V) had only its aria-label to say so. When a draft has played to its
  // end untouched, the knob pulses twice, once per browser: it can be taken hold of. No words.
  function nudgeOnce() {
    try { if (localStorage.getItem(NUDGED_KEY)) return; localStorage.setItem(NUDGED_KEY, "1") } catch { return }
    handle.setAttribute("data-nudge", "")
    handle.addEventListener("animationend", () => handle.removeAttribute("data-nudge"), { once: true, signal: listeners.signal })
  }
  function autoStep(t: number) {
    autoFrame = 0
    if (!autoplay || disposed) return
    const pace = playing ? REVEAL_WPS : AUTOPLAY_WPS
    autoCarry += autoLast ? Math.min(100, t - autoLast) * pace / 1000 : 0
    autoLast = t
    if (autoText !== stream.text) { autoText = stream.text; autoTotal = countWords(autoText) }
    const now = shownCount ?? 0
    if (now >= autoTotal) {
      autoCarry = 0
      if (isComplete && autoTotal > 0) { stopAutoplay(); return nudgeOnce() }
    } else if (autoCarry >= 1) {
      const n = Math.min(autoTotal - now, Math.floor(autoCarry))
      autoCarry -= n
      const next = caretAfterWords(now + n)
      if (next) {
        const point = pointAt(next, metricsOf())
        moveTo(point)
        if (playing) sounds.word(1, n, 0.5, point.x)
      }
    }
    autoFrame = requestAnimationFrame(autoStep)
  }
  /** ▶ Write and Space: plays the letter on from the knob at stream pace, from what is there (no call); again pauses. */
  function togglePlay() {
    if (playing) return stopAutoplay()
    if (!isComplete || (shownCount ?? 0) >= countWords(stream.text)) return
    endWriteHint()
    autoplay = true
    playing = true
    autoCarry = 0
    handle.setAttribute("data-autoplay", "")
    autoFrame ||= requestAnimationFrame(autoStep)
    placeChips()
  }
  root.addEventListener("pointerdown", () => { if (autoplay) stopAutoplay() }, { capture: true, signal: listeners.signal })
  // Space toggles play itself; any other key on the knob takes it.
  handle.addEventListener("keydown", (e) => { if (autoplay && e.key !== " ") stopAutoplay() }, { capture: true, signal: listeners.signal })
  if (autoplay) {
    handle.setAttribute("data-autoplay", "")
    autoFrame = requestAnimationFrame(autoStep)
  }
  // The first stored letter opened: the knob pulses gently and says how to write it, until the first drag or play.
  let writeHint: HTMLElement | undefined
  try { if (revealing && !localStorage.getItem(WRITE_HINT_KEY)) showWriteHint() } catch { /* storage off: no hint */ }
  function showWriteHint() {
    writeHint = Object.assign(document.createElement("p"), { className: "sp-writehint", textContent: WRITE_HINT })
    writeHint.setAttribute("role", "note")
    const at = toLayer(mainAt)
    writeHint.style.translate = `${Math.round(at.x + KNOB_PX)}px ${Math.round(at.y + KNOB_PX)}px`
    el.knobLayer.append(writeHint)
    handle.setAttribute("data-writehint", "")
  }
  function endWriteHint() {
    if (!writeHint) return
    writeHint.remove()
    writeHint = undefined
    handle.removeAttribute("data-writehint")
    try { localStorage.setItem(WRITE_HINT_KEY, "1") } catch { /* fine */ }
  }

  // Cover feel 3 E: what each sentence written by a pass answers to, kept by its text for the hover afterwards.
  const traced = new Map<string, TraceSource[]>()
  let traceFocus: Connection | undefined
  let traceTimer = 0
  let traceCtrl: AbortController | undefined
  /** How much of the letter the trace has read for finished sentences. */
  let traceRead = 0
  /** The sources lit now: the attribute set on their elements. */
  let lit: { attr: string; elements: Element[] } = { attr: "", elements: [] }
  // After the pass, the quiet trace: pointing at a sentence lights what it answered to most (and the rail, as before).
  let hoverFrame = 0
  let hovered = ""
  on(element, "pointermove", ({ clientX, clientY }) => {
    if (hoverFrame || stream.activity().isGenerating || handle.hasAttribute("data-dragging")) return
    hoverFrame = requestAnimationFrame(() => {
      hoverFrame = 0
      const text = sentenceUnder(clientX, clientY)
      if (text === hovered) return
      hovered = text
      showSources(traced.get(text) ?? [], "data-traced")
    })
  })
  on(element, "pointerleave", () => { hovered = ""; if (lit.attr === "data-traced") showSources([], "data-traced") })

  return {
    /** Something outside the knobs that steers changed (the base dials): the text past the knob is written again. */
    invalidate: invalidateFuture,
    /** The whole letter, as generated so far. */
    text: () => stream.text,
    /** Where the main knob is, as a character offset in the letter (the end of the last word shown). */
    knobOffset: () => firstWords(stream.text, shownCount ?? 0).length,
    /** Redraws the claim marks (new checks arrived). */
    mark: paintMarks,
    /** Adds a knob already tuned to `dimension`, midway at half strength, beside the main knob (the tray's buttons). */
    addKnob: (dimension: Dimension) => futureKnobs.addTuned(dimension)?.focus(),
    /** Cover live 4: the job's axes arrived (or changed): a fan still choosing shows them first. */
    jobAxesChanged: () => futureKnobs.refresh(),
    /** Cover feel 2 C: ▶ Write (plays the letter on from the knob, or pauses it). */
    play: () => togglePlay(),
    /**
     * Cover feel 2 D: a phrase selected in the job ad leads the next text ("emphasise", source ad). At most MAX_LEADS
     * leads in all: the oldest ad phrase makes room. Returns whether it was added.
     */
    addAdLead(phrase: string, source: Exclude<LeadSource, "letter"> = "ad") {
      const p = phrase.replace(/\s+/g, " ").trim().slice(0, 200)
      if (!p || adLeads.some((l) => l.keyword === p)) return false
      const others = attention.leads().length + evidenceLeads.length
      if (others >= MAX_LEADS) return false
      adLeads = [...adLeads, { before: "", keyword: p, after: "", source }].slice(-(MAX_LEADS - others))
      sounds.boxCreate(mainAt.x)
      reportAdLeads()
      invalidateFuture()
      return true
    },
    removeAdLead(phrase: string) {
      if (!adLeads.some((l) => l.keyword === phrase)) return
      adLeads = adLeads.filter((l) => l.keyword !== phrase)
      sounds.remove(mainAt.x)
      reportAdLeads()
      invalidateFuture()
    },
    /** The ad chips were laid out (or moved): their lines to the knob are measured again. */
    placeAdChips() {
      const s = pageScroll()
      adChipAt = [...(root.closest(".sp") ?? root.parentElement ?? root).querySelectorAll(".sp-adlead")].map((c) => {
        const r = c.getBoundingClientRect()
        return { x: r.left + r.width / 2 + s.x, y: r.bottom + s.y }
      })
      drawAdLinks()
    },
    /** Starts the first draft. */
    start: () => topUp(),
    /**
     * Cover v3 C2: the paragraphs shown in full (a paragraph the playhead is inside is not one yet), with their
     * character span in the letter and their top and bottom inside `root`. Pure arithmetic on the laid-out lines: no
     * DOM read but the column's box, so the margin can place its handles on every new paragraph.
     */
    paragraphs(): Paragraph[] {
      const full = stream.text
      const shown = shownCount ?? 0
      const m = metricsOf()
      const origin = toLayer({ x: 0, y: 0 })
      const out: Paragraph[] = []
      const re = /[^\n]+(?:\n(?!\n)[^\n]*)*/g
      for (let hit; (hit = re.exec(full)); ) {
        const text = hit[0].trim()
        if (!text) continue
        const before = countWords(full.slice(0, hit.index))
        const through = before + countWords(text)
        if (through > shown) break
        const a = caretAfterWords(before + 1), b = caretAfterWords(through)
        if (!a || !b) break
        const lh = m.lineHeight
        out.push({ start: hit.index, end: hit.index + hit[0].length, text, top: pointAt(a, m).y - lh / 2 + origin.y, bottom: pointAt(b, m).y + lh / 2 + origin.y })
      }
      return out
    },
    /**
     * Cover v3 C2: one paragraph swapped for another (a margin handle's stop), the rest of the letter as it was. The
     * playhead stays at the end if it was there, so the whole new paragraph shows.
     */
    replaceParagraph(start: number, end: number, text: string) {
      const full = stream.text
      const atEnd = (shownCount ?? 0) >= countWords(full)
      const lead = full.slice(start, end).match(/^\s*/)![0], tail = full.slice(start, end).match(/\s*$/)![0]
      stream.restore(full.slice(0, start) + lead + text.trim() + tail + full.slice(end))
      isComplete = true
      isFutureStale = false
      steered()
      // Live 2026-12-04: with the knob short of the end, only the text was drawn again; the chips kept the place they had
      // before the paragraph changed length (1287 px off after a version). The knob and its chips go back on the caret.
      const end2 = atEnd ? caretAfterWords(countWords(stream.text)) : undefined
      moveTo(pointAt(end2 ?? caret, metricsOf()))
      placeChips()
      paintMarks()
      return stream.text
    },
    /**
     * Cover v6: the whole letter swapped at once (a fan spoke previewed or taken). The text before the knob is the
     * caller's to keep the same; the knob stays on its word, or at the end if it was there, so the new text shows.
     */
    showText: (full: string, toEnd?: boolean) => showFull(full, toEnd),
    /** Cover v6: a pass is being written (spokes wait until it is done). */
    generating: () => stream.activity().isGenerating,
    /** Cover v3 C2: the text column's left and right edges inside `root` (px), for the margin handles. */
    column() {
      const left = metricsOf().left + toLayer({ x: 0, y: 0 }).x
      return { left, right: left + columnWidth() }
    },
    /** The owner asked again after the writer stopped (two failures or a cap): one more try. */
    retry: () => { retryAt = 0; retryMs = RETRY_MS; failures = 0; topUp() },
    /** Cover v4 A4: write on from the end after a pass stopped mid-sentence (its half sentence was taken out). */
    resume: () => { isComplete = false; retryAt = 0; retryMs = RETRY_MS; failures = 0; topUp() },
    dispose() {
      disposed = true
      cancelAnimationFrame(autoFrame)
      listeners.abort()
      pointer.dispose()
      resize.disconnect()
      futureKnobs.dispose()
      reqPins?.dispose()
      evidenceTip.remove()
      attention.dispose()
      cancelAnimationFrame(railFrame)
      railElement.remove()
      attentionLinks.remove()
      attentionActiveLink.remove()
      attentionAutoLinks.remove()
      clearTimeout(ghostTimer)
      cancelAnimationFrame(boxFrame)
      unwatch.forEach((f) => f())
      scrub?.ctrl.abort()
      stream.truncate(countWords(stream.text)) // aborts a running generation
      for (const t of [restTimer, dwellTimer, topUpTimer, lookaheadTimer, traceTimer]) clearTimeout(t)
      traceCtrl?.abort()
    },
  }

  /** The main knob's viewport box, from where it was put. */
  function mainRect() {
    return new DOMRect(mainAt.x - pageScroll().x - KNOB_PX / 2, mainAt.y - pageScroll().y - KNOB_PX / 2, KNOB_PX, KNOB_PX)
  }

  /** Page point to a point inside `root`, where the knobs and the links are placed. */
  function toLayer({ x, y }: Point): Point {
    const r = box(el.knobLayer)
    return { x: x - r.left - pageScroll().x, y: y - r.top - pageScroll().y }
  }

  /** The knob stops at the column's right edge, as no line reaches past it. */
  function moveTo({ x, y }: Point) {
    const { left } = box(element)
    const point = { x: Math.min(x, left + pageScroll().x + cssOf().padL + columnWidth()), y }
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
      // Cover feel 3 C (owner's recording: 25 s of forward drags sent no /stream): the knob dragged by the owner rests
      // with nothing written past it, so it is a new ask, as upstream's rest always is: a writer that gave up after
      // empty passes (the repeat guard trimmed them) or a refused source tries again, from the knob.
      if (movedByOwner && !isComplete && !isStored && (shownCount ?? 0) >= countWords(stream.text)) {
        failures = 0
        retryAt = 0
        retryMs = RETRY_MS
      }
      movedByOwner = false
      topUp()
    }, DWELL_MS)
  }

  /**
   * Dragging back far enough to hide the word the knob rested on means the reader wants another continuation, so the
   * text past the knob is discarded at once. Never below the first sentence or a locked one: a draft from an empty
   * prefix is a new letter, metered as one.
   */
  function discardIfBehindRest() {
    const count = shownCount ?? 0
    if (count >= restCount) return
    restCount = count
    if (isStored) return
    const from = Math.max(count, lockFloor(), firstSentenceWords())
    if (from >= countWords(stream.text)) return
    stream.truncate(from)
    isRegenerationHeld = true
    isComplete = false
    isFutureStale = false
    failures = 0
    retryAt = 0
    retryMs = RETRY_MS
    steered()
  }

  /** Words through the end of the letter's first sentence (all of them while it has none). */
  function firstSentenceWords() {
    const m = stream.text.match(/^[\s\S]*?[.!?]["')\]]*(?=\s|$)/)
    return countWords(m ? m[0] : stream.text)
  }

  /** The first steer that did something ends the ghost hint, for good. */
  function steered() {
    if (!hinting) return
    hinting = false
    handle.removeAttribute("data-hint")
    try { localStorage.setItem(STEERED_KEY, "1") } catch { /* fine */ }
  }

  /** Puts `full` on the page as the letter (a rewrite, a preview), the knob on its word or at the end. */
  function showFull(full: string, toEnd?: boolean, upTo?: number) {
    // Cover v7: a caller that streams a rewrite through several texts says once whether the knob was at the end
    // (a longer interim text would otherwise leave it mid-letter, hiding the rest).
    const atEnd = toEnd ?? (shownCount ?? 0) >= countWords(stream.text)
    // Owner 10:40 hover lag: a rewrite streams through here once per token. The restore used to render (writing
    // the text), then the knob's move read the layer's box and rendered again, so every token forced a layout
    // and drew the text, the chips and the marks twice. Now the text is drawn once, by the move, after its reads.
    const shown = element.textContent
    quiet = true
    try { stream.restore(full) } finally { quiet = false }
    isComplete = true
    isFutureStale = false
    // `upTo`: the knob goes after that many words (an ending previewed past it must be seen).
    const end = upTo !== undefined ? caretAfterWords(upTo) : atEnd ? caretAfterWords(countWords(stream.text)) : undefined
    moveTo(pointAt(end ?? caret, metricsOf()))
    // render() painted the marks if the text changed; new marks over the same text still need painting.
    if (element.textContent === shown) paintMarks()
    return stream.text
  }

  /** The chips sit in the tray: shown or hidden by state only (under the playhead they covered pins and took knob presses). */
  function placeChips() {
    const c = el.chips
    if (!c) return
    const total = countWords(stream.text)
    const generating = stream.activity().isGenerating
    if (chipEndings) chipEndings.hidden = !(opts.variants && total > 0 && !generating && !endingsOff)
    if (chipClear) chipClear.hidden = futureKnobs.count() === 0
    if (chipWrite) {
      chipWrite.hidden = !playing && !(isComplete && !generating && (shownCount ?? 0) < total)
      const label = playing ? "❚❚ Pause" : "▶ Write"
      if (chipWrite.textContent !== label) chipWrite.textContent = label
      chipWrite.setAttribute("aria-pressed", String(playing))
    }
    c.hidden = !!scrub || [chipEndings, chipClear, chipWrite].every((b) => !b || b.hidden)
  }

  function detachAll() {
    if (!futureKnobs.count()) return
    sounds.collapse(mainAt.x)
    futureKnobs.clear()
  }

  function detachAllOrExpand() {
    if (!attention.isExpanded() && !futureKnobs.count()) return void revealAttention()
    sounds.collapse(mainAt.x)
    attention.collapse()
    futureKnobs.clear()
    evidenceLeads = []
  }

  /** The continuation generated alongside the prefetched boxes was not led by them, so it is replaced as soon as they are all shown. */
  async function revealAttention() {
    await attention.expand()
    if (disposed) return
    // At the end of a finished letter no pass follows (regenerateFuture returns), and a pass is what reported: the
    // status line counts the revealed boxes now.
    report()
    regenerateFuture()
    stream.streaming().then(() => { if (!disposed) futureKnobs.preload() })
  }


  /**
   * The sentences a streaming pass has finished that no trace has seen yet, at most the last 2 (shown or still ahead
   * of the knob: the pass is what is being written). Read per token from where the last read stopped.
   */
  function traceNew(ended = false) {
    const full = stream.text
    // A pass rewrote from the knob: what it kept was traced (or was there) before; read on from where it starts.
    if (full.length < traceRead) traceRead = full.length
    const end = ended ? /^[\s\S]*[.!?]["')\]]*(?=\s|$)/ : /^[\s\S]*[.!?]["')\]]*(?=\s)/
    const done = full.slice(0, (full.slice(traceRead).match(end)?.[0].length ?? 0) + traceRead)
    if (done.length <= traceRead) return
    const { leads, controls } = steering()
    // From the start of the sentence the pass joined (it may have begun before the knob).
    const from = done.slice(0, traceRead).search(/(?:^|[.!?]["')\]]*\s+)[^.!?]*$/)
    const fresh = done.slice(from <= 0 ? 0 : from)
    traceRead = done.length
    if (!leads.length && !controls.length) return
    const sentences = fresh.match(/[^.!?]+[.!?]+["')\]]*/g) ?? []
    for (const raw of sentences.slice(-2)) {
      const text = keyOfSentence(raw)
      if (!text || traced.has(text)) continue
      traced.set(text, [])
      const at = story.combined.lastIndexOf(text)
      void traceSentence(at >= 0 ? { start: at, end: at + text.length } : undefined, text, leads)
    }
  }

  /** Scores one new sentence against the active leads (links: the lead phrases as sentences, one call) and vectors. */
  async function traceSentence(span: Span | undefined, text: string, leads: Lead[]) {
    traceCtrl ??= new AbortController()
    const leadScores = leads.map(() => 0)
    if (leads.length) {
      try {
        for await (const { index, strength } of parity.influence(leads.map((l) => `${[l.before, l.keyword, l.after].filter(Boolean).join(" ").replace(/[.!?]+$/, "")}.`), { kind: "next sentence", text }, traceCtrl.signal)) {
          if (index >= 0 && index < leadScores.length) leadScores[index] = strength
        }
      } catch { /* links busy: the vectors may still say */ }
    }
    // The vectors' p comes from the realisation tracker, batched a little after the sentence: waited for, briefly.
    let vectors = futureKnobs.confidencesFor(text)
    for (let t = 0; t < TRACE_P_TRIES && vectors.some((p) => p === undefined) && !disposed; t++) {
      await new Promise((done) => window.setTimeout(done, TRACE_P_WAIT_MS))
      vectors = futureKnobs.confidencesFor(text)
    }
    if (disposed) return
    const sources = sourcesOf(leadScores, vectors)
    traced.set(text, sources)
    opts.onTrace?.({ sentence: text, sources })
    // The rail's meter for the new line fills from its best lead score, for a moment.
    const best = Math.max(0, ...leadScores, ...sources.map((s) => s.score))
    if (span) { traceFocus = { kind: "box", focus: span, strengths: [{ span, strength: best }] }; refreshRail() }
    showSources(sources, "data-pulse")
    clearTimeout(traceTimer)
    traceTimer = window.setTimeout(() => { traceFocus = undefined; refreshRail(); showSources([], "data-pulse") }, TRACE_SHOW_MS)
  }

  /** The page point and element (if any) of a source: an attention box's phrase, an ad or CV chip, or a vector knob. */
  function whereIs(source: TraceSource): { at: Point; element?: Element } | undefined {
    const s = pageScroll()
    if (source.kind === "vector") {
      const element = futureKnobs.tunedElements()[source.index]
      if (!element) return
      const r = element.getBoundingClientRect()
      return { at: { x: r.left + r.width / 2 + s.x, y: r.top + r.height / 2 + s.y }, element }
    }
    const boxes = attention.leads().length
    if (source.index < boxes) {
      const phrase = attention.spans()[source.index]?.phrase
      const r = phrase && clientRectsOf(phrase)[0]
      return r ? { at: { x: r.left + r.width / 2 + s.x, y: r.bottom + s.y } } : undefined
    }
    const ad = source.index - boxes - evidenceLeads.length
    if (ad < 0) return
    const chip = (root.closest(".sp") ?? root.parentElement ?? root).querySelectorAll(".sp-adlead")[ad]
    if (!chip) return
    const r = chip.getBoundingClientRect()
    return { at: { x: r.left + r.width / 2 + s.x, y: r.bottom + s.y }, element: chip }
  }

  /** Lights the sources (an attribute on their elements, and lines to the knob), or clears them with none. */
  function showSources(sources: TraceSource[], attr: "data-pulse" | "data-traced") {
    for (const e of lit.elements) e.removeAttribute(lit.attr)
    const found = sources.flatMap((src) => { const w = whereIs(src); return w ? [w] : [] })
    lit = { attr, elements: found.flatMap((w) => (w.element ? [w.element] : [])) }
    for (const e of lit.elements) e.setAttribute(attr, "")
    const main = mainCircle()
    // A leader to a vector's label or an ad chip never crosses the text (leaders.ts); one to a box ends in it.
    const text = textBoxes(el.text)
    traceLinks.setAttribute("d", pathOf(found.map((w) => {
      const seg = linkBetween({ center: main.center, radius: main.radius }, { center: w.at, radius: 3 })
      const shown = w.element ? clearOfText(seg, text) : seg
      return shown && ([toLayer(shown[0]), toLayer(shown[1])] as Segment)
    })))
    traceLinks.toggleAttribute("data-on", found.length > 0)
    traceLinks.toggleAttribute("data-steady", attr === "data-traced")
  }

  /** The sentence of the shown text under a viewport point, trimmed, or "". */
  function sentenceUnder(x: number, y: number) {
    const doc = document as Document & { caretRangeFromPoint?: (x: number, y: number) => Range | null }
    const range = doc.caretRangeFromPoint?.(x, y)
    if (!range || !element.contains(range.startContainer)) return ""
    const at = textOffsetOf(element, range.startContainer, range.startOffset)
    const content = element.textContent ?? ""
    // The shown text breaks its lines with newlines: a sentence starts after an end mark and a space or break.
    let start = 0
    for (let i = at - 1; i > 0; i--) if (/\s/.test(content[i]) && /[.!?]["')\]]*$/.test(content.slice(Math.max(0, i - 3), i))) { start = i; break }
    const tail = content.slice(at).search(/[.!?]["')\]]*(?=\s|$)/)
    const end = tail < 0 ? content.length : at + tail + 1
    return keyOfSentence(content.slice(start, end))
  }

  /** A sentence's key for the trace: its words, single-spaced. */
  function keyOfSentence(text: string) {
    return text.replace(/\s+/g, " ").trim()
  }

  /** Redraws the rail beside the text once per frame, however many changes ask for it. */
  function refreshRail() {
    if (railFrame || disposed) return
    railFrame = requestAnimationFrame(() => {
      railFrame = 0
      if (disposed) return
      const leads = attention.leads()
      relevance.update(story, leads)
      const autoLeads = attention.autoLeads()
      autoRelevance.update(story, autoLeads)
      railWidth ||= railElement.offsetWidth || 144
      const at = toLayer({ x: metricsOf().left, y: metricsOf().top })
      railElement.style.translate = `${Math.round(at.x - railWidth - RAIL_GAP_PX)}px ${Math.round(at.y)}px`
      rail.show({
        lines: lineSpansOf(story.content),
        boxes: [
          ...attention.spans().map((spans, i) => ({ ...spans, ...relevance.relevanceOf(leads[i]) })),
          ...attention.autoSpans().map((spans, i) => ({ ...spans, ...autoRelevance.relevanceOf(autoLeads[i]) })),
        ],
        connection: vectorFocus ?? traceFocus ?? connections.current(),
      })
    })
  }

  /**
   * After a rest of LOOKAHEAD_REST_MS, once the continuation is streaming (it is what the reader waits for), and when
   * the second has a slot spare beside the next pass: a prefetch in a busy second made the fourth call in it (cost
   * tally, peak cap 3/s). A double click or a vector asks at once all the same.
   */
  function restartLookahead() {
    clearTimeout(lookaheadTimer)
    const fire = () => {
      if (disposed) return
      if (!take(1)) { lookaheadTimer = window.setTimeout(fire, callStarts[0] + 1000 - performance.now() + 1); return }
      attention.prefetch()
      futureKnobs.preload()
    }
    lookaheadTimer = window.setTimeout(() => stream.streaming().then(fire), LOOKAHEAD_REST_MS)
  }

  function render() {
    if (disposed || quiet) return
    if (stream.text.length !== grownTo) { grownTo = stream.text.length; grewAt = Date.now() }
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
    connections.update(story)
    shownText = text
    attention.update(text)
    // Cost (spaceship-parity §5 step 2): realisation is scored when nothing streams (a pass end, a knob move) or when a
    // streamed sentence is new, never per token; the tracker batches every tracked knob's new sentences into one call.
    if (!stream.activity().isGenerating || story.sentences.length !== followedSentences) {
      followedSentences = story.sentences.length
      futureKnobs.follow(story)
    }
    if (stream.activity().isGenerating) traceNew()
    // W1: requirements are scored once the text holds after a pass (one call per pass end, never mid-stream).
    if (!stream.activity().isGenerating) reqPins?.follow(story)
    // The future knobs hang off the main knob: laid out again only when it moved (not on every streamed token).
    if (mainAt.x !== laidAt.x || mainAt.y !== laidAt.y) {
      laidAt = { ...mainAt }
      futureKnobs.layout()
      drawAdLinks()
    }
    report()
    placeChips()
    opts.onText?.(stream.text, count)
  }

  /** The text after the knob was steered by the previous future knobs, so it is regenerated once they settle. */
  function invalidateFuture() {
    refreshRail()
    isFutureStale = true
    if (futureKnobs.count()) steered()
    placeChips()
    // Not at the end of a finished letter: there the steering waits for a drag back, and nothing is regenerated.
    const atEnd = isComplete && (shownCount ?? 0) >= countWords(stream.text)
    // The kept text is made only when asked: the caller asks once per new stop, not on every pointer move.
    if (stream.text && !atEnd) opts.onSteer?.(() => firstWords(stream.text, shownCount ?? 0), futureKnobs.controls(), take)
    restartDwell()
    report()
  }

  function report() {
    const activity = stream.activity()
    const total = countWords(stream.text)
    const buffer = Math.max(0, total - (shownCount ?? 0))
    handle.toggleAttribute("data-generating", activity.isGenerating)
    handle.style.setProperty("--buffer", `${isComplete && !activity.isGenerating ? 1 : Math.min(1, buffer / BUFFER_WORDS)}`)
    const l = opts.length?.()
    showStatus(el.status, { ...activity, words: shownCount ?? 0, buffer, ...(l ? { length: { total, ...l } } : {}), boxes: attention.leads().length + evidenceLeads.length, steering: futureKnobs.controls().length, pinned: futureKnobs.pinnedCount(), calls: opts.calls?.() })
    const gutter = futureKnobs.inGutter()
    if (gutter !== inGutter) { inGutter = gutter; opts.onGutter?.(gutter) }
  }

  function restartDwell() {
    clearTimeout(dwellTimer)
    dwellTimer = window.setTimeout(() => {
      if (isFutureStale) regenerateFuture()
      else topUp()
    }, DWELL_MS)
    restartLookahead()
  }

  /** Words up to the end of the last locked sentence: no rewrite starts before it (the bar #1). */
  function lockFloor() {
    const ends = (opts.locked?.() ?? []).map((sp) => sp.end)
    return ends.length ? countWords(stream.text.slice(0, Math.max(...ends))) : 0
  }

  function regenerateFuture() {
    // Nothing written yet: the first draft is the owner's to start. The knob at the end of a finished letter has
    // nothing past it to steer: the change waits until the knob is dragged back.
    // (Not stale either: the first pass reads the steering as it is then.)
    if (!stream.text && !stream.activity().isGenerating) { isFutureStale = false; return }
    if (isComplete && (shownCount ?? 0) >= countWords(stream.text)) return
    isFutureStale = false
    restCount = shownCount ?? 0
    const from = Math.max(shownCount ?? 0, lockFloor())
    if (from >= countWords(stream.text) && isComplete) return // everything past the knob is locked
    failures = 0 // a new ask from the owner gets its own try
    isComplete = false
    isStored = false
    ghostFrom(from)
    settle(stream.regenerate(from, "steering changed", steering()))
  }

  function reportAdLeads() {
    opts.onAdLeads?.(adLeads.map((l) => ({ phrase: l.keyword, source: l.source === "cv" ? "cv" as const : "ad" as const })))
  }

  /** A line from each ad chip to the knob (cached points: no read per frame). */
  function drawAdLinks() {
    const knob = { center: toLayer(mainAt), radius: KNOB_PX / 2 }
    adLeadLinks.setAttribute("d", adLeads.length ? pathOf(adChipAt.slice(0, adLeads.length).map((p) => linkBetween({ center: toLayer(p), radius: 0 }, knob))) : "")
  }

  function steering(): Steering {
    // At most MAX_LEADS (the contract's 5): the ad's phrases come last and are the first left out.
    return { leads: [...attention.leads(), ...evidenceLeads, ...adLeads].slice(0, MAX_LEADS), controls: futureKnobs.controls() }
  }

  function scheduleTopUp() {
    topUpTimer ??= window.setTimeout(() => {
      topUpTimer = undefined
      topUp()
    })
  }

  /** The letter has reached its length target (live wl-e2e: top-ups past it grew a letter to 794 words). */
  function isFull() {
    const l = opts.length?.()
    return !!l && countWords(stream.text) >= l.target
  }

  function topUp() {
    if (disposed || isComplete || isRegenerationHeld || stream.activity().isGenerating || performance.now() < retryAt) return
    if (isFull()) { isComplete = true; return report() }
    const words = countWords(stream.text)
    if (words - (shownCount ?? 0) >= BUFFER_WORDS) return
    isStored = false
    settle(stream.generate("buffer low", steering()), words)
  }

  /**
   * Cover v4 A4: the letter never ends inside a sentence. Takes out the words after its last full sentence (and any
   * blank lines after it), moves the knob back if it was past them, and says whether anything was taken out.
   */
  function rollBack(trim = true): boolean {
    const full = stream.text
    const body = full.replace(/\s+$/, "")
    const half = body && !/[.!?]["')\]]*$/.test(body)
    // A failed pass keeps a paragraph break after a full sentence: the next pass starts a new paragraph there.
    const kept = half ? lastSentence(body)[0].replace(trim ? /\s+$/ : /$^/, "") : trim ? body : full
    if (kept === full) return false
    const atEnd = (shownCount ?? 0) >= countWords(kept)
    stream.restore(kept)
    const end = atEnd ? caretAfterWords(countWords(kept)) : undefined
    if (end) moveTo(pointAt(end, metricsOf()))
    else render()
    paintMarks()
    return !!half
  }

  /** Ends a pass that has sent nothing for STALL_MS: it is aborted and handled as one that ended mid-sentence. */
  function watchStall(run: Promise<GenerationOutcome>) {
    grewAt = Date.now()
    const timer = window.setInterval(() => {
      if (disposed || !stream.activity().isGenerating) return window.clearInterval(timer)
      if (Date.now() - grewAt < STALL_MS) return
      window.clearInterval(timer)
      stream.truncate(countWords(stream.text)) // aborts the pass; its outcome is then "aborted"
      isComplete = true
      retryAt = Infinity
      if (rollBack()) opts.onStopped?.("stalled")
      report()
    }, 1000)
    run.finally(() => window.clearInterval(timer)).catch(() => {})
  }

  /** A generation that ends on its own completes the letter; one that added no words waits before trying again, longer each time. */
  function settle(run: Promise<GenerationOutcome>, wordsBefore = shownCount ?? 0) {
    watchStall(run)
    run.then(
      (outcome) => {
        if (outcome !== "done") return
        if (countWords(stream.text) > wordsBefore) {
          retryMs = RETRY_MS
          retryAt = 0
          failures = 0
          isComplete = true
          if (rollBack()) opts.onStopped?.("ended")
          traceNew(true)
          ghostPass()
          // W3: the pass is kept as a version, with what steered it.
          const { leads, controls } = steering()
          opts.onPass?.({ text: stream.text, leads: leads.map((l) => l.keyword), controls: steerWire({ leads: [], controls }).controls.map(controlLine) })
          return render()
        }
        // The tailor writes nothing past a full letter: it has ended, which is not a failure.
        if (isFull()) { isComplete = true; return report() }
        // A pass that ended with no words failed too (review cover-v3-B #5: it was retried for ever, a full pass each).
        failures += 1
        if (failures >= MAX_FAILURES) { retryAt = Infinity; opts.onGiveUp?.(new Error("The writer sent no words")); return report() }
        retryAt = performance.now() + retryMs
        window.setTimeout(scheduleTopUp, retryMs)
        retryMs = Math.min(retryMs * 2, MAX_RETRY_MS)
      },
      (error) => {
        console.error(error)
        // The next pass (or the owner) continues from a full sentence, never from a half one (cover v4 A1, A4).
        if (rollBack(false) && ((error as { final?: boolean } | null)?.final || failures + 1 >= MAX_FAILURES)) opts.onStopped?.("failed")
        // A source error marked final (a spent day cap) is not retried: only a new ask (a release, a steer) writes again.
        if ((error as { final?: boolean } | null)?.final) { retryAt = Infinity; return report() }
        failures += 1
        if (failures >= MAX_FAILURES) { retryAt = Infinity; opts.onGiveUp?.(error); return report() }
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
    // The letter's own lines and one to pull the knob into, so the sign-off follows the body. The text already holds
    // every word generated past the knob, so no more room is needed; the page grows a line as the stream does.
    // (final-5 R3: a 300 px floor and three spare lines left ~160 px of blank before "Kind regards" at every size.)
    // Owner 10:40: the chips (28 px, 6 px under the knob) hung past that spare line onto the rule below the letter.
    pageHeight = cssOf().padT * 2 + (lines + 1) * lineHeightOf() + CHIP_ROOM_PX
    root.style.height = `${Math.max(pageHeight, fanFloor)}px`
  }

  /**
   * Cover feel 2 A: a fan opens in the room under the knob's line. The page grows to hold it, so the sign-off and the
   * rows under the letter move down while it is open and come back on close; nothing above the knob moves. One
   * layout read per open, none per frame.
   */
  /**
   * Cover feel 3 D: a knob released within KEEP_IN_VIEW_PX of the bottom of its scroller is scrolled up, smoothly, so
   * it and the fan below it (FAN_ROOM_PX) are in view (the owner's fan was cut off by the screen at 26 s). Once per
   * release, never while pressed: the knob would slide out from under the hand.
   */
  function keepInView() {
    if (knobDown || disposed) return
    let scroller: HTMLElement | null = root.parentElement
    while (scroller && !(/(auto|scroll)/.test(getComputedStyle(scroller).overflowY) && scroller.scrollHeight > scroller.clientHeight)) scroller = scroller.parentElement
    const r = handle.getBoundingClientRect()
    const bottom = scroller ? Math.min(innerHeight, scroller.getBoundingClientRect().bottom) : innerHeight
    const room = bottom - (r.top + r.height / 2)
    // The fan's room under the knob, kept while the knob stays there (the letter's end may be the page's end).
    const floor = mainAt.y - (root.getBoundingClientRect().top + pageScroll().y) + FAN_ROOM_PX + 40
    if (floor !== viewFloor) {
      viewFloor = floor
      // A min-height, apart from the letter's own height (sizePage), so it holds before the page is first sized.
      root.style.minHeight = `${Math.round(viewFloor)}px`
    }
    if (room >= KEEP_IN_VIEW_PX) return
    const by = KEEP_IN_VIEW_PX + 20 - room
    if (scroller) scroller.scrollBy({ top: by, behavior: "smooth" })
    else scrollBy({ top: by, behavior: "smooth" })
  }

  function makeFanRoom(open: boolean) {
    fanFloor = open ? mainAt.y - (root.getBoundingClientRect().top + pageScroll().y) + FAN_ROOM_PX : 0
    root.toggleAttribute("data-fan", open)
    // Cover feel 3 D: the crosshair shows only while a fan is open, and only below the knob's line (the fan's room),
    // so it never runs through the letter (the owner's recording: a red rule through every line).
    el.cursor.toggleAttribute("data-fan", open)
    if (open) el.cursor.style.setProperty("--fan-top", `${Math.round(mainAt.y - pageScroll().y + lineHeightOf() / 2)}px`)
    if (pageHeight) root.style.height = `${Math.max(pageHeight, fanFloor)}px`
  }

  /** What the pointer frames as the hand nears it: the main knob (labelled with its word count) and each future knob. */
  function pointerTargets(): PointerTarget[] {
    return [
      // The word count sits in the page's right gutter, level with the knob: above it, it covered the line being read
      // (final-6 F5). box() is cached, so this reads no layout.
      { rects: [mainRect()], pad: 5, wake: handle, label: () => `<b>${shownCount ?? 0}</b> words`,
        labelAt: () => { const r = mainRect(); return { x: box(element).right + 12, y: r.top + r.height / 2 - 9 } } },
      ...futureKnobs.rects().map((r) => ({ rects: [r], pad: 5 })),
      ...attention.spans().map(({ phrase }, i) => ({
        rects: clientRectsOf(phrase),
        pad: 3,
        label: () => {
          const lead = attention.leads()[i]
          if (!lead) return "box"
          const { relevance: value, isMeasuring } = relevance.relevanceOf(lead)
          return isMeasuring ? "box <b>··</b>" : value === undefined ? "box" : `box <b>${value >= 1 ? "1.0" : value.toFixed(2).replace(/^0/, "")}</b>`
        },
      })),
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
    const point = { x: x + pageScroll().x, y: y + pageScroll().y }
    if (attention.isDragging()) return "box"
    if (target.closest(".knob, button, a, select, input, [data-sp-tray]")) return "other"
    if (!target.closest(".sp-page")) return "other"
    if (isAhead(caretAt(point, metricsOf()), caret)) return "ahead"
    if (!target.closest(".sp-text")) return "other"
    return attention.isOverBox(point) ? "box" : "text"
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
    const textTop = top + cssOf().padT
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
    const target = caretAt({ x: x + pageScroll().x, y: y + pageScroll().y }, metricsOf())
    const lines = layoutLines(prepareWords(), { line: target.line, x: Math.min(target.x, width) }, width)
    return {
      gap: countWords(lines.join(" ")) - (shownCount ?? 0),
      tip: tipRect(),
      knob: { x: mainAt.x - pageScroll().x, y: mainAt.y - pageScroll().y },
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
    const x = left + cssOf().padL + widthOf(line.slice(0, line.length - word.length))
    return new DOMRect(x, top + cssOf().padT + index * lineHeight, widthOf(word), lineHeight)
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
    // An empty highlight set again on every streamed token still restyles the page: written only when it matters.
    if (ranges.length || hadMarks.unsupported) CSS.highlights.set("cover-unsupported", new Highlight(...ranges))
    hadMarks.unsupported = ranges.length > 0
    // Locked sentences (the bar #1) wear the page's focus tint (index.css ::highlight(cover-focus)).
    const locks = (opts.locked?.() ?? []).flatMap(({ start, end }) => {
      const a = map(start), b = map(end)
      if (a === undefined || b === undefined || b <= a) return []
      const range = document.createRange()
      range.setStart(...domPointAt(element, a))
      range.setEnd(...domPointAt(element, b))
      return [range]
    })
    if (locks.length || hadMarks.focus) CSS.highlights.set("cover-focus", new Highlight(...locks))
    hadMarks.focus = locks.length > 0
    paintGhost()
    scheduleBoxes()
  }

  /** Cover feel 2 B: a steered pass is about to write again from `words`: the text it replaces is kept to diff. */
  function ghostFrom(words: number) {
    const { leads, controls } = steering()
    const at = firstWords(stream.text, words).length
    // Cover feel 3 E: a pass that replaces one still being written, or one whose changes past the knob are not yet
    // shown (the live path sends a steer as several passes), is diffed against the text before the first of them,
    // not against that pass's own words: a later pass writing the same words found nothing to underline.
    const pending = ghostBase ?? (ghost.some((g) => g.end > at && g.seenAt === undefined) ? lastGhostBase : undefined)
    const before = pending && pending.words <= words ? firstWords(stream.text, pending.words) + pending.tail : stream.text
    // Runs before the knob keep fading; those past it are written again.
    ghost = ghost.filter((g) => g.end <= at)
    ghostBase = leads.length || controls.length ? { words, tail: before.slice(firstWords(before, words).length) } : undefined
    paintGhost()
  }

  /** The steered pass ended: the words it changed against the text it replaced are underlined as they are shown. */
  function ghostPass() {
    const base = ghostBase
    ghostBase = undefined
    if (!base) return
    lastGhostBase = base
    const at = firstWords(stream.text, base.words).length
    ghost = changedSpans(base.tail, stream.text.slice(at), at).map((span) => ({ ...span }))
    paintGhost()
  }

  /**
   * The word-diff ghost (as the scrubber's), on the letter: each changed run fades over GHOST_STEPS seconds from when
   * it is first shown, one highlight per step (CSS highlights take no transition), so no React render and no frame
   * loop: at most one timer a second while any are left.
   */
  function paintGhost() {
    clearTimeout(ghostTimer)
    if (typeof CSS === "undefined" || !("highlights" in CSS)) return
    if (!ghost.length && !hadGhost) return
    const content = element.textContent ?? ""
    const map = offsetMap(stream.text, content)
    const now = performance.now()
    const levels: Range[][] = Array.from({ length: GHOST_STEPS }, () => [])
    ghost = ghost.filter((g) => {
      const a = map(g.start)
      if (a === undefined) return true
      g.seenAt ??= now
      const step = GHOST_STEPS - Math.floor((now - g.seenAt) / 1000)
      if (step <= 0) return false
      const b = map(g.end) ?? content.length
      if (b > a) {
        const range = document.createRange()
        range.setStart(...domPointAt(element, a))
        range.setEnd(...domPointAt(element, b))
        levels[step - 1].push(range)
      }
      return true
    })
    levels.forEach((ranges, i) => CSS.highlights.set(`steer-ghost-${i + 1}`, new Highlight(...ranges)))
    hadGhost = levels.some((l) => l.length)
    root.dataset.ghost = String(levels.flat().length)
    if (ghost.some((g) => g.seenAt !== undefined)) ghostTimer = window.setTimeout(paintGhost, 1000)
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
    const rects: { kind: string; r: DOMRect; size?: number }[] = []
    const emph = opts.emphasised?.() ?? []
    // Cover v6: with word boxes (emphasised) the layer draws only them; the claim boxes were replaced by an underline.
    const claims = opts.emphasised ? [] : [["backed", opts.backed?.() ?? []], ["unbacked", opts.unsupported?.() ?? []]] as const
    for (const [kind, spans] of [...claims, ["emph", emph]] as const) {
      for (const sp of spans as (Span & { size?: number })[]) {
        const { start, end } = sp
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
        for (const r of lines.values()) rects.push({ kind, r, size: sp.size })
      }
    }
    while (layer.children.length < rects.length) layer.append(document.createElement("i"))
    ;[...layer.children].forEach((node, i) => {
      const box = node as HTMLElement
      const it = rects[i]
      if (!it) { box.hidden = true; return }
      box.hidden = false
      box.dataset.kind = it.kind
      if (it.size) box.dataset.size = String(it.size); else delete box.dataset.size
      box.style.transform = `translate(${it.r.left - origin.left - 3}px, ${it.r.top - origin.top - 1}px)`
      box.style.width = `${it.r.width + 6}px`
      box.style.height = `${it.r.height + 2}px`
    })
  }

  /**
   * The variant scrubber (Wavelength's; the 2027 research's "scrub alternative futures"). Up to four endings for the
   * sentence at the knob arrive in one call; moving sideways (or arrow keys) picks one, with its words diffed against
   * the current ending and its claim check shown; release (Enter) takes it in place, Escape or slot 0 keeps the text.
   */
  /** The sentence the scrubber would offer endings for at the knob: the text before it, its lead space, the ending. */
  function endingAtKnob() {
    const full = stream.text
    let before = firstWords(full, shownCount ?? 0)
    let after = full.slice(before.length)
    // The knob at the letter's end (where autoplay leaves it, and where the pulse invites a press): scrub the last
    // sentence. It used to return here with nothing on screen, so hold and V silently did nothing (final-5 R1).
    if (!after.trim()) [before, after] = lastSentence(full)
    const lead = after.match(/^\s*/)![0]
    const end = after.slice(lead.length).match(/^[\s\S]*?[.!?]["')\]]*(?=\s|$)/)
    const ending = end ? end[0] : after.slice(lead.length)
    if (!ending.trim()) return null
    // A locked sentence keeps its words (the bar #1).
    const at = before.length + lead.length
    if ((opts.locked?.() ?? []).some((sp) => at < sp.end && at + ending.length > sp.start)) return null
    return { before, lead, ending, after }
  }

  function openScrub(x: number, keyboard = false) {
    if (scrub || !opts.variants || !el.scrub || stream.activity().isGenerating) return
    const at = endingAtKnob()
    if (!at) return
    const { before, lead, ending, after } = at
    const ctrl = new AbortController()
    scrub = { before: before + lead, ending, rest: after.slice(lead.length + ending.length), x0: x, list: null, index: 0, ctrl, keyboard, original: stream.text, caret }
    handle.toggleAttribute("data-scrubbing", true)
    drawScrub("asking for endings…")
    // Cost (spaceship-parity §5): endings are asked for only here, on the chip or V, never on a rest.
    opts.variants(scrub.before, ending, ctrl.signal).then(({ variants, reason }) => {
      if (!scrub || scrub.ctrl !== ctrl) return
      scrub.list = variants
      if (!variants.length) {
        sounds.menuFailed(mainAt.x)
        // Cover v4 E3: a spent share hides the chip (and V) for the day rather than saying so in the scrubber.
        if (reason === "cap") { endingsOff = true; closeScrub(false); opts.onFastSpent?.(); return placeChips() }
        drawScrub(reason === "rate_limited" ? "No endings this minute. Try again shortly." : "No endings this time.")
      } else {
        sounds.menuReady(mainAt.x)
        drawScrub()
      }
    }, () => scrub?.ctrl === ctrl && drawScrub("no endings this time"))
  }

  function pickAt(x: number) {
    if (!scrub?.list?.length) return
    setSlot(Math.round((x - scrub.x0) / SLOT_PX))
  }

  function setSlot(i: number) {
    if (!scrub?.list?.length) return
    const index = Math.max(0, Math.min(scrub.list.length, i))
    if (index === scrub.index) return
    scrub.index = index
    sounds.candidate(index, mainAt.x)
    sounds.variantFlip(index, mainAt.x) // cover v4 Sound: the flip itself, beside the slot's pitch
    // Shown in place in the letter, read to its end (0: the letter as it was, the knob where it was).
    if (index > 0) { const t = withEnding(scrub, scrub.list[index - 1]); showFull(t, false, countWords(t.slice(0, t.length - scrub.rest.length))) }
    else { showFull(scrub.original); moveTo(pointAt(scrub.caret, metricsOf())) }
    drawScrub()
  }

  function closeScrub(take: boolean) {
    const s = scrub
    if (!s) return
    scrub = null
    s.ctrl.abort()
    handle.removeAttribute("data-scrubbing")
    if (el.scrub) el.scrub.hidden = true
    placeChips()
    const chosen = take && s.list && s.index > 0 ? s.list[s.index - 1] : undefined
    if (!chosen) {
      // A previewed ending goes back to the letter as it was, the knob where it was.
      if (s.index > 0) { showFull(s.original); moveTo(pointAt(s.caret, metricsOf())) }
      return
    }
    sounds.accept(mainAt.x)
    // Taken in place: the words before the knob and the sentences after this one stay as they are.
    stream.restore(withEnding(s, chosen))
    if (s.index > 0) moveTo(pointAt(s.caret, metricsOf()))
    steered()
    sounds.take(mainAt.x)
    opts.onVariant?.(s.before.length, chosen)
    paintMarks()
  }

  /** The letter with `v` in place of the sentence's ending. */
  function withEnding(s: { before: string; rest: string }, v: Variant) {
    const glue = /^\s/.test(v.text) || !s.before || /\s$/.test(s.before) ? "" : " "
    return s.before + glue + v.text + s.rest
  }

  /**
   * The panel (owner 10:40): the endings as a list of their own words, top to bottom. Pointing at one shows it in the
   * letter; a click (or Enter) takes it; Esc or a click away keeps the letter. Built from text nodes only (model text
   * is never HTML).
   */
  function drawScrub(message?: string) {
    const panel = el.scrub
    if (!panel || !scrub) return
    panel.hidden = false
    // Opened from the chip or V: it takes clicks (and keeps them from the page's drag).
    panel.toggleAttribute("data-clickable", scrub.keyboard)
    if (el.chips) el.chips.hidden = true
    panel.replaceChildren()
    const at = toLayer({ x: mainAt.x, y: mainAt.y + 14 })
    panel.style.transform = `translate(${Math.round(at.x - 16)}px, ${Math.round(at.y)}px)`
    const add = (tag: string, cls: string, text = "") => { const n = document.createElement(tag); n.className = cls; n.textContent = text; return n }
    if (message || !scrub.list) {
      panel.append(add("p", "sp-scrub-msg", message ?? ""))
      return
    }
    const list = add("ol", "sp-scrub-list")
    list.setAttribute("aria-label", "Other endings for this sentence")
    scrub.list.forEach((v, k) => {
      const i = k + 1
      const li = add("li", "")
      const pick = add("button", "sp-scrub-item", v.text.trim())
      pick.setAttribute("type", "button")
      if (i === scrub!.index) pick.setAttribute("aria-current", "true")
      if (!v.supported) {
        pick.dataset.unbacked = ""
        pick.append(add("span", "sp-scrub-note", `not in your CV or the ad: ${(v.unsupported ?? []).join(", ") || "a claim"}`))
      }
      pick.addEventListener("pointerenter", () => setSlot(i))
      pick.addEventListener("focus", () => setSlot(i))
      pick.addEventListener("click", () => { setSlot(i); closeScrub(true) })
      li.append(pick)
      list.append(li)
    })
    // Pointing away from the list shows the letter as it was again.
    list.addEventListener("pointerleave", () => setSlot(0))
    panel.append(list)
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
    return { left: left + pageScroll().x + cssOf().padL, top: top + pageScroll().y + cssOf().padT, lineHeight: lineHeightOf() }
  }
}

/** Each line's span of the text, where lines are joined by single spaces. */
function lineSpansOf(content: string): Span[] {
  let start = 0
  return content.split("\n").map((line) => {
    const span = { start, end: start + line.length }
    start = span.end + 1
    return span
  })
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

/** `text` split before its last sentence: [everything before it, the sentence and what trails it]. */
export function lastSentence(text: string): [string, string] {
  const body = text.replace(/\s+$/, "")
  let start = 0
  for (const m of body.matchAll(/[.!?]["')\]]*\s+/g)) if (m.index! + m[0].length < body.length) start = m.index! + m[0].length
  return [text.slice(0, start), text.slice(start)]
}
