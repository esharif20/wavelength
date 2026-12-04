import { useEffect } from "react";

const HELD = ["label", "meta", "data", "tab", "body", "lede", "panel", "item", "object", "figure"]
  .flatMap((n) => [`--fs-${n}`, `--lh-${n}`]).concat("--pad", "--gutter", "--margin");

/**
 * Type, gaps and side columns follow the window width (index.css), and each change re-lays every line of text: about 90 ms at 6x
 * on the heavy sample, a dropped frame each time a size crosses a px mid-drag. While the window is being resized
 * they are held at the px of the drag's first frame, and let go once it has been still for 150 ms, so the drag
 * re-lays only the middle pane and the rest catches up once.
 * The values are read in the resize event, after the browser has already styled the new width: holding the px from
 * before the drag would put them back and restyle the whole page a second time.
 */
export function useSettleOnResize() {
  useEffect(() => {
    const root = document.documentElement;
    let timer = 0, held = false, side = false;
    // Jobs folds Why into a drawer below a 1400 px window (index.css), which changes its column count: a drag that
    // crosses it lets go and holds the new tracks. innerWidth, not a measured box, so the check forces no layout.
    const narrow = () => innerWidth < 1400;
    let benches: [HTMLElement, string][] = [];
    const release = () => {
      held = false;
      for (const p of HELD) root.style.removeProperty(p);
      for (const [el, was] of benches) el.style.gridTemplateColumns = was;
      benches = [];
    };
    const resize = () => {
      if (held && narrow() !== side) { for (const [el, was] of benches) el.style.gridTemplateColumns = was; benches = []; held = false; }
      if (!held) {
        side = narrow();
        held = true;
        const cs = getComputedStyle(root);
        for (const p of HELD) { const v = cs.getPropertyValue(p).trim(); if (v.endsWith("px")) root.style.setProperty(p, v); }
        // The side columns too, as the bench's own grid tracks (the second is always the stage, which takes the
        // change). Not as custom properties: changing one of those restyles every element below it.
        for (const el of document.querySelectorAll<HTMLElement>(".bench")) {
          const tracks = getComputedStyle(el).gridTemplateColumns.split(" ");
          if (tracks.length < 2 || !tracks.every((t) => t.endsWith("px"))) continue;
          tracks[1] = "minmax(0, 1fr)";
          benches.push([el, el.style.gridTemplateColumns]);
          el.style.gridTemplateColumns = tracks.join(" ");
        }
      }
      clearTimeout(timer);
      timer = window.setTimeout(release, 150);
    };
    addEventListener("resize", resize, { passive: true });
    return () => { removeEventListener("resize", resize); clearTimeout(timer); if (held) release(); };
  }, []);
}
