import type { RoleType } from "./roletype";
// Job Radar shapes. They mirror the M5 contract in .tsf/plan.md ("M5 shared contract"); keep field names identical.
import type { EventDots, MixDots, SubDots } from "./rescore";
import type { Concept, Delivery, Weights } from "./types";

export type Seniority = "intern" | "grad" | "junior" | "mid" | "senior" | "unknown";
export type Remote = "onsite" | "hybrid" | "remote" | "unknown";
export type JobSource = "greenhouse" | "lever" | "ashby" | "workable" | "hn_hiring" | "paste";

export interface Bullet { id: string; section: string; text: string }
/** Cover v5: one answer to a gap question (profile_evidence/{uid}). */
export interface GapAnswer { id: string; text: string; requirement: string; section?: string; created_at: string }

/** `role_types` (JR-51): allow-list of internship|placement|graduate|junior|unstated; empty allows all. */
export interface Rules { country?: string; seniority_max?: Seniority; visa_needed?: boolean; remote_ok?: boolean; fields?: string[]; role_types?: RoleType[] }

/** JR-49: an own spoke; ids look like "own:<slug>". */
export interface OwnSpoke { id: string; label: string; created_at: string; /** What was embedded when it differs from the label (FDE -> forward deployed engineer). */ text?: string }

/** JR-41: counts from replaying the last 7 days of open jobs through the rules and the bar. */
export interface FillStats { open: number; passed_rules: number; above_bar: number; picked: number }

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
  /** Calibrated bar as a rank (the k-th best of the month): 0 or missing = 60, -1 = manual threshold. */
  pick_k?: number;
  daily_cap: number;
  sub_id: string;
  /** Index version the profile's subscription is on (the api may omit it). */
  index_version?: number;
  /** JR-41: what the 7-day fill did right after the CV upload. */
  fill_stats?: FillStats;
  /** JR-49: spokes the owner added by typing a phrase; their weights live in `weights` under the spoke id. */
  own_spokes?: OwnSpoke[];
  /** JR-59: phrases that hide jobs (like own spokes, but pushing away), and skills you want to learn. */
  avoid?: OwnSpoke[];
  learn?: string[];
  /** JR-69: is the calendar feed in use, and when a calendar app last fetched it. */
  calendar_active?: boolean;
  last_fetched_at?: string;
  bullets: Bullet[];
  cv_uri?: string;
  last_active_at?: string;
  rules?: Rules;
  /** "pending" until the upload has been read and embedded; "ready" after. */
  status?: "pending" | "ready" | "deleting";
}

/** The job fields an Event carries when kind is "job". */
export interface JobEvent {
  title: string;
  url: string;
  source: JobSource | string;
  published_at: string;
  kind?: "job" | "research";
  company?: { id: string; name: string; /** https logo URL from the posting's own source, when it sends one. */ logo?: string };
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
  /** Canonical skill names from the requirements (JR-19). */
  skills?: string[];
}

export interface RequirementFit { requirement: string; bullet_id: string; score: number }

export type AppState = "new" | "shortlist" | "tailoring" | "ready" | "applied" | "assessment" | "interview" | "skipped";
export type SkipReason = "too_senior" | "wrong_stack" | "location" | "company" | "other";

export interface Application {
  state: AppState;
  skip_reason?: SkipReason | null;
  /** JR-70: set only when the owner confirms a mail proposal. */
  outcome?: "offer" | "rejected" | null;
  /** JR-70: what the recruiting mail said (never the mail itself): the label, the platform, the deadline and the one quoted sentence. */
  mail?: MailInfo | null;
  shortlisted_at?: string | null;
  applied_at?: string | null;
  closes_at?: string | null;
  updated_at?: string;
}

/** Delivery + {application state}. Contributions gain "cv" and "target" (the base split by Stretch). */
/** JR-58: the live preview of a typed phrase: how many jobs it would match and the top three titles. */
export interface SpokePreview { count: number; titles: string[] }
/** POST /profile/aim/propose: a sentence read into proposed interests and role types. Nothing is saved by it. */
export interface AimChip {
  label: string; text: string; tier: "primary" | "open" | "maybe"; weight: number; preview: SpokePreview;
  expansion?: { label: string; text: string; preview: SpokePreview }; exists?: boolean; blocked?: string;
}
export interface AimProposal { chips: AimChip[]; role_types: { type: string; on: boolean }[]; notes: string[] }

