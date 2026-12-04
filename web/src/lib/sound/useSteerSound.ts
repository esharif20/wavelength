// The Jobs page's sounds in one place, so views never call play() directly (.tsf/research/jobs-design.md §1).
// Every cue goes through cue(), which is off unless the header's sound toggle is on.
import { useMemo, useRef } from "react";
import type { Weights } from "../types";
import { sounds } from "./sounds";

/** How far a spoke moves between ticks while dragged. */
const TICK = 0.05;

export interface SteerSound {
  /** A spoke moved: a tick for each 0.05 it crosses, pitched by its weight. */
  spoke(w: Weights, x: number): void;
  /** A spoke was taken. */
  grab(x: number): void;
  /** The drag ended; `moved` when the list order changed. */
  release(moved: boolean, x: number): void;
  added(x: number): void;
  removed(x: number): void;
  tab(index: number, x: number): void;
  keep(x: number): void;
  skip(x: number): void;
  /** The Cover note or Tailor CV writer opened. */
  writer(x: number): void;
  /** A keyboard step on a dial, as a mouse crossing would sound. */
  dialStep(frac: number, x: number): void;
}

export function useSteerSound(): SteerSound {
  // The bucket each spoke last ticked at; a drag that ends clears it.
  const last = useRef<Record<string, number>>({});
  return useMemo<SteerSound>(() => ({
    spoke(w, x) {
      for (const [id, v] of Object.entries(w)) {
        const b = Math.round(v / TICK);
        const was = last.current[id];
        last.current[id] = b;
        if (was !== undefined && was !== b) sounds.step(Math.min(4, Math.round(Math.abs(v) * 8)), 4, x);
      }
    },
    grab: (x) => sounds.latch(true, x),
    release(moved, x) {
      last.current = {};
      sounds.latch(false, x);
      if (moved) sounds.ladderReady(x);
    },
    added: (x) => sounds.spawn(x),
    removed: (x) => sounds.remove(x),
    tab: (i, x) => sounds.sector(i, x),
    keep: (x) => sounds.ladderReady(x),
    skip: (x) => sounds.remove(x),
    writer: (x) => sounds.spawn(x),
    dialStep: (frac, x) => sounds.step(Math.round(Math.min(1, Math.max(0, frac)) * 4), 4, x),
  }), []);
}
