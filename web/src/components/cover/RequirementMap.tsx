// Cover v7: the Requirement map. The empty column right of the letter becomes the job ad distilled and wired to the
// letter: one row per job theme (the axes, then the gaps: at most 6), each at the height of the sentence that serves it
// best, with a thin curved link to each sentence that carries it. Hover a row and its sentences light; hover a sentence
// and its rows light. A row with no sentence is hollow ("not in your letter yet"). Hover shows its evidence in one line;
// a click shows the ad's own words for the theme, and selecting in them steers the letter (select to steer). The fill
// is the letter's measured coverage, and after a rewrite reads "same" when the move is inside the dead band.
// No numbers, no paragraphs; under 1200 px it is a thin rail; Focus hides it.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { CoverAxes } from "../../lib/cover";
import { GapQuestion } from "./GapQuestion";

export const MAX_ROWS = 6;
const ROW_GAP = 48; // px between rows that would otherwise overlap
const SETTLE_MS = 250;
const PIN_H = 84; // the "Why here" pin's least room at the top of the column (its measured height wins) // a selection in the ad's words steers once it is still this long

export interface MapRow { id: number; label: string; text: string; covers: string[]; value: number; evidence: string | null; gap: boolean }

/** The rows: the axes (strongest headroom first, as measured), then the gaps, at most MAX_ROWS. */
export function rowsOf(data: CoverAxes | null): MapRow[] {
  if (!data) return [];
  const axes = data.axes.map((a) => ({ id: a.id, label: a.label, text: a.text ?? a.label, covers: a.covers ?? [], value: a.value,
    evidence: a.evidence[0]?.text ?? null, gap: false }));
  const gaps = data.gaps.map((g) => ({ id: g.id, label: g.label, text: g.text ?? g.label, covers: [], value: 0, evidence: null, gap: true }));
  return [...axes, ...gaps].slice(0, MAX_ROWS);
}

const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);
type HL = { set(k: string, v: unknown): void; delete(k: string): void };
const highlights = () => (globalThis as { CSS?: { highlights?: HL } }).CSS?.highlights;
const HighlightCtor = () => (globalThis as { Highlight?: new (...r: Range[]) => unknown }).Highlight;

/** Ranges of `sentence` in the letter's single text node (whitespace may differ: the writer wraps lines). */
function rangeOf(node: Node, sentence: string): Range | null {
  const text = node.textContent ?? "";
  const words = sentence.trim().split(/\s+/).filter(Boolean);
  if (!words.length) return null;
  const re = new RegExp(words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("\\s+"));
  const m = re.exec(text);
  if (!m) return null;
  const r = document.createRange();
  r.setStart(node, m.index);
  r.setEnd(node, m.index + m[0].length);
  return r;
}

/** A covered sentence, relative to the text element's top: where it starts and ends, and its last line's middle. */
type Geo = { top: number; bottom: number; y: number };
const MARK_GAP = 22; // px between edge markers
const ROW_SPACE = 6; // px left under a row's measured height

/**
 * Pure placement (owner 10:40). `textTop` is the text element's top in the map's coordinates; `vt`..`vb` the part of
 * the map on screen. A row with a sentence in view sits level with its first one there (rows kept ROW_GAP apart, in
 * the order of their sentences), linked only to its sentences in view. A row whose sentences are all above or below
 * becomes a marker at that edge. Hollow rows (no sentence) float after the last placed row.
 */
