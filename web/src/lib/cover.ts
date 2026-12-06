import type { CompanyFact, CoverLetterFrame, JobEvent } from "./jobtypes";
import type { Spoke } from "./coverspokes";
// Cover note writer state. The server (JR-24, lane profile) streams SSE frames; the api proxy is not
// merged yet, so `mockCoverSource` stands in. Sentences are the unit of steering: a dial change cancels
// text not yet shown and the writer continues from the last shown sentence.

/** A CV bullet close to a sentence (bge cosine), for the focus rail. */
export interface Near { bullet_id: string; text?: string; score: number }

/** The cover letters left today (drafts and Regenerates; rewrites past the knob do not count). */
export interface Cap { left: number; limit: number }

export interface Dials { warmth: number; technical: number; length: number }
export const DEFAULT_DIALS: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };

/** The prompt band of warmth or technical, as services/tailor cover._style reads it (<0.34, middle, >0.66). */
const band = (v: number) => (v < 0.34 ? 0 : v > 0.66 ? 2 : 1);
/** The word count the length dial asks for (cover._style: 80 + 220·length, after the 2-decimal round we send). */
const words = (v: number) => Math.floor(80 + 220 * (Math.round(v * 100) / 100));
/** Two dial settings that make the identical prompt: a release between them would spend 2 to 4 model calls on the
 *  same note, so it opens no stream (spaceship-reuse §0, the band snap). */
export const samePrompt = (a: Dials, b: Dials) => promptKey(a) === promptKey(b);
/** The prompt a set of dials makes, as a key (the dwell prefetch caches by it). */
export const promptKey = (d: Dials) => `${band(d.warmth)}|${band(d.technical)}|${words(d.length)}`;
/** The middle of each prompt band, where a prefetch for that band is written. */
export const BAND_MIDS = [0.17, 0.5, 0.83] as const;
export { band as promptBand };

export type CoverEvent =
  | { type: "token"; text: string }
  /** Drop every sentence from index `from` on (0-based); more tokens follow. */
  | { type: "cancel"; from: number }
  /** Claim check result for one finished sentence. */
  | { type: "claim"; sentence: number; ok: boolean; reason?: string }
  /** JR-68b: the CV bullet a finished sentence is closest to on our embedder, or null if none is close enough. */
  /** S1/S2: also its bge cosine to each job requirement (in `requirements` order) and its nearest CV bullets. */
  | { type: "draws"; sentence: number; bullet: string | null; score: number; reqs?: number[]; near?: Near[] }
  /** The job requirements the reqs scores refer to (sent with the draws). */
  | { type: "requirements"; list: string[] }
  /** Swaps one sentence's text (a rewrite landing, or its Undo), dropping its old marks. */
  | { type: "replace"; sentence: number; text: string }
  /** `cap`: today's cover calls left (tailor reads its counter), for the dwell prefetch rule. */
  | { type: "done"; text?: string; cap?: Cap; letter?: CoverLetterFrame; provider?: CoverSource; prewritten?: boolean; reason?: string; refused?: string;
      /** Cover v4 aim: the claim check of the sentence the new span makes. */
      checks?: { supported: boolean; unsupported: string[] }[];
      /** Cover v4 alts (the bar #5): versions of one paragraph. */
      alts?: string[];
      /** Cover v6: the fan's spokes for the text ahead of the knob, and the one to try first. */
      spokes?: Spoke[]; best?: string;
      /** F emphasis: a gist and its meter anchors (gist), or the meters per theme per paragraph (meter). */
      gist?: string; low?: number; high?: number; meters?: number[][];
      /** Cover v7 select: an ad phrase no CV line evidences (ask the gap question), the rewritten range, its cost. */
      gap?: { requirement: string }; scope?: { start: number; end: number }; micro_usd?: number; first_ms?: number }
  /** Owner 10:50: a served letter's paragraph that repeats the job ad (kept, not deleted). `message` is the line to
   * show; the redraft is a mode "alts" request on that paragraph. */
  | { type: "flag"; para: number; kind: "restates_ad"; message: string }
  /** Cover v7 select: the letter range [start, end) the streamed tokens replace. */
  | { type: "scope"; start: number; end: number }
  /** Cover budget: where this stream's words come from, sent before the first of them. */
  | { type: "source"; provider: CoverSource }
  /** Cover v2 part 3: the company facts the writer may use (sourced), and lines no source backed (not used). */
  | { type: "facts"; facts: CompanyFact[]; unverified: string[]; error?: string }
  /** The scrubber: up to four endings for the sentence at the knob, each claim-checked; empty with a reason when refused. */
  | { type: "variants"; variants: Variant[]; reason?: string; provider?: string | null };

