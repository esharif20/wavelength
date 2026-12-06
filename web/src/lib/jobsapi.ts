import { ApiRequestError } from "./api";
import type { WireControl, WireSteering } from "./spaceship/steerwire";
import { NO_FACTS, type CompanyFacts, type EmailAccount, type EmailAccounts, type Facts, type MailProposals, type MarketFamilies } from "./jobtypes";
import type { GoogleConnection, GoogleConnections, ActivityEvent, ActivitySummary, LabelVerdict, SpokePreview, AimProposal } from "./jobtypes";
import type { Call, OpenStream } from "./api";
import { sentences, type CoverAxes, type CoverOutline, type CoverEvent, type Dials } from "./cover";
import { tidyLetter } from "./lettertidy";
import { coverEditSource, coverSource, type CoverEdit } from "./coverstream";
import type { TasteResult, WhatIfResult } from "./whatif";
import type { SubDots } from "./rescore";
import type { OwnSpoke } from "./jobtypes";
import type { Baselines } from "../components/baselines/types";
import type { Loops } from "../components/loops/types";
import type { Activity, CheckNow, DiscoverResult, SearchRequest, SearchResult, AppState, Application, ApplicationRow, Inbox, InboxItem, JobEvent, SearchHit, Market, MarketNext, MarketScope, Profile, RenderResult, Rules, SkipReason, SteerResult, Tailoring, GapAnswer } from "./jobtypes";
import type { Route, Weights } from "./types";
import type { CvEditorApi } from "../components/editor/client";

/** JR-52: the owner's cover routine, private like the CV. doc_template is a Google Docs document id. */
/** A CV bullet's nearest radar dial (curated or the owner's own spoke): centred cosine of their vectors (api core.BulletDials). */
export interface BulletDial { bullet_id: string; dial: string; name: string; cos: number }

export interface CoverKit { prompt: string; example: string; doc_template: string; /** The uploaded file the example came from. */ example_file?: string }
export interface SentenceCheck { text: string; supported: boolean; unsupported: string[] }

/** JR-45: a link, pasted ad text, or both. A Greenhouse, Lever, Ashby or Workable link is read through that ATS's API. */
export interface CaptureInput { url?: string; title?: string; company?: string; text?: string; state?: "new" | "applied"; applied_at?: string }
export interface CaptureResult { event_id: string; application_id: string; state: "new" | "applied"; title: string; company: string; fetched: boolean }

