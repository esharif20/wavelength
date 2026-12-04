import { useEffect } from "react";
import { clampDock, clampSide, loadSizes, MIN, saveSizes, STEP, type PaneSizes } from "../../lib/panes";

type Kind = "list" | "details" | "dock";
const LABEL: Record<Kind, string> = { list: "Resize list", details: "Resize details", dock: "Resize dock" };
const WIDE = 900; // below this the bench is one stacked column and has no splitters

/**
 * Splitters between the bench columns and between the bench and its dock. The views stay as they are: the splitters are
 * absolutely placed children of whatever `.bench` the view rendered. A drag writes the bench's own grid tracks (no
 * custom property, so nothing below the bench restyles); letting go commits the size as --list-w, --details-w or
 * --dock-h on the bench and drops the inline tracks, so the stylesheet's own layout rules keep deciding the rest.
 */
export function Panes({ view }: { view: string }) {
  useEffect(() => {
    const main = document.getElementById("main");
    if (!main) return;
    let bench: HTMLElement | null = null;
    let teardown = () => {};
    const attach = () => {
      const next = main.querySelector<HTMLElement>(".bench");
      if (next === bench) return;
      teardown();
      bench = next;
      teardown = next ? mount(next, view) : () => {};
    };
    attach();
    let raf = 0;
    const mo = new MutationObserver(() => { cancelAnimationFrame(raf); raf = requestAnimationFrame(attach); });
    mo.observe(main, { childList: true, subtree: true });
    return () => { mo.disconnect(); cancelAnimationFrame(raf); teardown(); };
  }, [view]);
  return null;
}

