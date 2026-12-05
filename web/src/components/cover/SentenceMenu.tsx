// Cover v6: the sentence tools off the main surface. A right-click on a sentence opens this small menu at the pointer:
// Lock (or Unlock), Swap evidence, Versions and Emphasise. Esc, a press outside or a choice closes it.
import { useEffect, useRef } from "react";

export interface SentenceMenuProps {
  x: number;
  y: number;
  locked: boolean;
  onLock: () => void;
  onSwap?: () => void;
  onVersions?: () => void;
  onEmphasise?: () => void;
  onClose: () => void;
}

export function SentenceMenu({ x, y, locked, onLock, onSwap, onVersions, onEmphasise, onClose }: SentenceMenuProps) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    ref.current?.querySelector<HTMLButtonElement>("button")?.focus();
    const away = (e: PointerEvent) => { if (!ref.current?.contains(e.target as Node)) onClose(); };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.preventDefault(); onClose(); return; }
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      e.preventDefault();
      const items = [...(ref.current?.querySelectorAll<HTMLButtonElement>("button") ?? [])];
      const i = items.indexOf(document.activeElement as HTMLButtonElement);
      items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
    };
    window.addEventListener("pointerdown", away, true);
    window.addEventListener("keydown", key, true);
    return () => { window.removeEventListener("pointerdown", away, true); window.removeEventListener("keydown", key, true); };
  }, [onClose]);
  const item = (label: string, act: () => void) => (
    <button type="button" role="menuitem" className="btn ghost t-tab justify-start" onClick={() => { onClose(); act(); }}>{label}</button>
  );
  return (
    <div ref={ref} role="menu" aria-label="Sentence" className="sp-ctx ov" style={{ left: Math.round(x), top: Math.round(y) }}>
      {item(locked ? "Unlock" : "Lock", onLock)}
      {onSwap && item("Swap evidence", onSwap)}
      {onVersions && item("Versions", onVersions)}
      {onEmphasise && item("Emphasise", onEmphasise)}
    </div>
  );
}
