import { useCallback, useEffect, useState } from "react";

export const TOUR = [
  { id: "describe", title: "Describe", text: "Say what you want in a sentence." },
  { id: "steer", title: "Steer", text: "Drag a spoke toward a Concept, or inward to push it away." },
  { id: "bar", title: "Set the bar", text: "Everything above the bar is delivered. Move it." },
  { id: "follow", title: "Follow one home", text: "Pin an item and watch its trip, timed at every hop." },
  { id: "brief", title: "Read the briefing", text: "A small model summarises your items. Drag while it writes." },
] as const;
export type TourId = (typeof TOUR)[number]["id"];

const KEY = "wl-tour";
const EVT = "wl-tour-change";

function read(): TourId[] {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
}

/** Tour progress in localStorage, shared by every component that shows it (top bar card, list, callout). */
export function useTour() {
  const [done, setDone] = useState<TourId[]>(read);
  useEffect(() => {
    const f = () => setDone(read());
    addEventListener(EVT, f);
    addEventListener("storage", f);
    return () => { removeEventListener(EVT, f); removeEventListener("storage", f); };
  }, []);
  const mark = useCallback((id: TourId) => {
    const cur = read();
    if (cur.includes(id)) return;
    localStorage.setItem(KEY, JSON.stringify([...cur, id]));
    dispatchEvent(new Event(EVT));
  }, []);
  const current = TOUR.findIndex((s) => !done.includes(s.id));
  return { done, mark, current: current < 0 ? TOUR.length : current };
}
