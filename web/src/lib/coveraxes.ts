// Cover v4 (tailor logs 18:29Z): POST /cover/axes answered 503 five times in 3 s when the embedder was busy, and the
// page said "Couldn't read this job's themes". A reading is now asked at most once every 3 s across all of the
// owner's tabs (a stamp in localStorage), retried once after a pause, and kept per job and text, so a second tab or
// a re-render reads the cache instead of the embedder.
import type { CoverAxes } from "./cover";

export const AXES_MIN_MS = 3000;
export const AXES_RETRY_MS = 1200;
const STAMP = "wl.cover.axes.at";
const cache = new Map<string, CoverAxes>();

const now = () => Date.now();
const lastAsk = () => { try { return Number(localStorage.getItem(STAMP)) || 0; } catch { return 0; } };
const stamp = (t: number) => { try { localStorage.setItem(STAMP, String(t)); } catch { /* private mode: this tab only */ } };
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** `read` for one job, throttled, retried once and cached by text. */
export function axesReader(job: string, read: (text: string) => Promise<CoverAxes>) {
  let local = 0;
  return async (text: string): Promise<CoverAxes> => {
    const key = `${job}\n${text}`;
    const hit = cache.get(key);
    if (hit) return hit;
    const wait = Math.max(lastAsk(), local) + AXES_MIN_MS - now();
    if (wait > 0) await sleep(wait);
    const ask = async () => { local = now(); stamp(local); return read(text); };
    let got: CoverAxes;
    try { got = await ask(); }
    catch { await sleep(AXES_RETRY_MS); got = await ask(); }
    if (cache.size > 64) cache.clear();
    cache.set(key, got);
    return got;
  };
}

/** Tests: forget the cache and the stamp. */
export function resetAxesReader() { cache.clear(); try { localStorage.removeItem(STAMP); } catch { /* fine */ } }
