import { useMemo } from "react";
import { useJobs } from "../jobs/JobRadar";
import { BaselinesPanel } from "./BaselinesPanel";
import type { BaselinesApi } from "./types";

/** Mount point inside Job Radar: the api's baselines call, and Follow through the watch call until JR-39. */
export function BaselinesTab() {
  const { api, sample } = useJobs();
  const live = useMemo<BaselinesApi>(() => ({ baselines: (d) => api.baselines(d), follow: (id) => api.watchCompany(id) }), [api]);
  return <BaselinesPanel api={live} sample={sample} />;
}
