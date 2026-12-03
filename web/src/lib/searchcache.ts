import type { SearchHit, SearchRequest, SearchResult } from "./jobtypes";

/**
 * Stale-while-revalidate for Search (JR-66). The last answer for the same question is shown at once, from
 * memory or sessionStorage, while the api is asked again in the background. Only a question never asked in
 * this tab is a cold search that shows the progress loader.
 */
interface Entry { data: SearchResult; at: number }
const mem = new Map<string, Entry>();
const PREFIX = "wl-search:";
const MAX = 12;

const round = (x: number) => Math.round(x / 0.05) * 0.05;
/** Same normalisation the api keys on: lower-cased words, weights rounded to 0.05, role types sorted. */
export function searchKey(b: SearchRequest): string {
  const w = Object.entries(b.weights ?? {}).map(([k, v]) => [k, round(v).toFixed(2)]).filter(([, v]) => v !== "0.00" && v !== "-0.00").sort(([a], [c]) => a.localeCompare(c));
  return JSON.stringify([b.text.toLowerCase().split(/\s+/).filter(Boolean).join(" "), b.days ?? 30, !!b.all, [...(b.role_types ?? [])].sort(), w]);
}

export function getCached(key: string): Entry | null {
  const m = mem.get(key);
  if (m) return m;
  try {
    const raw = sessionStorage.getItem(PREFIX + key);
    if (!raw) return null;
    const e = JSON.parse(raw) as Entry;
    mem.set(key, e);
    return e;
  } catch { return null; }
}

export function putCached(key: string, data: SearchResult, at = Date.now()): void {
  const e = { data, at };
  mem.set(key, e);
  while (mem.size > MAX) mem.delete(mem.keys().next().value as string);
  try { sessionStorage.setItem(PREFIX + key, JSON.stringify(e)); } catch { /* storage full or off: memory still serves */ }
}
export function clearCached(): void {
  mem.clear();
  try { Object.keys(sessionStorage).filter((k) => k.startsWith(PREFIX)).forEach((k) => sessionStorage.removeItem(k)); } catch { /* ignore */ }
}

/** Jobs in the fresh answer that the last one did not have, best first. */
export function newSince(prev: SearchResult, next: SearchResult): SearchHit[] {
  const had = new Set([...prev.results, ...(prev.older ?? [])].map((h) => h.event_id));
  return next.results.filter((h) => !had.has(h.event_id));
}
export const clock = (t: number) => new Date(t).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
