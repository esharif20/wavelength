// Modelled on React Bits' ShinyText (github.com/DavidHDev/react-bits, MIT). Written here from scratch; see
// web/NOTICE. Plain CSS: a light band moves across the text by background-position (.shiny in index.css).
import type { ReactNode } from "react";

/** Text with a light band sweeping across it `on` (twice, then still). Reduced motion: no sweep. */
export function ShinyText({ children, on = true }: { children: ReactNode; on?: boolean }) {
  return <span className={on ? "shiny" : undefined}>{children}</span>;
}