export interface InboxItem extends Omit<Delivery, "event"> {
  /** "hiring_soon" (JR-22): no score; a watched company whose signals line up. */
  kind?: "job" | "hiring_soon";
  /** "hiring_soon" on those deliveries. */
  reason?: string;
  /** hiring_soon only: the company and the signals that lined up. */
  company?: { id: string; name: string };
  signals?: CompanySignal[];
  event: JobEvent;
  requirement_fit?: RequirementFit[];
  /** JR-49: dot products for in-browser re-rank; absent until the api sends them. */
  dots?: EventDots;
  application?: Application | null;
  /** Delivered by the 7-day replay that runs on the first CV upload, not live. */
  replayed?: boolean;
  /** JR-58: the own spoke (phrase) with the largest contribution to this job: "matches your interest: X". */
  matched_interest?: string;
  /** JR-58 (api): the id of the own spoke nearest this job; map it to a label through profile.own_spokes. */
  matched_spoke?: string;
  /** JR-67: the CV bullets that best back this job, strongest first, and the score they ranked it by. */
  evidence?: Evidence[];
  evidence_score?: number;
  /** JR-60: the ad's stated must-haves held against the owner's facts. Inbox items carry it inside `verdict` once JR-59 lands. */
  eligibility?: Eligibility;
  /** JR-59: the one verdict. Lists carry only show=true; `learn` are skills you want to learn that this job uses. */
  verdict?: Verdict;
  /** Other places this posting was seen (e.g. LinkedIn), with when; absent until the api sends them. */
  sightings?: { linkedin_at?: string; lead_s?: number };
}

export type SignalType = "funding" | "launch" | "first_eng_post" | "github_spike";
export interface CompanySignal { type: SignalType | string; source: string; evidence_url: string; at: string }
export const SIGNAL_LABEL: Record<string, string> = { funding: "Funding", launch: "Launch", first_eng_post: "First engineering post", github_spike: "GitHub activity" };
export const isHiringSoon = (it: InboxItem) => it.kind === "hiring_soon" || it.reason === "hiring_soon";

/** `older`: open jobs delivered in the last 30 days but posted before the window ("older, still open"). */
/** `spoke_ids` is the order of every ed[] and bd[] (curated dials, then own spokes); `dots` are the profile subscription's. */
export interface Inbox { hidden_by?: Record<string, number>; top: InboxItem[]; below: { count: number; items: InboxItem[] };
  /** Radar v2: delivered jobs the dials now leave under the bar, listed "below your bar" rather than dropped. */
  under_bar?: { count: number; items: InboxItem[] }; older?: { count: number; items: InboxItem[] }; spoke_ids?: string[]; dots?: SubDots; /** The Stretch the dots were made at, for a live Stretch preview (rescore.ts rebase). */ mix?: MixDots }

export interface ApplicationRow extends Application { event_id: string; event: JobEvent }

export interface LadderStep {
  text: string;
  why: string;
  adds_facts: boolean;
  /** Indexes into the job's requirements that this version addresses. */
  addresses?: number[];
  /** reasons say why a rung was refused; unsupported is what the claim check found new, in its words (e2e-live #8). */
  guard: { ok: boolean; new_tokens: string[]; claim_ok: boolean; reasons?: string[]; unsupported?: string[] };
  fit: number;
  /** JR-68b: the CV bullet this version is closest to on our embedder; bullet_id null when none is close enough. */
  draws_on?: { bullet_id: string | null; score: number };
  /** This rung's candidates that passed every check, best requirement fit first (the rung's own text first). */
  alternatives?: LadderStep[];
  /** Tailor v2: this version's cosine to each requirement (Tailoring.requirements order). */
  cover?: number[];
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
  /** Why a failed tailoring failed: budget, job_missing, cv_missing, bad_input, latex_*, error. */
  reason?: string;
  /** The last cover note the api saved when its stream finished (e2e-live #10: shown again, not rewritten). */
  cover?: SavedCover | null;
  /** The job's requirements, in the order `addresses` and `cover` use. */
  requirements?: string[];
  /** Tailor v2: each requirement's best cosine over the whole CV as written (the match's "before"). */
  coverage_base?: number[];
  /** Tailor v2: where a pending tailoring is; its rows are the bullets as written until they are. */
  progress?: { stage: "writing" | "checking" | "measuring"; done: number; total: number; written?: string[] };
}

