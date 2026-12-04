// The Live dock (lane mail): today's jobs as radar blips and as dots down the pipeline. Pure geometry and data here;
// LiveDock draws it on one canvas in one rAF loop.
import type { ActivityEvent, InboxItem } from "./jobtypes";

/** Role families, in their order round the radar (clockwise from the top). Labels are one or two words. */
export const FAMILIES = [
  { id: "backend", label: "Backend" },
  { id: "infra", label: "Infra" },
  { id: "data", label: "Data" },
  { id: "ml", label: "ML / AI" },
  { id: "web", label: "Web" },
  { id: "mobile", label: "Mobile" },
  { id: "security", label: "Security" },
  { id: "other", label: "Other" },
] as const;
export type Family = (typeof FAMILIES)[number]["id"];

// Checked in this order, so "ML Platform Engineer" is ML, not Backend, and "Data Infrastructure" is Infra.
const RULES: [RegExp, Family][] = [
  [/\b(machine learning|ml|ai|deep learning|nlp|computer vision|llm|research scientist|applied scientist)\b/i, "ml"],
  [/\b(security|appsec|secops|pentest\w*)\b/i, "security"],
  [/\b(mobile|ios|android|flutter)\b/i, "mobile"],
  [/\b(infra\w*|devops|sre|site reliability|cloud|kubernetes|systems|platform|network\w*)\b/i, "infra"],
  [/\b(data|analytics|analyst|bi)\b/i, "data"],
  [/\b(front[- ]?end|frontend|web|ui|react|full[- ]?stack)\b/i, "web"],
  [/\b(back[- ]?end|backend|software|developer|engineer|programmer|go|java|python)\b/i, "backend"],
];

export function familyOf(title: string): Family {
  for (const [re, f] of RULES) if (re.test(title)) return f;
  return "other";
}

/** A stable 0..1 from an id, so a blip keeps its place in its sector across renders and reloads. */
export function hash01(id: string): number {
  let h = 2166136261;
  for (let i = 0; i < id.length; i++) h = Math.imul(h ^ id.charCodeAt(i), 16777619);
  return ((h >>> 0) % 10007) / 10007;
}

/** How far the fit reaches either side of the bar on the radar: a job this far above it sits near the centre. */
export const FIT_SPAN = 0.2;
/** The bar's ring, as a fraction of the radius. */
export const BAR_RING = 0.5;

/** Distance from the centre (0..1) for a score against its bar: closer is a better fit; the bar is the middle ring. */
export function radiusOf(score: number, bar: number): number {
  const r = BAR_RING - ((score - bar) / FIT_SPAN) * (BAR_RING - 0.06);
  return Math.min(0.97, Math.max(0.06, r));
}

/** Angle in radians (0 at the top, clockwise) for a job: its family's sector, spread inside it by its id. */
export function angleOf(id: string, family: Family): number {
  const i = FAMILIES.findIndex((f) => f.id === family);
  const w = (2 * Math.PI) / FAMILIES.length;
  return i * w + (0.12 + 0.76 * hash01(id)) * w;
}

export type Fate = "picked" | "above" | "below" | "removed";
export interface Blip {
  id: string; title: string; company: string; url: string;
  family: Family; angle: number; r: number; score: number; fate: Fate;
  /** When it arrived (ms epoch). */
  at: number;
  /** It arrived today. False for a pick delivered on an earlier day (an inbox fill): it counts at the matcher and
   *  You, not at ingest, embedder or router, so steering never changes how many jobs came in (final-5 R4). */
  today: boolean;
  /** In the inbox: a click opens it there. Otherwise a click opens the posting. */
  listed: boolean;
  /** Real milliseconds into each pipeline node after ingest (embedder, router, matcher, you); null where not recorded. */
  legs: (number | null)[];
  /** The matcher shard that scored it, when known. */
  shard?: number;
  /** A removed job's log entry: its rule names the reason, and "Show anyway" sends it to the inbox. */
  ev?: ActivityEvent;
}

/** A removed job sits outside the bar ring whatever its score: a rule cut it, so its fit is not the point. */
export function removedRadius(id: string): number {
  return BAR_RING + 0.12 + 0.33 * hash01(`${id}:r`);
}

// The router's rule ids (search.Rule*, plus the sample's wording) as two words.
const REASONS: Record<string, string> = {
  seniority: "Too senior", "too senior": "Too senior", country: "Wrong country", visa: "Needs visa", field: "Wrong field",
  role_type: "Wrong role", interest: "Off interest", avoid: "Avoided topic", eligibility: "Not eligible", junk_title: "Not a job",
};