/** The Job Radar REST surface from the M5 contract. The sample store implements the same interface. */
export interface JobsApi {
  uploadCv(tex: string): Promise<Profile>;
  getProfile(): Promise<Profile>;
  patchProfile(b: { target_role?: string; stretch?: number; weights?: Weights; threshold?: number; pick_k?: number; daily_cap?: number; rules?: Rules }): Promise<{ profile: Profile; index_version: number }>;
  deleteProfile(): Promise<void>;
  /** JR-60: the owner's private eligibility answers. PUT replaces them all. */
  getFacts(): Promise<Facts>;
  putFacts(f: Facts): Promise<Facts>;
  /** `within` (24h|3d|7d|14d|30d, default 30d) filters on each posting's own date; older open jobs come back in `older`. */
  /** keep: the picks the page shows, held unless beaten (radar v2 hysteresis). */
  inbox(within?: string, keep?: string[]): Promise<Inbox>;
  paste(b: { title: string; company: string; text: string; url?: string }): Promise<{ event_id: string }>;
  /** JR-45: one-box add, also behind the bookmarklet and the Android share sheet. Owner only (sandbox gets 403). */
  captureJob(b: CaptureInput): Promise<CaptureResult>;
  setApplication(eventId: string, b: { state: AppState; skip_reason?: SkipReason }): Promise<Application>;
  applications(): Promise<ApplicationRow[]>;
  tailoring(eventId: string): Promise<Tailoring>;
  /** `alts`: which of the chosen rung's alternatives, per bullet (absent = the rung's first). */
  render(eventId: string, choices: Record<string, number>, alts?: Record<string, number>): Promise<RenderResult>;
  /** Cover v5 gap answers: the owner's own, evidence for later letters. */
  gapAnswers(): Promise<GapAnswer[]>;
  putGapAnswer(b: { id?: string; text: string; requirement: string; section?: string }): Promise<GapAnswer>;
  /** One answer by id, or every answer without one. */
  deleteGapAnswer(id?: string): Promise<void>;
  /** Tailor v2's live row on the fast model; a draft that passes both checks prints as choice -1 (LIVE). */
  steer(eventId: string, bulletId: string, requirement: number, mode: "steer" | "shorten"): Promise<SteerResult>;
  /** GET /profile/cv (lane profile): the stored .tex, for the editor's source view. */
  cvSource(): Promise<string>;
  /** GET /profile/bullet-dials: each CV bullet's nearest radar dial by its vector (bullets near none are absent). */
  bulletDials(): Promise<BulletDial[]>;
  /** JR-42: the owner's own .tex compiled as it prints; the link is signed and lasts 10 minutes. */
  cvPdf(): Promise<{ pdf_url: string; pages: number }>;
  /** JR-20: recent job events with their outcome, plus the sources' sweep status. */
  activity(): Promise<Activity>;
  /** JR-69: today's funnel counts from the api. */
  activitySummary(): Promise<ActivitySummary>;
  /** JR-69: tell the api a removal was wrong (feeds the owner's labelled set). */
  label(eventId: string, verdict: LabelVerdict): Promise<void>;
  /** JR-20: exact scores for a query over the last `days` of jobs, with outcomes. */
  search(b: SearchRequest): Promise<SearchResult>;
  /** The search box's reading as it is typed: chips and up to 5 completions from the archive (GET /search/read). */
  searchRead(q: string): Promise<SearchReadAnswer>;
  /** Coverage: look for a company no source covers, named by a search ({q}) or by the owner ({company}). */
  discover(b: { q?: string; company?: string }): Promise<DiscoverResult>;
  /** JR-20: owner-only ingest tick, at most one per 5 minutes. */
  checkNow(): Promise<CheckNow>;
  /** JR-29: add a company to the ones ingest polls for me. */
  watchCompany(companyId: string): Promise<void>;
  /** JR-29: stop watching it. */
  unwatchCompany(companyId: string): Promise<void>;
  /** Asked of the Lead: the ids of companies whose watched_by contains me (companies isn't client-readable). */
  watchedCompanies(): Promise<string[]>;
  /** Every archived company's signal, by company id (size band, hiring growth, boards). */
  companySignals(): Promise<Record<string, CompanyFacts>>;
  /** "Watch this": the search becomes a Subscription (POST /subscriptions), so matching jobs reach me. */
  /** No threshold: the api calibrates a watched search's own bar (its top 20 a month). */
  watchSearch(b: { text: string; weights?: Record<string, number>; pick_k?: number }): Promise<{ id: string }>;
  /** JR-32a: register this browser's FCM token for push. */
  addPushDevice(token: string): Promise<void>;
  removePushDevice(token: string): Promise<void>;
  /** JR-27: a new secret calendar feed of my deadlines (rotates any old one). */
  calendarToken(): Promise<{ token: string; path: string }>;
  /** JR-27: turn the feed off. */
  deleteCalendarToken(): Promise<void>;
  /** Connections B: the owner's Google accounts (404 when the api has no OAuth client configured). */
  googleConnections(): Promise<GoogleConnections>;
  connectGoogle(code: string): Promise<GoogleConnection>;
  useGoogleCalendar(id: string): Promise<GoogleConnection>;
  setGoogleTemplate(id: string, fileId: string): Promise<GoogleConnection>;
  /** Revokes the account's access at Google, then forgets it. */
  disconnectGoogle(id: string): Promise<void>;
  /** JR-34: a new token for the Gmail script that forwards LinkedIn alerts (rotates any old one). */
  emailIngestToken(): Promise<{ token: string }>;
  /** JR-70: up to `max` labelled Gmail accounts, each with its own token (shown once), one of them the calendar writer. */
  /** JR-70: what the mail suggests (confirm or dismiss each; nothing changes until confirmed) and how many mails could not be read yet. */
  mailProposals(): Promise<MailProposals>;
  /** `application_id` is required for an ambiguous suggestion (one of its candidates). */
  confirmProposal(id: string, application_id?: string): Promise<void>;
  dismissProposal(id: string): Promise<void>;
  emailAccounts(): Promise<EmailAccounts>;
  /** With an address the account is keyless: no token comes back. Without, the old token flow. */
  addEmailAccount(label: string, address?: string): Promise<{ account: EmailAccount; token?: string }>;
  /** The six digits the waiting script logged. 400 wrong code, 409 limit (5 wrong), 404 nothing waiting or expired. */
  pairEmailAccount(id: string, code: string): Promise<EmailAccount>;
  /** Re-pair: a connected account takes a new script's request for 15 minutes. */
  repairEmailAccount(id: string): Promise<EmailAccount>;
  editEmailAccount(id: string, b: { label?: string; calendar?: boolean; live?: boolean }): Promise<EmailAccount>;
  deleteEmailAccount(id: string): Promise<void>;
  rotateEmailAccountToken(id: string): Promise<{ token: string }>;
  resetDryRun(id: string): Promise<void>;
  /** JR-34: turn LinkedIn alert ingest off. */
  deleteEmailIngestToken(): Promise<void>;
  /** The api's base URL, for links a calendar app subscribes to. */
  base?: string;
  /** Live CV editor (preview, versions). Absent for the sample store, which has no compiler. */
  cvEditor?: CvEditorApi;
  /** JR-26: jobs that would cross the bar with one more bullet naming each skill. */
  whatIf(skills: string[]): Promise<WhatIfResult>;
  /** JR-26: kept vs skipped per dial, with proposed weight changes. */
  taste(): Promise<TasteResult>;
  /** JR-24: the cover note for a job, streamed from `fromSentence` (the shown text is kept). */
  cover(eventId: string, dials: Dials, shownText: string, fromSentence: number, signal: AbortSignal, fresh?: boolean, fast?: boolean, steer?: WireSteering): AsyncIterable<CoverEvent>;
  /** Spaceship batch 2: rewrite one sentence, restore a text (no model call), or pre-write a band (not stored). */
  coverEdit(eventId: string, dials: Dials, edit: CoverEdit, signal: AbortSignal): AsyncIterable<CoverEvent>;
  /** JR-52: GET/PUT /profile/cover and the paste-back claim check. */
  coverKit(): Promise<CoverKit>;
  setCoverKit(k: CoverKit): Promise<CoverKit>;
  /** Cover v2: upload an example letter (.txt, .md, .docx, up to 1 MB); its text becomes the kit's example. */
  setCoverExample(file: File): Promise<CoverKit>;
  /** The Cover tab opened: the tailor builds its clients now, so the first rewrite does not wait for them. */
  coverWarm(): Promise<void>;
  /** A job was opened: the tailor starts its company search now (a state back, never facts). */
  coverResearch(eventId: string): Promise<string>;
  deleteCoverExample(): Promise<CoverKit>;
  checkCover(eventId: string, text: string): Promise<{ checks: SentenceCheck[] }>;
  /** Cover v3 C2+C3: the job's axes and the letter's place on each (the embedder only). */
  coverAxes(eventId: string, text: string): Promise<CoverAxes>;
  /** Spaceship parity (the tailor's /cover/lookahead, links, relevance, realize). Absent for the sample store, which simulates them. */
  coverParity?: CoverParityApi;
  /** Cover v4 D1: the outline before a letter is written (the same axes, no text, no model call). */
  coverOutline?(eventId: string): Promise<CoverOutline>;
  /** JR-20: skills asked for in scope, ranked by companies asking, with CV coverage. */
  market(scope: MarketScope): Promise<Market>;
  /** JR-54: skills you lack, ranked by the near-miss jobs one bullet naming them would lift. */
  marketNext(): Promise<MarketNext>;
  marketFamilies(): Promise<MarketFamilies>;
  /** JR-38b: what a baseline (LinkedIn alerts, captures) showed vs when we had it. */
  baselines(days: number): Promise<Baselines>;
  /** JR-55: the three process-power numbers (first to know, right for you, never invents). */
  loops(): Promise<Loops>;
  /** JR-49: add an own spoke from a phrase (2 to 40 characters, up to 8): the api embeds `text` (else the label) and returns the new dots. */
  addSpoke(label: string, text?: string): Promise<{ spoke: OwnSpoke; spoke_ids?: string[]; dots: SubDots }>;
  removeSpoke(id: string): Promise<void>;
  /** JR-59: phrases that fold matching jobs away; skills you want to learn (PUT replaces the list). */
  addAvoid(label: string): Promise<OwnSpoke>;
  removeAvoid(id: string): Promise<void>;
  putLearn(skills: string[]): Promise<{ skills: string[] }>;
  /** JR-58: what a phrase would match, before it is added (GET /profile/spokes/preview?label=). */
  previewSpoke(label: string): Promise<SpokePreview>;
  /** The aim: a sentence read into proposed interests (tier, weight, preview) and role types. Saves nothing. */
  proposeAim(text: string): Promise<AimProposal>;
}

