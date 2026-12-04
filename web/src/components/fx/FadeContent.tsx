// Modelled on React Bits' FadeContent (github.com/DavidHDev/react-bits, MIT). Written here from scratch; see
// web/NOTICE. CSS only (.fade-in in index.css): opacity and a small rise, so a swap stays on the compositor.
import type { ReactNode } from "react";

/** Its children fade and rise in each time `k` changes (a new job). Reduced motion: they appear. */
export function FadeContent({ k, children, className = "" }: { k: string; children: ReactNode; className?: string }) {
  return <div key={k} className={`fade-in ${className}`}>{children}</div>;
}
