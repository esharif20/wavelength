// Cover feel 3 E (owner 2026-12-06: "the IDE thing where you highlight things and see they're contributing"): which
// lead or vector each new sentence answers to. Leads are scored by links (bge, no model call): the lead phrases as
// sentences against the new sentence, one call per sentence. Vectors use the realisation `p` already tracked.

/** One source a sentence answers to: a lead (box, CV line or ad phrase) or a vector, by its index, and its score. */
export type TraceSource = { kind: "lead" | "vector"; index: number; score: number }

/**
 * A sentence answers to a source at this score or more. bge cosines of a sentence to an unrelated phrase sit near
 * 0.2 to 0.3 after the links scale; a lead the sentence is about scores 0.5 or more (not measured on live letters yet).
 */
export const TRACE_MIN = 0.4
/** At most this many sources are shown for one sentence. */
export const TRACE_TOP = 2

/** The sources a sentence answers to, best first: every lead or vector at TRACE_MIN or more, at most TRACE_TOP. */
export function sourcesOf(leadScores: readonly number[], vectorScores: readonly (number | undefined)[], min = TRACE_MIN): TraceSource[] {
  const all: TraceSource[] = [
    ...leadScores.map((score, index) => ({ kind: "lead" as const, index, score })),
    ...vectorScores.flatMap((score, index) => (score === undefined ? [] : [{ kind: "vector" as const, index, score }])),
  ]
  // A vector before a lead at the same score: the owner set it on purpose, a lead may be the letter's own box.
  return all.filter((s) => s.score >= min).sort((a, b) => b.score - a.score || (a.kind === b.kind ? a.index - b.index : a.kind === "vector" ? -1 : 1)).slice(0, TRACE_TOP)
}

/** The source a sentence answers to most, if any. */
export const sourceOf = (leadScores: readonly number[], vectorScores: readonly (number | undefined)[], min = TRACE_MIN) => sourcesOf(leadScores, vectorScores, min)[0]
