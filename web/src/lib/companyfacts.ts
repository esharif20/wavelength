import { useEffect, useSyncExternalStore } from "react";
import type { JobsApi } from "./jobsapi";
import type { CompanyFacts } from "./jobtypes";

/**
 * Company facts (GET /companies/signals), loaded once per api and shared by every job row: a row's chip subscribes
 * here instead of taking a prop, so the rows' memo comparators stay as they are. Kept per api object, so a new
 * session (or a test's fresh store) never sees another's facts.
 */
type Entry = { facts: Record<string, CompanyFacts> | null; loading: boolean; subs: Set<() => void>; subscribe: (cb: () => void) => () => void; get: () => Record<string, CompanyFacts> | null };
const byApi = new WeakMap<JobsApi, Entry>();

function entry(api: JobsApi): Entry {
  let e = byApi.get(api);
  if (!e) {
    // subscribe and get are made once per api: a new function each render would make React resubscribe every row on
    // every frame of a dial drag (6x trace: one dropped frame).
    const subs = new Set<() => void>();
    const x: Entry = { facts: null, loading: false, subs, subscribe: (cb) => { subs.add(cb); return () => { subs.delete(cb); }; }, get: () => x.facts };
    e = x;
    byApi.set(api, e);
  }
  return e;
}

function load(api: JobsApi) {
  const e = entry(api);
  if (e.facts || e.loading) return;
  e.loading = true;
  // A failure leaves rows without chips (facts are extra) and lets the next row's mount try again.
  api.companySignals().then((f) => { e.facts = f; e.subs.forEach((s) => s()); }, () => {}).finally(() => { e.loading = false; });
}

/** The facts for one company id, once loaded. */
export function useCompanyFacts(api: JobsApi, id: string | undefined): CompanyFacts | undefined {
  const e = entry(api);
  useEffect(() => load(api), [api]);
  const facts = useSyncExternalStore(e.subscribe, e.get);
  return id ? facts?.[id] : undefined;
}

const BAND: Record<CompanyFacts["band"], string> = { startup: "Startup", "scale-up": "Scale-up", large: "Large", unknown: "" };

/** The chip's text: the size band and the growth arrow ("Scale-up ↑"); "Hiring ↑" with growth but no size; null with
 * neither (nothing worth a chip). */
export function chipText(f: CompanyFacts | undefined): string | null {
  if (!f) return null;
  const arrow = f.growth === "up" ? "↑" : f.growth === "down" ? "↓" : "";
  const band = BAND[f.band];
  if (band) return arrow ? `${band} ${arrow}` : band;
  return arrow ? `Hiring ${arrow}` : null;
}

/** The facts behind the chip, as one sentence for its tooltip and screen readers. */
export function chipDetail(f: CompanyFacts): string {
  const parts = [
    f.employees ? `about ${f.employees.toLocaleString("en-GB")} employees (Wikidata)` : "size unknown",
    f.founded ? `founded ${f.founded}` : "",
    `${f.open} open ${f.open === 1 ? "role" : "roles"}`,
    `${f.posted_30d} posted in the last 30 days, ${f.posted_prev_30d} in the 30 before`,
    f.boards.length ? `on ${f.boards.join(", ")}` : "",
  ];
  return `${f.name}: ${parts.filter(Boolean).join("; ")}.`;
}
