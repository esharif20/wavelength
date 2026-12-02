// Shard placement, read from the same inputs as index/meta.json: for each shard, rank workers by
// fnv1a64("<shard>:<worker>") descending and keep the top `replication` (rendezvous hashing, plan §Index snapshot).
// When the api serves meta.placement, pass it in and it wins; the computed map is the same rule, not a guess.

const MASK = 0xffffffffffffffffn;
export function fnv1a64(s: string): bigint {
  let h = 0xcbf29ce484222325n;
  for (const b of new TextEncoder().encode(s)) h = ((h ^ BigInt(b)) * 0x100000001b3n) & MASK;
  return h;
}

export interface IndexMeta { shards: number; replication: number; workers: string[]; placement?: Record<string, string[]> }
export const DEFAULT_META: IndexMeta = { shards: 12, replication: 2, workers: ["matcher-0", "matcher-1", "matcher-2"] };

/** shard -> workers holding it. */
export function placement(meta: IndexMeta = DEFAULT_META): Record<number, string[]> {
  const out: Record<number, string[]> = {};
  for (let s = 0; s < meta.shards; s++) {
    const given = meta.placement?.[String(s)];
    out[s] = given ?? [...meta.workers].sort((a, b) => {
      const x = fnv1a64(`${s}:${a}`), y = fnv1a64(`${s}:${b}`);
      return x > y ? -1 : x < y ? 1 : 0;
    }).slice(0, meta.replication);
  }
  return out;
}

/** worker -> shards it holds, ascending. */
export function shardsByWorker(meta: IndexMeta = DEFAULT_META): Record<string, number[]> {
  const out: Record<string, number[]> = Object.fromEntries(meta.workers.map((w) => [w, [] as number[]]));
  for (const [s, ws] of Object.entries(placement(meta))) for (const w of ws) (out[w] ??= []).push(Number(s));
  return out;
}

/** "0-1, 3-5, 7-11": runs collapsed so the label fits a node card. */
export function shardRuns(xs: number[]): string {
  const out: string[] = [];
  for (let i = 0; i < xs.length; i++) {
    let j = i;
    while (j + 1 < xs.length && xs[j + 1] === xs[j] + 1) j++;
    out.push(i === j ? `${xs[i]}` : `${xs[i]}-${xs[j]}`);
    i = j;
  }
  return out.join(", ");
}