/** Cover v2 part 3: a fact about the company from a web search, with the pages that state it. */
export interface CompanyFact { section?: string; text: string; sources: { title: string; url: string }[] }

/** Cover v2: the letter around the body, made without a model (the header is the owner's, from their CV source). */
export interface CoverLetterFrame {
  header: string[];
  salutation: string;
  sign_off: string[];
  words: number;
  lint: string[];
  /** Lane clen: the body's length target in words and the cap no pass writes past (the tailor's letter.target, cap). */
  target?: number;
  cap?: number;
  /** Each body paragraph against the owner's word range (absent when their own prompt sets the structure). */
  lengths?: { para: number; name: string; words: number; min: number; max: number; ok: boolean }[];
  /** The company facts the letter could use, listed after it with their sources. */
  facts?: CompanyFact[];
  /** Cover v4, the bar #6: what set the voice: the owner's example letter, their own prompt, or the default. */
  style?: "example" | "prompt" | "default";
  /** Cover v5: written on Cerebras after the day's letters ran out (the status row says "Fast draft"). */
  fast_draft?: boolean;
}

export interface SavedCover {
  letter?: CoverLetterFrame | null;
  text: string;
  dials: { warmth: number; technical: number; length: number };
  checks: { text: string; supported: boolean; unsupported: string[] }[];
  created_at: string;
}

export interface RenderResult { pdf_url: string | null; pages: number; overflow_lines: number }
/** Tailor v2's live row (POST /tailorings/{id}/steer): one bullet toward one requirement, or shorter, on Cerebras. */
export interface SteerResult {
  /** The draft if it passed both checks, else the original. */
  text: string;
  draft: string;
  mode: "steer" | "shorten";
  provider: string;
  /** A steer shown after the local guard: claim_ok is null until the same call is made again (lib/tailorv2 steerChecked). */
  pending?: boolean;
  /** Each bullet's cosine to every requirement, when the tailoring lacked them and the tailor computed them now. */
  covers?: Record<string, number[]>;
  guard: { ok: boolean; claim_ok: boolean | null; new_tokens?: string[]; reasons: string[]; unsupported?: string[] };
}

export const APP_STATES: AppState[] = ["new", "shortlist", "tailoring", "ready", "applied", "assessment", "interview", "skipped"];
export const STATE_LABEL: Record<AppState, string> = {
  new: "New", shortlist: "Shortlist", tailoring: "Tailoring", ready: "Ready", applied: "Applied", assessment: "Assessment", interview: "Interview", skipped: "Skipped",
};
export const SKIP_LABEL: Record<SkipReason, string> = {
  too_senior: "Too senior", wrong_stack: "Wrong stack", location: "Location", company: "Company", other: "Other",
};
export const SENIORITY: Seniority[] = ["intern", "grad", "junior", "mid", "senior", "unknown"];

/** Names for the parts of a job score: the base split by Stretch, then the tech Radar's dials (radars/tech.json). */
export const PART_NAMES: Record<string, string> = {
  cv: "Your CV", target: "Target role", base: "Your CV", query: "Your search",
  startup: "Startup", research: "Research", platform: "Infra and platform", ml_ai: "ML and AI",
  security: "Security", frontend: "Frontend", data: "Data",
};
export const partName = (id: string) => PART_NAMES[id] ?? (id.startsWith("own:") ? id.slice(4).replace(/-/g, " ") : id);

