// Sounds for the plain controls of Search, Queue and Profile (buttons, links, selects, toggles): one handler on the
// view's root instead of a call in every onClick. Gated by the header toggle through cue(); nothing plays on load,
// and at most one sound per 60 ms (a click that also bubbles through a labelled control makes one sound, not two).
import { useMemo, useRef, type SyntheticEvent } from "react";
import { useSteerSound } from "./useSteerSound";

const CONTROL = "button, a[href], select, [role=tab], [role=switch], input[type=checkbox], input[type=radio], summary";
const GAP_MS = 60;

/** Which sound a control makes, from what it says: undoing, accepting, or just moving around. */
export function kindOf(el: Element): "removed" | "keep" | "tab" {
  const t = `${el.getAttribute("aria-label") ?? ""} ${el.textContent ?? ""}`.trim().toLowerCase();
  if (/^(remove|delete|dismiss|skip|clear|undo|drop|stop|×)/.test(t)) return "removed";
  if (el.classList.contains("primary") || /^(confirm|add|watch|keep|save|propose|connect|apply|mark applied|check|search)/.test(t)) return "keep";
  return "tab";
}

export function useClickCue() {
  const snd = useSteerSound();
  const last = useRef(0);
  return useMemo(() => {
    const play = (e: SyntheticEvent) => {
      const el = (e.target as Element | null)?.closest?.(CONTROL);
      if (!el || (el as HTMLButtonElement).disabled || el.getAttribute("aria-disabled") === "true") return;
      const now = performance.now();
      if (now - last.current < GAP_MS) return;
      last.current = now;
      const x = innerWidth / 2;
      const k = kindOf(el);
      if (k === "removed") snd.removed(x); else if (k === "keep") snd.keep(x); else snd.tab(0, x);
    };
    return { onClickCapture: play, onChangeCapture: play };
  }, [snd]);
}