export function layoutRows(geo: { id: number; spans: Geo[] }[], textTop: number, vt: number, vb: number, pin = 0, heights?: Map<number, number>) {
  // Lead review (cover feel 2): a row that wraps is taller than ROW_GAP; the next starts below what it really takes.
  const stepOf = (id: number) => Math.max(ROW_GAP, (heights?.get(id) ?? 0) + ROW_SPACE)
  const rowsAt = new Map<number, { top: number; edge?: "up" | "down" }>();
  const links = new Map<number, { y: number; rowTop: number }[]>();
  const placed: { id: number; want: number; seen: Geo[] }[] = [];
  const up: number[] = [], down: number[] = [], hollow: number[] = [];
  for (const g of geo) {
    if (!g.spans.length) { hollow.push(g.id); continue; }
    const seen = g.spans.filter((s) => textTop + s.bottom > vt && textTop + s.top < vb);
    if (seen.length) placed.push({ id: g.id, want: textTop + Math.min(...seen.map((s) => s.top)) - 2, seen });
    else if (g.spans.every((s) => textTop + s.bottom <= vt)) up.push(g.id);
    else down.push(g.id);
  }
  up.forEach((id, k) => rowsAt.set(id, { top: vt + pin + k * MARK_GAP, edge: "up" }));
  const bottom = vb - ROW_GAP;
  down.forEach((id, k) => rowsAt.set(id, { top: bottom - (down.length - 1 - k) * MARK_GAP, edge: "down" }));
  let floor = vt + pin + up.length * MARK_GAP;
  placed.sort((a, b) => a.want - b.want);
  for (const p of placed) {
    const top = Math.max(floor, p.want);
    rowsAt.set(p.id, { top });
    links.set(p.id, p.seen.map((s) => ({ y: s.y, rowTop: top })));
    floor = top + stepOf(p.id);
  }
  hollow.forEach((id) => { rowsAt.set(id, { top: floor }); floor += stepOf(id); });
  return { rowsAt, links };
}