const enc = encodeURIComponent;

/** The Go api marshals a nil slice as null. `list` reads a list the views always expect; `orNone` keeps an optional
 *  list absent when it was absent, and makes a null one empty. */
const list = <T,>(x: T[] | null | undefined): T[] => x ?? [];
/** The api's preview ({count, top}) as the web reads it. */
function previewOf(r: { count?: number; top?: string[] | null } | undefined): SpokePreview {
  return { count: r?.count ?? 0, titles: r?.top ?? [] };
}

function orNone<T extends object, K extends keyof T>(o: T, ...keys: K[]): T {
  if (!keys.some((k) => o[k] === null)) return o;
  const out = { ...o };
  for (const k of keys) if (out[k] === null) (out as Record<K, unknown>)[k] = [];
  return out;
}
/** Dot products are only usable as a whole: a null `ed` drops them, as if the api had sent none. */
const withDots = <T extends { dots?: { ed: number[] } | null }>(x: T): T => (x.dots && !Array.isArray(x.dots.ed) ? { ...x, dots: undefined } : x);
/** The api sends a posting's company as a plain string; the views read {id, name}. Accept both. */
export const normCompany = <C>(c: C | string | null | undefined): C | { id: string; name: string } | undefined => (typeof c === "string" ? { id: "", name: c } : c ?? undefined);
const normEvent = <E extends JobEvent>(e: E): E => (e ? { ...orNone(e, "requirements", "responsibilities", "skills"), ...(e.company !== undefined ? { company: normCompany(e.company) } : {}) } as E : e);
const normRoute = (r: Route | null | undefined): Route | null | undefined => (r && (r.calls === null || r.shards === null) ? { ...r, shards: list(r.shards), calls: list(r.calls) } : r);

