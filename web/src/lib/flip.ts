import { useLayoutEffect, useRef, type RefObject } from "react";
import { useReducedMotionPref } from "./theme";

/**
 * FLIP motion for a list: after each render, rows whose position changed slide from where they were to where
 * they are now (First, Last, Invert, Play). Rows are the container's descendants with `data-flip="<id>"`.
 * Reduced motion: rows jump. No layout is read between renders unless the order key changed.
 */
export function useFlip(container: RefObject<HTMLElement | null>, order: string, ms = 260) {
  const reduce = useReducedMotionPref();
  const before = useRef(new Map<string, number>());
  const last = useRef(order);
  useLayoutEffect(() => {
    const root = container.current;
    if (!root) return;
    const rows = [...root.querySelectorAll<HTMLElement>("[data-flip]")];
    const now = new Map(rows.map((el) => [el.dataset.flip!, el.getBoundingClientRect().top]));
    if (!reduce && last.current !== order) {
      for (const el of rows) {
        const was = before.current.get(el.dataset.flip!);
        const to = now.get(el.dataset.flip!)!;
        if (was === undefined || Math.abs(was - to) < 1) continue;
        el.animate([{ transform: `translateY(${was - to}px)` }, { transform: "none" }], { duration: ms, easing: "cubic-bezier(.2,.8,.2,1)" });
      }
    }
    last.current = order;
    before.current = now;
  }, [order, reduce, ms, container]);
}
