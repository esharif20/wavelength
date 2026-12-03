// What-if skills (POST /whatif) and Taste Mirror (GET /taste) shapes, plus the pure helpers the panels use.
// Endpoints belong to lane jobs (JR-26); until they land, `mockWhatIf` and `mockTaste` stand in.
// Shapes follow the JR-26 line in plan.md; the Lead confirms field names at merge.

export type Call = <T>(method: "GET" | "POST", path: string, body?: unknown) => Promise<T>;

export interface WhatIfSkill {
  skill: string;
  /** Current jobs that would cross the bar if the profile gained one bullet naming this skill. */
  crosses: number;
  /** The same count split by Stretch direction: roles at your level vs roles a step up. */
  split: { level: number; stretch: number };
}
export interface WhatIfResult { skills: WhatIfSkill[] }

export interface JobRef { event_id: string; title: string; company: string }
export interface TasteProposal {
  concept: string;
  /** Mean contribution of this Concept for jobs you kept and for jobs you skipped. */
  kept_mean: number;
  skipped_mean: number;
  from: number;
  to: number;
  add: JobRef[];
  drop: JobRef[];
}
export interface TasteResult { kept: number; skipped: number; proposals: TasteProposal[] }

export const whatIf = (call: Call, skills: string[]) => call<WhatIfResult>("POST", "/whatif", { skills });
export const taste = (call: Call) => call<TasteResult>("GET", "/taste");

/** Split "kubernetes, Go" into trimmed, de-duplicated (case-insensitive) names, keeping the first spelling. */
export function parseSkills(input: string, existing: string[] = []): string[] {
  const seen = new Set(existing.map((s) => s.toLowerCase()));
  const out: string[] = [];
  for (const raw of input.split(/[,\n;]/)) {
    const s = raw.trim().replace(/\s+/g, " ");
    if (!s || s.length > 40 || seen.has(s.toLowerCase())) continue;
    seen.add(s.toLowerCase());
    out.push(s);
  }
  return out;
}

export const plusRoles = (n: number) => `+${n} ${n === 1 ? "role" : "roles"}`;

/** "0.30 → 0.45 (+0.15)" with a real minus sign, so a screen reader reads a decrease as one. */
export function describeChange(from: number, to: number): string {
  const d = to - from;
  const sign = d < 0 ? "−" : "+";
  return `${from.toFixed(2)} → ${to.toFixed(2)} (${sign}${Math.abs(d).toFixed(2)})`;
}

/** Net effect of accepting a proposal, as one plain sentence. */
export function previewLine(p: TasteProposal): string {
  const a = p.add.length, d = p.drop.length;
  if (!a && !d) return "No current job changes.";
  return `Adds ${a} ${a === 1 ? "job" : "jobs"}, drops ${d}.`;
}

export const mockWhatIf = async (skills: string[]): Promise<WhatIfResult> => ({
  skills: skills.map((skill, i) => ({ skill, crosses: 7 - i * 3 > 0 ? 7 - i * 3 : 0, split: { level: 5 - i * 2 > 0 ? 5 - i * 2 : 0, stretch: 2 } })),
});

export const mockTaste = async (): Promise<TasteResult> => ({
  kept: 14, skipped: 31,
  proposals: [{
    concept: "Systems", kept_mean: 0.41, skipped_mean: 0.22, from: 0.3, to: 0.45,
    add: [{ event_id: "e1", title: "Backend Engineer", company: "Acme" }],
    drop: [{ event_id: "e2", title: "Data Analyst", company: "Beta" }],
  }],
});
