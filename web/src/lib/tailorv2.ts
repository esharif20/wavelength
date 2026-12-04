// Tailor v2: the numbers behind "Match 62 → 81" and the requirement meters, and the choices kept per job. Pure, so
// the editor's drag path only reads them.
import type { TailoredBullet, Tailoring } from "./jobtypes";
import { rungAt, shownRung, type Alts } from "./spider";

/** A choice per bullet: a ladder step, or null for "keep my original". Undefined = not decided yet. */
export type Choice = number | null | undefined;

/**
 * One scale for every number the owner sees, 0 to 100. It maps the embedder's cosine (bge-small-en-v1.5) between a
 * requirement and a line of the CV: about 0.5 is a sentence about something else, about 0.9 says the same thing. The
 * model's scores sit in that band, so raw cosines read as "72 vs 75" where the meaning is "barely vs clearly".
 */
export const SCALE = { lo: 0.5, hi: 0.9 } as const;
export const toScore = (cos: number) => Math.round(Math.max(0, Math.min(1, (cos - SCALE.lo) / (SCALE.hi - SCALE.lo))) * 100);

/** The text a bullet shows for a choice (an undecided bullet follows the Me ↔ Job position, `at`). */
export function textOf(b: TailoredBullet, c: Choice, at: number, alts: Alts): { rung: number; text: string } {
  if (c === null) return { rung: 0, text: b.original };
  const want = typeof c === "number" ? c : at;
  const q = shownRung(b, Math.min(want, b.ladder.length - 1)).at;
  return { rung: q, text: rungAt(b, q, alts).text };
}

/** The cosines a bullet's shown version has to each requirement (empty when the tailor sent none). */
function coverOf(b: TailoredBullet, rung: number, alts: Alts): number[] {
  const r = rungAt(b, rung, alts) as { cover?: number[] };
  return r.cover ?? b.ladder[rung]?.cover ?? [];
}

/**
 * Each requirement's coverage before (the CV as written) and now (with what each bullet shows): the best line of
 * the CV for it. "Now" never falls below "before": bullets outside the ladder still cover what they covered.
 */
export function coverage(t: Tailoring, shown: Record<string, number>, alts: Alts): { before: number[]; now: number[] } {
  const n = t.requirements?.length ?? 0;
  const before = Array.from({ length: n }, (_, r) => t.coverage_base?.[r] ?? Math.max(-1, ...t.bullets.map((b) => b.ladder[0]?.cover?.[r] ?? -1)));
  const now = before.slice();
  for (const b of t.bullets) {
    const c = coverOf(b, shown[b.bullet_id] ?? 0, alts);
    for (let r = 0; r < n; r++) if ((c[r] ?? -1) > now[r]!) now[r] = c[r]!;
  }
  return { before, now };
}

/** The match: the mean of the requirements' coverage on the 0 to 100 scale. */
export const matchOf = (cov: number[]) => (cov.length ? Math.round(cov.reduce((a, c) => a + toScore(c), 0) / cov.length) : 0);

/** A bullet's pull toward the job on the same scale: its shown version's best requirement, against its original's. */
export function pullOf(b: TailoredBullet, rung: number, alts: Alts): { before: number; now: number } {
  const best = (c: number[], fit: number) => (c.length ? Math.max(...c) : fit);
  return { before: toScore(best(coverOf(b, 0, alts), b.ladder[0]?.fit ?? 0)), now: toScore(best(coverOf(b, rung, alts), rungAt(b, rung, alts).fit)) };
}

/** Choices kept per job (closing the editor never loses them). Local: no request, no server state to migrate. */
export type Saved = { choice: Record<string, Choice>; at: number; pos: Record<string, number>; alts: Alts };
const key = (eventId: string) => `wl.tailor.v2.${eventId}`;
export function loadChoices(eventId: string): Saved | null {
  try {
    const raw = localStorage.getItem(key(eventId));
    const s = raw ? JSON.parse(raw) as Partial<Saved> : null;
    if (!s || typeof s !== "object") return null;
    return { choice: s.choice ?? {}, at: Number(s.at) || 0, pos: s.pos ?? {}, alts: s.alts ?? {} };
  } catch { return null; }
}
export function saveChoices(eventId: string, s: Saved) {
  try { localStorage.setItem(key(eventId), JSON.stringify(s)); } catch { /* private mode: choices live for the session */ }
}

/**
 * The paper's sections in CV order: the parsed bullets, and any tailored bullet the profile no longer lists (or
 * all of them, when the profile's bullets were not loaded) at the end, so every row has a line on the paper.
 */
export function paperOf(bullets: { id: string; section: string; text: string }[], tailored: TailoredBullet[]): { name: string; items: { id: string; text: string }[] }[] {
  const out: { name: string; items: { id: string; text: string }[] }[] = [];
  const at = new Map<string, number>();
  const add = (section: string, id: string, text: string) => {
    let k = at.get(section);
    if (k === undefined) { k = out.length; at.set(section, k); out.push({ name: section, items: [] }); }
    out[k]!.items.push({ id, text });
  };
  const seen = new Set<string>();
  for (const b of bullets) { seen.add(b.id); add(b.section || "Experience", b.id, b.text); }
  for (const b of tailored) if (!seen.has(b.bullet_id)) add(bullets.length ? "Also tailored" : "Experience", b.bullet_id, b.original);
  return out;
}