/** Where a stream's words came from: a pre-written stop (instant), the fast model, or the Gemini fallback. */
export type CoverSource = "cache" | "cerebras" | "gemini";

/**
 * The dials at the stops the tailor's prompt can tell apart (services/tailor/cover.py snap): warmth and technical in
 * their three bands, length in tenths. Two settings with the same stop make the same prompt, so a pre-written stop
 * serves both.
 */
export function snapDials(d: Dials): Dials {
  const band = (v: number) => (v < 0.34 ? 0.17 : v > 0.66 ? 0.83 : 0.5);
  return { warmth: band(d.warmth), technical: band(d.technical), length: Math.round(d.length * 10) / 10 };
}

/** The stop one band past `d` along `key` in direction `dir` (±1), or null at the end of the scale. */
export function nextStop(d: Dials, key: keyof Dials, dir: number): Dials | null {
  const s = snapDials(d);
  if (key === "length") {
    const v = Math.round((s.length + dir * 0.1) * 10) / 10;
    return v < 0 || v > 1 ? null : { ...s, length: v };
  }
  const bands = [0.17, 0.5, 0.83];
  const i = bands.indexOf(s[key]) + dir;
  return i < 0 || i >= bands.length ? null : { ...s, [key]: bands[i] };
}

/** Cover v3 C2+C3: one of the job's steering axes and where the letter sits on it (tailor axes.py). Values are in
 *  units of the job's emphasis on the theme; `para` is the paragraph a steer rewrites. */
export interface CoverAxis {
  id: number; label: string; source: string; value: number; headroom: number; para: number; para_value: number;
  evidence: { bullet_id: string; text: string }[];
  /** Cover v7 Requirement map: the ad's own words for the theme, and the letter's sentences that carry it (text). */
  text?: string; covers?: string[];
}
/** Signal check consequence 1: "away" is offered only where the paragraph has some of the theme to remove (beyond
 *  the dead band); elsewhere a lean away is refused, so the bar does not offer it. */
export const canLeanAway = (a: CoverAxis, deadBand: number) => a.para_value > deadBand;

export interface CoverAxes { axes: CoverAxis[]; gaps: { id: number; label: string; source?: string; text?: string }[]; dead_band: number;
  /** Cover v7 map: the strongest "why here" hook from the company research, pinned and selectable to steer. */
  why_here?: { text: string } }

/** Cover v4 D1: the plan before prose. Each body paragraph answers a requirement with a CV bullet (the first of its
 *  options) and at most one company fact (an index into facts, or -1). From the job's axes: no model call. */
export interface OutlinePara { requirement: string; bullets: { bullet_id: string; text: string }[]; fact: number }
export interface CoverOutline { outline: OutlinePara[]; facts: string[] }
/** What a first draft is sent: the owner's outline, one entry per paragraph. */
export interface PlanPara { requirement: string; bullet: string; fact: number }

/** The outline as the owner left it, as the request's plan. */
export function planOf(o: CoverOutline): PlanPara[] {
  return o.outline.filter((p) => p.bullets[0]).slice(0, 4).map((p) => ({ requirement: p.requirement.slice(0, 200), bullet: p.bullets[0].bullet_id, fact: p.fact }));
}

export interface Variant { text: string; supported: boolean; unsupported: string[] }

/** A check entry that is not a verdict: the check never ran for it (a spent cap, a busy counter, a skipped sentence). */
const NOT_CHECKED = /^not checked/i;

