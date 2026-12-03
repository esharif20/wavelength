// JR-49: re-rank inbox items and search hits in the browser from the api's dot products (the contract in plan.md),
// so a dial drag moves the list at once with the exact maths of the Research feed (lib/rescore.ts) and the api is
// asked only when the drag is released.
import { rebase, rescore, type MixDots, type SubDots } from "./rescore";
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
/** `mix` is the Stretch the dots were made at (GET /inbox); with it a Stretch drag re-ranks live. */
export interface Basis { ids: string[]; sub: SubDots; mix?: MixDots }
export function basisOf(ids: string[] | undefined, sub: SubDots | undefined, items: { dots?: unknown }[], mix?: MixDots | null): Basis | null {
  if (!(Array.isArray(ids) && ids.length && sub && Array.isArray(sub.bd) && Array.isArray(sub.dd) && items.some((x) => x.dots))) return null;
  return typeof mix?.stretch === "number" ? { ids, sub, mix } : { ids, sub };
}

/** JR-67: the api ranks the top 100 by CV evidence. A drag must not undo that: those 100 (the first 100 of the order the api
 *  sent) stay sorted by evidence_score; only what is beyond them is ordered by the rescored score. */
export const EVIDENCE_TOP = 100;
export function keepEvidenceOrder<T extends { score: number; evidence_score?: number }>(sent: T[], rescored: T[]): T[] {
  if (!sent.some((x) => x.evidence_score !== undefined)) return rescored.sort((a, c) => c.score - a.score);
  const byId = new Map(sent.map((x, i) => [x, rescored[i]] as const));
  const head = sent.slice(0, EVIDENCE_TOP).map((x) => byId.get(x)!);
  const tail = sent.slice(EVIDENCE_TOP).map((x) => byId.get(x)!);
  const ev = (x: T) => x.evidence_score ?? -Infinity;
  return [...head.sort((a, c) => ev(c) - ev(a) || c.score - a.score), ...tail.sort((a, c) => c.score - a.score)];
}

/** Inbox items at weights `w`, best first. Base parts (cv, target) keep their split; each dial's part is w_i·(e·d_i)/Z. */
export function rerankInbox(items: InboxItem[], b: Basis, w: Weights): InboxItem[] {
  return keepEvidenceOrder(items, items.map((it) => rescoreItem(it, b, w)));
}

/**
 * Today's list and the rest at weights `w`, split the way the api splits them (services/api core.Inbox): top and below
 * are one pool, dated postings first and then by score, cut where the api cut (today's count); today's list is then
 * ordered by CV evidence when the api sent it. A drag therefore moves jobs across the cut as the api's reply will, and
 * that reply lands without reshuffling the list (lag trace, .tsf/review/lag.md).
 */
export function rerankPool(top: InboxItem[], below: InboxItem[], b: Basis, w: Weights, dated: (it: InboxItem) => boolean, stretch?: number): { top: InboxItem[]; below: InboxItem[] } {
  const pool = [...top, ...below].map((it) => rescoreItem(it, b, w, stretch));
  const isDated = new Map(pool.map((it) => [it, dated(it)] as const));
  pool.sort((a, c) => Number(isDated.get(c)) - Number(isDated.get(a)) || c.score - a.score);
  const today = pool.slice(0, top.length);
  if (today.some((x) => x.evidence_score !== undefined)) {
    const ev = (x: InboxItem) => x.evidence_score ?? -Infinity;
    const head = today.slice(0, EVIDENCE_TOP).sort((a, c) => ev(c) - ev(a) || c.score - a.score);
    return { top: [...head, ...today.slice(EVIDENCE_TOP)], below: pool.slice(top.length) };
  }
  return { top: today, below: pool.slice(top.length) };
}

/** `stretch`: a Stretch being dragged; the dots are rebased to it first (exact: own spokes scale, nothing else moves). */
function rescoreItem(it: InboxItem, b: Basis, w: Weights, stretch?: number): InboxItem {
  if (!it.dots) return it;
  const [sub, ev] = stretch !== undefined && b.mix ? rebase(b.sub, b.mix, it.dots, stretch) : [b.sub, it.dots];
  const r = rescore(b.ids, sub, ev, w);
  const oldBase = (it.contributions.cv ?? 0) + (it.contributions.target ?? 0) + (it.contributions.base ?? 0);
  const k = oldBase ? r.contributions.base / oldBase : 0;
  const contributions: Record<string, number> = {};
  for (const key of ["cv", "target", "base"]) if (key in it.contributions) contributions[key] = it.contributions[key] * k;
  if (!Object.keys(contributions).length) contributions.base = r.contributions.base;
  for (const id of b.ids) if (id in r.contributions) contributions[id] = r.contributions[id];
  return { ...it, score: r.score, contributions };
}

/** Search hits at weights `w`: new score, gap and above/below outcome (removed, closed and delivered stay as they are).
 * The order stays the api's: what was typed decides it (hybrid search), and the dials only break ties there. */
export function rerankHits(hits: SearchHit[], b: Basis, w: Weights): SearchHit[] {
  return hits.map((h) => {
    if (!h.dots) return h;
    const score = rescore(b.ids, b.sub, h.dots, w).score;
    const outcome: SearchHit["outcome"] = h.outcome === "above_bar" || h.outcome === "below_bar" ? (score >= h.bar ? "above_bar" : "below_bar") : h.outcome;
    return { ...h, score, gap: score - h.bar, outcome };
  });
}
