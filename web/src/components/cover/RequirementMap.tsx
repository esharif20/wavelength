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
const PIN_H = 84; // the "Why here" pin's room at the top of the column // a selection in the ad's words steers once it is still this long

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
  const [place, setPlace] = useState<{ tops: Record<number, number>; links: { id: number; d: string }[] }>({ tops: {}, links: [] });
  const [tick, setTick] = useState(0);
  const [lit, setLit] = useState<number | null>(null);
  const [fromText, setFromText] = useState<number[]>([]);
  const [open, setOpen] = useState<number | null>(null);
  const steerTimer = useRef(0);

  // Rows at their best sentence's height (top to bottom, hollow rows last), pushed down to keep ROW_GAP apart; links
  // from each row to its sentences, in the layer's coordinates.
  useLayoutEffect(() => {
    const el = textEl(), b = box.current, node = el?.firstChild, L = layer();
    if (!el || !b || !L || !node || node.nodeType !== Node.TEXT_NODE || typeof Range.prototype.getClientRects !== "function") {
      setPlace({ tops: Object.fromEntries(rows.map((r, i) => [r.id, i * ROW_GAP])), links: [] });
      return;
    }
    // The links' origin is the svg's own box (the section is not a positioned ancestor); until it is drawn, once more.
    const at = b.getBoundingClientRect(), lay = svg.current?.getBoundingClientRect();
    if (!lay) { requestAnimationFrame(() => setTick((t) => t + 1)); }
    const placed = rows.map((r) => {
      const lines = r.covers.map((s) => rangeOf(node, s)).filter((x): x is Range => !!x).map((x) => [...x.getClientRects()].filter((q) => q.width > 0)).filter((q) => q.length);
      // A row lines up with where its first sentence starts; its links leave from where each sentence ends.
      return { r, rects: lines.map((q) => q.at(-1)!), want: lines.length ? Math.min(...lines.map((q) => q[0].top)) - at.top - 2 : Infinity };
    }).sort((x, y) => x.want - y.want);
    const tops: Record<number, number> = {};
    const links: { id: number; d: string }[] = [];
    let floor = data?.why_here ? PIN_H : 0; // the pin sits at the top
    for (const { r, rects, want } of placed) {
      const top = Math.max(floor, Number.isFinite(want) ? want : floor);
      tops[r.id] = top;
      floor = top + ROW_GAP;
      for (const q of lay ? rects : []) {
        // From the text column's right edge beside the sentence's last line (never across words), to the row's dot.
        const x1 = Math.max(q.right, el.getBoundingClientRect().right) - lay!.left + 4, y1 = q.top - lay!.top + q.height / 2;
        const x2 = at.left - lay!.left + 2, y2 = at.top - lay!.top + top + 11;
        const mx = (x1 + x2) / 2;
        links.push({ id: r.id, d: `M${x1.toFixed(1)},${y1.toFixed(1)} C${mx.toFixed(1)},${y1.toFixed(1)} ${mx.toFixed(1)},${y2.toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}` });
      }
    }
    setPlace({ tops, links });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, version, tick]);

  // The letter plays in and wraps: place again when its text changes size or the column scrolls (once per frame).
  useEffect(() => {
    const el = textEl(), b = box.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let f = 0;
    const again = () => { cancelAnimationFrame(f); f = requestAnimationFrame(() => setTick((t) => t + 1)); };
    const ro = new ResizeObserver(again);
    ro.observe(el);
    const scroller = b?.closest(".sp-aside");
    scroller?.addEventListener("scroll", again, { passive: true });
    addEventListener("scroll", again, { passive: true, capture: true });
    return () => { ro.disconnect(); cancelAnimationFrame(f); scroller?.removeEventListener("scroll", again); removeEventListener("scroll", again, { capture: true }); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data]);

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
  const height = Math.max(0, ...Object.values(place.tops)) + ROW_GAP * 2;
  const L = layer();
  return (
    <div ref={box} className="sp-reqmap" aria-label="What the job asks for, and where your letter answers it" style={{ minHeight: height }}>
      {L && createPortal(
        <svg ref={svg} className="rm-links" aria-hidden="true">
          {place.links.map((l, k) => <path key={k} d={l.d} data-lit={on(l.id) || undefined} />)}
        </svg>, L)}
      {data?.why_here && (
        <div className="rm-pin" data-testid="why-here">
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
            style={{ top: place.tops[r.id] ?? i * ROW_GAP }}
            onPointerEnter={() => setLit(r.id)} onPointerLeave={() => setLit((x) => (x === r.id ? null : x))}>
            <button type="button" className="rm-head" aria-expanded={open === r.id} onClick={() => setOpen((x) => (x === r.id ? null : r.id))}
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
