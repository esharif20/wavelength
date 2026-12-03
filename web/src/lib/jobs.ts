import { useCallback, useEffect, useState } from "react";
import { useSession } from "./session";
import type { JobsApi } from "./jobsapi";

export { createJobsApi, type JobsApi } from "./jobsapi";

let sampleStore: Promise<JobsApi> | null = null;
/** The sample store is loaded on first use so the Research Radar never pays for it. */
export function sampleJobs(): Promise<JobsApi> {
  sampleStore ??= import("./jobstore").then((m) => m.createSampleStore());
  return sampleStore;
}
/** Tests reset the shared store between cases. */
export function resetSampleJobs() { sampleStore = null; }

export interface JobsSource { api: JobsApi | null; sample: boolean }

/**
 * Owners talk to the api; everyone else (and owners with ?jobs=sample) gets a made-up CV and sample jobs,
 * labelled as such. The plan keeps real CVs owner-only; the public sandbox only ever sees made-up ones.
 */
export function useJobsSource(): JobsSource {
  const { role, jobsApi } = useSession();
  const forced = typeof location !== "undefined" && new URLSearchParams(location.search).get("jobs") === "sample";
  const sample = role !== "owner" || forced;
  const [store, setStore] = useState<JobsApi | null>(null);
  useEffect(() => {
    if (!sample) return;
    let off = false;
    sampleJobs().then((s) => !off && setStore(s));
    return () => { off = true; };
  }, [sample]);
  if (role === "loading") return { api: null, sample: false };
  return sample ? { api: store, sample: true } : { api: jobsApi, sample: false };
}

export type Load<T> = { state: "loading" } | { state: "ready"; data: T } | { state: "error"; code: string; message: string };

/** One GET with reload; `key` changes refetch. */
export function useLoad<T>(fn: ((a: JobsApi) => Promise<T>) | null, api: JobsApi | null, key: unknown = 0): [Load<T>, () => void, (d: T) => void] {
  const [s, setS] = useState<Load<T>>({ state: "loading" });
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!api || !fn) return;
    let off = false;
    fn(api).then(
      (data) => !off && setS({ state: "ready", data }),
      (e: { code?: string; message?: string }) => !off && setS({ state: "error", code: e.code ?? "network", message: e.message ?? "Request failed" }),
    );
    return () => { off = true; };
  }, [api, n, key]); // eslint-disable-line react-hooks/exhaustive-deps
  const reload = useCallback(() => setN((x) => x + 1), []);
  const set = useCallback((data: T) => setS({ state: "ready", data }), []);
  return [s, reload, set];
}

/** "posted 3 h ago" style ages, in the shell's plain voice. */
export function age(iso: string, now = Date.now()): string {
  if (!postedKnown(iso, now)) return "date unknown";
  const h = Math.max(0, (now - Date.parse(iso)) / 3600e3);
  if (h < 1) return `${Math.max(1, Math.round(h * 60))} min ago`;
  if (h < 48) return `${Math.round(h)} h ago`;
  return `${Math.round(h / 24)} days ago`;
}

/**
 * A usable posted date: parseable, from 2000 on, and not more than a day ahead. Boards send zero dates
 * ("0001-01-01"), which once read as "739952 days ago"; the api treats them as unknown too (jobclass.Posted).
 */
/** Thousands separators for any count shown to the owner ("9,323"). */
// One formatter, not one per call (toLocaleString builds an Intl.NumberFormat each time; same output).
const gbNumber = new Intl.NumberFormat("en-GB");
export const num = (n: number): string => gbNumber.format(n);

export function postedKnown(iso: string | null | undefined, now = Date.now()): boolean {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) && new Date(t).getUTCFullYear() >= 2000 && t <= now + 86400e3;
}

/** Whole days until a closing date (negative when past). */
export function daysLeft(iso: string, now = Date.now()): number {
  return Math.ceil((Date.parse(iso) - now) / 86400e3);
}
