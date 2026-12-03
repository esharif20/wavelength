import type { Baselines } from "./types";

/** Made-up rows for the sample profile and for tests. Times are fixed so the text is stable. */
export const SAMPLE_BASELINES: Baselines = {
  days: 30,
  linkedin: { seen: 12, had_first: 9, missed: 3, lead_median_s: 14400, lead_p90_s: 59400 },
  capture: { seen: 4, had_first: 3, missed: 1, lead_median_s: 7200, lead_p90_s: 21600 },
  recent: [
    { event_id: "s1", source: "linkedin_alert", baseline_at: "2026-12-02T11:52:00Z", ours_first_seen: "2026-12-02T02:14:00Z", ours_source: "greenhouse", lead_s: 34680, company_id: "monzo", company: "Monzo", title: "Backend Engineer, Payments", created_at: "2026-12-02T11:55:00Z" },
    { event_id: "s2", source: "linkedin_alert", baseline_at: "2026-12-02T09:03:00Z", ours_first_seen: null, lead_s: null, company_id: "nova-labs", company: "Nova Labs", title: "Graduate Software Engineer", created_at: "2026-12-02T09:05:00Z" },
    { event_id: "s3", source: "capture", baseline_at: "2026-12-01T16:30:00Z", ours_first_seen: "2026-12-01T14:30:00Z", ours_source: "lever", lead_s: 7200, company_id: "wise", company: "Wise", title: "Software Engineer, Platform", created_at: "2026-12-01T16:30:00Z" },
  ],
  missed_companies: [
    { company_id: "nova-labs", company: "Nova Labs", count: 2 },
    { company_id: "", company: "Brightwave", count: 1 },
  ],
};
