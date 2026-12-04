import type { OwnSpoke } from "./jobtypes";
import { partName } from "./jobtypes";

export type MatchLabel = "Strong" | "Good" | "Stretch" | "Below your bar";

/** JR-62: the score in a word, by how far it clears the owner's bar. */
export function matchLabel(score: number, bar: number): MatchLabel {
  const over = score - bar;
  return over >= 0.1 ? "Strong" : over >= 0.03 ? "Good" : over >= 0 ? "Stretch" : "Below your bar";
}

export type FitWord = "Strong" | "Partial" | "Weak";

/** A requirement's fit (its best CV bullet) in a word. Strong is "met" (0.6 and up, FitMap's MET); the number
 *  stays in a tooltip and for screen readers. */
export function fitWord(score: number): FitWord {
  return score >= 0.6 ? "Strong" : score >= 0.45 ? "Partial" : "Weak";
}

/** text is the sentence (tooltip, screen readers); short is the chip, three words at most (final-4 N5). */
export interface Reason { sign: "+" | "−"; text: string; short: string }

/** What raised or lowered the score, in plain sentences, biggest first; the numbers stay behind "Show the maths". */
export function reasons(contributions: Record<string, number>, own: OwnSpoke[]): Reason[] {
  const out: (Reason & { w: number })[] = [];
  const cv = contributions.cv ?? contributions.base;
  if (cv !== undefined) out.push({ w: Math.abs(cv) + 1, sign: cv >= 0.02 ? "+" : "−", text: cv >= 0.5 ? "Your CV fits the requirements strongly" : cv >= 0.3 ? "Your CV fits the requirements reasonably" : "Your CV only loosely fits the requirements",
    short: cv >= 0.5 ? "Strong CV fit" : cv >= 0.3 ? "Fair CV fit" : "Loose CV fit" });
  const t = contributions.target;
  if (t !== undefined && Math.abs(t) >= 0.02) out.push({ w: Math.abs(t) + 0.5, sign: t >= 0 ? "+" : "−", text: t >= 0 ? "It is close to the role you aim for" : "It is far from the role you aim for", short: t >= 0 ? "Near your aim" : "Far from aim" });
  for (const [k, v] of Object.entries(contributions)) {
    if (k === "cv" || k === "base" || k === "target" || Math.abs(v) < 0.02) continue;
    const spoke = own.find((s) => s.id === k);
    const name = spoke ? spoke.label : partName(k);
    out.push({ w: Math.abs(v), sign: v >= 0 ? "+" : "−", text: spoke ? (v >= 0 ? `Matches your interest: ${name}` : `Far from your interest: ${name}`) : v >= 0 ? `Leans ${name}, which you turned up` : `${name}-heavy, which you turned down`,
      short: name.split(/\s+/).slice(0, 3).join(" ") });
  }
  return out.sort((a, b) => b.w - a.w).slice(0, 5).map(({ sign, text, short }) => ({ sign, text, short }));
}
