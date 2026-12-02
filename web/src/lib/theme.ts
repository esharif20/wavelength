import { useEffect, useState } from "react";

export type Theme = "light" | "dark";

export const currentTheme = (): Theme => (document.documentElement.dataset.theme === "dark" ? "dark" : "light");

/** Re-renders when <html data-theme> changes, so canvas and JS-coloured parts can re-read tokens. */
export function useTheme(): Theme {
  const [t, setT] = useState<Theme>(currentTheme);
  useEffect(() => {
    const mo = new MutationObserver(() => setT(currentTheme()));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => mo.disconnect();
  }, []);
  return t;
}

/** A token's computed value, for components that parse colours (hex) instead of taking var(). */
export function tokenValue(name: string, fallback: string): string {
  if (typeof getComputedStyle !== "function") return fallback;
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
}

export function useToken(name: string, fallback: string): string {
  const theme = useTheme();
  const [v, setV] = useState(() => tokenValue(name, fallback));
  useEffect(() => setV(tokenValue(name, fallback)), [theme, name, fallback]);
  return v;
}

export function setTheme(next: Theme, from?: { x: number; y: number }) {
  const apply = () => {
    document.documentElement.dataset.theme = next;
    localStorage.setItem("wl-theme", next);
  };
  const reduce = matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  const doc = document as Document & { startViewTransition?: (cb: () => void) => { ready: Promise<void> } };
  if (!doc.startViewTransition || reduce) return apply();
  // Transitions off during the swap so every token changes in the same frame (PE's circle reveal).
  document.documentElement.classList.add("theme-swap");
  const vt = doc.startViewTransition(apply);
  const x = from?.x ?? innerWidth - 40, y = from?.y ?? 28;
  const r = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y));
  vt.ready.then(() => {
    document.documentElement.animate(
      { clipPath: [`circle(0 at ${x}px ${y}px)`, `circle(${r}px at ${x}px ${y}px)`] },
      { duration: 650, easing: "cubic-bezier(.16,1,.3,1)", pseudoElement: "::view-transition-new(root)" },
    );
  }).finally(() => setTimeout(() => document.documentElement.classList.remove("theme-swap"), 700));
}

export function useReducedMotionPref(): boolean {
  const [r, setR] = useState(() => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches);
  useEffect(() => {
    if (typeof matchMedia !== "function") return;
    const m = matchMedia("(prefers-reduced-motion: reduce)");
    const f = () => setR(m.matches);
    m.addEventListener?.("change", f);
    return () => m.removeEventListener?.("change", f);
  }, []);
  return r;
}
