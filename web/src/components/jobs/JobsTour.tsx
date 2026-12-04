import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

const KEY = "wl.jobs.tour";
export const TOUR_EVENT = "wl-jobs-tour";
export const REPLAY_FLAG = "wl.jobs.tour.replay";

/** `target`: selectors tried in order; the first on screen is the spotlight. */
interface Step { target: string | string[]; title: string; text: string }
/** Five steps, in the order a first visit reads the page: matches, what you want, steer, one job, the trip. */
export const STEPS: Step[] = [
  // The list itself, not the whole Today panel: the panel is mostly filters, and a card pinned inside it hid the jobs.
  { target: ['[aria-label="Picked for you"]', '[aria-labelledby="today-title"]'], title: "Your matches, best first", text: "Every job here fits your CV and your rules. The best match is on top; pick one to see why." },
  { target: ['[role="group"][aria-label="Role types"]', "#today-filters-toggle"], title: "Say what you want", text: "Open Filters to choose the kinds of role you want and add phrases like “robotics software”. The list follows." },
  // Steer is the stage's first view (identity layout); Why holds the small radar when the stage shows Why it fits.
  { target: ['[role="tabpanel"]#jobstage-panel-dials', '[aria-labelledby="why-job-title"]'], title: "Drag to re-rank live", text: "Each dial on the radar is something you care about. Drag one and the list re-ranks as you move; nothing is saved until you let go." },
  { target: ['[role="group"][aria-label="Write for this job"]', '[aria-label="Job stage"]'], title: "Write for this job", text: "Cover note writes a letter you steer as it streams; Tailor CV moves your bullets toward the job, with a PDF." },
  { target: '[aria-labelledby="trip-title"]', title: "Watch each job arrive", text: "This is the pipeline a job travels, timed at every stop, from the company's board to your list." },
];

const seen = () => { try { return localStorage.getItem(KEY) === "done"; } catch { return true; } };
const remember = () => { try { localStorage.setItem(KEY, "done"); } catch { /* private mode: it asks again next visit */ } };
/** Ask the mounted tour to start (the "Take the tour" button); if Jobs is not open yet it starts when it mounts. */
export function replayTour() {
  try { sessionStorage.setItem(REPLAY_FLAG, "1"); } catch { /* the event below still reaches a mounted tour */ }
  window.dispatchEvent(new Event(TOUR_EVENT));
}

const visible = (el: Element | null): el is HTMLElement => !!el && (el as HTMLElement).getBoundingClientRect().width > 0;
/** The step's spotlight: the first of its selectors that is on screen. */
export const targetOf = (step: Step): HTMLElement | null => {
  for (const sel of Array.isArray(step.target) ? step.target : [step.target]) {
    const el = document.querySelector(sel);
    if (visible(el)) return el;
  }
  return null;
};

/**
 * First-visit tour of the Jobs page (JR-63): a spotlight on one region and a short card. Next, Back and Skip,
 * arrow keys and Escape, focus kept inside the card, no motion under reduced-motion, remembered per device.
 * A step whose region is not on screen (a phone hides some) is skipped.
 */
