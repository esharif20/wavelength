// JR-65: today's radar in plain words, from GET /activity events: scanned -> passed your rules -> above your bar -> picked.
import type { Activity, ActivityEvent, InboxItem } from "./jobtypes";
import { postedKnown } from "./jobs";

export interface Funnel {
  scanned: number; passed: number; above: number; picked: number;
  /** Why postings were removed, biggest first; each carries its jobs so the chip can list them. */
  removed: { rule: string; count: number; events: ActivityEvent[] }[];
}

export function funnelOf(a: Activity | null): Funnel {
  const ev = a?.events ?? [];
  const live = ev.filter((e) => e.outcome !== "closed");
  const gone = live.filter((e) => e.outcome === "removed");
  const by = new Map<string, ActivityEvent[]>();
  for (const e of gone) by.set(e.rule || "a rule", [...(by.get(e.rule || "a rule") ?? []), e]);
  return {
    scanned: ev.length,
    passed: live.length - gone.length,
    above: live.filter((e) => e.outcome === "delivered" || e.outcome === "above_bar").length,
    picked: live.filter((e) => e.outcome === "delivered").length,
    removed: [...by.entries()].map(([rule, events]) => ({ rule, count: events.length, events })).sort((x, y) => y.count - x.count),
  };
}

const SOURCE_LABEL: Record<string, string> = { ashby: "Ashby", greenhouse: "Greenhouse", lever: "Lever", workable: "Workable", linkedin: "LinkedIn", hn: "Hacker News", github: "GitHub" };
const sourceName = (s: string) => SOURCE_LABEL[s.toLowerCase()] ?? s;

/** A rule name for people: "junk_title" reads "junk title". */
export const ruleName = (rule: string): string => rule.replace(/_/g, " ").toLowerCase();

export function span(ms: number): string {
  const m = Math.round(ms / 60000);
  if (m < 1) return "under a minute";
  if (m < 60) return `${m} min`;
  const h = ms / 3600000;
  return h < 10 ? `${(Math.round(h * 10) / 10).toString().replace(/\.0$/, "")} h` : `${Math.round(h)} h`;
}
const clock = (iso: string) => new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });

/** "Posted 14:31 on Ashby", "reached you 14:36 (5 min)", "3 h before LinkedIn": one short step each, absent when unknown. */
export function timelineOf(it: InboxItem): string[] {
  const out: string[] = [];
  const posted = Date.parse(it.event.published_at), reached = Date.parse(it.hops?.delivered ?? "");
  if (postedKnown(it.event.published_at)) out.push(`Posted ${clock(it.event.published_at)} on ${sourceName(String(it.event.source))}`);
  if (Number.isFinite(reached)) out.push(`reached you ${clock(it.hops!.delivered!)}${postedKnown(it.event.published_at) && reached >= posted ? ` (${span(reached - posted)})` : ""}`);
  // JR-69: lead_s is how long before LinkedIn's copy this one reached you (seconds); else work it out from linkedin_at.
  const sg = it.sightings;
  const lead = sg?.lead_s ?? (sg?.linkedin_at && Number.isFinite(reached) ? (Date.parse(sg.linkedin_at) - reached) / 1000 : 0);
  if (lead && lead > 0) out.push(`${span(lead * 1000)} before LinkedIn`);
  return out;
}
