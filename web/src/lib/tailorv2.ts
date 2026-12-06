// Tailor v2: the numbers behind "Match 62 → 81" and the requirement meters, and the choices kept per job. Pure, so
// the editor's drag path only reads them.
import type { SteerResult, TailoredBullet, Tailoring } from "./jobtypes";
import type { JobsApi } from "./jobsapi";
import { rungAt, shownRung, type Alts } from "./spider";
import { fitScore } from "./fit";

/** A choice per bullet: a ladder step, LIVE, or null for "keep my original". Undefined = not decided yet. */
export type Choice = number | null | undefined;

/** The choice for an accepted live draft (POST /steer): the tailor kept the checked text and prints it as -1. */
export const LIVE = -1;

/**
 * One scale for every number the owner sees, 0 to 100. It maps the embedder's cosine (bge-small-en-v1.5) between a
 * requirement and a line of the CV: about 0.5 is a sentence about something else, about 0.9 says the same thing. The
 * model's scores sit in that band, so raw cosines read as "72 vs 75" where the meaning is "barely vs clearly".
 */
export const SCALE = { lo: 0.5, hi: 0.9 } as const;
/**
 * The site's one match scale (lib/fit.ts): 60 is the bar. A requirement counts as covered from REQ_BAR, the middle of
 * the old 0.5 to 0.9 range, so the range is the same (0.5 is 0, 0.9 is 100) and 60 means covered as it means "clears
 * your bar" on Search and Why this job. The bar is a choice, not measured against labelled pairs.
 */
export const REQ_BAR = (SCALE.lo + SCALE.hi) / 2;
export const toScore = (cos: number) => fitScore(cos, REQ_BAR);

