import { useEffect, useState } from "react";

/** Two Radars on one engine. Each owns its views; the shell shows the current Radar's views only. */
export const RADARS = ["job", "research"] as const;
export type Radar = (typeof RADARS)[number];
export const RADAR_LABEL: Record<Radar, string> = { job: "Job", research: "Research" };
export const RADAR_VIEWS = {
  research: ["steer", "inspect", "lab", "briefing"],
  job: ["jobs", "search", "queue", "profile"],
} as const;

/** #/capture?u=&t=&s= is the bookmarklet and share-target landing (JR-36); it has no nav link either. */
/** #/tailor/<event id> opens the Job workbench on that job's Tailor tab; it has no nav link of its own. */
export const VIEWS = [...RADAR_VIEWS.research, ...RADAR_VIEWS.job, "tailor", "capture"] as const;
export type View = (typeof VIEWS)[number];
export const VIEW_LABEL: Record<View, string> = {
  steer: "Steer", inspect: "Inspect", lab: "Lab", briefing: "Briefing",
  jobs: "Jobs", search: "Search", queue: "Queue", tailor: "Tailor", capture: "Capture", profile: "Profile",
};
export const radarOf = (v: View): Radar => ((RADAR_VIEWS.job as readonly string[]).includes(v) || v === "tailor" || v === "capture" ? "job" : "research");

export interface Route { view: View; arg?: string; /** Query string inside the hash, e.g. #/capture?u=... */ query?: Record<string, string> }

/** Views are pages, so they are hash links: #/steer, #/inspect/<delivery id>, #/jobs, #/tailor/<event id>. */
export function parseHash(hash: string): Route {
  // The query goes first: its values may hold raw slashes that would otherwise split into the arg.
  const [path, ...q] = hash.replace(/^#/, "").split("?");
  const query = q.length ? Object.fromEntries(new URLSearchParams(q.join("?"))) : undefined;
  const [, v, ...rest] = path.split("/");
  const view = (VIEWS as readonly string[]).includes(v) ? (v as View) : "steer";
  const arg = rest.length ? decodeURIComponent(rest.join("/")) : undefined;
  return { view, ...(arg ? { arg } : {}), ...(query ? { query } : {}) };
}

export const href = (view: View, arg?: string) => `#/${view}${arg ? "/" + encodeURIComponent(arg) : ""}`;

export function navigate(view: View, arg?: string) {
  location.hash = href(view, arg);
}

export function useRoute(): Route {
  const [r, setR] = useState(() => parseHash(location.hash));
  useEffect(() => {
    const f = () => setR(parseHash(location.hash));
    addEventListener("hashchange", f);
    return () => removeEventListener("hashchange", f);
  }, []);
  return r;
}