export function JobsTour({ ready }: { ready: boolean }) {
  const [at, setAt] = useState<number | null>(null);
  const [rect, setRect] = useState<DOMRect | null>(null);
  const card = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const start = useCallback(() => { opener.current = document.activeElement as HTMLElement | null; try { sessionStorage.removeItem(REPLAY_FLAG); } catch { /* ignore */ } setAt(0); }, []);
  const end = useCallback(() => { remember(); setAt(null); opener.current?.focus?.(); }, []);

  useEffect(() => {
    const f = () => start();
    window.addEventListener(TOUR_EVENT, f);
    return () => window.removeEventListener(TOUR_EVENT, f);
  }, [start]);
  // First visit starts by itself, but never over someone mid-click: it opens only after 1.5 s without a pointer, key or touch,
  // and not while anything on the page is still loading. It does not wait for the (slow) inbox: its steps point at regions
  // that are on the page from the start. An owner who asked for it ("Take the tour") gets it at once. Tests never start it unasked.
  useEffect(() => {
    if (at !== null) return;
    let wanted = false;
    try { wanted = sessionStorage.getItem(REPLAY_FLAG) === "1"; } catch { /* ignore */ }
    if (!wanted && (import.meta.env.MODE === "test" || seen())) return;
    if (wanted) { if (ready) { const t = window.setTimeout(start, 700); return () => window.clearTimeout(t); } return; }
    let last = Date.now();
    const poke = () => { last = Date.now(); };
    const evs = ["pointerdown", "keydown", "touchstart", "wheel"] as const;
    evs.forEach((e) => window.addEventListener(e, poke, { passive: true }));
    const busy = () => !!document.querySelector('[aria-busy="true"], [data-loading="true"], [data-testid="upload-progress"]');
    const t = window.setInterval(() => { if (Date.now() - last >= 1500 && !busy()) { window.clearInterval(t); start(); } }, 300);
    return () => { window.clearInterval(t); evs.forEach((e) => window.removeEventListener(e, poke)); };
  }, [ready]); // eslint-disable-line react-hooks/exhaustive-deps

  const move = useCallback((from: number, d: 1 | -1) => {
    for (let i = from + d; i >= 0 && i < STEPS.length; i += d) if (targetOf(STEPS[i])) return i;
    return null;
  }, []);
  // The first step must be on screen: skip forward to one that is, or end.
  useEffect(() => {
    if (at === null || targetOf(STEPS[at])) return;
    const n = move(at, 1);
    if (n === null) end(); else setAt(n);
  }, [at, move, end]);

  useLayoutEffect(() => {
    if (at === null) return;
    const el = targetOf(STEPS[at]);
    if (!el) return;
    // Bring the region's top into view (inside its panel's own scroller too), so the card never points off screen.
    el.scrollIntoView?.({ block: innerWidth < 900 ? "start" : "nearest", behavior: "auto" });
    // A region inside a scroller (the job list) is outlined only where the scroller shows it.
    const clip = el.parentElement?.closest(".scroll");
    const measure = () => {
      const r = el.getBoundingClientRect();
      if (!clip) { setRect(r); return; }
      const c = clip.getBoundingClientRect(), top = Math.max(r.top, c.top), bottom = Math.min(r.bottom, c.bottom);
      setRect(new DOMRect(r.left, top, r.width, Math.max(0, bottom - top)));
    };
    measure();
    window.addEventListener("resize", measure); window.addEventListener("scroll", measure, true);
    return () => { window.removeEventListener("resize", measure); window.removeEventListener("scroll", measure, true); };
  }, [at]);
  useEffect(() => { if (at !== null) card.current?.querySelector<HTMLElement>("[data-primary]")?.focus(); }, [at]);

  if (at === null) return null;
  const step = STEPS[at];
  const next = move(at, 1), prev = move(at, -1);
  const go = (n: number | null) => (n === null ? end() : setAt(n));
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") { e.preventDefault(); end(); }
    else if (e.key === "ArrowRight") { e.preventDefault(); go(next); }
    else if (e.key === "ArrowLeft" && prev !== null) { e.preventDefault(); go(prev); }
    else if (e.key === "Tab") {
      const f = [...card.current!.querySelectorAll<HTMLElement>("button")];
      const i = f.indexOf(document.activeElement as HTMLElement);
      if (e.shiftKey && i <= 0) { e.preventDefault(); f[f.length - 1].focus(); }
      else if (!e.shiftKey && i === f.length - 1) { e.preventDefault(); f[0].focus(); }
    }
  };
  // Card sits below the spotlight when there is room, else above; on a narrow screen it is pinned above the bottom nav.
  const narrow = innerWidth < 900;
  const pad = 6;
  const tall = !!rect && rect.height > innerHeight * 0.55;
  const below = rect ? rect.bottom + 12 + 190 < innerHeight : true;
  const x = rect ? Math.max(12, Math.min(innerWidth - 332, tall ? rect.left + 16 : rect.left)) : 12;
  // A tall region sits beside the card when there is room to its right, so the card covers none of it; with no
  // room, the card sits inside it at the bottom.
  const besideX = rect && tall && rect.right + 12 + 320 <= innerWidth - 12 ? rect.right + 12 : null;
  const cardStyle: React.CSSProperties = narrow || !rect
    ? { left: 12, right: 12, bottom: 76 }
    : besideX !== null
      ? { left: besideX, width: 320, top: Math.max(12, Math.min(rect.top, innerHeight - 220)) }
      : { left: x, width: 320, ...(tall ? { bottom: 24 } : below ? { top: rect.bottom + 12 } : { bottom: innerHeight - rect.top + 12 }) };
  // A region taller than the screen is outlined by the part that is on screen.
  const hole = rect && { left: rect.left - pad, top: Math.max(0, rect.top - pad), width: rect.width + pad * 2, height: Math.min(rect.height + pad * 2, innerHeight) };

  return (
    <div className="tour-root" onKeyDown={onKey}>
      <div className="tour-hole" style={hole ?? { left: 0, top: 0, width: 0, height: 0 }} aria-hidden="true" />
      <div ref={card} className="tour-card" role="dialog" aria-modal="true" aria-labelledby="jtour-h" aria-describedby="jtour-t" style={cardStyle}>
        <p className="t-label m-0" aria-live="polite">Step {at + 1} of {STEPS.length}</p>
        <h2 id="jtour-h" className="t-body m-0 mt-1 font-semibold text-ink-strong">{step.title}</h2>
        <p id="jtour-t" className="t-body m-0 mt-1">{step.text}</p>
        <div className="mt-3 flex items-center gap-2">
          <button type="button" className="btn ghost t-tab" onClick={end}>Skip</button>
          <span className="ml-auto" />
          <button type="button" className="btn t-tab" onClick={() => go(prev)} disabled={prev === null}>Back</button>
          <button type="button" className="btn primary t-tab" data-primary onClick={() => go(next)}>{next === null ? "Done" : "Next"}</button>
        </div>
      </div>
    </div>
  );
}