/** The text a bullet shows for a choice (an undecided bullet follows the Me ↔ Job position, `at`). */
export function textOf(b: TailoredBullet, c: Choice, at: number, alts: Alts, live: Record<string, string> = {}): { rung: number; text: string } {
  if (c === null) return { rung: 0, text: b.original };
  // A live draft has no cosine yet: it counts as rung 0 for the meters and shows its own text.
  if (c === LIVE) return { rung: 0, text: live[b.bullet_id] ?? b.original };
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
    const c = coverOf(b, Math.max(0, shown[b.bullet_id] ?? 0), alts);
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
export type Saved = { choice: Record<string, Choice>; at: number; pos: Record<string, number>; alts: Alts; live?: Record<string, string> };
const key = (eventId: string) => `wl.tailor.v2.${eventId}`;
export function loadChoices(eventId: string): Saved | null {
  try {
    const raw = localStorage.getItem(key(eventId));
    const s = raw ? JSON.parse(raw) as Partial<Saved> : null;
    if (!s || typeof s !== "object") return null;
    return { choice: s.choice ?? {}, at: Number(s.at) || 0, pos: s.pos ?? {}, alts: s.alts ?? {}, live: s.live ?? {} };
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

/** Why a live rewrite did not come back, in plain words; Gemini's written versions still work in every case. */
export function steerWhy(code: string): string {
  switch (code) {
    case "fast_spent": return "The fast model's share is spent for today. The written versions (Gemini) still work; live rewrites are back at 00:00.";
    case "steer_off": return "Live rewrites are off here. The written versions still work.";
    case "budget_exhausted": return "Today's claim checks are spent, so a live rewrite cannot be checked. Back at 00:00.";
    case "rate_limited": return "At most 30 live rewrites a minute. Try again shortly.";
    case "model_unavailable": return "The fast model is busy. Try again in a moment.";
    case "not_found": return "This bullet is no longer in the tailoring. Tailor again.";
    default: return "The fast model did not answer. Try again in a minute.";
  }
}

/** Why a live draft cannot be accepted, or null when both checks cleared. */
export function draftBlocked(g: { ok: boolean; claim_ok: boolean | null; new_tokens?: string[]; unsupported?: string[]; reasons?: string[] }): string | null {
  // The draft only repeats the bullet: nothing in it bears on this requirement, so there is nothing honest to change.
  if (!g.ok && g.reasons?.includes("unchanged")) return "nothing in this bullet speaks to that requirement, so it stays as written";
  // The bullet already opens with what the requirement asks for (TK-1): no rewrite needed, and not a refusal.
  if (!g.ok && g.reasons?.includes("already_covers")) return "this bullet already leads with what that requirement asks for, so it stays as written";
  if (!g.ok && g.reasons?.includes("no_evidence")) return "nothing in this bullet is evidence for that requirement";
  if (!g.ok && g.reasons?.includes("background")) return "that asks about your background (degree, years, location), which no bullet's wording changes";
  if (!g.ok && g.new_tokens?.length) return `adds ${g.new_tokens.slice(0, 3).join(", ")}, which your bullet does not say`;
  // Live 2026-12-04: the tailor marks a failed claim check as ok false with reason "claim_check"; say which check.
  if (!g.ok && (g.claim_ok === false || g.reasons?.includes("claim_check"))) {
    return g.unsupported?.length ? `the claim check could not back "${g.unsupported[0]}"` : "the claim check did not clear it";
  }
  if (!g.ok) return "it did not pass the local check";
  if (g.claim_ok !== true) return g.unsupported?.length ? `the claim check could not back "${g.unsupported[0]}"` : "the claim check did not clear it";
  return null;
}

/** A requirement's cosine must rise by more than this for a rewrite to count (below it the two read the same). */
export const DEAD = 0.02;

export type Suggestion = {
  /** The ladder step to show and keep. */
  rung: number;
  /** The requirement it serves (index into Tailoring.requirements). */
  req: number;
  /** Cosine gained on that requirement over the bullet as written. */
  gain: number;
  /** True when this rewrite takes the requirement over the bar and the CV as written did not cover it. */
  lifts: boolean;
};

const passes = (r: { guard: { ok: boolean; claim_ok: boolean | null } } | undefined) => !!r && r.guard.ok && !!r.guard.claim_ok;

/**
 * The one rewrite worth offering for a bullet, or null (the bullet then shows plain, with no controls). It must pass
 * the truth guard, differ from the original, and cover some requirement better than the bullet as written by more
 * than DEAD. Among such steps the biggest single-requirement gain wins; ties go to the step nearer the user's words.
 */
export function suggestionOf(b: TailoredBullet, alts: Alts, base: number[] = []): Suggestion | null {
  const own = coverOf(b, 0, alts);
  let best: Suggestion | null = null;
  for (let k = 1; k < b.ladder.length; k++) {
    if (!passes(b.ladder[k]) || rungAt(b, k, alts).text === b.original) continue;
    const c = coverOf(b, k, alts);
    for (let r = 0; r < c.length; r++) {
      const gain = c[r]! - (own[r] ?? -1);
      if (gain <= DEAD) continue;
      const lifts = c[r]! >= REQ_BAR && (base[r] ?? -1) < REQ_BAR;
      if (!best || gain > best.gain + 1e-9) best = { rung: k, req: r, gain, lifts };
    }
  }
  return best;
}

/** Suggestions in the order to review them: requirements gained first, then the biggest gain. */
export const byImpact = (a: Suggestion, b: Suggestion) => Number(b.lifts) - Number(a.lifts) || b.gain - a.gain;

/** How many requirements a coverage list clears (the same bar the meters use). */
export const coveredCount = (cov: number[]) => cov.filter((c) => c >= REQ_BAR).length;

// Evidence for a steer: the same rule as services/tailor/steer.py `evidence` (keep the two in step). A bullet carries
// evidence for a requirement when they share a content word (cut to five letters, so "deploying" meets "deployed"), a
// skill token (c++, node.js, s3) or a skill by any of its names. A cosine alone is not evidence: on bge-small nearly
// every bullet clears any useful floor (live 2026-12-06), and a bullet with nothing in common comes back unchanged.
const STOP = new Set(`the and for with from that this into over your our you are was were has have had will can may
able using use used work worked working team teams across within strong experience skills skill knowledge good great
excellent ability including such other more most also both each their them they its out not all any per via etc
role roles years year who what when where which while new build built develop developing developed design designed
deliver delivered help helped make made ensure environment environments solution solutions looking ideally following
engineer engineers engineering`.split(/\s+/));
const WORD = /[a-z0-9][a-z0-9+#.]*[a-z0-9+#]|[a-z0-9]/g;
const TOOLISH = /[+#.]|\d/;

export function termsOf(text: string): Set<string> {
  const out = new Set<string>();
  for (const w of text.toLowerCase().match(WORD) ?? []) {
    if (w.length >= 3 && !STOP.has(w)) out.add(w.slice(0, 5));
    if (TOOLISH.test(w)) out.add(w);
  }
  return out;
}

export const sharedTerms = (a: string, b: string) => { const t = termsOf(b); return [...termsOf(a)].filter((w) => t.has(w)).length; };

export const hasEvidence = (bullet: string, requirement: string) => sharedTerms(bullet, requirement) > 0 || namesSkill(bullet, requirement);

/**
 * The bullets to steer toward a requirement, at most the best `n`: only those with evidence for it, ranked by shared
 * terms first, then cosine. Empty when none shares a term: the chip then says so and asks the gap question, with no
 * model call.
 */
export function steerTargets(bullets: { id: string; text: string; cos: number | undefined }[], requirement: string, n = 2): string[] {
  return bullets
    .map((b) => ({ id: b.id, ev: hasEvidence(b.text, requirement), t: sharedTerms(b.text, requirement) + (namesSkill(b.text, requirement) ? 1 : 0), c: b.cos ?? 0 }))
    .filter((b) => b.ev).sort((a, b) => b.t - a.t || b.c - a.c).slice(0, n).map((b) => b.id);
}

/**
 * A steer in its two calls: the draft (shown at once via `onDraft`, Keep disabled) once the local guard passes, then
 * the same call again for the claim check. `current()` false means a newer ask replaced this one: the check is
 * skipped (the draft stays parked server-side and the next press of this chip checks it) and null comes back.
 */
export async function steerChecked(api: Pick<JobsApi, "steer">, eventId: string, bulletId: string, requirement: number,
  onDraft: (r: SteerResult) => void, current: () => boolean = () => true): Promise<SteerResult | null> {
  const first = await api.steer(eventId, bulletId, requirement, "steer");
  if (!first.pending) return current() ? first : null;
  if (!current()) return null;
  onDraft(first);
  const done = await api.steer(eventId, bulletId, requirement, "steer");
  return current() ? done : null;
}

// Requirement kinds: the same rule as services/tailor/steer.py `kind` (keep the two in step). A background ask (degree,
// years, right to work, location) is an info chip read against the whole CV, never steered. A skill ask steers only
// bullets that name one of its skills or a synonym; with none it says "Not in your CV", with the gap question.
export type ReqKind = "background" | "skill" | "other";
const BACKGROUND = /\b(?:degree|bachelor'?s?|masters?|bsc|msc|beng|meng|phd|doctorate|stem|graduate|graduated|graduating|undergraduate|academic|qualifications?|right to work|visa|sponsorship|citizenship|security clearance|relocat\w*|located|location|based in|on-?site|commut\w*)\b|\b\d+\s*(?:\+|–|-|to)?\s*\d*\s*\+?\s*years?\b|\byears? of (?:\w+ )?experience\b/i;
const SKILLS: Record<string, { label: string; names: string[] }> = {
  python: { label: "Python", names: ["python", "pytest", "pandas", "numpy", "django", "flask", "fastapi", "pyspark"] },
  pytorch: { label: "PyTorch", names: ["pytorch", "torch"] }, tensorflow: { label: "TensorFlow", names: ["tensorflow", "keras"] },
  ml: { label: "machine learning", names: ["machine learning", "ml", "pytorch", "tensorflow", "scikit-learn", "sklearn", "classifier", "model training"] },
  java: { label: "Java", names: ["java"] }, javascript: { label: "JavaScript", names: ["javascript", "node.js", "nodejs"] },
  typescript: { label: "TypeScript", names: ["typescript"] }, go: { label: "Go", names: ["golang"] }, "c++": { label: "C++", names: ["c++", "cpp"] },
  "c#": { label: "C#", names: ["c#", ".net"] }, rust: { label: "Rust", names: ["rust"] }, scala: { label: "Scala", names: ["scala"] },
  sql: { label: "SQL", names: ["sql", "postgresql", "postgres", "mysql", "sqlite"] }, aws: { label: "AWS", names: ["aws", "amazon web services"] },
  gcp: { label: "GCP", names: ["gcp", "google cloud"] }, azure: { label: "Azure", names: ["azure"] },
  kubernetes: { label: "Kubernetes", names: ["kubernetes", "k8s"] }, docker: { label: "Docker", names: ["docker", "containerised", "containerized", "containers"] },
  react: { label: "React", names: ["react"] }, spark: { label: "Spark", names: ["spark", "pyspark"] },
  mapreduce: { label: "MapReduce", names: ["mapreduce", "hadoop", "spark"] }, hpc: { label: "HPC", names: ["hpc", "slurm", "gpu cluster"] },
  kafka: { label: "Kafka", names: ["kafka"] }, redis: { label: "Redis", names: ["redis"] }, terraform: { label: "Terraform", names: ["terraform"] },
  linux: { label: "Linux", names: ["linux"] }, grpc: { label: "gRPC", names: ["grpc"] },
};
const esc = (x: string) => x.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const SKILL_RE = Object.fromEntries(Object.entries(SKILLS).map(([k, v]) => [k, new RegExp(v.names.map((n) => `(?<![\\w+#.])${esc(n)}(?![\\w+#])`).join("|"), "i")]));
const GO = /(?<![\w-])Go(?![\w-])/; // "Go" the language is capitalised; "go" is a verb

export function skillsIn(text: string): Set<string> {
  const out = new Set(Object.keys(SKILL_RE).filter((k) => SKILL_RE[k]!.test(text)));
  if (GO.test(text)) out.add("go");
  return out;
}
export const skillLabels = (text: string) => [...skillsIn(text)].map((k) => SKILLS[k]!.label);
export const kindOf = (requirement: string): ReqKind => (BACKGROUND.test(requirement) ? "background" : skillsIn(requirement).size ? "skill" : "other");
/** Bullets that may be steered toward a skill ask: they name one of its skills (or a synonym). */
export const namesSkill = (bullet: string, requirement: string) => { const want = skillsIn(requirement); return [...skillsIn(bullet)].some((k) => want.has(k)); };

const LEVEL = /\b(?:msc|m\.sc|masters?|meng|phd|doctorate|dphil)\b/i;
const DEGREE = /\b(?:bsc|b\.sc|msc|m\.sc|beng|meng|phd|dphil|bachelor'?s?|masters?|degree|university)\b/i;
const SUBJECT = /\b(?:computer science|computing|software engineering|engineering|mathematics|maths|math|physics|statistics|data science|electronics|chemistry|economics|stem)\b/i;
const UNREADABLE = /\b(?:years?|right to work|visa|sponsorship|citizenship|clearance|relocat\w*|located|location|based in|on-?site|commut\w*)\b/i;

/** A background ask read against the whole CV (its source, or the parsed bullets): no model call. */
export function backgroundOf(requirement: string, cv: string): "met" | "not met" | "unclear" {
  if (UNREADABLE.test(requirement) && !DEGREE.test(requirement) && !/\b(?:stem|graduate|academic)\b/i.test(requirement)) return "unclear";
  if (!DEGREE.test(cv)) return "unclear";
  const level = LEVEL.exec(requirement);
  if (level) return LEVEL.test(cv) ? "met" : "not met";
  if (/\b(?:stem|quantitative|computer science|engineering|mathematics|physics|related discipline)\b/i.test(requirement)) return SUBJECT.test(cv) ? "met" : "unclear";
  return "met";
}
