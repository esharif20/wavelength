// Cover v4 F emphasis (.tsf/research/emphasis-steering.md 3). The owner highlights any span (in the letter, or a
// requirement from the ad); it becomes an emphasis: the span, its gist (one short call, made once), where it came from
// (the licence: CV and letter spans are facts, ad and research spans an angle only) and a strength of 1 to 3. Every
// rewrite after that carries it in a THEMES block, as an allusion, never a quote. Nothing is predefined.
//
// - Weight is frequency: touch (one sentence), thread (the opening and one more paragraph), motif (recurs).
// - Decay by revisions: each full rewrite multiplies strength by 0.7 unless the emphasis is pinned.
// - Budget: live strength adds up to at most 4; a new emphasis fades the oldest first.
// - Closed loop: a paragraph whose meter is already at its target is rewritten without that theme.

export type EmphasisSource = "cv" | "letter" | "ad" | "research";
export interface Emphasis {
  id: string;
  span: string;
  gist: string;
  source: EmphasisSource;
  /** Set by the owner, 1 to 3. */
  strength: number;
  pinned: boolean;
  /** Full rewrites since it was set (or last touched). */
  revs: number;
  /** The meter's anchors from the gist call; without them there is no meter, the theme still steers. */
  low?: number;
  high?: number;
}
export type Weight = "touch" | "thread" | "motif";

export const DECAY = 0.7;
export const BUDGET = 4;
/** The meter value each weight aims for (0 = as close as the letter was before, 1 = as close as a paraphrase). */
export const TARGET: Record<Weight, number> = { touch: 0.35, thread: 0.55, motif: 0.75 };

export const effective = (e: Emphasis) => (e.pinned ? e.strength : e.strength * DECAY ** e.revs);
export const weightOf = (e: Emphasis): Weight => { const s = effective(e); return s >= 2.5 ? "motif" : s >= 1.5 ? "thread" : "touch"; };
/** Faded below a touch: it no longer steers (shown faded, removable). */
export const faded = (e: Emphasis) => effective(e) < 0.5;
export const licence = (e: Emphasis) => (e.source === "cv" || e.source === "letter" ? "fact" : "angle only");

const KEY = (k: string) => `wl.cover.emph.${k}`;
export function loadEmphases(key: string): Emphasis[] {
  try {
    const got = JSON.parse(localStorage.getItem(KEY(key)) ?? "[]");
    return Array.isArray(got) ? got.filter((e) => e && typeof e.span === "string" && typeof e.gist === "string").slice(0, 6) : [];
  } catch { return []; }
}
export function saveEmphases(key: string, list: Emphasis[]) {
  try { if (list.length) localStorage.setItem(KEY(key), JSON.stringify(list)); else localStorage.removeItem(KEY(key)); } catch { /* storage off */ }
}

/** Adds `e` (newest last) and fades the oldest unpinned ones until the live strength is within the budget. */
export function addWithin(list: Emphasis[], e: Emphasis): Emphasis[] {
  const next = [...list.filter((x) => x.span !== e.span), e].slice(-6);
  let over = next.reduce((s, x) => s + effective(x), 0) - BUDGET;
  return next.map((x) => {
    if (over <= 0 || x === e || x.pinned) return x;
    const cut = Math.min(over, x.strength - 1);
    over -= cut;
    return cut > 0 ? { ...x, strength: x.strength - cut } : x;
  });
}

/** One full rewrite landed: every unpinned emphasis fades a step. */
export const decayed = (list: Emphasis[]) => list.map((e) => (e.pinned ? e : { ...e, revs: e.revs + 1 }));

/** What a request carries: the live themes, without the ones whose meter for `para` is already on target. */
export function themesOf(list: Emphasis[], meters: number[][] | null, para?: number) {
  return list.map((e, k) => ({ e, m: para !== undefined ? meters?.[k]?.[para] : undefined }))
    .filter(({ e, m }) => !faded(e) && !(m !== undefined && m >= TARGET[weightOf(e)]))
    .map(({ e }) => ({ span: e.span, gist: e.gist, source: e.source, weight: weightOf(e),
      ...(e.low !== undefined && e.high !== undefined ? { low: e.low, high: e.high } : {}) }));
}
export type ThemeWire = ReturnType<typeof themesOf>[number];

// The writer registers its emphases (and their last meters) under its key; the request builders read them.
const live = new Map<string, { list: Emphasis[]; meters: number[][] | null }>();
export function setLiveEmphases(key: string, list: Emphasis[], meters: number[][] | null) {
  if (list.length) live.set(key, { list, meters }); else live.delete(key);
}
/** The themes for a request on job `eventId` that rewrites paragraph `para` (undefined: the whole letter). */
export function themesFor(eventId: string, para?: number): ThemeWire[] {
  const got = live.get(`cover-${eventId}`);
  return got ? themesOf(got.list, got.meters, para) : [];
}

/** Cover v6 word boxes: the letter's characters [start, end) that a span covers, matched word by word (any spacing). */
export function spanIn(text: string, span: string): { start: number; end: number } | null {
  const words = span.trim().split(/\s+/).filter(Boolean);
  if (!words.length) return null;
  const re = new RegExp(words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("\\s+"));
  const m = re.exec(text);
  return m ? snapToWords(text, m.index, m.index + m[0].length) : null;
}

/**
 * Owner 10:40: a box began inside a word ("dete|ction") because the drag that made it did. A span is widened to the
 * whole words it touches, and its outer spaces and punctuation-free edges are kept off it.
 */
export function snapToWords(text: string, start: number, end: number): { start: number; end: number } {
  const word = /[\p{L}\p{N}'’-]/u;
  while (start < end && /\s/.test(text[start])) start++;
  while (end > start && /\s/.test(text[end - 1])) end--;
  while (start > 0 && word.test(text[start - 1]) && word.test(text[start])) start--;
  while (end < text.length && word.test(text[end]) && word.test(text[end - 1])) end++;
  return { start, end };
}

/** Cover v6: the boxes to draw, one per emphasis the owner boxed in the letter (source "letter") that is still in it. */
export function boxesIn(text: string, list: Emphasis[]): { id: string; start: number; end: number; size: 1 | 2 | 3 }[] {
  return list.flatMap((e) => {
    if (e.source !== "letter" || faded(e)) return [];
    const at = spanIn(text, e.span);
    return at ? [{ id: e.id, ...at, size: (Math.max(1, Math.min(3, Math.round(e.strength))) as 1 | 2 | 3) }] : [];
  });
}

/** Cover v6: a click on a box steps it small, medium, big, then off (null). */
export const nextSize = (strength: number): number | null => (strength >= 3 ? null : Math.floor(strength) + 1);

/** A drag over this many words (at most) boxes them; longer selections are for Swap and Emphasise. */
export const BOX_MAX_WORDS = 12;