/** The tech Radar's dials as Concepts (ids from JR-3's radars/tech.json), for the radar on the Job workbench. */
export const TECH_DIALS: Concept[] = [
  { id: "startup", name: "Startup vs big company", description: "Small, early teams, versus large established companies.", max_weight: 0.5 },
  { id: "research", name: "Research vs product", description: "Research roles, versus shipping product.", max_weight: 0.5 },
  { id: "platform", name: "Infra", description: "Platforms, infrastructure and developer tooling.", max_weight: 0.5 },
  { id: "ml_ai", name: "ML and AI", description: "Machine learning and AI systems.", max_weight: 0.5 },
  { id: "security", name: "Security", description: "Security engineering.", max_weight: 0.5 },
  { id: "frontend", name: "Frontend", description: "Web and UI engineering.", max_weight: 0.5 },
  { id: "data", name: "Data", description: "Data engineering and analytics.", max_weight: 0.5 },
];

// JR-20 (services/api/internal/{search,activity,market}). Outcomes: above_bar would be delivered,
// delivered did reach you (activity only), removed names the hard rule, closed is a closed posting.
export type OutcomeKind = "above_bar" | "below_bar" | "removed" | "closed" | "delivered";
export interface Judged {
  event_id: string;
  title: string;
  company: { id: string; name: string; logo?: string };
  url: string;
  score: number;
  bar: number;
  /** score - bar: negative below the bar. */
  gap: number;
  outcome: OutcomeKind;
  rule?: string;
}
/** Connections B: a Google account connected for the Wavelength calendar and the Docs template (never Gmail). */
export interface GoogleConnection {
  id: string; email: string;
  /** Which of the two the account granted on Google's screen. */
  calendar: boolean; docs: boolean;
  calendar_writer: boolean; calendar_id?: string;
  template: { id: string; name: string } | null;
  connected_at: string;
}
export interface GoogleConnections { client_id: string; picker_app_id: string; connections: GoogleConnection[] }

export interface ActivityEvent extends Judged { lifecycle: string; arrived_at: string; index_version?: number;
  /** The pipeline's hops in ms from the router's stamps (every routed job, delivered or not): ingest to embedder,
   *  embedder to router, the router's scatter to the matchers; deliver_ms only for a routed delivery. */
  embed_ms?: number; route_ms?: number; match_ms?: number; deliver_ms?: number }
export interface SourceSweep {
  id: string;
  last_check: string;
  outcome: "unchanged" | "published" | "error" | "held"; // held: ingest's close breaker stopped a mass close
  published: number;
  next_due: string;
  error?: string;
  /** The last poll's published events by lifecycle, and the closes ingest's breaker held (0 when nothing changed). */
  opened?: number; closed?: number; edited?: number; refreshed?: number; held?: number;
  /** Health from ingest; absent from an older api or a source not yet polled. */
  latency_ms?: number; ok_rate?: number; last_good_at?: string; jobs?: number; jobs_delta?: number; fails?: number;
  /** "open" until breaker_until passes, then a trial poll is allowed (shown as half open). */
  breaker?: "" | "open"; breaker_until?: string;
  /** UTC date ("2006-01-02") that day_opened and day_closed count; they are today's only when it is today. */
  day?: string; day_opened?: number; day_closed?: number;
}
/** JR-69 GET /activity/summary: today's funnel counted by the api, so a capped event list cannot make it low. */
export interface ActivitySummary { scanned: number; passed: number; above: number; picked: number; removed_by_reason: Record<string, number>;
  /** The same four counts for yesterday (UTC), judged by today's profile; absent from an older api. */
  yesterday?: { scanned: number; passed: number; above: number; picked: number } }
export type LabelVerdict = "show_anyway" | "wrong_level" | "wrong_country" | "not_relevant" | "wrong_field" | "wrong_industry" | "not_eligible" | "pay_too_low" | "good_fit";

export interface Activity { events: ActivityEvent[]; sources: SourceSweep[]; deliveries?: unknown[] }