function mount(bench: HTMLElement, view: string): () => void {
  const sizes: PaneSizes = loadSizes(view);
  const pane = (sel: string) => bench.querySelector<HTMLElement>(`:scope > ${sel}`);
  const gutter = () => parseFloat(getComputedStyle(bench).columnGap) || 12;
  const els = {} as Record<Kind, HTMLElement>;
  const seps = {} as Record<Kind, HTMLElement>;
  const make = (kind: Kind) => {
    const s = document.createElement("div");
    s.className = `pane-split ${kind === "dock" ? "h" : "v"}`;
    s.setAttribute("role", "separator");
    s.setAttribute("aria-orientation", kind === "dock" ? "horizontal" : "vertical");
    s.setAttribute("aria-label", LABEL[kind]);
    s.tabIndex = 0;
    bench.appendChild(s);
    seps[kind] = s;
  };
  (["list", "details", "dock"] as const).forEach(make);

  const live = (el: HTMLElement | null) => !!el && getComputedStyle(el).position !== "fixed" && el.offsetWidth > 0;
  const size = (kind: Kind) => (kind === "dock" ? els[kind].offsetHeight : els[kind].offsetWidth);

  /** Place the splitters in the gutters. Reads layout, so it runs on resize and at drag ends, never per drag frame. */
  const place = () => {
    const wide = innerWidth >= WIDE;
    els.list = pane(".a-list")!; els.details = pane(".a-details")!; els.dock = pane(".a-dock")!;
    const g = gutter(), b = bench.getBoundingClientRect();
    const cols = getComputedStyle(bench).gridTemplateColumns.split(" ").length;
    for (const kind of ["list", "details", "dock"] as const) {
      const el = els[kind], s = seps[kind];
      const ok = wide && live(el) && (kind !== "list" || el.offsetWidth < b.width * 0.9) && (kind !== "details" || cols >= 3) && (kind !== "dock" || !bench.classList.contains("no-dock"));
      s.hidden = !ok;
      if (!ok) continue;
      const r = el.getBoundingClientRect();
      if (kind === "dock") {
        s.style.cssText = `left:${r.left - b.left}px;width:${r.width}px;top:${r.top - b.top - g / 2 - 6}px`;
        s.setAttribute("aria-valuenow", String(Math.round(r.height)));
      } else {
        const x = kind === "list" ? r.right - b.left + g / 2 : r.left - b.left - g / 2;
        s.style.cssText = `left:${x - 6}px;top:${r.top - b.top}px;height:${r.height}px`;
        s.setAttribute("aria-valuenow", String(Math.round(r.width)));
      }
      s.setAttribute("aria-valuemin", String(MIN[kind]));
    }
  };

  /** Commit stored sizes as bench variables, kept within the bench so a smaller window never squeezes the stage out. */
  const apply = () => {
    if (innerWidth < WIDE) return;
    const b = bench.getBoundingClientRect(), g = gutter();
    const list = sizes.list && clampSide(sizes.list, sizes.details ?? 0, b.width, g, MIN.list);
    const details = sizes.details && clampSide(sizes.details, list ?? 0, b.width, g, MIN.details);
    const dock = sizes.dock && clampDock(sizes.dock, b.height, g);
    const set = (name: string, v: number | undefined) => v ? bench.style.setProperty(name, `${v}px`) : bench.style.removeProperty(name);
    set("--list-w", list || undefined); set("--details-w", details || undefined); set("--dock-h", dock || undefined);
    // --dock-h is a registered length that transitions; a dragged size must not glide back from the default.
    bench.style.transition = dock ? "none" : "";
  };

  const refresh = () => { apply(); place(); };

  /** Run a size change through the inline tracks, then commit it as variables. */
  const track = (kind: Kind, v: number) => {
    const b = bench.getBoundingClientRect(), g = gutter();
    const ncols = getComputedStyle(bench).gridTemplateColumns.split(" ").length;
    if (kind === "dock") {
      const h = clampDock(v, b.height, g);
      // Search at 900 to 1279 px has a query bar row above the stage: its row stays auto.
      const nrows = getComputedStyle(bench).gridTemplateRows.split(" ").length;
      bench.style.gridTemplateRows = `${nrows >= 3 ? "auto " : ""}minmax(0, 1fr) ${h}px`;
      return h;
    }
    const L = kind === "list" ? clampSide(v, ncols >= 3 ? size("details") : 0, b.width, g, MIN.list) : size("list");
    const D = kind === "details" ? clampSide(v, size("list"), b.width, g, MIN.details) : size("details");
    bench.style.gridTemplateColumns = ncols >= 3 ? `${L}px minmax(0, 1fr) ${D}px` : `${L}px minmax(0, 1fr)`;
    return kind === "list" ? L : D;
  };
  const commit = (kind: Kind, v: number) => {
    sizes[kind] = v;
    saveSizes(view, sizes);
    bench.style.gridTemplateColumns = ""; bench.style.gridTemplateRows = "";
    refresh();
  };

  const onDown = (kind: Kind) => (e: PointerEvent) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const s = seps[kind], start = size(kind), at = kind === "dock" ? e.clientY : e.clientX;
    const sign = kind === "details" || kind === "dock" ? -1 : 1; // the bar moves with the pointer; these panes grow the other way
    const x0 = parseFloat(s.style.left), y0 = parseFloat(s.style.top);
    let want = start, raf = 0, last = start;
    s.setPointerCapture(e.pointerId);
    // A column drag moves two or three panes' edges. Their contents keep the width they had at the start and are clipped
    // or left bare as the edge moves, so the text is laid out once, at the end, and not on every frame (6x CPU: 100 ms).
    const frozen = kind === "dock" ? [] : Array.from(bench.querySelectorAll<HTMLElement>(":scope > .a-list, :scope > .a-stage, :scope > .a-details, :scope > .a-dock"));
    for (const f of frozen) { f.style.setProperty("--fw", `${f.offsetWidth}px`); f.classList.add("pane-frozen"); }
    s.classList.add("is-drag");
    document.body.classList.add("pane-dragging");
    const frame = () => {
      raf = 0;
      last = track(kind, want);
      const d = (last - start) * sign;
      if (kind === "dock") s.style.top = `${y0 + d}px`; else s.style.left = `${x0 + d}px`;
      s.setAttribute("aria-valuenow", String(last));
    };
    const move = (m: PointerEvent) => {
      want = start + ((kind === "dock" ? m.clientY : m.clientX) - at) * sign;
      if (!raf) raf = requestAnimationFrame(frame);
    };
    const up = () => {
      s.removeEventListener("pointermove", move); s.removeEventListener("pointerup", up); s.removeEventListener("pointercancel", up);
      cancelAnimationFrame(raf);
      s.classList.remove("is-drag");
      document.body.classList.remove("pane-dragging");
      frame();
      for (const f of frozen) { f.classList.remove("pane-frozen"); f.style.removeProperty("--fw"); }
      commit(kind, last);
    };
    s.addEventListener("pointermove", move); s.addEventListener("pointerup", up); s.addEventListener("pointercancel", up);
  };
  const onKey = (kind: Kind) => (e: KeyboardEvent) => {
    const grow = kind === "dock" ? "ArrowUp" : kind === "list" ? "ArrowRight" : "ArrowLeft";
    const shrink = kind === "dock" ? "ArrowDown" : kind === "list" ? "ArrowLeft" : "ArrowRight";
    if (e.key !== grow && e.key !== shrink) return;
    e.preventDefault();
    commit(kind, clampNow(kind, size(kind) + (e.key === grow ? STEP : -STEP)));
    seps[kind].focus();
  };
  const clampNow = (kind: Kind, v: number) => {
    const b = bench.getBoundingClientRect(), g = gutter();
    if (kind === "dock") return clampDock(v, b.height, g);
    return kind === "list" ? clampSide(v, sizes.details ?? size("details"), b.width, g, MIN.list) : clampSide(v, sizes.list ?? size("list"), b.width, g, MIN.details);
  };
  const onDbl = (kind: Kind) => () => {
    delete sizes[kind];
    saveSizes(view, sizes);
    bench.style.removeProperty(kind === "dock" ? "--dock-h" : kind === "list" ? "--list-w" : "--details-w");
    if (kind === "dock") bench.style.transition = "";
    refresh();
  };

  const cleanups: (() => void)[] = [];
  for (const kind of ["list", "details", "dock"] as const) {
    const s = seps[kind], d = onDown(kind), k = onKey(kind), dbl = onDbl(kind);
    s.addEventListener("pointerdown", d); s.addEventListener("keydown", k); s.addEventListener("dblclick", dbl);
    cleanups.push(() => { s.removeEventListener("pointerdown", d); s.removeEventListener("keydown", k); s.removeEventListener("dblclick", dbl); s.remove(); });
  }

  // Panes the view swaps in and out (the dock folding, the drawer opening) move the gutters without moving the bench.
  let raf = 0;
  const soon = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; if (!document.body.classList.contains("pane-dragging")) refresh(); }); };
  const ro = new ResizeObserver(soon);
  const watch = () => { ro.disconnect(); ro.observe(bench); for (const c of Array.from(bench.children)) if (!(c as HTMLElement).classList.contains("pane-split")) ro.observe(c); };
  watch();
  const mo = new MutationObserver((recs) => { if (recs.some((r) => [...r.addedNodes, ...r.removedNodes].some((n) => !(n as HTMLElement).classList?.contains("pane-split")))) { watch(); soon(); } });
  mo.observe(bench, { childList: true });
  refresh();

  return () => {
    cancelAnimationFrame(raf); ro.disconnect(); mo.disconnect(); cleanups.forEach((c) => c());
    for (const v of ["--list-w", "--details-w", "--dock-h"]) bench.style.removeProperty(v);
    bench.style.transition = ""; bench.style.gridTemplateColumns = ""; bench.style.gridTemplateRows = "";
  };
}