/** The api sends the application state flat on each inbox item (`state`, `skip_reason`); the views read it as `application`.
 *  Without this a reload forgets which jobs were kept, and the Tailor and Cover note tabs stay shut. */
export function normInbox(inb: Inbox): Inbox {
  const one = (raw: InboxItem & { state?: AppState; skip_reason?: SkipReason | null }): InboxItem => {
    const x = withDots(orNone({ ...raw, eligibility: raw.eligibility ?? raw.verdict?.eligibility, contributions: raw.contributions ?? {}, event: normEvent(raw.event), route: normRoute(raw.route) as Route }, "requirement_fit", "signals"));
    return x.application || !x.state ? x : { ...x, application: { state: x.state, skip_reason: x.skip_reason ?? null } };
  };
  const linkedin = (inb as { from_linkedin?: { items?: InboxItem[] | null } | null }).from_linkedin;
  return { ...orNone(inb, "spoke_ids"), hidden_by: inb.hidden_by ?? {}, top: list(inb.top).map(one), below: { count: inb.below?.count ?? 0, items: list(inb.below?.items).map(one) },
    older: { count: inb.older?.count ?? 0, items: list(inb.older?.items).map(one) },
    under_bar: { count: inb.under_bar?.count ?? 0, items: list(inb.under_bar?.items).map(one) },
    ...(linkedin ? { from_linkedin: { ...linkedin, items: list(linkedin.items).map(one) } } : {}) };
}

/** The api omits unset fields: fill them so the form reads one shape. */
export const normFacts = (f: Partial<Facts> | null | undefined): Facts => ({ ...NO_FACTS, ...(f ?? {}), right_to_work: f?.right_to_work ?? null, nationalities: f?.nationalities ?? null, clearances: f?.clearances ?? null, languages: f?.languages ?? null, needs_sponsorship: f?.needs_sponsorship ?? null, years_experience: f?.years_experience ?? null });

export const normSearch = (r: SearchResult): SearchResult => {
  const hit = (h: SearchHit) => withDots({ ...orNone(h, "skills"), eligibility: h.eligibility ?? h.verdict?.eligibility, ...(h.company !== undefined ? { company: normCompany(h.company) as SearchHit["company"] } : {}) });
  return { ...orNone(r, "spoke_ids"), results: list(r.results).map(hit), ...(r.older !== undefined ? { older: list(r.older).map(hit) } : {}) };
};
export const normActivity = (a: Activity): Activity => ({ ...orNone(a, "deliveries"), events: list(a.events).map((e) => (e.company !== undefined ? { ...e, company: normCompany(e.company) as ActivityEvent["company"] } : e)), sources: list(a.sources) });
export const normMarket = (m: Market): Market => ({ ...m, skills: list(m.skills).map((s) => ({ ...s, event_ids: list(s.event_ids) })) });
export const normMarketNext = (m: MarketNext): MarketNext => ({ ...m, skills: list(m.skills).map((s) => ({ ...s, examples: list(s.examples), gained: list(s.gained) })) });
/** A bullet with no versions (a null ladder) has nothing to dial through, so it is left as written; while pending,
 *  though, the bullets as written are the rows the editor fills in (Tailor v2), so they stay. */
