// JR-49: re-rank inbox items and search hits in the browser from the api's dot products (the contract in plan.md),
// so a dial drag moves the list at once with the exact maths of the Research feed (lib/rescore.ts) and the api is
// asked only when the drag is released.
import { rebase, rescore, type MixDots, type SubDots } from "./rescore";
import { above, selectPicks, type PickCand } from "./picks";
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

/** rerankPool's radar v2 inputs: the bar (with the additive dots a job is above it by `above`), the jobs under it the
 *  api sent (a drag can lift them back) and how many picks (default: today's count as the api sent it). */
export interface PoolOpts { bar?: number; under?: InboxItem[]; n?: number }

/**
 * Today's list and the rest at weights `w`, picked the way the api picks them (services/api core.Inbox, core.SelectPicks):
 * each raised dial keeps its best job in a reserved slot, the rest go by score with dated postings first, and today's
 * jobs as the api sent them hold their places unless beaten by PICK_MARGIN, so a drag never trades one dial's jobs for
 * another's. Today's list is then ordered by CV evidence when the api sent it. A job the drag leaves under the bar moves
 * to `under` ("below your bar"), never out of sight. The api's reply lands without reshuffling (lag trace, lag.md).
 */
export function rerankPool(top: InboxItem[], below: InboxItem[], b: Basis, w: Weights, dated: (it: InboxItem) => boolean, stretch?: number, opts: PoolOpts = {}): { top: InboxItem[]; below: InboxItem[]; under: InboxItem[] } {
  const all = [...top, ...below, ...(opts.under ?? [])].map((it) => rescoreItem(it, b, w, stretch));
  const additive = (b.sub.sigma?.length ?? 0) > 0;
  const cvOf = (it: InboxItem) => (it.contributions.cv ?? 0) + (it.contributions.target ?? 0) + (it.contributions.base ?? 0);
  // Without a bar (or the steered dots) nothing is judged here: what the api listed stays listed.
  const isUnder = (it: InboxItem, i: number) => (opts.bar !== undefined && additive && it.dots ? !above(it.score, cvOf(it), opts.bar) : i >= top.length + below.length);
  const pool = all.filter((it, i) => !isUnder(it, i));
  const under = all.filter((it, i) => isUnder(it, i)).sort((a, c) => c.score - a.score);
  const cands: PickCand[] = pool.map((it) => ({ id: it.event_id, score: it.score, cv: cvOf(it), tier: dated(it) ? 1 : 0,
    parts: Object.fromEntries(b.ids.filter((id) => id in it.contributions).map((id) => [id, it.contributions[id]])) }));
  const picks = selectPicks(cands, opts.n ?? top.length, w, new Set(top.map((x) => x.event_id)));
  const picked = new Set(picks);
  const today = picks.map((i) => pool[i]);
  const isDated = new Map(pool.map((it) => [it, dated(it)] as const));
  const rest = pool.filter((_, i) => !picked.has(i)).sort((a, c) => Number(isDated.get(c)) - Number(isDated.get(a)) || c.score - a.score);
  if (today.some((x) => x.evidence_score !== undefined)) {
    const ev = (x: InboxItem) => x.evidence_score ?? -Infinity;
    const head = today.slice(0, EVIDENCE_TOP).sort((a, c) => ev(c) - ev(a) || c.score - a.score);
    return { top: [...head, ...today.slice(EVIDENCE_TOP)], below: rest, under };
  }
  return { top: today, below: rest, under };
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

/** Radar v2's explain pill ("ML +"): the dial that added most to a job, when one added at least LIFT_MIN. The score is a
 *  sum of per-dial terms (steer Score), so each term is exactly what that dial added and moves only with that dial. */
export const LIFT_MIN = 0.005;
const SHORT: Record<string, string> = { ml_ai: "ML", frontend: "Frontend", platform: "Infra", security: "Security", data: "Data", research: "Research", startup: "Startup" };
const BASE_PARTS = new Set(["cv", "target", "base"]);
export function dialLift(contributions: Record<string, number> | undefined): { id: string; name: string; value: number } | null {
  let best: { id: string; value: number } | null = null;
  for (const [id, x] of Object.entries(contributions ?? {})) if (!BASE_PARTS.has(id) && x >= LIFT_MIN && (!best || x > best.value)) best = { id, value: x };
  return best && { ...best, name: SHORT[best.id] ?? best.id.replace(/^own:/, "").replace(/-/g, " ") };
}