export function RequirementMap({ data, textEl, layer, version, deltas, onSteer }: {
  data: CoverAxes | null;
  /** The letter's text element (one text node). */
  textEl: () => HTMLElement | null;
  /** The writer's section: the links are drawn over it (the column itself scrolls, and would clip them). */
  layer: () => HTMLElement | null;
  /** Changes whenever the letter's text or layout may have: links and rows are placed again. */
  version: string;
  /** After a rewrite: each theme's measured move (null: none yet). */
  deltas: Record<number, number | null>;
  /** A selection in a row's ad words: the phrase, and the sentence that carries the theme now (if any). */
  onSteer?: (phrase: string, cover?: string, source?: "ad" | "research") => void;
}) {
  const rows = rowsOf(data);
  const box = useRef<HTMLDivElement>(null);
  const svg = useRef<SVGSVGElement>(null);
  const rowEls = useRef(new Map<number, HTMLDivElement>());
  const pathEls = useRef(new Map<number, SVGPathElement>());
  const [tick, setTick] = useState(0);
  const [lit, setLit] = useState<number | null>(null);
  const [fromText, setFromText] = useState<number[]>([]);
  const [open, setOpen] = useState<number | null>(null);
  const steerTimer = useRef(0);
  // Each row's sentences, measured once per layout change, relative to the text element's box (owner 10:40: the
  // map follows the letter as it scrolls; a scroll frame then reads four boxes and does arithmetic, nothing more).
  const geo = useRef<{ id: number; spans: Geo[] }[]>([]);
  const frame = useRef(0);
  const pin = useRef<HTMLDivElement>(null);

  /** Rows level with their sentences in view; rows whose sentences are all off screen go to the edge as markers. */
  const place = () => {
    frame.current = 0;
    const el = textEl(), b = box.current, L = layer();
    if (!el || !b) return;
    // Reads first, then writes (one layout per frame at most).
    const er = el.getBoundingClientRect(), mb = b.getBoundingClientRect(), lay = svg.current?.getBoundingClientRect();
    const sc = b.closest(".stage-body")?.getBoundingClientRect();
    // The pin wraps to three lines plus its label in a narrow aside: rows start below what it really takes (final-2).
    const pinH = pinHeight();
    const vt = Math.max(0, (sc?.top ?? 0) - mb.top, -mb.top), vb = Math.min(mb.height, (sc?.bottom ?? innerHeight) - mb.top, innerHeight - mb.top);
    const { rowsAt, links } = layoutRows(geo.current, er.top - mb.top, vt, vb, pinH, rowHeights());
    for (const [id, at] of rowsAt) {
      const n = rowEls.current.get(id);
      if (!n) continue;
      const t = `translateY(${Math.round(at.top)}px)`;
      if (n.style.transform !== t) n.style.transform = t;
      if ((n.dataset.edge ?? "") !== (at.edge ?? "")) { if (at.edge) n.dataset.edge = at.edge; else delete n.dataset.edge; }
    }
    if (!L || !lay) return;
    // Short links from the column's right edge beside each sentence in view to its row's dot.
    const x1 = er.right - lay.left + 4, x2 = mb.left - lay.left + 2;
    for (const r of geo.current) {
      const p = pathEls.current.get(r.id);
      if (!p) continue;
      const d = (links.get(r.id) ?? []).map(({ y, rowTop }) => {
        const y1 = er.top - lay.top + y, y2 = mb.top - lay.top + rowTop + 11, mx = (x1 + x2) / 2;
        return `M${x1.toFixed(1)},${y1.toFixed(1)} C${mx.toFixed(1)},${y1.toFixed(1)} ${mx.toFixed(1)},${y2.toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}`;
      }).join(" ");
      if (p.getAttribute("d") !== d) p.setAttribute("d", d);
    }
  };
  const schedule = () => { if (!frame.current) frame.current = requestAnimationFrame(place); };
  /** The pin's room at the top as it is laid out (it wraps in a narrow aside), at least PIN_H; none without a pin. */
  const pinHeight = () => (data?.why_here ? Math.max(PIN_H, (pin.current?.offsetHeight ?? 0) + 12) : 0);
  /** Each row's height as laid out (a long label wraps to two lines). */
  const rowHeights = () => new Map(rows.map((r) => [r.id, rowEls.current.get(r.id)?.offsetHeight ?? 0]));

  // The sentences each row covers, measured when the letter or its layout changes (not on scroll).
  useLayoutEffect(() => {
    const el = textEl(), node = el?.firstChild;
    if (!el || !node || node.nodeType !== Node.TEXT_NODE || typeof Range.prototype.getClientRects !== "function") {
      geo.current = rows.map((r) => ({ id: r.id, spans: [] }));
      // No sentences to sit level with (an empty letter): stacked below the pin, each below the one before, by the
      // heights they have (fixed 48 px steps put the pin over the first rows).
      let y = pinHeight();
      const h = rowHeights();
      rows.forEach((r) => { const n = rowEls.current.get(r.id); if (n) n.style.transform = `translateY(${y}px)`; y += Math.max(ROW_GAP, (h.get(r.id) ?? 0) + ROW_SPACE); });
      if (box.current && y > box.current.offsetHeight) box.current.style.minHeight = `${y}px`;
      return;
    }
    const er = el.getBoundingClientRect();
    geo.current = rows.map((r) => ({ id: r.id, spans: r.covers.flatMap((c) => {
      const q = rangeOf(node, c), rects = q ? [...q.getClientRects()].filter((x) => x.width > 0) : [];
      if (!rects.length) return [];
      const last = rects[rects.length - 1];
      return [{ top: rects[0].top - er.top, bottom: last.bottom - er.top, y: last.top - er.top + last.height / 2 }];
    }) }));
    place();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, version, tick]);

  // The letter plays in and wraps: measured again when its text changes size; a scroll only places (once per frame).
  useEffect(() => {
    const el = textEl();
    if (!el || typeof ResizeObserver === "undefined") return;
    let f = 0;
    const again = () => { cancelAnimationFrame(f); f = requestAnimationFrame(() => setTick((t) => t + 1)); };
    const ro = new ResizeObserver(again);
    ro.observe(el);
    addEventListener("scroll", schedule, { passive: true, capture: true });
    addEventListener("resize", again, { passive: true });
    return () => { ro.disconnect(); cancelAnimationFrame(f); cancelAnimationFrame(frame.current); frame.current = 0;
      removeEventListener("scroll", schedule, { capture: true }); removeEventListener("resize", again); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data]);

  /** A marker at the edge brings its sentence into view. */
  const bringIn = (r: MapRow) => {
    const node = textEl()?.firstChild, b = box.current;
    const q = node && r.covers.map((c) => rangeOf(node, c)).find(Boolean);
    const sc = b?.closest(".stage-body") ?? document.scrollingElement;
    if (!q || !sc) return;
    const top = q.getBoundingClientRect().top, view = sc === document.scrollingElement ? { top: 0, height: innerHeight } : sc.getBoundingClientRect();
    sc.scrollBy?.({ top: top - view.top - view.height / 3, behavior: "smooth" });
  };

  // Hover a row: its sentences light in the letter.
  useEffect(() => {
    const hl = highlights(), H = HighlightCtor(), node = textEl()?.firstChild;
    if (!hl || !H) return;
    const r = rows.find((x) => x.id === lit);
    if (!r || !node) { hl.delete("sp-link"); return; }
    hl.set("sp-link", new H(...r.covers.map((s) => rangeOf(node, s)).filter((x): x is Range => !!x)));
    return () => hl.delete("sp-link");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lit, data, version]);

  // Hover a sentence: the rows it serves light.
  useEffect(() => {
    const el = textEl();
    if (!el) return;
    const move = (e: PointerEvent) => {
      const node = el.firstChild;
      const doc = document as Document & { caretRangeFromPoint?: (x: number, y: number) => Range | null };
      const c = doc.caretRangeFromPoint?.(e.clientX, e.clientY);
      if (!node || !c || c.startContainer !== node) { setFromText((p) => (p.length ? [] : p)); return; }
      const at = c.startOffset;
      const hit = rows.filter((r) => r.covers.some((s) => { const g = rangeOf(node, s); return !!g && g.startOffset <= at && at <= g.endOffset; })).map((r) => r.id);
      setFromText((p) => (p.join() === hit.join() ? p : hit));
    };
    const leave = () => setFromText([]);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerleave", leave);
    return () => { el.removeEventListener("pointermove", move); el.removeEventListener("pointerleave", leave); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, version]);

  if (!rows.length) return null;
  const on = (id: number) => lit === id || fromText.includes(id);
  const L = layer();
  return (
    <div ref={box} className="sp-reqmap" aria-label="What the job asks for, and where your letter answers it" style={{ minHeight: rows.length * ROW_GAP + ROW_GAP }}>
      {L && createPortal(
        <svg ref={svg} className="rm-links" aria-hidden="true">
          {rows.map((r) => <path key={r.id} ref={(n) => { if (n) pathEls.current.set(r.id, n); else pathEls.current.delete(r.id); }} data-lit={on(r.id) || undefined} />)}
        </svg>, L)}
      {data?.why_here && (
        <div ref={pin} className="rm-pin" data-testid="why-here">
          <span className="rm-pin-k t-meta">Why here</span>
          <p className="rm-ad rm-pin-t" onMouseUp={() => {
            const s = getSelection()?.toString().trim() ?? "";
            window.clearTimeout(steerTimer.current);
            if (s && onSteer) steerTimer.current = window.setTimeout(() => onSteer(s.slice(0, 300), undefined, "research"), SETTLE_MS);
          }}>{data.why_here.text}</p>
        </div>
      )}
      {rows.map((r, i) => {
        const d = deltas[r.id];
        const same = typeof d === "number" && data && Math.abs(d) <= data.dead_band;
        const hollow = r.covers.length === 0;
        return (
          <div key={r.id} className="rm-row" data-lit={on(r.id) || undefined} data-hollow={hollow || undefined} data-open={open === r.id || undefined}
            ref={(n) => { if (n) rowEls.current.set(r.id, n); else rowEls.current.delete(r.id); }} style={{ transform: `translateY(${i * ROW_GAP}px)` }}
            onPointerEnter={() => setLit(r.id)} onPointerLeave={() => setLit((x) => (x === r.id ? null : x))}>
            <button type="button" className="rm-head" aria-expanded={open === r.id}
              onClick={(e) => { if (e.currentTarget.parentElement?.dataset.edge) return bringIn(r); setOpen((x) => (x === r.id ? null : r.id)); }}
              title={r.gap ? "gap: ask me" : r.evidence ? `from your CV: ${r.evidence}` : undefined}>
              <i className="rm-dot" aria-hidden="true" />
              <span className="rm-label">{r.label}</span>
              {same && <span className="rm-same t-meta">same</span>}
            </button>
            <span className="rm-fill" aria-hidden="true"><i style={{ width: `${Math.round(Math.max(0, Math.min(1, r.value)) * 100)}%` }} /></span>
            <span className="rm-why t-meta">{r.gap ? "gap: ask me" : r.evidence ? `from your CV: ${clip(r.evidence, 60)}` : ""}{hollow && !r.gap ? " · not in your letter yet" : ""}</span>
            {open === r.id && (r.gap
              ? <GapQuestion requirement={r.text} />
              : (
                <p className="rm-ad" onMouseUp={() => {
                  const s = getSelection()?.toString().trim() ?? "";
                  window.clearTimeout(steerTimer.current);
                  if (s && onSteer) steerTimer.current = window.setTimeout(() => onSteer(s.slice(0, 300), r.covers[0]), SETTLE_MS);
                }}>{r.text}</p>
              ))}
          </div>
        );
      })}
    </div>
  );
}
