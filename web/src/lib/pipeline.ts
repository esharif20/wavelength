// The dock's Engineering view ("what would have caught today") and Today's radar headline, built only from what
// the page already holds: the inbox's deliveries (each embeds its route and hops) and GET /activity. No new polling.
import type { ActivityEvent, InboxItem, SourceSweep } from "./jobtypes";

const HOUR = 3600e3;
const DAY = 24 * HOUR;
const ms = (iso: string | undefined | null) => (iso ? Date.parse(iso) : NaN);

export interface HourBucket { start: number; push: number; fill: number }

/** The last 24 hours of deliveries, one bucket per hour (oldest first, the last ends now). A delivery is "fill" when the
 *  api filled the list from the archive (route.mode "fill"), else "push": a live match as the job arrived. */
export function pushFillByHour(items: InboxItem[], now: number): HourBucket[] {
  const out = Array.from({ length: 24 }, (_, i) => ({ start: now - (24 - i) * HOUR, push: 0, fill: 0 }));
  for (const it of items) {
    const t = ms(it.hops?.delivered);
    if (!(t <= now && now - t < DAY)) continue;
    const b = out[23 - Math.floor((now - t) / HOUR)];
    if (it.route?.mode === "fill") b.fill++;
    else b.push++;
  }
  return out;
}

export interface SourceRow {
  id: string; lastCheck: string; nextDue: string; outcome: SourceSweep["outcome"]; held: boolean; error?: string;
  /** Postings the last poll published. */
  published: number;
  /** Today's lifecycle events from this source, for the jobs the page can place (an event is joined to its source
   *  through the inbox; /activity does not say the source itself). */
  opened: number; closed: number; refreshed: number;
}

/** Every polled source: held by the close breaker first, then failing ones, then by last poll, newest first. */
export function sourceRows(sources: SourceSweep[], events: ActivityEvent[], items: InboxItem[], now: number): SourceRow[] {
  const src = new Map(items.map((it) => [it.event_id, it.event?.source] as const));
  const counts = new Map<string, { opened: number; closed: number; refreshed: number }>();
  for (const e of events) {
    const s = src.get(e.event_id);
    const t = ms(e.arrived_at);
    if (!s || !(now - t < DAY)) continue;
    const c = counts.get(s) ?? { opened: 0, closed: 0, refreshed: 0 };
    if (e.lifecycle === "opened" || e.lifecycle === "closed" || e.lifecycle === "refreshed") c[e.lifecycle]++;
    counts.set(s, c);
  }
  const rank = (r: SourceSweep) => (r.outcome === "held" ? 0 : r.outcome === "error" ? 1 : 2);
  return [...sources]
    .sort((a, b) => rank(a) - rank(b) || ms(b.last_check) - ms(a.last_check))
    .map((s) => ({
      id: s.id, lastCheck: s.last_check, nextDue: s.next_due, outcome: s.outcome, held: s.outcome === "held", published: s.published,
      ...(s.error ? { error: s.error } : {}), ...(counts.get(s.id) ?? { opened: 0, closed: 0, refreshed: 0 }),
    }));
}

export interface SubRow { sub_id: string; today: number; last: string | null }

/** Each subscription the inbox holds deliveries for: how many in the last 24 h and when it last matched. */
export function subRows(items: InboxItem[], now: number): SubRow[] {
  const by = new Map<string, SubRow & { lastMs: number }>();
  for (const it of items) {
    if (!it.sub_id) continue;
    const r = by.get(it.sub_id) ?? { sub_id: it.sub_id, today: 0, last: null, lastMs: -Infinity };
    const d = ms(it.hops?.delivered);
    if (d <= now && now - d < DAY) r.today++;
    const m = it.hops?.matched || it.hops?.delivered;
    if (m && ms(m) > r.lastMs) { r.last = m; r.lastMs = ms(m); }
    by.set(it.sub_id, r);
  }
  return [...by.values()].sort((a, b) => b.lastMs - a.lastMs).map(({ lastMs: _, ...r }) => r);
}

const n = (x: number) => x.toLocaleString("en-US");
const plural = (x: number, one: string, many = `${one}s`) => `${n(x)} ${x === 1 ? one : many}`;

/** Today's radar in one sentence: what Wavelength did for you today. */
export function todayLine(f: { scanned: number; passed: number; above: number; picked: number; removed: number; ready: number }, sources: SourceSweep[], now: number): { lead: string; rest: string } {
  const polled = sources.filter((s) => now - ms(s.last_check) < DAY).length;
  const lead = f.picked > 0 ? `${plural(f.picked, "new job")} for you today` : "No new jobs for you yet today";
  const parts = [`from ${plural(f.scanned, "posting")} checked across ${plural(polled, "source")}`];
  if (f.removed > 0) parts.push(`${n(f.removed)} removed by your rules`);
  if (f.ready > 0) parts.push(`${plural(f.ready, "tailored CV")} ready`);
  return { lead, rest: parts.join("; ") };
}
