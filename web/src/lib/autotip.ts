import { useEffect } from "react";

/** True when the element's own text is cut by an ellipsis or a line clamp. */
export function isTruncated(el: HTMLElement): boolean {
  const cs = getComputedStyle(el);
  if (cs.textOverflow === "ellipsis" && el.scrollWidth > el.clientWidth + 1) return true;
  const clamp = cs.webkitLineClamp;
  return !!clamp && clamp !== "none" && el.scrollHeight > el.clientHeight + 1;
}

/**
 * Any text cut short anywhere in the app reads whole on hover: when the pointer enters an element (or one of the two
 * above it) that is truncated and has no title of its own, its text becomes the title. One delegated listener, and the
 * measuring happens only on entering an element, never on a frame. A title it set is taken off again once the text fits.
 */
export function useAutoTitles() {
  useEffect(() => {
    const over = (e: PointerEvent) => {
      let el = e.target instanceof HTMLElement ? e.target : null;
      for (let i = 0; el && i < 3; i++, el = el.parentElement) {
        const mine = el.dataset.autotip === "1";
        if (el.title && !mine) return;
        const cut = isTruncated(el);
        if (cut) {
          const text = (el.innerText || el.textContent || "").replace(/\s+/g, " ").trim();
          if (text) { el.title = text; el.dataset.autotip = "1"; }
          return;
        }
        if (mine) { el.removeAttribute("title"); delete el.dataset.autotip; }
      }
    };
    document.addEventListener("pointerover", over, { passive: true });
    return () => document.removeEventListener("pointerover", over);
  }, []);
}
