import { placement } from "./placement";
import { useEffect, useState } from "react";
import { rescore, type SubDots } from "./rescore";
import type { Concept, Delivery, Run, Subscription, Weights } from "./types";

/** public/demo/steer.json, written by web/scripts/demo_export.py from real Events and the production model. */
export interface DemoData {
  recorded_at: string;
  window_days: number;
  concepts: Concept[];
  subscription: Subscription;
  dots: SubDots;
  events: { event_id: string; title: string; url: string; source: string; published_at: string; eb: number; ed: number[] }[];
}

/** public/demo/runs.json. `sample: true` means the numbers were not measured and the UI must say so. */
export interface DemoRuns { sample: boolean; note: string; runs: Run[] }

export interface FeedItem {
  id: string;
  event: Delivery["event"];
  score: number;
  threshold: number;
  contributions: Record<string, number>;
  above: boolean;
  /** The Delivery behind the row, when there is one (live deliveries, or a demo item with sample timings). */
  delivery?: Delivery;
}

let steerP: Promise<DemoData> | null = null;
let runsP: Promise<DemoRuns> | null = null;
const base = () => (import.meta.env.BASE_URL ?? "/").replace(/\/?$/, "/");
const get = <T,>(p: string) => fetch(new URL(base() + p, location.href)).then((r) => { if (!r.ok) throw new Error(`${p} ${r.status}`); return r.json() as Promise<T>; });
export const loadDemo = () => (steerP ??= get<DemoData>("demo/steer.json").catch((e) => { steerP = null; throw e; }));
export const loadDemoRuns = () => (runsP ??= get<DemoRuns>("demo/runs.json").catch((e) => { runsP = null; throw e; }));

export function useDemo(enabled: boolean) {
  const [data, setData] = useState<DemoData | null>(null);
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  useEffect(() => {
    if (!enabled) return;
    let off = false;
    loadDemo().then((d) => { if (!off) { setData(d); setState("ready"); } }).catch(() => !off && setState("error"));
    return () => { off = true; };
  }, [enabled]);
  return { data, state };
}

/** Every pool Event scored under `w`, best first. Exact maths, so the bars still add up to the score. */
export function scoreDemo(d: DemoData, w: Weights, threshold: number): FeedItem[] {
  const ids = d.concepts.map((c) => c.id);
  return d.events
    .map((e) => {
      const { score, contributions } = rescore(ids, d.dots, e, w);
      const event = { title: e.title, url: e.url, source: e.source, published_at: e.published_at };
      const item: FeedItem = { id: e.event_id, event, score, threshold, contributions, above: score >= threshold };
      item.delivery = sampleDelivery(d, item);
      return item;
    })
    .sort((a, b) => b.score - a.score);
}

function hash(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return h >>> 0;
}

/**
 * A Delivery for a demo item so Inspect and the fact list have something to play. Route and hop timings
 * are SAMPLE values (sample: true), shaped like the pipeline's but not measured; the UI labels them.
 */
export function sampleDelivery(d: DemoData, it: FeedItem): Delivery {
  const h = hash(it.id);
  const r = (n: number, lo: number, hi: number) => lo + ((h >>> n) % (hi - lo + 1));
  const cold = h % 7 === 0;
  const t0 = Date.parse(it.event.published_at) + 60_000 * r(3, 2, 40);
  const embed = cold ? 3515 : r(5, 60, 120);
  const route = r(9, 30, 80);
  // Sharded mode asks every shard once, from its first replica in the rendezvous placement.
  const place = placement();
  const calls = [0, 1, 2].map((m) => ({
    worker: `matcher-${m}`, shards: Object.keys(place).map(Number).filter((sh) => place[sh][0] === `matcher-${m}`),
    status: (m === 1 && h % 5 === 0 ? "hedged" : "ok") as Delivery["route"]["calls"][number]["status"],
    latency_us: (m === 1 && h % 5 === 0 ? 61 : r(13 + m, 3, 7)) * 1000,
  }));
  const match = Math.max(...calls.map((c) => c.latency_us / 1000)) + r(17, 4, 12);
  const deliver = r(21, 40, 90);
  const iso = (ms: number) => new Date(t0 + ms).toISOString();
  return {
    id: `demo__${it.id}`, sub_id: d.subscription.id, owner_uid: "demo", event_id: it.id, event: it.event,
    score: it.score, threshold: it.threshold, contributions: it.contributions,
    route: { mode: "sharded", shards: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11], calls, degraded: false },
    hops: { published: iso(0), embedded: iso(embed), routed: iso(embed + route), matched: iso(embed + route + match), delivered: iso(embed + route + match + deliver) },
    index_version: d.subscription.index_version,
    sample: true,
  };
}

/** Live deliveries as feed rows: they matched, so they are all on the wavelength. */
export function deliveryItems(ds: Delivery[]): FeedItem[] {
  return ds.map((x) => ({ id: x.id, event: x.event, score: x.score, threshold: x.threshold, contributions: x.contributions, above: x.score >= x.threshold, delivery: x }));
}
