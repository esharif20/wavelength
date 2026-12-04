// Modelled on React Bits' TextType (github.com/DavidHDev/react-bits, MIT). Written here from scratch; see
// web/NOTICE. One timer that writes the span's text, no re-render per character.
import { useEffect, useRef } from "react";
import { useReducedMotionPref } from "../../lib/theme";

/** `text` typed in at `ms` per character, once per text. Reduced motion: shown whole. */
export function TextType({ text, ms = 24, className }: { text: string; ms?: number; className?: string }) {
  const el = useRef<HTMLSpanElement>(null);
  const reduce = useReducedMotionPref();
  useEffect(() => {
    const node = el.current;
    if (!node) return;
    if (reduce) { node.textContent = text; return; }
    let n = 0;
    node.textContent = "";
    const t = window.setInterval(() => {
      n += 1;
      node.textContent = text.slice(0, n);
      if (n >= text.length) window.clearInterval(t);
    }, ms);
    return () => window.clearInterval(t);
  }, [text, ms, reduce]);
  return <span className={className}><span ref={el} aria-hidden="true">{text}</span><span className="sr-only">{text}</span></span>;
}
