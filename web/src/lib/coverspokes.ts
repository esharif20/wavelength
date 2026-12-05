// Cover v6: the fan's spokes for the text ahead of the knob. Pure: where the knob snaps (the sentence boundary at or
// before it), what the spokes rewrite (the rest of that paragraph), and the letter with one spoke put in.

/** One spoke: a continuation of the paragraph that brings in other material (a CV line, an answer, a company fact). */
export interface Spoke { id: string; kind: "cv" | "answer" | "fact"; label: string; text: string; values: Record<string, number> }

/** The knob's rest, snapped back to a sentence boundary: [start, end) is the rest of its paragraph. */
export interface Rest { start: number; end: number }

export function restAt(full: string, offset: number): Rest | null {
  const at = Math.max(0, Math.min(offset, full.length));
  const gap = full.lastIndexOf("\n\n", at - 1);
  const paraStart = gap < 0 ? 0 : gap + 2;
  const head = full.slice(paraStart, at);
  // The last sentence end in this paragraph before the knob; none: the paragraph's own start.
  let cut = paraStart;
  for (const m of head.matchAll(/[.!?]["')\]]?(\s+)/g)) cut = paraStart + m.index! + m[0].length;
  if (at >= full.trimEnd().length && /[.!?]["')\]]?\s*$/.test(head)) cut = full.trimEnd().length;
  const next = full.indexOf("\n\n", cut);
  const end = next < 0 ? full.length : next;
  if (cut === 0 || !full.slice(0, cut).trim()) return null; // nothing kept before it: a first draft's job, not a spoke's
  return { start: cut, end };
}

/** The letter with the rest of the paragraph at `r` replaced by `text` (spacing kept around it). */
export function withSpoke(full: string, r: Rest, text: string): string {
  const lead = r.start > 0 && !/\s$/.test(full.slice(0, r.start)) ? " " : "";
  return full.slice(0, r.start) + lead + text.trim() + full.slice(r.end);
}

/** The cache key for one rest: the kept text and what follows are what the spokes were written for. */
export const spokeKey = (full: string, r: Rest) => `${r.start}:${full.length}:${full.slice(Math.max(0, r.start - 80), r.start)}|${full.slice(r.end, r.end + 40)}`;
