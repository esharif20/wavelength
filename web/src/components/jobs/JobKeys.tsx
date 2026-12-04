import { Fragment, useEffect, useRef } from "react";
import { Close } from "../shell/Icons";

const KEYS: [string, string][] = [["J", "Next job"], ["K", "Previous job"], ["1", "Steer"], ["2", "Why it fits"], ["3", "Write note"], ["?", "This sheet"], ["Esc", "Close"]];

/** Keys on the Jobs page. Off while `off` (the writer is open), in a text field, or with a modifier held. */
export function useJobKeys({ off, ids, current, onSelect, onTab, onKeys }: {
  off: boolean; ids: string[]; current: string | null; onSelect(id: string): void; onTab(n: 0 | 1 | 2): void; onKeys(): void;
}) {
  // The latest props, so the listener is added once.
  const at = useRef({ off, ids, current, onSelect, onTab, onKeys });
  at.current = { off, ids, current, onSelect, onTab, onKeys };
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const a = at.current;
      if (a.off || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
      const t = e.target as HTMLElement | null;
      if (t?.closest?.("input, textarea, select, [contenteditable=true], [role=slider], [role=dialog]")) return;
      const k = e.key.toLowerCase();
      if (k === "j" || k === "k") {
        if (!a.ids.length) return;
        const i = a.current ? a.ids.indexOf(a.current) : -1;
        const n = i < 0 ? 0 : Math.min(a.ids.length - 1, Math.max(0, i + (k === "j" ? 1 : -1)));
        e.preventDefault();
        if (a.ids[n] !== a.current) a.onSelect(a.ids[n]);
      } else if (k === "1" || k === "2" || k === "3") {
        e.preventDefault();
        a.onTab((Number(k) - 1) as 0 | 1 | 2);
      } else if (e.key === "?") {
        e.preventDefault();
        a.onKeys();
      }
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, []);
}

/** The shortcut sheet (?): a modal list of the page's keys; Esc or a click outside closes it. */
export function KeysSheet({ onClose }: { onClose(): void }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    box.current?.focus();
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape" || e.key === "?") { e.preventDefault(); onClose(); } };
    window.addEventListener("keydown", esc);
    return () => { window.removeEventListener("keydown", esc); prev?.focus?.(); };
  }, [onClose]);
  return (
    <div className="keys-sheet" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="keys-title" tabIndex={-1} className="ov">
        <div className="ov-head">
          <h2 id="keys-title" className="ov-eyebrow m-0">Keyboard</h2>
          <button type="button" className="btn icon" aria-label="Close" onClick={onClose}><Close /></button>
        </div>
        <dl className="kv">
          {KEYS.map(([k, what]) => <Fragment key={k}><dt><kbd>{k}</kbd></dt><dd>{what}</dd></Fragment>)}
        </dl>
      </div>
    </div>
  );
}
