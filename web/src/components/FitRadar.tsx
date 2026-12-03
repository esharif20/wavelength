import { useLayoutEffect, useRef, useState } from "react";
import type { Concept, Weights } from "../lib/types";
import { Radar, RADAR_H, RADAR_W } from "./Radar";

/**
 * The radar sized so its outer chips fit the panel: the ring takes what is left after ~130px of chip room
 * on each side, and the SVG overflows its own viewBox into that room.
 */
export function FitRadar({ room = 130, ...props }: { concepts: Concept[]; weights: Weights; onChange(w: Weights): void; onDragEnd?(w?: Weights): void; /** Chip room per side, px. */ room?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const [s, setS] = useState(0.4);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => setS(Math.max(0.3, Math.min(1, (el.clientWidth - room * 2) / 392)));
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, [room]);
  // Height covers the ring plus chips above and below it.
  const h = 392 * s + room + 20;
  return (
    <div ref={ref} className="relative w-full" style={{ height: h }}>
      <div className="absolute left-1/2 top-1/2" style={{ width: RADAR_W * s, height: RADAR_H * s, transform: "translate(-50%, -50%)" }}>
        <Radar {...props} scale={s} />
      </div>
    </div>
  );
}
