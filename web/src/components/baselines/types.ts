/** GET /baselines (services/api/internal/baselines). */
export interface BaselineStats {
  seen: number;
  had_first: number;
  missed: number;
  /** Seconds, over jobs we had before the baseline; 0 when there are none. */
  lead_median_s: number;
  lead_p90_s: number;
}
export interface Sighting {
  event_id: string;
  source: "linkedin_alert" | "capture";
  baseline_at: string;
  ours_first_seen: string | null;
  /** Source that first gave us the job (greenhouse, lever...); the api may omit it. */
  ours_source?: string;
  lead_s: number | null;
  company_id: string;
  company: string;
  title: string;
  created_at: string;
}
export interface MissedCompany { company_id: string; company: string; count: number }
export interface Baselines {
  days: number;
  linkedin: BaselineStats;
  capture: BaselineStats;
  recent: Sighting[];
  missed_companies: MissedCompany[];
}

/** What the panel needs from the api. */
export interface BaselinesApi {
  baselines(days: number): Promise<Baselines>;
  /** Follow a company: the JR-39 resolver, or the plain watch until it lands. */
  follow(companyId: string): Promise<void>;
}
