import { useEffect, type RefObject } from "react";

/**
 * Marks a scroller with data-more="1" while content sits below its fold, so CSS can fade the bottom edge
 * (impeccable #7: "Not covered by your CV" and the cover hand-off were clipped with no cue). Watches scroll,
 * resize and content changes; `key` re-checks when the panel's content swaps (a new tab or job).
 *
 * Sizes are read only where layout is already done: on scroll and in ResizeObserver callbacks (the scroller and each
 * direct child, so any growth inside a child is seen). A subtree MutationObserver used to read scrollHeight on every
 * DOM change, which forced a layout on frames of a dial drag while the list re-ranked (lag trace, 2026-12-03); now a
 * childList-only observer just re-observes the children.
 */
export function useScrollCue(ref: RefObject<HTMLElement | null>, key?: unknown) {
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => {
      const more = el.scrollHeight - el.clientHeight - el.scrollTop > 8 ? "1" : "0";
      if (el.dataset.more !== more) el.dataset.more = more;
    };
    el.addEventListener("scroll", check, { passive: true });
    // Without an observer, check now; with one, its first callback (after layout) checks. Checking here read
    // scrollHeight before layout and forced it: 19 ms of the frame the cover writer opened in, at 6x.
    if (typeof ResizeObserver === "undefined") { check(); return () => el.removeEventListener("scroll", check); }
    const ro = new ResizeObserver(check);
    const watch = () => { ro.disconnect(); ro.observe(el); for (const c of Array.from(el.children)) ro.observe(c); };
    watch();
    // A ResizeObserver reports each newly observed element once, after layout, so a new or removed child re-checks.
    const mo = typeof MutationObserver !== "undefined" ? new MutationObserver(watch) : null;
    mo?.observe(el, { childList: true });
    return () => { el.removeEventListener("scroll", check); ro.disconnect(); mo?.disconnect(); };
  }, [ref, key]);
}