export type MarketScope = "seen" | "kept" | "shortlist";
export interface MarketSkill {
  skill: string;
  /** Distinct companies asking for it in scope. */
  companies: number;
  jobs: number;
  /** Asked by two or more companies. */
  repeat: boolean;
  covered: boolean;
  bullet_id?: string;
  best_score: number;
  event_ids: string[];
}
export interface Market { scope: MarketScope; jobs: number; skills: MarketSkill[] }

/** JR-54 GET /market/next: one job in a skill's what-if preview, scored before and after. */
export interface NextJob { event_id: string; title: string; company: string; before: number; after: number }
/** One skill to add: near misses asking for it, lifted over the bar, picks dropped under it. */
export interface NextSkill { wanted?: boolean; skill: string; asked: number; lifted: number; dropped: number; best_score: number; examples: NextJob[]; gained: NextJob[] }
export interface MarketNext { threshold: number; jobs: number; above: number; near_miss: number; margin: number; skills: NextSkill[] }
/** One of a role family's skills as your CV meets it (GET /market/families). jobs: the family's ads naming it;
 *  lift: the family's jobs under your bar that one bullet naming it puts over (0 when covered). */
export interface FamilySkill { skill: string; jobs: number; covered: boolean; best_score: number; lift: number; rising: boolean }
/** A role family built nightly from the 30-day archive. week: posted in the last 7 days; trend: per day, oldest first;
 *  above: its jobs over your bar that pass your rules. */
export interface RoleFamily { id: string; name: string; jobs: number; week: number; trend: number[]; above: number; skills: FamilySkill[] }
export interface MarketFamilies { built: string; threshold: number; families: RoleFamily[] }

/** `days` is the posted-date window (1..30); `all` also shows the jobs your hard rules and junk-title rule remove. */
/** `role_types` replaces the profile's list for this query only. */
export interface SearchRequest { sort?: "" | "pay"; include_estimates?: boolean; text: string; weights?: Record<string, number>; days?: number; all?: boolean; role_types?: RoleType[] }
export interface SearchHit extends Judged { eligibility?: Eligibility; verdict?: Verdict; pay?: Pay; evidence?: Evidence[]; evidence_score?: number; published_at: string; /** Board the posting came from, when the api sends it. */ source?: string; skills?: string[]; posted?: "recent" | "old" | "unknown"; dots?: EventDots }
/** `older`: open postings dated before the window. `hidden`: how many the rules removed (0 with `all`). */
export interface Evidence { bullet_id: string; score: number }
/** GET /companies/signals: one company's facts. employees and founded come from Wikidata when the name matched a
 * business there; band is "unknown" without a count. growth compares roles posted in the last 30 days with the 30
 * before ("up", "down", or absent when flat or too few). Never a judgement of the company. */
export interface CompanyFacts {
  id: string; name: string; open: number; posted_30d: number; posted_prev_30d: number; boards: string[];
  employees?: number; founded?: number; wikidata?: string; band: "startup" | "scale-up" | "large" | "unknown"; growth?: "up" | "down";
}
/** How the api read the query (POST /search read): the corrected words, shown as "Searching for", only when one was
 * corrected; the company and place it named, which filter the results. */
export interface SearchRead { shown?: string; text: string; company?: string; city?: string; country?: string; remote?: boolean }
/** Coverage: one name looked for on the public boards. added = followed and polled now; known = already polled. */
export interface DiscoverSeek { name: string; status: "known" | "missed" | "capped" | "added" | "not_found"; company_id?: string; company?: string;
  board?: { type: string; slug: string }; roles: number; published: number }
export interface DiscoverResult { names: string[]; results: DiscoverSeek[] }
export interface SearchResult { read?: SearchRead; cached?: boolean; took_ms?: number; bar: number; days: number; all?: boolean; results: SearchHit[]; spoke_ids?: string[]; dots?: SubDots; older?: SearchHit[]; hidden?: number; hidden_by?: Record<string, number> }
export interface CheckNow { started: boolean }

