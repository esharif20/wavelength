import { useMemo } from "react";
import { useJobs } from "../jobs/JobRadar";
import { BaselinesPanel } from "./BaselinesPanel";
import { SAMPLE_BASELINES } from "./sample";
import type { Baselines, BaselinesApi } from "./types";

/**
 * Mount point inside Job Radar. The real api method (`baselines`) is added to JobsApi by
 * lane ui; until it is, the sample profile shows made-up rows and a real one says so.
 */
export function BaselinesTab() {
  const { api, sample } = useJobs();
  const live = useMemo<BaselinesApi>(() => {
    const maybe = api as unknown as { baselines?(days: number): Promise<Baselines> };
    return {
      baselines: (days) =>
        maybe.baselines ? maybe.baselines(days)
          : sample ? Promise.resolve({ ...SAMPLE_BASELINES, days })
          : Promise.reject(new Error("the baselines call is not wired into the web api yet")),
      follow: (id) => api.watchCompany(id),
    };
  }, [api, sample]);
  return <BaselinesPanel api={live} sample={sample} />;
}
