// Cover v3 C2+C3: the margin acts on the job's axes, one paragraph at a time. Each paragraph after the opening has two
// handles for the top-ranked axis: lean toward, lean away. Hovering still on "toward" previews it (the only preview:
// the top axis, one direction); a press puts it in. Nothing is asked while anything moves. The ghost under a paragraph
// shows the word diff (flipped words underlined), a refusal and its reason, or Undo. The rule beside a paragraph marks
// what a hovered axis would rewrite. The opening has no handles: rewriting it from nothing is a first draft.
import { useEffect, useRef } from "react";
import type { CoverAxis } from "../../lib/cover";
import type { Paragraph } from "../../lib/spaceship/writer";
import { wordDiff } from "../../lib/spaceship/worddiff";

/** The page's own pointer handlers (drag the knob) sit on .sp-page, natively, so React's stopPropagation is too late:
 *  a press on the card stops at the card. Stable, so it runs once per mount. */
export function keepPointer(el: HTMLElement | null) {
  for (const t of ["pointerdown", "pointermove", "pointerup"]) el?.addEventListener(t, (e) => e.stopPropagation());
}

/** The ghost shows the flipped words with a few words either side; long unchanged runs fold to "…", so a lean on a
 *  long paragraph stays a short card instead of a second copy of the letter. */
export function folded(old: string, next: string, keep = 4) {
  const parts = wordDiff(old, next);
  return parts.map((p, k) => {
    if (p.kind !== "same") return p;
    const w = p.text.split(/\s+/).filter(Boolean);
    const head = k > 0 ? keep : 0, tail = k < parts.length - 1 ? keep : 0;
    if (w.length <= head + tail + 2) return p;
    return { ...p, text: [...w.slice(0, head), "…", ...w.slice(w.length - tail)].join(" ") };
  });
}

/** Hovering still this long on "toward" previews the lean (cover v4 E2: a pass-over never asks the model). */
export const HOVER_MS = 400;

export type Ghost = {
  /** The paragraph (index among the letter's paragraphs). */
  i: number;
  state: "loading" | "preview" | "applied" | "refused";
  old: string;
  next?: string;
  reason?: string;
  axis: number;
  pull: number;
};

export function MarginHandles({ paras, column, width, top, away, ghost, ruleFor, onLean, onUndo, onClose }: {
  paras: Paragraph[];
  column: { left: number; right: number };
  width: number;
  /** The top-ranked axis (the handles act on it), or null while the axes are unknown. */
  top: CoverAxis | null;
  /** Paragraphs with some of the top axis's theme to remove: only they offer "away" (signal check consequence 1). */
  away: (i: number) => boolean;
  ghost: Ghost | null;
  /** The paragraph a hovered axis would rewrite: a rule beside it. */
  ruleFor: number | null;
  /** Lean paragraph `i` on the top axis; `preview` asks without putting it in. */
  onLean: (i: number, pull: number, preview: boolean) => void;
  onUndo: () => void;
  onClose: () => void;
}) {
  const hover = useRef(0);
  useEffect(() => () => clearTimeout(hover.current), []);
  useEffect(() => {
    if (!ghost) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      if (ghost.state === "applied") onUndo(); else onClose();
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [ghost, onUndo, onClose]);

  const x = Math.min(column.right + 16, width - 72);
  const rule = ruleFor !== null ? paras[ruleFor] : undefined;
  return (
    <div className="sp-margin">
      {rule && <span className="sp-rule" aria-hidden="true"
        style={{ transform: `translate(${Math.round(column.left - 12)}px, ${Math.round(rule.top)}px)`, height: Math.round(rule.bottom - rule.top) }} />}
      {top && paras.map((p, i) => i === 0 ? null : (
        <div key={p.start} ref={keepPointer} className="sp-handles" style={{ transform: `translate(${Math.round(x)}px, ${Math.round(p.top)}px)` }} data-para={i}>
          <button type="button" className="sp-lean" data-dir="+" aria-label={`Lean paragraph ${i + 1} toward ${top.label}`}
            onPointerDown={(e) => e.stopPropagation()}
            onPointerEnter={() => { clearTimeout(hover.current); hover.current = window.setTimeout(() => onLean(i, 0.5, true), HOVER_MS); }}
            onPointerLeave={() => clearTimeout(hover.current)}
            onClick={() => { clearTimeout(hover.current); onLean(i, 0.5, false); }}>+</button>
          {away(i) && <button type="button" className="sp-lean" data-dir="-" aria-label={`Lean paragraph ${i + 1} away from ${top.label}`}
            onPointerDown={(e) => e.stopPropagation()}
            onClick={() => onLean(i, -0.5, false)}>−</button>}
        </div>
      ))}
    </div>
  );
}


/**
 * Cover v4 F: the lean's preview, its result or its refusal, in the side panel beside the letter. It was drawn over
 * the text under the paragraph; nothing is drawn over the letter now.
 */
export function GhostPanel({ ghost, onUse, onUndo, onClose }: { ghost: Ghost; onUse: () => void; onUndo: () => void; onClose: () => void }) {
  return (
    <section className="ov sp-ghost" role="status" aria-label="Paragraph rewrite" data-state={ghost.state}>
      <h3 className="ov-eyebrow m-0">Paragraph {ghost.i + 1}</h3>
      {ghost.state === "loading" ? <p className="sp-ghost-msg">rewriting this paragraph…</p>
        : ghost.state === "refused" ? <p className="sp-ghost-msg">Not rewritten: {ghost.reason}.</p>
        : (
          <p className="sp-ghost-diff">
            {folded(ghost.old, ghost.next ?? "").map((part, k) => part.kind === "same"
              ? <span key={k}>{part.text} </span>
              : part.kind === "ins" ? <ins key={k}>{part.text} </ins> : <del key={k}>{part.text} </del>)}
          </p>
        )}
      <p className="sp-ghost-acts">
        {ghost.state === "applied" && <button type="button" className="btn ghost t-tab" onClick={onUndo}>Undo</button>}
        {ghost.state === "preview" && <button type="button" className="btn t-tab" onClick={onUse}>Use this</button>}
        {ghost.state !== "loading" && ghost.state !== "applied" && <button type="button" className="btn ghost t-tab" onClick={onClose}>Close</button>}
        <span className="t-meta">{ghost.state === "applied" ? "Put in. Esc undoes." : ghost.state === "preview" ? "Preview. Esc closes." : ""}</span>
      </p>
    </section>
  );
}
