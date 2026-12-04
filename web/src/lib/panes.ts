/** Pane sizes the owner dragged, per view, kept in localStorage. Pure helpers: the DOM side is components/shell/Panes.tsx. */
export type PaneSizes = { list?: number; details?: number; dock?: number };
export const STEP = 16;
export const MIN = { list: 200, details: 240, dock: 120, stage: 360, stageH: 240 } as const;

const key = (view: string) => `wl.panes.${view}`;

export function loadSizes(view: string): PaneSizes {
  try {
    const raw = JSON.parse(localStorage.getItem(key(view)) ?? "{}") as Record<string, unknown>;
    const out: PaneSizes = {};
    for (const k of ["list", "details", "dock"] as const) {
      const v = raw[k];
      if (typeof v === "number" && Number.isFinite(v) && v > 0) out[k] = v;
    }
    return out;
  } catch { return {}; }
}

export function saveSizes(view: string, sizes: PaneSizes) {
  try {
    if (Object.keys(sizes).length === 0) localStorage.removeItem(key(view));
    else localStorage.setItem(key(view), JSON.stringify(sizes));
  } catch { /* private mode: sizes last for the session only */ }
}

/** A side column's width: at least its minimum, and leaving the stage its own minimum beside the other side column. */
export function clampSide(want: number, other: number, benchW: number, gutter: number, min: number): number {
  const max = benchW - other - MIN.stage - 2 * gutter;
  return Math.round(Math.max(min, Math.min(want, Math.max(min, max))));
}

/** The dock's height: at least its minimum, and leaving the stage its rows. */
export function clampDock(want: number, benchH: number, gutter: number): number {
  const max = benchH - MIN.stageH - gutter;
  return Math.round(Math.max(MIN.dock, Math.min(want, Math.max(MIN.dock, max))));
}
