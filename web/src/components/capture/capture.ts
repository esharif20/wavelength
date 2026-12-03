/** Pure helpers for JR-36 capture: share-target rewrite, title cleanup, host. */

const URL_IN_TEXT = /https?:\/\/[^\s<>"']+/i;

/** Page titles end in the site name ("Role at Co | LinkedIn"); it is noise in the queue. */
export function trimSiteSuffix(t: string): string {
  const cut = t.replace(/\s+[|–—-]\s+(LinkedIn|Indeed|Glassdoor|Greenhouse|Lever|Ashby|Workable|Wellfound|The Trackr|Trackr)\s*$/i, "");
  return cut.trim();
}

export const hostOf = (u: string): string => { try { return new URL(u).hostname.replace(/^www\./, ""); } catch { return ""; } };

/**
 * The Android share sheet opens /capture?url=&title=&text=. Many apps put the link in `text` and leave `url` empty,
 * so fall back to the first http(s) link in text. Returns the hash to land on, or null when this is not a share.
 */
export function shareTargetHash(pathname: string, search: string): string | null {
  if (pathname.replace(/\/+$/, "") !== "/capture") return null;
  const q = new URLSearchParams(search);
  const text = q.get("text") ?? "";
  const url = q.get("url") || text.match(URL_IN_TEXT)?.[0] || "";
  const out = new URLSearchParams({ u: url, t: q.get("title") ?? "", s: text });
  return `/#/capture?${out.toString()}`;
}

/** Runs before the app renders so the router sees the hash route. */
export function rewriteShareTarget(loc: Location = location, hist: History = history): void {
  const h = shareTargetHash(loc.pathname, loc.search);
  if (h) hist.replaceState(null, "", h);
}