/** Cover v4: no verdict either way. Shown as "not checked yet", never as a failed claim. */
export const isUnchecked = (c: { supported: boolean; unsupported: string[] }) =>
  !c.supported && c.unsupported.length > 0 && c.unsupported.every((m) => NOT_CHECKED.test(m));

/** Why a sentence is flagged, naming the claim words the check could not find; null when the check never ran. */
export function claimReason(unsupported: string[]): string | null {
  const words = unsupported.filter((m) => !NOT_CHECKED.test(m));
  if (unsupported.length && !words.length) return null;
  return words.length ? `Not in your CV or the ad: ${words.map((w) => `"${w}"`).join(", ")}` : "Not in your CV or the ad.";
}

/** A saved note as writer events: its text, then each sentence's check, then done. No request, no model call. */
export function savedEvents(saved: { text: string; checks: { supported: boolean; unsupported: string[] }[] }): CoverEvent[] {
  const n = sentences(saved.text).length;
  const out: CoverEvent[] = [{ type: "token", text: saved.text }];
  saved.checks.slice(0, n).forEach((c, i) => {
    if (isUnchecked(c)) return;
    out.push(c.supported ? { type: "claim", sentence: i, ok: true } : { type: "claim", sentence: i, ok: false, reason: claimReason(c.unsupported) ?? undefined });
  });
  out.push({ type: "done" });
  return out;
}

export interface CoverState {
  text: string;
  /** sentence index -> why it is unsupported. Absent means supported or not yet checked. */
  unsupported: Record<number, string>;
  /** sentence index -> the CV bullet it draws on (null: none close enough). Absent means not looked up yet. */
  draws?: Record<number, { bullet: string | null; score: number; reqs?: number[]; near?: Near[] }>;
  /** Sentences whose claim check has come back (supported or not). */
  checked?: Record<number, true>;
  requirements?: string[];
  cap?: Cap;
  done: boolean;
}
export const initialCover: CoverState = { text: "", unsupported: {}, draws: {}, checked: {}, requirements: [], done: false };

