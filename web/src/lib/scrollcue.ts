import { useEffect, type RefObject } from "react";

/**
 * Marks a scroller with data-more="1" while content sits below its fold, so CSS can fade the bottom edge
 * (impeccable #7: "Not covered by your CV" and the cover hand-off were clipped with no cue). Watches scroll,
 * resize and content changes; `key` re-checks when the panel's content swaps (a new tab or job).
 */
export function useScrollCue(ref: RefObject<HTMLElement | null>, key?: unknown) {
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => { el.dataset.more = el.scrollHeight - el.clientHeight - el.scrollTop > 8 ? "1" : "0"; };
    check();
    el.addEventListener("scroll", check, { passive: true });
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(check) : null;
    ro?.observe(el);
    if (el.firstElementChild) ro?.observe(el.firstElementChild);
    const mo = typeof MutationObserver !== "undefined" ? new MutationObserver(check) : null;
    mo?.observe(el, { childList: true, subtree: true });
    return () => { el.removeEventListener("scroll", check); ro?.disconnect(); mo?.disconnect(); };
  }, [ref, key]);
}
