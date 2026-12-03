import { memo, useEffect, useRef } from "react";
import "./editor.css";

/**
 * Draws every page of `pdf` into `into` (fresh canvases), sized to `width` CSS pixels. Rejects if `signal`
 * aborts. The default is PDF.js, loaded on first use so the editor's chunk carries it, not the app's.
 */
export type PageRenderer = (pdf: ArrayBuffer, into: HTMLElement, width: number, signal: AbortSignal) => Promise<number>;

// Letter at 96 dpi: past this the paper only gets blurrier, not more legible.
const MAX_W = 816;

type PdfJs = typeof import("pdfjs-dist");
let lib: Promise<{ pdfjs: PdfJs; worker: InstanceType<PdfJs["PDFWorker"]> }> | null = null;
// One worker for the page's life: a fresh one per compile would cost a script load every few seconds.
// rendererSrc moves page drawing to PDF.js's renderer worker (OffscreenCanvas): on the main thread a 3-page draw
// cost 12 to 25 ms slices per frame on a 6x-throttled CPU, which dropped frames while the owner typed.
const loadPdfJs = () => (lib ??= Promise.all([
  import("pdfjs-dist"), import("pdfjs-dist/build/pdf.worker.min.mjs?url"), import("pdfjs-dist/build/pdf.renderer.min.mjs?url"),
]).then(([pdfjs, url, renderer]) => {
  pdfjs.GlobalWorkerOptions.workerSrc = url.default;
  pdfjs.GlobalWorkerOptions.rendererSrc = renderer.default;
  const worker = new pdfjs.PDFWorker();
  // A worker that cannot start (no Worker support, a blocked script) rejects its ready promise with no reader;
  // each getDocument on it fails and is handled where the paper is drawn.
  worker.promise.catch(() => undefined);
  return { pdfjs, worker };
}));

/** Starts loading PDF.js (and its workers) ahead of the first paper, e.g. as Profile opens. */
export const preloadPdfJs = () => { void loadPdfJs().catch(() => { lib = null; }); };

export const pdfjsRenderer: PageRenderer = async (pdf, into, width, signal) => {
  const { pdfjs, worker } = await loadPdfJs();
  // getDocument transfers the buffer to the worker; keep the caller's copy for a re-render on resize.
  // disableFontFace: otherwise every compile adds its embedded fonts to document.fonts, and each addition
  // relays out the whole page (1,070 boxes, 11 to 18 ms at 6x throttle), three times per compile.
  const task = pdfjs.getDocument({ data: new Uint8Array(pdf.slice(0)), worker, disableFontFace: true });
  signal.addEventListener("abort", () => void task.destroy());
  const doc = await task.promise;
  try {
    // Capped at 2: a 3x canvas costs 2.25 times the pixels of 2x for no visible gain on paper.
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    for (let i = 1; i <= doc.numPages; i++) {
      if (signal.aborted) throw new DOMException("aborted", "AbortError");
      const page = await doc.getPage(i);
      const base = page.getViewport({ scale: 1 });
      const viewport = page.getViewport({ scale: (width / base.width) * dpr });
      const canvas = document.createElement("canvas");
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
      canvas.style.aspectRatio = `${base.width} / ${base.height}`;
      canvas.style.width = `${width}px`;
      canvas.setAttribute("aria-hidden", "true");
      const r = page.render({ canvas, viewport });
      signal.addEventListener("abort", () => r.cancel());
      await r.promise;
      into.append(canvas);
    }
    return doc.numPages;
  } finally {
    // Frees this document only; the shared worker was passed in, so it stays up.
    void task.destroy();
  }
};

interface Props {
  pdf: ArrayBuffer | null;
  label: string;
  renderer?: PageRenderer;
  /** After each swap, with the page count and the time from bytes to pixels. */
  onDrawn?(pages: number, ms: number): void;
}

/**
 * Two stacked layers. The new PDF draws into the hidden one; only when every page is drawn do the layers
 * trade places, in one animation frame, so the paper never blanks or flickers. The scroll position is kept
 * across the swap. A failed draw leaves the previous paper up.
 */
/** Letter's width over its height; an A4 page is a little taller and scrolls a few pixels. */
const PAGE_RATIO = 8.5 / 11;
/** Narrower than this, 11 pt body text drops under about 10 px, so the paper fits the width and scrolls instead. */
const READABLE_W = 560;
/**
 * The paper's width: the whole first page in the pane's height when that is still readable, else the pane's
 * width. At 1512 with both rails open it was 360 px wide and half the pane stood empty (final-live P1).
 */
export function paperWidth(paneW: number, paneH: number): number {
  const byW = paneW - 32;
  const byH = (paneH - 32) * PAGE_RATIO;
  return Math.round(Math.min(MAX_W, Math.max(200, byH >= READABLE_W ? Math.min(byW, byH) : byW)));
}

export const PdfView = memo(function PdfView({ pdf, label, renderer = pdfjsRenderer, onDrawn }: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const layers = useRef<[HTMLDivElement | null, HTMLDivElement | null]>([null, null]);
  const front = useRef(0);
  const drawn = useRef<{ pdf: ArrayBuffer | null; width: number }>({ pdf: null, width: 0 });
  const job = useRef<AbortController | null>(null);
  const cb = useRef(onDrawn);
  cb.current = onDrawn;

  const draw = (bytes: ArrayBuffer) => {
    const sc = scroller.current;
    const back = layers.current[1 - front.current];
    if (!sc || !back) return;
    const width = paperWidth(sc.clientWidth, sc.clientHeight);
    job.current?.abort();
    const ac = new AbortController();
    job.current = ac;
    const t0 = performance.now();
    const fresh = document.createElement("div");
    fresh.className = "cv-pages";
    renderer(bytes, fresh, width, ac.signal).then((pages) => {
      if (ac.signal.aborted) return;
      const raf = window.requestAnimationFrame ?? ((f: FrameRequestCallback) => setTimeout(() => f(performance.now()), 0));
      raf(() => {
        if (ac.signal.aborted) return;
        const top = sc.scrollTop;
        back.replaceChildren(fresh);
        const old = layers.current[front.current]!;
        back.dataset.front = "true";
        delete old.dataset.front;
        front.current = 1 - front.current;
        sc.scrollTop = top;
        drawn.current = { pdf: bytes, width };
        cb.current?.(pages, Math.round(performance.now() - t0));
      });
    }, () => { /* aborted or unreadable: the last good paper stays */ });
  };

  useEffect(() => { if (pdf) draw(pdf); }, [pdf]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => job.current?.abort(), []);

  // A new width (panel resize) redraws the same bytes at the new size.
  useEffect(() => {
    const sc = scroller.current;
    if (!sc || typeof ResizeObserver === "undefined") return;
    let t: ReturnType<typeof setTimeout> | undefined;
    const ro = new ResizeObserver(() => {
      clearTimeout(t);
      t = setTimeout(() => {
        const w = paperWidth(sc.clientWidth, sc.clientHeight);
        if (drawn.current.pdf && Math.abs(w - drawn.current.width) > 4) draw(drawn.current.pdf);
      }, 150);
    });
    ro.observe(sc);
    return () => { ro.disconnect(); clearTimeout(t); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div ref={scroller} className="cv-paper scroll" role="img" aria-label={label} data-testid="cv-paper">
      <div className="cv-paper-stack">
        <div ref={(el) => { layers.current[0] = el; }} className="cv-layer" data-front="true" />
        <div ref={(el) => { layers.current[1] = el; }} className="cv-layer" />
      </div>
    </div>
  );
});
