import { useEffect } from "react"
import type { JobsApi } from "./jobsapi"

/** How long a job stays open before its company search starts: scanning with the arrow keys costs nothing. */
export const RESEARCH_DWELL_MS = 1200

/**
 * Starts the company search for the job the owner has open (cover budget: the Cover's first word waited 3 to 3.5 s
 * for it). Once per job per page, after a dwell; the tailor caches it 7 days and refuses once half the day's cover
 * calls are spent, the api allows 30 an hour.
 */
export function useCompanyResearch(api: Pick<JobsApi, "coverResearch">, eventId: string | null | undefined, dwellMs = RESEARCH_DWELL_MS) {
  useEffect(() => {
    if (!eventId || asked.has(eventId)) return
    const t = window.setTimeout(() => {
      asked.add(eventId)
      void api.coverResearch(eventId)
    }, dwellMs)
    return () => window.clearTimeout(t)
  }, [api, eventId, dwellMs])
}

const asked = new Set<string>()