export const normTailoring = (t: Tailoring): Tailoring => ({
  ...t, cover: t.cover?.text ? tidyCover({ ...t.cover, checks: list(t.cover.checks).map((c) => ({ ...c, unsupported: list(c.unsupported) })) }) : null,
  ...(t.progress ? { progress: { ...t.progress, written: list(t.progress.written) } } : {}),
  bullets: list(t.bullets).filter((b) => t.status === "pending" || b.ladder?.length).map((b) => ({ ...b, ladder: list(b.ladder).map((l) => ({ ...orNone(l, "addresses"), alternatives: list(l.alternatives), ...(l.guard ? { guard: { ...l.guard, new_tokens: list(l.guard.new_tokens) } } : {}) })) })),
});
/** Cover feel D: the stored letter as the tailor would serve it (lettertidy). Its checks are by sentence, in order, so a
 *  letter that lost a sentence keeps only the checks of the sentences it kept (each once), in their order. */
function tidyCover<C extends NonNullable<Tailoring["cover"]>>(c: C): C {
  const text = tidyLetter(c.text);
  if (text === c.text) return c;
  const left = new Map<string, number>();
  for (const s of sentences(text)) left.set(s.trim(), (left.get(s.trim()) ?? 0) + 1);
  const checks = c.checks.filter((k) => { const n = left.get(String(k.text ?? "").trim()) ?? 0; if (n) left.set(String(k.text).trim(), n - 1); return n > 0; });
  return { ...c, text, checks };
}
export const normTaste = (t: TasteResult): TasteResult => ({ ...t, proposals: list(t.proposals).map((p) => ({ ...p, add: list(p.add), drop: list(p.drop) })) });
export const normBaselines = (b: Baselines): Baselines => ({ ...b, recent: list(b.recent), missed_companies: list(b.missed_companies) });

/** The server marshals a Go nil slice as null (a profile whose upload was cut off mid-way is stored with status "pending" and no skills); the views read these as arrays. */
/** The web once sent dial ids `infra` and `ml`; the api's radar ids are `platform` and `ml_ai`. A saved weight under an old id moves to the new one (a value already under the new id wins). */
const LEGACY_DIALS: Record<string, string> = { infra: "platform", ml: "ml_ai" };
export function modernWeights(w: Record<string, number> | null | undefined): Record<string, number> {
  const out: Record<string, number> = {};
  for (const [k, v] of Object.entries(w ?? {})) if (!(k in LEGACY_DIALS)) out[k] = v;
  for (const [k, v] of Object.entries(w ?? {})) if (k in LEGACY_DIALS && !(LEGACY_DIALS[k] in out)) out[LEGACY_DIALS[k]] = v;
  return out;
}
export function normProfile(p: Profile): Profile {
  return { ...p, skills: p.skills ?? [], locations: p.locations ?? [], bullets: p.bullets ?? [], weights: modernWeights(p.weights), ...(p.own_spokes === null ? { own_spokes: [] } : {}), ...(p.avoid === null ? { avoid: [] } : {}), ...(p.learn === null ? { learn: [] } : {}),
    ...(p.rules ? { rules: { ...p.rules, ...(p.rules.role_types === null ? { role_types: [] } : {}), ...(p.rules.fields === null ? { fields: [] } : {}) } } : {}) };
}

/** Session flag: Google connections are not set up on this api (see googleConnections). */
const GOOGLE_OFF = "wl.google.off";

/** Spaceship parity calls, as the tailor's contract has them (the api adds uid and event_id). */
/** Cover release 2 I4: the CV bullet a sentence draws on most (bge top-1, no model call). */
export type CoverEvidence = { bullet_id: string; text: string };
export type CoverRealized = {
  hits: { control: number; i: number; p: number; evidence?: CoverEvidence }[];
  /** With `reqs`: the job's top requirements as short labels, and how surely each sentence shows each one (I2). */
  reqs?: string[];
  req_hits?: { req: number; i: number; p: number; evidence?: CoverEvidence }[];
};

export interface CoverParityApi {
  /** I1: `source` "job" for an axis from the ad's evidenced themes (sent first), "catalogue" for the letter catalogue. */
  /** `reveal`: a double-click reveal's fresh call (the tailor runs it at live priority, not prefetch). */
  lookahead(eventId: string, text: string, taken: string[], reveal?: boolean): Promise<{ phrases: string[]; dims: { name: string; options: string[]; source?: "job" | "catalogue" }[] }>;
  links(eventId: string, text: string, focus: { kind: "tip" | "box"; text: string }): Promise<{ i: number; s: number }[]>;
  relevance(eventId: string, text: string, tip: string, leads: string[]): Promise<number[]>;
  realize(eventId: string, controls: WireControl[], sentences: { i: number; text: string }[], reqs?: boolean): Promise<CoverRealized>;
}

