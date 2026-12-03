// JR-49: re-rank inbox items and search hits in the browser from the api's dot products (the contract in plan.md),
// so a dial drag moves the list at once with the exact maths of the Research feed (lib/rescore.ts) and the api is
// asked only when the drag is released.
import { rescore, type SubDots } from "./rescore";
import { TECH_DIALS, type InboxItem, type OwnSpoke, type SearchHit } from "./jobtypes";
import type { Concept, Weights } from "./types";

/** The radar's spokes: the curated dials, then the owner's own. */
export const dialConcepts = (own: OwnSpoke[] = []): Concept[] => [
  ...TECH_DIALS,
  ...own.map((s) => ({ id: s.id, name: s.label, description: s.label, max_weight: 0.5 })),
];

/** JR-58: the owner's phrases first. With three or more of them the seven fixed dials fold away until "Fine-tune" opens them. */
export const phraseConcepts = (own: OwnSpoke[] = [], fine = false): Concept[] => {
  const phrases = dialConcepts(own).filter((c) => own.some((s) => s.id === c.id));
  return own.length >= 3 && !fine ? phrases : [...phrases, ...TECH_DIALS];
};

/** What a re-rank needs: the id order, the subscription's dots, and at least one item carrying its own (an item with no
 *  stored vector has none and keeps its server score). */
export interface Basis { ids: string[]; sub: SubDots }
export function basisOf(ids: string[] | undefined, sub: SubDots | undefined, items: { dots?: unknown }[]): Basis | null {
  return Array.isArray(ids) && ids.length && sub && Array.isArray(sub.bd) && Array.isArray(sub.dd) && items.some((x) => x.dots) ? { ids, sub } : null;
}

/** Inbox items at weights `w`, best first. Base parts (cv, target) keep their split; each dial's part is w_i·(e·d_i)/Z. */
export function rerankInbox(items: InboxItem[], b: Basis, w: Weights): InboxItem[] {
  return items
    .map((it) => {
      if (!it.dots) return it;
      const r = rescore(b.ids, b.sub, it.dots, w);
      const oldBase = (it.contributions.cv ?? 0) + (it.contributions.target ?? 0) + (it.contributions.base ?? 0);
      const k = oldBase ? r.contributions.base / oldBase : 0;
      const contributions: Record<string, number> = {};
      for (const key of ["cv", "target", "base"]) if (key in it.contributions) contributions[key] = it.contributions[key] * k;
      if (!Object.keys(contributions).length) contributions.base = r.contributions.base;
      for (const id of b.ids) if (id in r.contributions) contributions[id] = r.contributions[id];
      return { ...it, score: r.score, contributions };
    })
    .sort((a, c) => c.score - a.score);
}

/** Search hits at weights `w`: new score, gap and above/below outcome (removed, closed and delivered stay as they are). */
export function rerankHits(hits: SearchHit[], b: Basis, w: Weights): SearchHit[] {
  return hits
    .map((h) => {
      if (!h.dots) return h;
      const score = rescore(b.ids, b.sub, h.dots, w).score;
      const outcome: SearchHit["outcome"] = h.outcome === "above_bar" || h.outcome === "below_bar" ? (score >= h.bar ? "above_bar" : "below_bar") : h.outcome;
      return { ...h, score, gap: score - h.bar, outcome };
    })
    .sort((a, c) => c.score - a.score);
}
