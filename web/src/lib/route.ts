import { useEffect, useState } from "react";

export const VIEWS = ["steer", "inspect", "lab", "briefing"] as const;
export type View = (typeof VIEWS)[number];
export const VIEW_LABEL: Record<View, string> = { steer: "Steer", inspect: "Inspect", lab: "Lab", briefing: "Briefing" };

export interface Route { view: View; arg?: string }

/** Views are pages, so they are hash links: #/steer, #/inspect/<delivery id>, #/lab, #/briefing. */
export function parseHash(hash: string): Route {
  const [, v, ...rest] = hash.replace(/^#/, "").split("/");
  const view = (VIEWS as readonly string[]).includes(v) ? (v as View) : "steer";
  const arg = rest.length ? decodeURIComponent(rest.join("/")) : undefined;
  return arg ? { view, arg } : { view };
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