/** A removal reason in at most two words. */
export function reasonOf(rule?: string): string {
  if (!rule) return "Rule";
  const known = REASONS[rule.toLowerCase()];
  if (known) return known;
  const w = rule.replace(/_/g, " ").trim().split(/\s+/).slice(0, 2).join(" ").toLowerCase();
  return w.charAt(0).toUpperCase() + w.slice(1);
}

const ms = (iso?: string | null) => (iso ? Date.parse(iso) : NaN);

/** The pipeline's nodes, left to right. Labels are at most two words. */
export const NODES = ["Ingest", "Embedder", "Router", "Matcher", "You"] as const;

/** Each hop's real time: embedded minus published, routed minus embedded, and so on. */
export function legsOf(h: InboxItem["hops"] | undefined): (number | null)[] {
  const t = [h?.published, h?.embedded, h?.routed, h?.matched, h?.delivered].map(ms);
  return [1, 2, 3, 4].map((i) => {
    const d = t[i] - t[i - 1];
    return Number.isFinite(d) && d >= 0 ? d : null;
  });
}

/** The last node (index into NODES) a job reached: removed by a rule at the router, under the bar at the matcher. */
export const stopOf = (fate: Fate) => (fate === "removed" ? 2 : fate === "below" ? 3 : 4);

/**
 * Today's jobs as blips: every inbox job that reached the owner since `dayStart`, and every other posting the
 * activity log saw arrive since then (closed ones aside). Oldest first.
 */
export function blipsOf(items: InboxItem[], events: ActivityEvent[], dayStart: number, picked?: ReadonlySet<string>): Blip[] {
  const out = new Map<string, Blip>();
  for (const it of items) {
    if (it.kind === "hiring_soon" || !it.event) continue;
    const at0 = ms(it.hops?.delivered) || ms(it.hops?.published) || ms(it.event.published_at);
    // Today's picks reach "You" whenever they were delivered (an inbox fill delivers archived jobs), so the dock's
    // count agrees with the list's "N picked today" (final-3 F2).
    const pick = !!picked?.has(it.event_id);
    if (!(at0 >= dayStart) && !pick) continue;
    const at = Math.max(at0 || dayStart, dayStart);
    const family = familyOf(it.event.title);
    const above = pick || it.score >= it.threshold;
    out.set(it.event_id, {
      id: it.event_id, title: it.event.title, company: it.event.company?.name ?? "", url: it.event.url,
      family, angle: angleOf(it.event_id, family), r: radiusOf(it.score, it.threshold), score: it.score,
      fate: above ? "picked" : "below", at, today: at0 >= dayStart, listed: true, legs: legsOf(it.hops), ...(it.route?.shards?.length ? { shard: it.route.shards[0] } : {}),
    });
  }
  for (const e of events) {
    const at = ms(e.arrived_at);
    if (out.has(e.event_id) || e.outcome === "closed" || !(at >= dayStart)) continue;
    const family = familyOf(e.title);
    const fate: Fate = e.outcome === "removed" ? "removed" : e.outcome === "delivered" ? "picked" : e.outcome === "above_bar" ? "above" : "below";
    out.set(e.event_id, {
      id: e.event_id, title: e.title, company: e.company?.name ?? "", url: e.url, family, angle: angleOf(e.event_id, family),
      // Every routed job carries its hop times (/activity, from the router's stamps), delivered or not.
      r: fate === "removed" ? removedRadius(e.event_id) : radiusOf(e.score ?? 0, e.bar ?? 0.5), score: e.score ?? 0, fate, at, today: true, listed: false,
      legs: [e.embed_ms ?? null, e.route_ms ?? null, e.match_ms ?? null, e.deliver_ms ?? null],
      ...(fate === "removed" ? { ev: e } : {}),
    });
  }
  return [...out.values()].sort((a, b) => a.at - b.at);
}

/** Screen time for one hop of a dot: the real time squeezed onto 220..900 ms, so a 3 s embed is slow but not a stall. */
export function legMs(real: number | null): number {
  if (real === null) return 320;
  return Math.round(Math.min(900, Math.max(220, 180 + 160 * Math.log10(1 + real))));
}

/** "212 ms", "3.4 s". */
export const msText = (x: number) => (x < 1000 ? `${Math.round(x)} ms` : `${(x / 1000).toFixed(1)} s`);

/** Fired when the owner says "Show anyway" on a removed job; the detail is the ActivityEvent. The inbox listens. */
export const SHOW_ANYWAY = "wl:show-anyway";
