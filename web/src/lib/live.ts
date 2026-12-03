// JR-49: re-rank inbox items and search hits in the browser from per-job dot products, so a dial drag moves the
// list at once (the exact maths of the Research feed, lib/rescore.ts) and the api is asked only when it is released.
import { rescore, type EventDots, type SubDots } from "./rescore";
import { TECH_DIALS, type InboxItem, type JobDots, type Profile, type SearchHit, type Spoke, type SubDotsJson } from "./jobtypes";
import type { Concept, Weights } from "./types";

export const dialIds = (spokes: Spoke[] = []) => [...TECH_DIALS.map((d) => d.id), ...spokes.map((s) => s.id)];

/** The radar's spokes: the curated dials, then the owner's own. */
export const dialConcepts = (spokes: Spoke[] = []): Concept[] => [
  ...TECH_DIALS,
  ...spokes.map((s) => ({ id: s.id, name: s.name, description: s.phrase ?? s.name, max_weight: 0.5 })),
];

const subDots = (ids: string[], s: SubDotsJson): SubDots => ({
  bb: s.bb, bd: ids.map((id) => s.bd[id] ?? 0), dd: ids.map((a) => ids.map((b) => s.dd[a]?.[b] ?? 0)),
});
const evDots = (ids: string[], d: JobDots): EventDots => ({ eb: d.eb, ed: ids.map((id) => d.ed[id] ?? 0) });

/** True when the profile and every item carry dots, i.e. a drag can be answered locally. */
export const canRerank = (p: Profile | null, items: { dots?: JobDots }[]) => !!p?.sub_dots && items.length > 0 && items.every((x) => x.dots);

/** Inbox items at weights `w`, best first. Base parts (cv, target) keep their split; each dial's part is w_i·(e·d_i)/Z. */
export function rerankInbox(items: InboxItem[], p: Profile, w: Weights): InboxItem[] {
  const ids = dialIds(p.spokes);
  const sub = subDots(ids, p.sub_dots!);
  return items
    .map((it) => {
      const r = rescore(ids, sub, evDots(ids, it.dots!), w);
      const oldBase = (it.contributions.cv ?? 0) + (it.contributions.target ?? 0) + (it.contributions.base ?? 0);
      const k = oldBase ? r.contributions.base / oldBase : 0;
      const contributions: Record<string, number> = {};
      for (const key of ["cv", "target", "base"]) if (key in it.contributions) contributions[key] = it.contributions[key] * k;
      if (!Object.keys(contributions).length) contributions.base = r.contributions.base;
      for (const id of ids) if (id in r.contributions) contributions[id] = r.contributions[id];
      return { ...it, score: r.score, contributions };
    })
    .sort((a, b) => b.score - a.score);
}

/** Search hits at weights `w`: new score, gap and above/below outcome (removed, closed and delivered stay as they are). */
export function rerankHits(hits: SearchHit[], p: Profile, w: Weights): SearchHit[] {
  const ids = dialIds(p.spokes);
  const sub = subDots(ids, p.sub_dots!);
  return hits
    .map((h) => {
      if (!h.dots) return h;
      const score = rescore(ids, sub, evDots(ids, h.dots), w).score;
      const outcome: SearchHit["outcome"] = h.outcome === "above_bar" || h.outcome === "below_bar" ? (score >= h.bar ? "above_bar" : "below_bar") : h.outcome;
      return { ...h, score, gap: score - h.bar, outcome };
    })
    .sort((a, b) => b.score - a.score);
}
