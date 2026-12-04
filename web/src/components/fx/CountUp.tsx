// Modelled on React Bits' CountUp (github.com/DavidHDev/react-bits, MIT). Written here from scratch; see
// web/NOTICE. Rewritten without its motion dependency: one rAF loop that writes the span's text, so a count never
// re-renders React.
import { useEffect, useRef } from "react";
import { useReducedMotionPref } from "../../lib/theme";

/** A number that counts from where it was to `to` over `ms`, easing out. Reduced motion: it jumps. */
export function CountUp({ to, decimals = 2, ms = 600, className, prefix = "", suffix = "" }: {
  to: number; decimals?: number; ms?: number; className?: string; prefix?: string; suffix?: string;
}) {
  const el = useRef<HTMLSpanElement>(null);
  const from = useRef<number | null>(null);
  const reduce = useReducedMotionPref();
  const fmt = (v: number) => `${prefix}${v.toFixed(decimals)}${suffix}`;
  useEffect(() => {
    const node = el.current;
    if (!node) return;
    const start = from.current ?? 0;
    from.current = to;
    if (reduce || start === to || typeof requestAnimationFrame !== "function") { node.textContent = fmt(to); return; }
    const t0 = performance.now();
    let raf = 0;
    const tick = (t: number) => {
      const k = Math.min(1, (t - t0) / ms);
      const e = 1 - (1 - k) ** 3;
      node.textContent = fmt(start + (to - start) * e);
      if (k < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [to, reduce]); // eslint-disable-line react-hooks/exhaustive-deps
  // The final value is the server-rendered and screen-reader text; the loop only changes what is drawn.
  return <span ref={el} className={className}>{fmt(to)}</span>;
}
