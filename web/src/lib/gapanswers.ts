// Cover v5 gap questions: "Have you done <requirement>? Where?" The owner's answer is stored (profile_evidence) and
// becomes evidence for later letters, marked "from your answer". Pure helpers; the api calls live in jobsapi.
import type { Profile } from "./jobtypes";

export const ANSWER_MAX = 280;
export const ANSWER_PREFIX = "answer:";

/** The question for a requirement the CV does not show, its requirement cut to six words. */
export function askOf(requirement: string): string {
  const words = requirement.trim().replace(/[.?!:;,]+$/, "").split(/\s+/).filter(Boolean);
  const short = words.slice(0, 6).join(" ") + (words.length > 6 ? "…" : "");
  return `Have you done ${short.charAt(0).toLowerCase()}${short.slice(1)}? Where?`;
}

/** The CV's sections, in CV order, for "which role or project". */
export function sectionsOf(p: Pick<Profile, "bullets"> | null | undefined): string[] {
  return [...new Set((p?.bullets ?? []).map((b) => b.section.trim()).filter(Boolean))];
}

/** An evidence line's source as the owner reads it: their CV, or an answer they gave. */
export const fromOf = (bulletId: string) => (bulletId.startsWith(ANSWER_PREFIX) ? "from your answer" : "from your CV");
