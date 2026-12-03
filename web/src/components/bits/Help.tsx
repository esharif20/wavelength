import { useEffect, useId, useRef, useState, type ReactNode } from "react";

/**
 * The "?" beside a heading: the explanation a first-time user may want, kept off the page until asked for.
 * Opens on click (not hover, so it works by touch and keyboard); Escape or a click elsewhere closes it.
 */
export function Help({ label, children }: { label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const root = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false); };
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("pointerdown", away);
    document.addEventListener("keydown", esc);
    return () => { document.removeEventListener("pointerdown", away); document.removeEventListener("keydown", esc); };
  }, [open]);
  return (
    <span ref={root} className="help">
      <button type="button" className="help-btn" aria-expanded={open} aria-controls={id} aria-label={`About ${label}`} onClick={() => setOpen(!open)}>?</button>
      {open && <span id={id} role="note" className="help-pop t-meta">{children}</span>}
    </span>
  );
}

/**
 * A labelled fold: a section that stays one line until opened. `summary` sits beside the label while closed.
 * The body stays mounted when closed (hidden), so a form inside keeps what it is doing. `bare` drops the fold
 * (no button, always open); `force` holds it open, e.g. while an upload inside it is running.
 */
export function Fold({ label, summary, children, start = false, bare = false, force = false }: { label: string; summary?: ReactNode; children: ReactNode; start?: boolean; bare?: boolean; force?: boolean }) {
  const [toggled, setOpen] = useState(start);
  const open = toggled || force || bare;
  const id = useId();
  return (
    <div className={bare ? "flex flex-col" : "fold"}>
      {!bare && <button type="button" className="fold-btn" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!toggled)}>
        <span aria-hidden="true" className={`fold-chev ${open ? "is-open" : ""}`}>›</span>
        <span className="t-label">{label}</span>
        {summary && !open && <span className="t-meta truncate"><span className="sr-only">: </span>{summary}</span>}
      </button>}
      <div id={id} className={bare ? "flex flex-col" : "fold-body"} hidden={!open}>{children}</div>
    </div>
  );
}
