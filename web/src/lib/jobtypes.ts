// Job Radar shapes. They mirror the M5 contract in .tsf/plan.md ("M5 shared contract"); keep field names identical.
import type { Delivery, Weights } from "./types";

export type Seniority = "intern" | "grad" | "junior" | "mid" | "senior" | "unknown";
export type Remote = "onsite" | "hybrid" | "remote" | "unknown";
export type JobSource = "greenhouse" | "lever" | "ashby" | "workable" | "hn_hiring" | "paste";

export interface Bullet { id: string; section: string; text: string }

export interface Rules { country?: string; seniority_max?: Seniority; visa_needed?: boolean; remote_ok?: boolean }

export interface Profile {
  radar_id: string;
  skills: string[];
  seniority: Seniority;
  locations: string[];
  visa_needed: boolean;
  remote_ok: boolean;
  target_role: string;
  target_vector_uri?: string;
  /** 0 = match my CV as it is, 1 = match the target role. */
  stretch: number;
  weights: Weights;
  threshold: number;
  daily_cap: number;
  sub_id: string;
  bullets: Bullet[];
  cv_uri?: string;
  last_active_at?: string;
  rules?: Rules;
}

/** The job fields an Event carries when kind is "job". */
export interface JobEvent {
  title: string;
  url: string;
  source: JobSource | string;
  published_at: string;
  kind?: "job" | "research";
  company?: { id: string; name: string };
  location?: { raw: string; country?: string; city?: string };
  remote?: Remote;
  seniority?: Seniority;
  salary?: { min?: number; max?: number; currency?: string } | null;
  closes_at?: string | null;
  apply_url?: string;
  ats?: { type: string; slug: string; job_id: string };
  sponsor?: boolean | null;
  lifecycle?: "opened" | "edited" | "closed";
  requirements?: string[];
  responsibilities?: string[];
}

export interface RequirementFit { requirement: string; bullet_id: string; score: number }

export type AppState = "new" | "shortlist" | "tailoring" | "ready" | "applied" | "interview" | "skipped";
export type SkipReason = "too_senior" | "wrong_stack" | "location" | "company" | "other";

export interface Application {
  state: AppState;
  skip_reason?: SkipReason | null;
  shortlisted_at?: string | null;
  applied_at?: string | null;
  closes_at?: string | null;
  updated_at?: string;
}

/** Delivery + {application state}. Contributions gain "cv" and "target" (the base split by Stretch). */
export interface InboxItem extends Omit<Delivery, "event"> {
  kind?: "job";
  event: JobEvent;
  requirement_fit?: RequirementFit[];
  application?: Application | null;
}

export interface Inbox { top: InboxItem[]; below: { count: number; items: InboxItem[] } }

export interface ApplicationRow extends Application { event_id: string; event: JobEvent }

export interface LadderStep {
  text: string;
  why: string;
  adds_facts: boolean;
  guard: { ok: boolean; new_tokens: string[]; claim_ok: boolean };
  fit: number;
}

export interface TailoredBullet {
  bullet_id: string;
  original: string;
  /** Five steps, index 0 = closest to me (the CV as written) … 4 = closest to the job. */
  ladder: LadderStep[];
  lines_budget: number;
}

export interface Tailoring {
  model: string;
  status: "pending" | "ready" | "failed";
  bullets: TailoredBullet[];
  created_at: string;
}

export interface RenderResult { pdf_url: string | null; pages: number; overflow_lines: number }

export const APP_STATES: AppState[] = ["new", "shortlist", "tailoring", "ready", "applied", "interview", "skipped"];
export const STATE_LABEL: Record<AppState, string> = {
  new: "New", shortlist: "Shortlist", tailoring: "Tailoring", ready: "Ready", applied: "Applied", interview: "Interview", skipped: "Skipped",
};
export const SKIP_LABEL: Record<SkipReason, string> = {
  too_senior: "Too senior", wrong_stack: "Wrong stack", location: "Location", company: "Company", other: "Other",
};
export const SENIORITY: Seniority[] = ["intern", "grad", "junior", "mid", "senior", "unknown"];

/** Names for the parts of a job score: the base split by Stretch, then the tech Radar's dials (radars/tech.json). */
export const PART_NAMES: Record<string, string> = {
  cv: "Your CV", target: "Target role", base: "Your CV",
  startup: "Startup", research: "Research", infra: "Infra and platform", ml: "ML and AI",
  security: "Security", frontend: "Frontend", data: "Data",
};
export const partName = (id: string) => PART_NAMES[id] ?? id;
