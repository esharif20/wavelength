// Cover v3 C2: steering in the margin, one paragraph at a time. Each paragraph after the opening gets a length thumb
// and a warmth/technical pad beside it. Nothing calls a model while a handle moves: a stop already written shows its
// ghost diff at once; hovering still on a stop (or pressing Enter) asks the fast model for it; releasing on a new stop
// puts it in, with Undo (and Esc). The opening has none: rewriting it from nothing is a first draft, on Gemini.
import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { snapDials, type Dials } from "../../lib/cover";
import type { Paragraph } from "../../lib/spaceship/writer";
import { wordDiff } from "../../lib/spaceship/worddiff";

/** Hovering still this long on a stop asks for it. */
export const HOVER_MS = 300;
/** The applied ghost (with Undo) stays this long. */
const APPLIED_MS = 8000;
const TRACK_PX = 64;
const PAD_PX = 48;
const BANDS = [0.17, 0.5, 0.83];

type Ghost = { i: number; old: string; next: string; state: "preview" | "applied" | "loading" | "none"; stop: Dials };

const same = (a: Dials, b: Dials) => a.warmth === b.warmth && a.technical === b.technical && a.length === b.length;
const band = (f: number) => BANDS[Math.max(0, Math.min(2, Math.floor(f * 3)))];

export function MarginHandles({ paras, column, width, base, cached, ask, apply }: {
  paras: Paragraph[];
  column: { left: number; right: number };
  /** The page's width (px): the handles sit right of the column, or inside its right edge when there is no room. */
  width: number;
  base: Dials;
  /** The paragraph at this stop, if it was written already (no call). */
  cached: (p: Paragraph, stop: Dials) => string | undefined;
  /** Asks the fast model for the paragraph at this stop (one call; refused when its share is spent). */
  ask: (p: Paragraph, stop: Dials, signal: AbortSignal) => Promise<string | undefined>;
  /** Puts `to` in place of the paragraph that reads `from` (found by its text near `near`: spans move as text changes). */
  apply: (from: string, to: string, near: number) => void;
}) {
  // The dials each paragraph is at (by its index), from the letter's base until a stop is put in.
  const [at, setAt] = useState<Record<number, Dials>>({});
  const [ghost, setGhost] = useState<Ghost | null>(null);
  const flying = useRef<AbortController | null>(null);
  const hover = useRef(0);
  const appliedTimer = useRef(0);
  const dialsOf = (i: number) => at[i] ?? snapDials(base);

  useEffect(() => () => { flying.current?.abort(); clearTimeout(hover.current); clearTimeout(appliedTimer.current); }, []);
  // A new letter (another pass) resets the paragraphs' dials.
  const first = paras[0]?.text;
  useEffect(() => { setAt({}); setGhost(null); }, [first]);

  /** Shows the stop: its cached text as a ghost diff, or nothing yet (no call). */
  const show = (i: number, stop: Dials, state: Ghost["state"] = "preview") => {
    const p = paras[i];
    if (!p) return;
    if (same(stop, dialsOf(i))) return setGhost((g) => (g?.state === "applied" ? g : null));
    const next = cached(p, stop);
    setGhost({ i, old: p.text, next: next ?? "", stop, state: next ? state : "none" });
  };

  /** Asks for the stop (hover dwell, Enter, or a release on an unwritten stop); `put` applies it once it arrives. */
  const fetchStop = (i: number, stop: Dials, put: boolean) => {
    const p = paras[i];
    if (!p || same(stop, dialsOf(i))) return;
    const have = cached(p, stop);
    if (have) return put ? putIn(i, stop, have) : setGhost({ i, old: p.text, next: have, stop, state: "preview" });
    flying.current?.abort();
    const ac = new AbortController();
    flying.current = ac;
    setGhost({ i, old: p.text, next: "", stop, state: "loading" });
    ask(p, stop, ac.signal).then((text) => {
      if (ac.signal.aborted) return;
      if (!text) return setGhost({ i, old: p.text, next: "", stop, state: "none" });
      if (put) putIn(i, stop, text);
      else setGhost({ i, old: p.text, next: text, stop, state: "preview" });
    }, () => !ac.signal.aborted && setGhost(null));
  };

  const putIn = (i: number, stop: Dials, text: string) => {
    const p = paras[i];
    if (!p) return;
    apply(p.text, text, p.start);
    setAt((a) => ({ ...a, [i]: stop }));
    setGhost({ i, old: p.text, next: text, stop, state: "applied" });
    clearTimeout(appliedTimer.current);
    appliedTimer.current = window.setTimeout(() => setGhost((g) => (g?.state === "applied" ? null : g)), APPLIED_MS);
  };

  const undo = () => {
    const g = ghost;
    const p = g && paras[g.i];
    if (!g || !p || g.state !== "applied") return;
    apply(g.next, g.old, p.start);
    setAt((a) => { const b = { ...a }; delete b[g.i]; return b; });
    setGhost(null);
  };

  useEffect(() => {
    if (!ghost) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      if (ghost.state === "applied") undo();
      else { flying.current?.abort(); setGhost(null); }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }); // eslint-disable-line react-hooks/exhaustive-deps

  // Where the handles go: right of the column when the page has room, else just inside its right edge.
  const x = Math.min(column.right + 16, width - (PAD_PX + 34));
  const g = ghost && paras[ghost.i];
  return (
    <div className="sp-margin">
      {paras.map((p, i) => i === 0 ? null : (
        <Handles key={p.start} p={p} x={x} dials={dialsOf(i)} index={i}
          onMove={(stop) => { clearTimeout(hover.current); show(i, stop); }}
          onHover={(stop) => { clearTimeout(hover.current); show(i, stop); hover.current = window.setTimeout(() => fetchStop(i, stop, false), HOVER_MS); }}
          onLeave={() => { clearTimeout(hover.current); }}
          onRelease={(stop) => { clearTimeout(hover.current); fetchStop(i, stop, true); }} />
      ))}
      {ghost && g && ghost.state !== "none" && (
        <div className="sp-ghost" role="status" data-state={ghost.state}
          style={{ transform: `translate(${Math.round(column.left)}px, ${Math.round(g.bottom + 6)}px)`, width: Math.round(column.right - column.left) }}>
          {ghost.state === "loading" ? <p className="sp-ghost-msg">writing this paragraph…</p> : (
            <p className="sp-ghost-diff">
              {wordDiff(ghost.state === "applied" ? ghost.old : g.text, ghost.next).map((part, k) => part.kind === "same"
                ? <span key={k}>{part.text} </span>
                : part.kind === "ins" ? <ins key={k}>{part.text} </ins> : <del key={k}>{part.text} </del>)}
            </p>
          )}
          <p className="sp-ghost-acts">
            {ghost.state === "applied" && <button type="button" className="btn ghost t-tab" onClick={undo}>Undo</button>}
            {ghost.state === "preview" && <button type="button" className="btn t-tab" onClick={() => putIn(ghost.i, ghost.stop, ghost.next)}>Use this</button>}
            <span className="t-meta">{ghost.state === "applied" ? "Put in. Esc undoes." : ghost.state === "preview" ? "Preview. Release on it, or Use this; Esc closes." : ""}</span>
          </p>
        </div>
      )}
    </div>
  );
}

