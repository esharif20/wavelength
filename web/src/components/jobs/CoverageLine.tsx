import { useEffect, useRef, useState } from "react";
import type { DiscoverSeek, SearchHit } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";

/** How long a found board's jobs may take to reach search (ingest poll, embed, archive) before the line stops waiting. */
const WAIT_MS = 30_000;
const EVERY_MS = 2_500;
/** A search fired by typing looks only once the text has been still this long: a half-typed word ("run" on the way
 *  to "runna") must not spend the day's probes. */
const TYPED_SETTLE_MS = 2_000;

// One look per query text per page load: a repeated search must not spend the daily probes again.
const looked = new Map<string, Promise<DiscoverSeek[]>>();

type Count = { total: number; match: number };

/**
 * Coverage (owner ask, "ai engineer runna"): after a search, the api looks for any company the query named that no
 * source covers. A board found is followed and polled at once; this line says what it holds once its jobs reach
 * search: "Runna: 6 roles · 0 match your rules · Show anyway". Show anyway turns the page to Everything.
 */
export function CoverageLine({ q, typed = false, everything, onEverything, onLanded }: { q: string; typed?: boolean; everything: boolean; onEverything(): void;
  /** The found board's jobs are in search now: the page re-runs its search to list them. */
  onLanded(): void }) {
  const { api } = useJobs();
  const [seeks, setSeeks] = useState<DiscoverSeek[]>([]);
  const [counts, setCounts] = useState<Record<string, Count>>({});
  const landed = useRef(onLanded);
  landed.current = onLanded;
  useEffect(() => {
    const text = q.trim();
    setSeeks([]); setCounts({});
    if (!api || !text) return;
    let off = false;
    const timers: number[] = [];
    const look = () => {
      let p = looked.get(text);
      if (!p) { p = api.discover({ q: text }).then((r) => r.results, () => []); looked.set(text, p); }
      void p.then((rs) => {
        if (off) return;
        const shown = rs.filter((r) => r.status === "added" || r.status === "capped");
        setSeeks(shown);
        for (const r of shown) {
          if (r.status !== "added" || !r.company_id) continue;
          const id = r.company_id, t0 = Date.now();
          // Everything, so the jobs a rule removes count too: that is the difference "match your rules" shows.
          const tick = async () => {
            if (off) return;
            const res = await api.search({ text, days: 30, all: true }).catch(() => null);
            if (off) return;
            const mine = res ? [...res.results, ...(res.older ?? [])].filter((h: SearchHit) => h.company?.id === id) : [];
            if (mine.length) {
              setCounts((c) => ({ ...c, [id]: { total: mine.length, match: mine.filter((h) => h.outcome !== "removed").length } }));
              landed.current();
              return;
            }
            if (Date.now() - t0 < WAIT_MS) timers.push(window.setTimeout(() => void tick(), EVERY_MS));
          };
          void tick();
        }
      });
    };
    if (typed && !looked.has(text)) timers.push(window.setTimeout(look, TYPED_SETTLE_MS));
    else look();
    return () => { off = true; timers.forEach((t) => window.clearTimeout(t)); };
  }, [api, q, typed]);
  if (!seeks.length) return null;
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label="Companies looked up">
      {seeks.map((r) => {
        if (r.status === "capped") return <li key={r.name} className="t-meta">{r.name}: lookups used today</li>;
        const c = r.company_id ? counts[r.company_id] : undefined;
        return (
          <li key={r.name} className="t-meta" data-testid="coverage-line">
            <span className="pill match t-eyebrow mr-2">New source</span>
            <b className="text-ink-strong">{r.company}</b>: <span className="t-num">{r.roles}</span> {r.roles === 1 ? "role" : "roles"}
            {" · "}{c ? <><span className="t-num">{c.match}</span> match your rules</> : "arriving…"}
            {c && c.match < c.total && !everything && <>{" · "}<button type="button" className="linkbtn" onClick={onEverything}>Show anyway</button></>}
          </li>
        );
      })}
    </ul>
  );
}

/** Tests only: forget earlier looks. */
export function resetCoverage() { looked.clear(); }
