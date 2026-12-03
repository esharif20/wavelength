import { useEffect, useState } from "react";

declare const __BUILD_SHA__: string;
/** The short git sha this bundle was built from ("dev" outside a git checkout). */
export const BUILD_SHA: string = typeof __BUILD_SHA__ === "string" ? __BUILD_SHA__ : "dev";

const ENTRY = /\/assets\/index-[A-Za-z0-9_-]+\.js/;

/** The entry bundle this page is running, from its own module script; null in dev (no hashed bundle). */
export function runningEntry(doc: Document = document): string | null {
  for (const s of doc.querySelectorAll<HTMLScriptElement>("script[type=module][src]")) {
    const m = ENTRY.exec(s.getAttribute("src") ?? "");
    if (m) return m[0];
  }
  return null;
}

/** The entry bundle the live index.html names now, or null if it can't be read. */
export async function liveEntry(fetcher: typeof fetch = fetch): Promise<string | null> {
  try {
    const r = await fetcher(`/index.html?v=${Date.now()}`, { cache: "no-store" });
    if (!r.ok) return null;
    return ENTRY.exec(await r.text())?.[0] ?? null;
  } catch { return null; }
}

const EVERY_MS = 5 * 60 * 1000;

/**
 * True once the deployed index.html names a different bundle from the one running: the owner kept long-lived tabs
 * on old builds. Checks every 5 minutes and whenever the tab comes back into view.
 */
export function useNewBuild(fetcher?: typeof fetch): boolean {
  const [stale, setStale] = useState(false);
  useEffect(() => {
    const mine = runningEntry();
    if (!mine) return;
    let off = false;
    const check = () => { void liveEntry(fetcher).then((live) => { if (!off && live && live !== mine) setStale(true); }); };
    const seen = () => { if (document.visibilityState === "visible") check(); };
    const t = window.setInterval(check, EVERY_MS);
    window.addEventListener("focus", check);
    document.addEventListener("visibilitychange", seen);
    return () => { off = true; window.clearInterval(t); window.removeEventListener("focus", check); document.removeEventListener("visibilitychange", seen); };
  }, [fetcher]);
  return stale;
}
