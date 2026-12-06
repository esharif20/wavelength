// Cover feel D (brief cover-feel-1206): the owner's saved letter opened with a "Version 1" line and its first sentence
// said twice. The tailor tidies a letter when it serves or stores one (services/tailor letter.py, cover.tidy), but the
// web reads the stored letter straight from the tailoring, so a letter stored before those guards reached the page as
// it was. This is the same tidy, ported: the patterns are letter.py's _LABEL, _RULE_LINE and _META.
import { sentences } from "./cover";

const SECTION = String.raw`(?:opening|introduction|intro|closing|conclusion|sign[- ]?off|body|why (?:this|the) (?:company|role|firm|team|job)|why (?:i|me)(?: fit| am a fit)?|fit|motivation)`;
const NUMBERED = String.raw`(?:version|option|spoke|draft|alternative|alt|variant|ending|paragraph|para|section|part|sentence)\s*#?\s*\d+`;
const LABEL = new RegExp(
  String.raw`^[\s>*_#]*(?:\d+[.)]\s*)?(?:(?:` + NUMBERED + String.raw`)\s*(?:\((?:[^)]{0,40})\))?\s*[:.)\-–—]*\s*` +
  String.raw`(?:` + SECTION + String.raw`\b\s*(?:paragraph)?\s*(?:\([^)]{0,40}\))?\s*[:.\-–—]*\s*)?` +
  String.raw`|` + SECTION + String.raw`\s*(?:paragraph)?\s*(?:\([^)]{0,40}\))?\s*(?:[:\-–—]+\s*|$))[*_]*\s*`, "i");
const RULE_LINE = /^\s*(?:[-*_=]{3,}|#+)\s*$/;
const META = new RegExp(
  String.raw`\b(?:I(?:'ll| will| am going to| shall| need to| should)(?: now)? (?:rewrite|revise|redo|rework)\b` +
  String.raw`|I(?:'ll| will| am going to| shall| need to| should)(?: now)? (?:write|draft|fix|remove|correct|adjust|shorten|expand) ` +
  String.raw`(?:the|this|a|an|my) (?:\w+ )?(?:letter|paragraph|sentence|draft|version|text|opening|closing)\b` +
  String.raw`|let me (?:rewrite|revise|redo|fix|try)\b` +
  String.raw`|(?:the|this|my|that) (?:current|previous|above|earlier|revised) (?:draft|version|rewrite|output|response|paragraph|letter)\b` +
  String.raw`|(?:this|the) (?:cover letter )?draft\b|(?:prohibited|banned|forbidden|disallowed) (?:terms?|words?|phrases?|patterns?)` +
  String.raw`|as an AI\b|language model\b|here(?: is|'s) (?:a|an|the|my|your) (?:revised |rewritten |new |updated |cover )?(?:draft|version|letter|paragraph|sentence|rewrite)` +
  String.raw`|word count\b|the (?:prompt|instructions)\b|(?:rewrite|rewriting) the (?:entire|whole|paragraph|sentence|letter)` +
  String.raw`|(?:uses?|using|repeats?|repeating) (?:the )?(?:word|term|phrase|company name)s?\b|\bversion \d` +
  String.raw`|^\s*(?:note|notes|output|answer|response|draft|revision)\s*:)`, "i");

/** letter.py's REPEAT_*: how alike two sentences are before the second is a repeat of the first. */
const REPEAT_RATIO = 0.9, REPEAT_MIN_WORDS = 12, REPEAT_INSIDE_MIN_WORDS = 6, REPEAT_INSIDE_SHARE = 0.6, REPEAT_RUN_WORDS = 10, REPEAT_RUN_SHARE = 0.7;

/** `text` without label lines or label prefixes ("Version 1", "Paragraph 2: Why this company", "---"). */
export function unlabel(text: string): string {
  const out: string[] = [];
  for (const ln of text.split("\n")) {
    if (RULE_LINE.test(ln)) continue;
    let s = ln;
    for (let k = 0; k < 2; k++) { // "Version 1" then "Opening:" on the same line
      const m = LABEL.exec(s);
      if (!m || !m[0].trim()) break;
      s = s.slice(m[0].length);
    }
    if (s !== ln && !s.trim()) continue;
    out.push(s);
  }
  return out.join("\n");
}

export const isMeta = (sentence: string) => { const s = sentence.trim(); return META.test(s) || (!!s && !unlabel(s).trim()); };
export const norm = (sentence: string) => (sentence.toLowerCase().match(/[a-z0-9']+/g) ?? []).join(" ");

/** The longest run of words the two lists share, side by side. */
function run(a: string[], b: string[]) {
  let best = 0, prev = new Array<number>(b.length + 1).fill(0);
  for (const x of a) {
    const row = [0];
    for (let j = 0; j < b.length; j++) { const n = x === b[j] ? prev[j] + 1 : 0; row.push(n); if (n > best) best = n; }
    prev = row;
  }
  return best;
}

/** Words the two lists share in order (the longest common subsequence), for the likeness ratio. */
function common(a: string[], b: string[]) {
  let prev = new Array<number>(b.length + 1).fill(0);
  for (const x of a) {
    const row = [0];
    for (let j = 0; j < b.length; j++) row.push(x === b[j] ? prev[j] + 1 : Math.max(prev[j + 1], row[j]));
    prev = row;
  }
  return prev[b.length];
}

/** Whether two normalised sentences (norm) are the same sentence or nearly so (letter.py near). */
export function near(a: string, b: string): boolean {
  if (a === b) return !!a;
  const wa = a.split(" ").filter(Boolean), wb = b.split(" ").filter(Boolean);
  const [short, long] = wa.length <= wb.length ? [wa, wb] : [wb, wa];
  if (short.length >= REPEAT_INSIDE_MIN_WORDS && short.length >= REPEAT_INSIDE_SHARE * long.length && ` ${long.join(" ")} `.includes(` ${short.join(" ")} `)) return true;
  // The same sentence with another lead-in ("In my last role I built X", "Earlier on, I built X").
  const shared = run(wa, wb);
  if (shared >= REPEAT_RUN_WORDS && shared >= REPEAT_RUN_SHARE * short.length) return true;
  if (short.length < REPEAT_MIN_WORDS) return false;
  return (2 * common(wa, wb)) / (wa.length + wb.length) >= REPEAT_RATIO;
}

/**
 * A stored letter without label lines, notes about the draft, or a sentence that nearly repeats one anywhere before it
 * in the letter. A letter with none of those comes back byte for byte.
 */
export function tidyLetter(text: string): string {
  let changed = false;
  const seen: string[] = [];
  const paras: string[] = [];
  for (const block of text.split(/\n\s*\n/)) {
    const bare = unlabel(block);
    if (bare !== block) changed = true;
    let kept = "";
    for (const piece of sentences(bare)) {
      const n = norm(piece);
      if (isMeta(piece) || seen.some((y) => near(n, y))) { changed = true; continue; }
      kept += piece;
      seen.push(n);
    }
    if (kept.trim()) paras.push(kept.trim());
    else if (block.trim()) changed = true;
  }
  return changed ? paras.join("\n\n") : text;
}