/** JR-60 eligibility: a band and the ad's own sentence, never a percentage. */
export type EligibilityBand = "eligible" | "have_a_chance" | "blocked" | "not_checked";
export interface EligibilityCheck { kind: string; value: string; subject?: string; essential: boolean; quote: string; status: "met" | "unmet" | "unknown" }
export interface Eligibility { band: EligibilityBand; checks?: EligibilityCheck[]; blocker?: EligibilityCheck }
/** What the owner tells us (private, never in GET /profile). null/absent list = not answered, which never blocks; [] = answered "none". */
export interface Facts {
  degree_level: "" | "bachelor" | "master" | "phd"; degree_subject: string; degree_class: "" | "first" | "2:1" | "2:2"; grad_year: number;
  right_to_work: string[] | null; needs_sponsorship: boolean | null; nationalities: string[] | null; clearances: string[] | null; languages: string[] | null; years_experience: number | null;
}
export const NO_FACTS: Facts = { degree_level: "", degree_subject: "", degree_class: "", grad_year: 0, right_to_work: null, needs_sponsorship: null, nationalities: null, clearances: null, languages: null, years_experience: null };

/** JR-70: one Gmail account's script. The token is shown once, when the account is made or its token rotated. */
export interface MailCounts { received: number; by_rules: number; needs_model: number; by_label: Record<string, number>; since?: string; latest_at?: string }
export interface EmailAccount { id: string; label: string; /** Keyless accounts carry the Gmail address the script runs as; token accounts do not. */ address?: string | null; /** Keyless: set once a script has paired. */ paired_at?: string | null; /** Keyless: a script is waiting for the owner to type the code it logged. Its fingerprint (from its Cloud project) matches the one in that script's log. */ pairing?: { expires_at: string; fingerprint?: string } | null; /** Keyless and connected: until then a new script may ask to take over (Re-pair). */ repair_until?: string | null; created_at: string; last_received_at: string | null; /** The calendar writer's last event write. */ last_written_at?: string | null; calendar: boolean; dry_run?: MailCounts | null; /** The owner pressed "Start reading": the api reads this account's mail, even from a copy still set to count only. */ live?: boolean }
export interface EmailAccounts { accounts: EmailAccount[]; max: number }

/** JR-59. `reason` is why a job is hidden (avoid, interest, eligibility, or a rule name); `pay_stated` false reads "pay not stated". */
export interface Verdict { show?: boolean; reason?: string; avoided?: string; eligibility?: Eligibility; learn?: string[]; pay_stated?: boolean }
/** `layer` says where pay came from: the posting (stated_*) or an estimate, which carries `n` postings it rests on and is never shown as stated. */
export interface Pay { min?: number; max?: number; currency?: string; period?: "year" | "month" | "week" | "day" | "hour"; layer?: "stated_structured" | "stated_text" | "estimated"; annual_min?: number; annual_max?: number; source?: string; n?: number; confidence?: "high" | "medium" | "low"; variable?: boolean }

/** JR-70. `deadline` is RFC3339 or null; `deadline_found` false reads "deadline not found". The link is shown as its host and is never fetched. */
export interface MailInfo { deadline: string | null; deadline_found: boolean; deadline_sentence?: string; platform?: string; link: string | null; link_host?: string; sentence: string; label: string; at: string }
/** A change the mail suggests to an application: nothing moves until the owner confirms it. */
export interface MailProposal {
  id: string; label: string; company: string; role: string; platform?: string; sentence: string; deadline: string | null; deadline_sentence?: string; deadline_found?: boolean;
  link: string | null; link_host?: string; sender_domain: string; received_at: string; application_id: string | null; account_id?: string; event_start?: string | null;
  by: "rules" | "model"; confidence: string;
  /** model: the model read it (always needs you); sender: rules, but not a known job site; no_match: confirming creates an application from the mail; outcome: offer or rejected; ambiguous: pick one of `candidates`; state: a plain state change. */
  reason?: "model" | "sender" | "no_match" | "outcome" | "ambiguous" | "state";
  candidates?: { id: string; company: string; title: string; state: string }[] | null;
}
/** `unsettled`: mails nothing could read yet; `reason` is daily_budget, monthly_budget, model_failed, model_invalid or no_model. */
export interface MailProposals { proposals: MailProposal[]; unsettled: (Omit<MailProposal, "label" | "reason"> & { label: ""; reason: string })[] }
