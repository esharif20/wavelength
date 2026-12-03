// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/drag.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Unchanged but for import paths.
import type { Point } from "./point"

type DragHandlers = {
  /** Return false to ignore this press. */
  onStart?: (point: Point) => boolean
  onDrag: (point: Point) => void
  onDrop?: () => void
}

export function makeDraggable(element: HTMLElement, { onStart, onDrag, onDrop }: DragHandlers) {
  element.addEventListener("pointerdown", ({ pointerId, pageX, pageY }) => {
    if (onStart?.({ x: pageX, y: pageY }) === false) return
    element.setPointerCapture(pointerId)
  })
  element.addEventListener("pointermove", ({ pointerId, pageX, pageY }) => {
    if (element.hasPointerCapture(pointerId)) onDrag({ x: pageX, y: pageY })
  })
  if (onDrop) element.addEventListener("lostpointercapture", onDrop)
}