/** Split into sentences, keeping the trailing space so joining restores the text. */
export function sentences(text: string): string[] {
  return text.match(/[^.!?]+(?:[.!?]+["')\]]*)?\s*/g)?.filter((s) => s.trim()) ?? [];
}
/** Sentences that are finished (end in terminal punctuation); the last one may still be growing. */
export function finishedCount(state: CoverState): number {
  const s = sentences(state.text);
  if (!s.length) return 0;
  return /[.!?]["')\]]*\s*$/.test(s[s.length - 1]) ? s.length : s.length - 1;
}

export function coverReducer(state: CoverState, e: CoverEvent): CoverState {
  switch (e.type) {
    case "token": return { ...state, text: state.text + e.text, done: false };
    case "cancel": {
      const keep = sentences(state.text).slice(0, e.from);
      const unsupported: Record<number, string> = {};
      for (const [k, v] of Object.entries(state.unsupported)) if (Number(k) < e.from) unsupported[Number(k)] = v;
      const draws: NonNullable<CoverState["draws"]> = {};
      for (const [k, v] of Object.entries(state.draws ?? {})) if (Number(k) < e.from) draws[Number(k)] = v;
      const checked: Record<number, true> = {};
      for (const k of Object.keys(state.checked ?? {})) if (Number(k) < e.from) checked[Number(k)] = true;
      return { ...state, text: keep.join(""), unsupported, draws, checked, done: false };
    }
    case "draws": return { ...state, draws: { ...state.draws, [e.sentence]: { bullet: e.bullet, score: e.score, ...(e.reqs ? { reqs: e.reqs } : {}), ...(e.near ? { near: e.near } : {}) } } };
    case "requirements": return e.list.join("\n") === (state.requirements ?? []).join("\n") ? state : { ...state, requirements: e.list };
    case "claim": {
      const unsupported = { ...state.unsupported };
      if (e.ok) delete unsupported[e.sentence]; else unsupported[e.sentence] = e.reason ?? "Not supported by your CV or the job ad";
      return { ...state, unsupported, checked: { ...state.checked, [e.sentence]: true } };
    }
    case "done": return { ...state, done: true, ...(e.cap ? { cap: e.cap } : {}) };
    case "scope": return state; // cover v7 select: the writer places the rewrite, not the reducer
    case "flag": return state; // owner 10:50: the Spaceship writer shows it beside its paragraph
    case "facts": case "variants": case "source": return state; // the old writer has no use for them
    case "replace": {
      const list = sentences(state.text);
      if (e.sentence < 0 || e.sentence >= list.length) return state;
      // The sentence's own trailing space or paragraph break stays, so the note keeps its shape.
      const tail = list[e.sentence].match(/\s*$/)![0];
      list[e.sentence] = e.text.trim() + tail;
      const drop = <T,>(r: Record<number, T> | undefined) => { const o = { ...r }; delete o[e.sentence]; return o; };
      return { ...state, text: list.join(""), unsupported: drop(state.unsupported), draws: drop(state.draws), checked: drop(state.checked) };
    }
  }
}

const TEX_ESC: Record<string, string> = {
  "\\": "\\textbackslash{}", "&": "\\&", "%": "\\%", "$": "\\$", "#": "\\#", "_": "\\_", "{": "\\{", "}": "\\}",
  "~": "\\textasciitilde{}", "^": "\\textasciicircum{}",
};
export const texEscape = (s: string) => s.replace(/[\\&%$#_{}~^]/g, (c) => TEX_ESC[c]);

/** Paragraph-ready snippet to paste into the CV's .tex; no preamble, so it never breaks the compile. */
/** The whole letter: header, greeting, body, sign-off, then the body's word count (the owner's layout). */
export function withFrame(text: string, f?: CoverLetterFrame | null): string[] {
  if (!f) return [text.trim()];
  const body = text.trim();
  const facts = f.facts?.length ? ["Company facts and sources:\n" + f.facts.map((x) => `- ${x.text} (${x.sources.map((s) => s.url).join(", ")})`).join("\n")] : [];
  return [f.header.join("\n"), f.salutation, body, f.sign_off.join("\n"), ...facts, `Body: ${body.split(/\s+/).filter(Boolean).length} words`];
}
export function toTex(text: string, f?: CoverLetterFrame | null): string {
  return withFrame(text, f).map((b) => b.split(/\n{2,}/).map((p) => p.split("\n").map(texEscape).join(" \\\\\n")).join("\n\n")).join("\n\n") + "\n";
}
export const toTxt = (text: string, f?: CoverLetterFrame | null) => withFrame(text, f).join("\n\n") + "\n";

const MOCK_NEAR = ["Built a Go service handling 2k requests per second", "Led a platform team of four", "Cut p99 latency by 40%", "Wrote the on-call runbook", "Mentored two graduates"];
const MOCK_REQS = [[0.41, 0.38, 0.2], [0.81, 0.33, 0.21], [0.3, 0.72, 0.12], [0.22, 0.2, 0.78]];

/** A fixed note streamed in small chunks. Dials change its length so tests can see a restart. */
export async function* mockCoverSource(dials: Dials, fromSentence = 0, delayMs = 0, cap: Cap = { left: 14, limit: 16 }): AsyncGenerator<CoverEvent> {
  const all = [
    "I am applying for the Backend Engineer role at Acme. ",
    "At Beta I built a Go service that handled 2k requests per second. ",
    "I would like to bring that experience to your platform team. ",
    "I also ran a Kubernetes migration. ",
  ];
  const n = dials.length < 0.34 ? 2 : dials.length < 0.67 ? 3 : 4;
  const out = all.slice(fromSentence, n);
  yield { type: "requirements", list: ["Go services at scale", "Platform team experience", "Kubernetes in production"] };
  for (let i = 0; i < out.length; i++) {
    for (const w of out[i].split(/(?<= )/)) {
      if (delayMs) await new Promise((r) => setTimeout(r, delayMs));
      yield { type: "token", text: w };
    }
    const idx = fromSentence + i;
    // Only sentence 2 restates a (fictional) CV bullet; the rest draw on none. Sentence 2 addresses the Go
    // requirement, 3 the platform team, 4 Kubernetes (which the check then cannot find in the CV).
    yield { type: "draws", sentence: idx, bullet: idx === 1 ? "Built a Go service handling 2k requests per second" : null, score: idx === 1 ? 0.84 : 0.52,
      reqs: MOCK_REQS[idx], near: MOCK_NEAR.map((t, k) => ({ bullet_id: `b${k}`, text: t, score: idx === 1 ? [0.84, 0.61, 0.55, 0.5, 0.48][k] : [0.52, 0.5, 0.47, 0.45, 0.41][k] })) };
    yield idx === 3
      ? { type: "claim", sentence: idx, ok: false, reason: "No CV bullet mentions Kubernetes" }
      : { type: "claim", sentence: idx, ok: true };
  }
  yield { type: "done", cap };
}

const MODE_WORDS = /\b(fully[- ]remote|remote[- ]friendly|remote|hybrid|on[- ]?site|in[- ]office|office|distributed|global|anywhere|worldwide|travel[- ]required|n\/a)\b/gi;
/** A location line with its work-mode words taken out: "Hybrid" or "Remote-Friendly" is never printed as a place. */
export function placeOf(raw: string): string {
  return raw.replace(MODE_WORDS, " ").replace(/[\s,;|/()\-]+$/g, "").replace(/^[\s,;|/()\-]+/g, "").replace(/\s+/g, " ").trim();
}

/**
 * The letter's frame as the tailor will make it (services/tailor/letter.py frame), from what the page already has:
 * today's date, the company, the place and the role. The name and contact lines are kept as blank lines, so the body
 * starts where it will stay when the real frame arrives with the stream (final-4 N2: a 262 px jump at about 3.5 s).
 */
/**
 * Lane clen: the body's length target and cap at a length dial value, as the tailor's letter.target and letter.cap work
 * them out (500 words at 0.5, scaled 0.75 to 1.25, to the nearest 10 rounding halves to even; the cap 15% over). Used
 * until a done event brings the tailor's own numbers.
 */
export function letterLength(length: number): { target: number; cap: number } {
  const x = (500 * (0.75 + 0.5 * Math.min(1, Math.max(0, length)))) / 10;
  let r = Math.round(x);
  if (Math.abs(x - Math.trunc(x)) === 0.5 && r % 2) r -= 1;
  const target = r * 10;
  return { target, cap: Math.floor(target * 1.15) };
}

export function draftFrame(job: JobEvent, today = new Date()): Pick<CoverLetterFrame, "header" | "salutation" | "sign_off"> {
  const one = (v: unknown) => String(v ?? "").split(/\s+/).filter(Boolean).join(" ");
  const loc = job.location;
  let place = [loc?.city, loc?.country].map(one).filter(Boolean).join(", ") || placeOf(one(loc?.raw));
  if (job.remote === "remote" || job.remote === "hybrid") place = place ? `${place} (${job.remote})` : job.remote[0].toUpperCase() + job.remote.slice(1);
  const date = `${today.getDate()} ${today.toLocaleString("en-GB", { month: "long" })} ${today.getFullYear()}`;
  const blank = "\u00a0";
  return {
    header: [blank, blank, "", date, "", "Hiring Manager", ...[one(job.company?.name), place].filter(Boolean), "", `Subject: Application for ${one(job.title) || "the role"}`],
    salutation: "Dear Hiring Manager,",
    sign_off: ["Kind regards,", blank],
  };
}

/** Cover v6: the writer's view, kept on the device. Letter (the default) is the letter and its knob; Plan adds the
 *  outline before a draft, the requirement cards, checks, facts and sentence tools. */
export const COVER_VIEW_KEY = "wl.cover.view";
export function readCoverView(): "letter" | "plan" {
  try { return localStorage.getItem(COVER_VIEW_KEY) === "plan" ? "plan" : "letter"; } catch { return "letter"; }
}
