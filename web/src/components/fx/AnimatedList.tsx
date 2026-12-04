// Modelled on React Bits' AnimatedList (github.com/DavidHDev/react-bits, MIT). Written here from scratch; see
// web/NOTICE. CSS only: each item rises in 40 ms after the one before (.list-in, --i), the first 8 at most.
import { Children, type ReactElement, type ReactNode } from "react";

/** An ordered list whose items enter one after another. Reduced motion: all at once. */
export function AnimatedList({ children, className = "", label }: { children: ReactNode; className?: string; label?: string }) {
  return (
    <ol className={`list-in m-0 list-none p-0 ${className}`} aria-label={label}>
      {Children.map(children, (c, i) => <li key={(c as ReactElement)?.key ?? i} style={{ ["--i" as string]: Math.min(i, 8) }}>{c}</li>)}
    </ol>
  );
}