/** One paragraph's handles: the length thumb (down is longer) and the pad (right is warmer, down more technical). */
function Handles({ p, x, dials, index, onMove, onHover, onLeave, onRelease }: {
  p: Paragraph; x: number; dials: Dials; index: number;
  onMove: (stop: Dials) => void; onHover: (stop: Dials) => void; onLeave: () => void; onRelease: (stop: Dials) => void;
}) {
  const thumb = useRef<HTMLSpanElement>(null);
  const dot = useRef<HTMLSpanElement>(null);
  const drag = useRef<{ stop: Dials; moved: boolean } | null>(null);
  const [kb, setKb] = useState<Dials | null>(null);
  const shown = kb ?? dials;

  const lengthAt = (e: ReactPointerEvent, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    // A box with no size (jsdom, a collapsed page) reads as the middle, never NaN.
    const f = r.height ? Math.max(0, Math.min(1, (e.clientY - r.top) / r.height)) : 0.5;
    return { stop: { ...dials, length: Math.round(f * 10) / 10 }, f };
  };
  const padAt = (e: ReactPointerEvent, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    const fx = r.width ? Math.max(0, Math.min(0.999, (e.clientX - r.left) / r.width)) : 0.5, fy = r.height ? Math.max(0, Math.min(0.999, (e.clientY - r.top) / r.height)) : 0.5;
    return { stop: { ...dials, warmth: band(fx), technical: band(fy) }, fx, fy };
  };
  // The thumb and dot move by transform on every pointer move (no React render); React hears a stop only when it changes.
  const place = (stop: Dials, fy?: number, fx?: number, fyPad?: number) => {
    if (thumb.current) thumb.current.style.transform = `translateY(${Math.round((fy ?? stop.length) * (TRACK_PX - 12))}px)`;
    if (dot.current) dot.current.style.transform = `translate(${Math.round((fx ?? (BANDS.indexOf(stop.warmth) + 0.5) / 3) * PAD_PX - 5)}px, ${Math.round((fyPad ?? (BANDS.indexOf(stop.technical) + 0.5) / 3) * PAD_PX - 5)}px)`;
  };
  useEffect(() => place(shown)); // eslint-disable-line react-hooks/exhaustive-deps

  const handlers = (pick: (e: ReactPointerEvent, el: HTMLElement) => { stop: Dials; f?: number; fx?: number; fy?: number }) => ({
    onPointerDown: (e: ReactPointerEvent<HTMLElement>) => {
      e.stopPropagation();
      e.currentTarget.setPointerCapture?.(e.pointerId);
      const { stop } = pick(e, e.currentTarget);
      drag.current = { stop, moved: false };
      onMove(stop);
    },
    onPointerMove: (e: ReactPointerEvent<HTMLElement>) => {
      e.stopPropagation();
      const got = pick(e, e.currentTarget);
      if (!drag.current) return onHover(got.stop);
      if ("f" in got) place(got.stop, got.f); else place(got.stop, undefined, got.fx, got.fy);
      if (!same(got.stop, drag.current.stop)) { drag.current = { stop: got.stop, moved: true }; onMove(got.stop); }
    },
    onPointerUp: (e: ReactPointerEvent<HTMLElement>) => {
      e.stopPropagation();
      const d = drag.current;
      drag.current = null;
      if (d) onRelease(d.stop);
      place(dials);
    },
    onPointerCancel: () => { drag.current = null; place(dials); },
    onPointerLeave: () => { if (!drag.current) onLeave(); },
  });

  // Keys: arrows move the stop (a ghost if it is written), Enter puts it in, Escape goes back.
  const key = (axis: "length" | "pad") => (e: React.KeyboardEvent) => {
    const cur = kb ?? dials;
    const step = (k: "warmth" | "technical", d: number) => BANDS[Math.max(0, Math.min(2, BANDS.indexOf(cur[k]) + d))];
    let next: Dials | null = null;
    if (axis === "length" && (e.key === "ArrowDown" || e.key === "ArrowUp")) next = { ...cur, length: Math.max(0, Math.min(1, Math.round((cur.length + (e.key === "ArrowDown" ? 0.1 : -0.1)) * 10) / 10)) };
    if (axis === "pad" && e.key.startsWith("Arrow")) next = e.key === "ArrowLeft" || e.key === "ArrowRight" ? { ...cur, warmth: step("warmth", e.key === "ArrowRight" ? 1 : -1) } : { ...cur, technical: step("technical", e.key === "ArrowDown" ? 1 : -1) };
    if (next) { e.preventDefault(); setKb(next); onMove(next); return; }
    if (e.key === "Enter" && kb) { e.preventDefault(); onRelease(kb); setKb(null); }
  };

  const top = Math.round(p.top);
  return (
    <div className="sp-handles" style={{ transform: `translate(${Math.round(x)}px, ${top}px)` }} data-para={index}>
      <div className="sp-thumb" role="slider" tabIndex={0} aria-label={`Length of paragraph ${index + 1}`} aria-orientation="vertical"
        aria-valuemin={0} aria-valuemax={10} aria-valuenow={Math.round(shown.length * 10)} onKeyDown={key("length")} onBlur={() => setKb(null)}
        {...handlers((e, el) => { const r = lengthAt(e, el); return { stop: r.stop, f: r.f }; })}>
        <span ref={thumb} aria-hidden="true" />
      </div>
      <div className="sp-pad" role="slider" tabIndex={0} aria-label={`Tone of paragraph ${index + 1}: left formal, right warm; up plain, down technical`}
        aria-valuetext={`warmth ${BANDS.indexOf(shown.warmth) + 1} of 3, technical ${BANDS.indexOf(shown.technical) + 1} of 3`} onKeyDown={key("pad")} onBlur={() => setKb(null)}
        {...handlers((e, el) => { const r = padAt(e, el); return { stop: r.stop, fx: r.fx, fy: r.fy }; })}>
        <span ref={dot} aria-hidden="true" />
      </div>
    </div>
  );
}
