/**
 * The aim: what the owner is open to, as interest phrases (own spokes) with a tier each. A tier IS the spoke weight the
 * Steer dial edits (services/api/internal/aim Tier), so a dialled weight reads back as its nearest tier.
 */
export type TierId = "primary" | "open" | "maybe";
export const TIERS: { id: TierId; label: string; weight: number }[] = [
  { id: "primary", label: "Primary", weight: 0.35 },
  { id: "open", label: "Open to", weight: 0.25 },
  { id: "maybe", label: "Maybe", weight: 0.15 },
];

export function tierOf(w: number): TierId | null {
  if (!(w > 0)) return null;
  let best = TIERS[0];
  for (const t of TIERS) if (Math.abs(w - t.weight) < Math.abs(w - best.weight)) best = t;
  return best.id;
}

export interface ParsedAim { chips: { label: string; text: string; tier: TierId }[]; role_types: string[]; notes: string[] }

const HEDGES: Record<string, TierId> = {
  mainly: "primary", mostly: "primary", primarily: "primary", especially: "primary", ideally: "primary", "focus on": "primary",
  "open to": "open", also: "open", "interested in": "open", maybe: "maybe", perhaps: "maybe", possibly: "maybe", "at a push": "maybe",
};
const FILLERS = ["i'm looking for", "looking for", "i want", "i'd like", "roles in", "jobs in", "work in", "things like", "such as", "like", "in", "on", "with", "for", "some", "a", "an", "the", "to"];
const LEVELS: [RegExp, string[], string?][] = [
  [/\b(early[- ]careers?|entry[- ]level)\b/gi, ["graduate", "junior", "internship"]],
  [/\b(new grads?|graduates?|grads?)\b/gi, ["graduate"]],
  [/\b(juniors?|jr)\b/gi, ["junior"]],
  [/\b(internships?|interns?)\b/gi, ["internship"]],
  [/\b(placements?|year in industry)\b/gi, ["placement"]],
  [/\b(senior|staff|principal)\b/gi, [], "senior: there is no role type for it; 'Up to' in your rules sets the highest level"],
];
const ACRONYMS: Record<string, string> = {
  fde: "forward deployed engineer", swe: "software engineer", sre: "site reliability engineering", ml: "machine learning",
  mle: "machine learning engineer", nlp: "natural language processing", hpc: "high performance computing", llms: "large language models",
  llm: "large language model", rl: "reinforcement learning", infra: "infrastructure",
};
const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const byLen = (a: string[]) => [...a].sort((x, y) => y.length - x.length).map(esc).join("|");
const LEAD = new RegExp(`^\\s*(${byLen([...Object.keys(HEDGES), ...FILLERS])})\\b\\.?\\s*`, "i");
const TRAIL = /\s*\b(roles|role|jobs|job|positions|position|work|stuff|opportunities|type)\s*$/i;
const ACR = new RegExp(`\\b(${byLen(Object.keys(ACRONYMS))})\\b`, "gi");

/** A small mirror of the api's rules parser, for the sample store only. */
export function parseAim(text: string): ParsedAim {
  const out: ParsedAim = { chips: [], role_types: [], notes: [] };
  const seen = new Set<string>();
  let tier: TierId = "open";
  for (let seg of text.split(/[,;\n/&]|\b(?:and|or|plus)\b/i)) {
    if (!seg) continue;
    for (const [re, types, note] of LEVELS) {
      if (!seg.match(re)) continue;
      seg = seg.replace(re, " ");
      for (const t of types) if (!out.role_types.includes(t)) out.role_types.push(t);
      if (note && !out.notes.includes(note)) out.notes.push(note);
    }
    seg = seg.split(/\s+/).filter(Boolean).join(" ");
    for (;;) {
      const m = seg.match(LEAD);
      if (m) { const h = HEDGES[m[1].toLowerCase()]; if (h) tier = h; seg = seg.slice(m[0].length); continue; }
      const t = seg.replace(TRAIL, "");
      if (t === seg) break;
      seg = t;
    }
    const label = seg.replace(/^[\s.!?:"'()-]+|[\s.!?:"'()-]+$/g, "").slice(0, 40).trim();
    if (label.length < 2 || !/[\p{L}\p{N}]/u.test(label) || seen.has(label.toLowerCase())) continue;
    seen.add(label.toLowerCase());
    out.chips.push({ label, text: label.replace(ACR, (w) => ACRONYMS[w.toLowerCase()]), tier });
  }
  return out;
}

/** The owner's aim: own spokes weighted above zero, most wanted first. */
export function aimOf(p: { own_spokes?: { id: string; label: string }[]; weights: Record<string, number> }) {
  return (p.own_spokes ?? []).filter((s) => (p.weights[s.id] ?? 0) > 0).sort((a, b) => (p.weights[b.id] ?? 0) - (p.weights[a.id] ?? 0));
}

/** The Stretch dial's words: it scales the interests, each counting (1 + stretch) times its weight. */
export function stretchText(stretch: number, hasAim: boolean) {
  if (!hasAim) return "No interests to stretch yet";
  // Plain words, not "Interests ×1.30" (final-5 heuristic 2).
  return stretch <= 0 ? "Interests as set" : `Interests up ${Math.round(stretch * 100)}%`;
}
