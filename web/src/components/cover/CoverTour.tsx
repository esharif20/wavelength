// Owner 10:40 item 6: "as a user it doesn't really explain how to use it". A short tour on the first open of a written
// letter (and from the "?" in the writer's toolbar): one sentence per step, each pointing at the real element. It is
// a small card, not a modal: the page stays usable, Skip tour ends it, and its keys work only while it has focus.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { sounds as cues } from "../../lib/spaceship/sounds";

const KEY = "wl.cover.tour";

export interface TourStep { at: string; text: string }
export const TOUR_STEPS: TourStep[] = [
  { at: ".sp-text", text: "Select a few words, or a phrase in the ad, and the letter is rewritten around them." },
  { at: ".sp-reqmap", text: "The Requirement map: what the job asks for, each line linked to the sentence that answers it." },
  { at: ".sp-main", text: "Hold the circle for directions the rest of the paragraph could take; swing out to pick one." },
  { at: '[data-chip="endings"]:not([hidden])', text: "Endings: other ways to finish the sentence at the circle. Point at one to see it in place." },
  { at: ".sp-text", text: "Changed your mind? Esc puts the last rewrite back." },
];

export function seenTour() {
  try { return localStorage.getItem(KEY) === "done"; } catch { return true; }
}
function markSeen() {
  try { localStorage.setItem(KEY, "done"); } catch { /* this visit only */ }
}

type Spot = { ring: { left: number; top: number; width: number; height: number }; card: { left: number; top: number } };
const CARD_W = 300;

/** Where the ring and the card go for `el`: the card beside the target's top, kept on screen. */
function spotOf(el: Element): Spot {
  const r = el.getBoundingClientRect();
  const ring = { left: r.left - 4, top: r.top - 4, width: r.width + 8, height: Math.min(r.height, innerHeight - r.top) + 8 };
  const right = r.right + 12 + CARD_W <= innerWidth;
  const left = right ? r.right + 12 : Math.max(8, Math.min(r.left, innerWidth - CARD_W - 8));
  // A tall target (the letter) is pointed at near its top; a small one from beside or just below it.
  const top = right ? Math.max(8, r.top) : Math.min(r.top + Math.min(r.height, 60) + 12, innerHeight - 140);
  return { ring, card: { left, top: Math.max(8, Math.min(top, innerHeight - 140)) } };
}

/** `focus`: opened by the owner ("?"), so its keys are ready; the first-open tour leaves focus where it is. */
export function CoverTour({ root, open, focus = false, onClose }: { root: () => HTMLElement | null; open: boolean; focus?: boolean; onClose: () => void }) {
  const [k, setK] = useState(0);
  const [spot, setSpot] = useState<Spot | null>(null);
  const next = useRef<HTMLButtonElement>(null);
  // The steps whose element is on the page now (no map without the job's themes, no Endings chip while writing).
  const steps = () => TOUR_STEPS.filter((s) => root()?.querySelector(s.at));

  useEffect(() => { if (open) setK(0); }, [open]);
  // Next takes focus once the card is up, when the owner asked for the tour or has stepped on.
  const shown = open && !!spot;
  useEffect(() => { if (shown && (focus || k > 0)) next.current?.focus({ preventScroll: true }); }, [shown, k, focus]);
  useLayoutEffect(() => {
    if (!open) return;
    const list = steps(), step = list[k], el = step && root()?.querySelector(step.at);
    if (!el) { setSpot(null); return; }
    let f = 0;
    const put = () => { f = 0; setSpot(spotOf(el)); };
    put();
    const again = () => { if (!f) f = requestAnimationFrame(put); };
    addEventListener("scroll", again, { passive: true, capture: true });
    addEventListener("resize", again, { passive: true });
    return () => { cancelAnimationFrame(f); removeEventListener("scroll", again, { capture: true }); removeEventListener("resize", again); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, k]);

  if (!open || !spot) return null;
  // The card is portalled to the body (a transformed ancestor would move a fixed card); the writer's colours are
  // scoped to it (.sp), so the few the card uses come along.
  const cs = root() ? getComputedStyle(root()!) : null;
  const vars = Object.fromEntries(["--bg", "--hot", "--ink-3", "--ink-4", "--panel"].map((v) => [v, cs?.getPropertyValue(v) || undefined]).filter(([, x]) => x)) as React.CSSProperties;
  const list = steps(), step = list[k];
  if (!step) return null;
  const x = () => spot.card.left;
  const end = (finished: boolean) => { markSeen(); (finished ? cues.accept : cues.reject)(x()); onClose(); };
  const go = (d: number) => {
    const n = k + d;
    if (n >= list.length) return end(true);
    if (n < 0) return;
    cues.boxHop(x());
    setK(n);
  };
  return createPortal(
    <>
      <div className="sp-tour-ring" aria-hidden="true" style={{ ...vars, ...spot.ring }} />
      <div className="sp-tour" role="dialog" aria-label="How to use the cover note" style={{ ...vars, ...spot.card }}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") { e.preventDefault(); go(1); }
          else if (e.key === "ArrowLeft") { e.preventDefault(); go(-1); }
          else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); end(false); }
        }}>
        <p className="t-body m-0">{step.text}</p>
        <div className="sp-tour-foot">
          <span className="t-meta">{k + 1} of {list.length}</span>
          <button type="button" className="linkbtn t-meta" onClick={() => end(false)}>Skip tour</button>
          {k > 0 && <button type="button" className="btn ghost t-tab" onClick={() => go(-1)}>Back</button>}
          <button ref={next} type="button" className="btn t-tab" onClick={() => go(1)}>{k + 1 < list.length ? "Next" : "Done"}</button>
        </div>
      </div>
    </>,
    document.body,
  );
}
