import { useLayoutEffect, useRef, type RefObject } from "react";
import { useReducedMotionPref } from "./theme";

/**
 * FLIP motion for a list: after each render, rows whose position changed slide from where they were to where
 * they are now (First, Last, Invert, Play). Rows are the container's descendants with `data-flip="<id>"`.
 * Transform and opacity only, so a re-rank during a drag stays on the compositor (lag trace, .tsf/review/lag.md).
 *
 * Positions are offsetTop (layout, unaffected by the list's scroll or by a running slide). A row still sliding
 * when the order changes again starts its new slide from where it is drawn (its slot plus the running
 * translate), so a continuous drag reads as one motion, not a row snapping back. Rows that join fade in.
 * Reduced motion: rows jump. Layout is read only when the order key changed.
 */
export function useFlip(container: RefObject<HTMLElement | null>, order: string, ms = 260, still = false) {
  const reduce = useReducedMotionPref();
  const before = useRef<Map<string, number> | null>(null);
  const last = useRef(order);
  useLayoutEffect(() => {
    const root = container.current;
    if (!root) return;
    if (before.current && last.current === order) return;
    // still: rows jump, and no layout is read. A list replaced while the owner types has nothing to slide from, and
    // reading every row's slot and transform was most of the frame the new list landed in (6x trace, 2026-12-03).
    if (still) { before.current = null; last.current = order; return; }
    const rows = [...root.querySelectorAll<HTMLElement>("[data-flip]")];
    // Reads first (slot, then the running slide's offset), then writes, so the browser lays out once.
    const slot = rows.map((el) => el.offsetTop);
    const drawn = rows.map((el) => translateY(getComputedStyle(el).transform));
    const prev = before.current;
    // No Web Animations (old browsers, jsdom): rows jump, as under reduced motion.
    if (prev && !reduce && typeof root.animate === "function") {
      rows.forEach((el, i) => {
        const id = el.dataset.flip!;
        for (const a of el.getAnimations?.() ?? []) a.cancel();
        const was = prev.get(id);
        if (was === undefined) {
          el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: Math.round(ms * 0.8), easing: "ease-out" });
          return;
        }
        const from = was + drawn[i] - slot[i];
        if (Math.abs(from) < 1) return;
        el.animate([{ transform: `translateY(${from}px)` }, { transform: "none" }], { duration: ms, easing: "cubic-bezier(.2,.8,.2,1)" });
      });
    }
    last.current = order;
    before.current = new Map(rows.map((el, i) => [el.dataset.flip!, slot[i]]));
  }, [order, reduce, ms, container, still]);
}

/** The y of a computed transform ("none", matrix(...) or matrix3d(...)). */
function translateY(t: string): number {
  const m = /^matrix(3d)?\((.+)\)$/.exec(t);
  if (!m) return 0;
  const v = m[2].split(",").map(Number);
  return (m[1] ? v[13] : v[5]) || 0;
}