export function createJobsApi(call: Call, open?: OpenStream, base?: string): JobsApi {
  return {
    base,
    calendarToken: () => call("POST", "/calendar/token"),
    addPushDevice: (fcm_token) => call("POST", "/push/devices", { fcm_token }),
    removePushDevice: (fcm_token) => call("DELETE", "/push/devices", { fcm_token }),
    deleteCalendarToken: () => call("DELETE", "/calendar/token"),
    // Off (not configured) is asked once a session: the api answers {"off": true}, or an older one 404s, and either
    // is kept so the Profile page sends no request (and the console logs no failure) on every load.
    googleConnections: () => {
      if (sessionStorage.getItem(GOOGLE_OFF)) return Promise.reject(new ApiRequestError(404, "not_found", "Google connections are not set up"));
      return call<GoogleConnections & { off?: boolean }>("GET", "/google/connections").then((r) => {
        if (r.off) { sessionStorage.setItem(GOOGLE_OFF, "1"); throw new ApiRequestError(404, "not_found", "Google connections are not set up"); }
        return { ...r, connections: r.connections ?? [] };
      }, (e) => {
        if (e instanceof ApiRequestError && e.status === 404) sessionStorage.setItem(GOOGLE_OFF, "1");
        throw e;
      });
    },
    connectGoogle: (code) => call("POST", "/google/connections", { code }),
    useGoogleCalendar: (id) => call("POST", `/google/connections/${encodeURIComponent(id)}/calendar`),
    setGoogleTemplate: (id, file_id) => call("POST", `/google/connections/${encodeURIComponent(id)}/template`, { file_id }),
    disconnectGoogle: (id) => call("DELETE", `/google/connections/${encodeURIComponent(id)}`),
    emailIngestToken: () => call("POST", "/email-ingest/token"),
    mailProposals: () => call<MailProposals>("GET", "/mail/proposals").then((r) => ({ proposals: (r.proposals ?? []).map((p) => ({ ...p, candidates: p.candidates ?? [] })), unsettled: r.unsettled ?? [] })),
    confirmProposal: (id, application_id) => call("POST", `/mail/proposals/${enc(id)}/confirm`, application_id ? { application_id } : undefined),
    dismissProposal: (id) => call("POST", `/mail/proposals/${enc(id)}/dismiss`),
    emailAccounts: () => call<EmailAccounts>("GET", "/email-ingest/accounts").then((r) => ({ max: r.max ?? 3, accounts: (r.accounts ?? []).map((x) => ({ ...x, last_received_at: x.last_received_at ?? null, dry_run: x.dry_run ? { ...x.dry_run, by_label: x.dry_run.by_label ?? {} } : null })) })),
    addEmailAccount: (label, address) => call("POST", "/email-ingest/accounts", address ? { label, address } : { label }),
    pairEmailAccount: (id, code) => call("POST", `/email-ingest/accounts/${enc(id)}/pair`, { code }),
    repairEmailAccount: (id) => call("POST", `/email-ingest/accounts/${enc(id)}/repair`),
    editEmailAccount: (id, b) => call("PATCH", `/email-ingest/accounts/${enc(id)}`, b),
    deleteEmailAccount: (id) => call("DELETE", `/email-ingest/accounts/${enc(id)}`),
    rotateEmailAccountToken: (id) => call("POST", `/email-ingest/accounts/${enc(id)}/token`),
    resetDryRun: (id) => call("DELETE", `/email-ingest/accounts/${enc(id)}/dry-run`),
    deleteEmailIngestToken: () => call("DELETE", "/email-ingest/token"),
    whatIf: (skills) => call<WhatIfResult>("POST", "/whatif", { skills }).then((r) => ({ ...r, skills: list(r.skills) })),
    taste: () => call<TasteResult>("GET", "/taste").then(normTaste),
    cover: (id, dials, shown, from, signal, fresh, fast, steer) => {
      if (!open) throw new Error("No stream opener for the cover note.");
      return coverSource(open, id, dials, shown, from, signal, fresh, fast, steer);
    },
    coverEdit: (id, dials, edit, signal) => {
      if (!open) throw new Error("No stream opener for the cover note.");
      return coverEditSource(open, id, dials, edit, signal);
    },
    uploadCv: (tex) => call<Profile>("POST", "/profile/cv", { tex }).then(normProfile),
    getProfile: () => call<Profile>("GET", "/profile").then(normProfile),
    patchProfile: (b) => call<{ profile: Profile; index_version: number }>("PATCH", "/profile", b).then((r) => ({ ...r, profile: normProfile(r.profile) })),
    deleteProfile: () => call("DELETE", "/profile"),
    getFacts: () => call<Facts>("GET", "/profile/facts").then(normFacts),
    putFacts: (f) => call<Facts>("PUT", "/profile/facts", f).then(normFacts),
    inbox: (within, keep) => {
      const q = [within ? `within=${enc(within)}` : "", keep?.length ? `keep=${enc(keep.slice(0, 50).join(","))}` : ""].filter(Boolean).join("&");
      return call<Inbox>("GET", q ? `/inbox?${q}` : "/inbox").then(normInbox);
    },
    paste: (b) => call("POST", "/jobs/paste", b),
    captureJob: (b) => call("POST", "/jobs/capture", b),
    coverKit: () => call("GET", "/profile/cover"),
    setCoverKit: (k) => call("PUT", "/profile/cover", k),
    coverWarm: () => call<void>("POST", "/cover/warm").catch(() => undefined),
    coverResearch: (id) => call<{ state: string }>("POST", `/cover/${encodeURIComponent(id)}/research`).then((r) => r.state, () => "error"),
    setCoverExample: (file) => call("PUT", `/profile/cover/example?name=${encodeURIComponent(file.name)}`, file),
    deleteCoverExample: () => call("DELETE", "/profile/cover/example"),
    coverParity: {
      lookahead: (id, text, taken, reveal) => call<{ phrases?: string[]; dims?: { name: string; options?: string[]; source?: string }[] }>("POST", `/cover/${enc(id)}/lookahead`, { text, taken, ...(reveal ? { reveal: true } : {}) })
        .then((r) => ({ phrases: list(r.phrases), dims: list(r.dims).map((d) => ({ name: d.name, options: list(d.options), ...(d.source === "job" || d.source === "catalogue" ? { source: d.source } : {}) })) })),
      links: (id, text, focus) => call<{ scores?: { i: number; s: number }[] }>("POST", `/cover/${enc(id)}/links`, { text, focus }).then((r) => list(r.scores)),
      relevance: (id, text, tip, leads) => call<{ scores?: number[] }>("POST", `/cover/${enc(id)}/relevance`, { text, tip, leads }).then((r) => list(r.scores)),
      realize: (id, controls, sentences, reqs) => call<CoverRealized>("POST", `/cover/${enc(id)}/realize`, { controls, sentences, ...(reqs ? { reqs: true } : {}) })
        .then((r) => ({ hits: list(r.hits).map(withEvidence), ...(reqs ? { reqs: list(r.reqs).map(String), req_hits: list(r.req_hits).map(withEvidence) } : {}) })),
    },
    coverAxes: (id, text) => call<CoverAxes>("POST", `/cover/${enc(id)}/axes`, { text }).then((r) => ({
      axes: list(r.axes).map((a) => ({ ...a, evidence: list(a.evidence) })), gaps: list(r.gaps), dead_band: Number(r.dead_band) || 0 })),
    coverOutline: (id) => call<CoverOutline>("POST", `/cover/${enc(id)}/axes`, { outline: true }).then((r) => ({
      outline: list(r.outline).map((p) => ({ requirement: String(p.requirement ?? ""), bullets: list(p.bullets).map((b) => ({ bullet_id: String(b.bullet_id), text: String(b.text) })), fact: Number.isInteger(p.fact) ? p.fact : -1 })),
      facts: list(r.facts).map(String) })),
    checkCover: (id, text) => call<{ checks: SentenceCheck[] | null }>("POST", `/cover/${enc(id)}/check`, { text }).then((r) => ({ checks: list(r.checks).map((c) => ({ ...c, unsupported: list(c.unsupported) })) })),
    setApplication: (id, b) => call("POST", `/applications/${enc(id)}`, b),
    applications: () => call<ApplicationRow[] | null>("GET", "/applications").then((rows) => list(rows).map((r) => ({ ...r, event: normEvent(r.event) }))),
    tailoring: (id) => call<Tailoring>("GET", `/tailorings/${enc(id)}`).then(normTailoring),
    render: (id, choices, alts) => call("POST", `/tailorings/${enc(id)}/render`, alts && Object.keys(alts).length ? { choices, alts } : { choices }),
    gapAnswers: () => call<{ answers: GapAnswer[] | null }>("GET", "/profile/evidence").then((r) => list(r.answers)),
    putGapAnswer: (b) => call<GapAnswer>("PUT", "/profile/evidence", b),
    deleteGapAnswer: (id) => call("DELETE", id ? `/profile/evidence?id=${enc(id)}` : "/profile/evidence"),
    steer: (id, bullet_id, requirement, mode) => call<SteerResult>("POST", `/tailorings/${enc(id)}/steer`, { bullet_id, requirement, mode }).then((r) => ({
      ...r, guard: { ...r.guard, reasons: r.guard?.reasons ?? [] } })),
    cvSource: () => call<{ tex: string }>("GET", "/profile/cv").then((r) => r.tex),
    bulletDials: () => call<{ bullets: BulletDial[] | null }>("GET", "/profile/bullet-dials").then((r) => r.bullets ?? []),
    cvPdf: () => call("POST", "/profile/cv/pdf"),
    activity: () => call<Activity>("GET", "/activity").then(normActivity),
    activitySummary: () => call<ActivitySummary>("GET", "/activity/summary").then((s) => ({ ...s, removed_by_reason: s.removed_by_reason ?? {} })),
    label: (event_id, verdict) => call("POST", "/labels", { event_id, verdict }),
    search: (b) => call<SearchResult>("POST", "/search", b).then(normSearch),
    searchRead: (q) => call<SearchReadAnswer>("GET", `/search/read?q=${encodeURIComponent(q)}`).then((r) => ({ read: r?.read ?? { text: q }, suggestions: r?.suggestions ?? [] })),
    discover: (b) => call<DiscoverResult>("POST", "/discover", b).then((r) => ({ names: r?.names ?? [], results: r?.results ?? [] })),
    checkNow: () => call("POST", "/check-now"),
    watchCompany: (id) => call("POST", `/companies/${enc(id)}/watch`),
    unwatchCompany: (id) => call("DELETE", `/companies/${enc(id)}/watch`),
    watchedCompanies: () => call<{ ids: string[] | null }>("GET", "/companies/watched").then((r) => list(r.ids), () => []),
    // Go sends a nil list as null: boards is always a list here.
    companySignals: () => call<{ signals: Record<string, CompanyFacts> | null }>("GET", "/companies/signals")
      .then((r) => Object.fromEntries(Object.entries(r?.signals ?? {}).map(([k, f]) => [k, { ...f, boards: list(f.boards) }]))),
    // radar "job": a Job Radar search, so it receives jobs (the matcher keeps radars apart).
    watchSearch: (b) => call("POST", "/subscriptions", { ...b, radar: "job" }),
    market: (scope) => call<Market>("GET", `/market?scope=${enc(scope)}`).then(normMarket),
    marketNext: () => call<MarketNext>("GET", "/market/next").then(normMarketNext),
    marketFamilies: () => call<MarketFamilies>("GET", "/market/families").then((r) => ({ ...r, families: (r.families ?? []).map((f) => ({ ...f, trend: f.trend ?? [], skills: f.skills ?? [] })) })),
    baselines: (days) => call<Baselines>("GET", `/baselines?days=${days}`).then(normBaselines),
    loops: () => call("GET", "/loops"),
    addSpoke: (label, text) => call<{ spoke: OwnSpoke; spoke_ids?: string[]; dots: SubDots }>("POST", "/profile/spokes", text ? { label, text } : { label }).then((r) => orNone(r, "spoke_ids")),
    // The api names the titles `top`.
    previewSpoke: (label) => call<{ count?: number; top?: string[] }>("GET", `/profile/spokes/preview?label=${encodeURIComponent(label)}`).then(previewOf),
    proposeAim: (text) => call<AimProposal>("POST", "/profile/aim/propose", { text }).then((r) => ({
      chips: (r.chips ?? []).map((c) => ({ ...c, preview: previewOf(c.preview as never), ...(c.expansion ? { expansion: { ...c.expansion, preview: previewOf(c.expansion.preview as never) } } : {}) })),
      role_types: r.role_types ?? [], notes: r.notes ?? [],
    })),
    removeSpoke: (id) => call("DELETE", `/profile/spokes/${enc(id)}`),
    addAvoid: (label) => call<OwnSpoke>("POST", "/profile/avoid", { label }),
    removeAvoid: (id) => call("DELETE", `/profile/avoid/${enc(id)}`),
    putLearn: (skills) => call<{ skills: string[] }>("PUT", "/profile/learn", { skills }).then((r) => ({ skills: r.skills ?? [] })),
  };
}

/** One reading of a search query. explicit: typed as "in London" or "at Acme"; inferred: a guess from one word, which
 *  never empties the results; confirmed: a guess the owner confirmed. applied is false when a guess was dropped. */
export interface SearchChip { kind: "company" | "city" | "country" | "work_mode" | "role_type"; value: string; source: "explicit" | "inferred" | "confirmed"; applied: boolean }
export interface SearchReadAnswer { read: { text: string; chips?: SearchChip[]; note?: string; role_type?: string }; suggestions: string[] }

/** A pin's evidence as sent, or none: a bullet id and its text, at most 160 characters. */
function withEvidence<T extends { evidence?: unknown }>(h: T): T {
  const e = h.evidence as { bullet_id?: unknown; text?: unknown } | null | undefined;
  const { evidence: _drop, ...rest } = h;
  return (e && typeof e.text === "string" && e.text.trim() ? { ...rest, evidence: { bullet_id: String(e.bullet_id ?? ""), text: e.text.slice(0, 160) } } : rest) as T;
}
