// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/hold.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Changes: `notSecondPressWithin`, so a single hold (the cover's spokes fan) and
// upstream's double press-hold (future knobs) can share one knob.
import { circleOf, distance } from "./links"

const STILL_TOLERANCE_PX = 4
/** Keeps a slow click from flashing the start of the sweep. */
const SWEEP_DELAY_MS = 100
/** A second press counts as part of a double press only this close to the first. */
const DOUBLE_PRESS_PX = 8

type HoldOptions = {
  /** The sweep starts filling. */
  onSweep?: () => void
  /** A started sweep ends: `completed` before `onHold` is called, or cancelled. */
  onSweepEnd?: (completed: boolean) => void
  /** If set, only the second press of a double press can hold: one starting within this many ms of the previous press, near the same spot. */
  secondPressWithin?: number
  /** If set, the second press of a double press (within this many ms, near the same spot) never holds. */
  notSecondPressWithin?: number
}

/**
 * Calls `onHold` with the latest pointer event once a press on `element` stays still for `SWEEP_DELAY_MS` plus `ms`, sweeping `--fill` on `element` from 0 to 1 over the `ms`, with `data-holding` set while it sweeps.
 * Moving more than `STILL_TOLERANCE_PX` before the sweep, or leaving the element's circle during it, or releasing cancels the hold; a cancelled press can't hold again.
 * Holding never blocks other handling of the press, such as a drag: moving away simply cancels it.
 */
export function onPressAndHold(
  element: HTMLElement,
  ms: number,
  onHold: (press: PointerEvent) => void,
  { onSweep, onSweepEnd, secondPressWithin, notSecondPressWithin }: HoldOptions = {},
) {
  let press: { start: PointerEvent; latest: PointerEvent; controller: AbortController; isSweeping: boolean } | undefined
  let lastPress: { at: number; x: number; y: number } | undefined

  element.addEventListener("pointerdown", (event) => {
    release()
    const previous = lastPress
    lastPress = { at: event.timeStamp, x: event.pageX, y: event.pageY }
    const within = secondPressWithin ?? notSecondPressWithin ?? 0
    const isSecondPress = previous !== undefined && event.timeStamp - previous.at <= within && distance(previous, lastPress) <= DOUBLE_PRESS_PX
    if (secondPressWithin !== undefined && !isSecondPress) return
    if (notSecondPressWithin !== undefined && isSecondPress) return
    press = { start: event, latest: event, controller: new AbortController(), isSweeping: false }
    sweep(press)
  })
  element.addEventListener("pointermove", (event) => {
    if (!press) return
    press.latest = event
    const { start, isSweeping } = press
    const { center, radius } = isSweeping ? circleOf(element) : { center: { x: start.pageX, y: start.pageY }, radius: STILL_TOLERANCE_PX }
    if (distance({ x: event.pageX, y: event.pageY }, center) > radius) release()
  })
  for (const type of ["pointerup", "pointercancel", "lostpointercapture"]) element.addEventListener(type, release)

  async function sweep(held: NonNullable<typeof press>) {
    const { signal } = held.controller
    for await (const fill of fillProgress(ms, signal, SWEEP_DELAY_MS)) {
      if (fill > 0 && !held.isSweeping) {
        held.isSweeping = true
        onSweep?.()
      }
      element.toggleAttribute("data-holding", fill > 0)
      element.style.setProperty("--fill", `${fill}`)
    }
    element.removeAttribute("data-holding")
    element.style.removeProperty("--fill")
    if (held.isSweeping) onSweepEnd?.(!signal.aborted)
    if (!signal.aborted) onHold(held.latest)
  }

  function release() {
    press?.controller.abort()
    press = undefined
  }
}

/** Yields progress once per animation frame, staying at 0 for `delayMs` then reaching 1 over `ms`; stops early once `signal` aborts. */
async function* fillProgress(ms: number, signal: AbortSignal, delayMs = 0) {
  const start = performance.now() + delayMs
  let fill = 0
  while (fill < 1) {
    // Upstream reads the frame's timestamp; performance.now() is the same clock in a browser, and jsdom's frame clock
    // has another origin, so a test's sweep never filled.
    await new Promise<number>((resolve) => requestAnimationFrame(resolve))
    const now = performance.now()
    if (signal.aborted) return
    fill = Math.min(1, Math.max(0, (now - start) / ms))
    yield fill
  }
}
