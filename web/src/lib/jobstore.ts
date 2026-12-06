// In-browser stand-in for the Job Radar api: the M5 contract's behaviour on made-up data. Used for public
// visitors (who must never see a real CV), for owners with ?jobs=sample, and by mock.html's msw handlers.
import { draftFrame, snapDials } from "./cover";
import { ApiRequestError } from "./api";
import { postedKnown } from "./jobs";
import { roleType } from "./roletype";
import { shortLabel } from "./shortlabel";
import type { CoverKit, JobsApi } from "./jobsapi";
import type { CoverAxes, CoverEvent, Dials } from "./cover";
import { SAMPLE_GOOGLE_CLIENT } from "./gis";
import { assess, statedFor } from "./eligibility";
import { NO_FACTS, type CompanyFacts, type Facts } from "./jobtypes";
import type { GoogleConnection, MailProposals, EmailAccount, Eligibility, Pay, Verdict, OwnSpoke, AimChip, Activity, ActivityEvent, JobEvent, SearchHit, SearchResult, DiscoverResult, DiscoverSeek, Application, ApplicationRow, InboxItem, MarketSkill, Profile, SourceSweep, Tailoring, GapAnswer } from "./jobtypes";
import { SAMPLE_BASELINES } from "../components/baselines/sample";
import { SAMPLE_LOOPS } from "../components/loops/sample";
import { parseBullets } from "./tex";
import { TIERS, parseAim } from "./aim";
import { mockTaste, mockWhatIf } from "./whatif";
import { placement } from "./placement";
import { SAMPLE_BULLET_DIALS, SAMPLE_JOBS, SAMPLE_PROFILE, SAMPLE_TAILORINGS, SAMPLE_TEX, hoursAgo } from "./jobsample";

const clone = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T;
const notFound = (what: string) => new ApiRequestError(404, "not_found", `${what} not found.`);
const hex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join("");

const DIALS = ["startup", "research", "platform", "ml_ai", "security", "frontend", "data"];
const seed = (s: string) => { let h = 2166136261; for (const c of s) h = Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0; return h; };

/**
 * Sample hop timings (labelled sample in the UI): ingest at publish, a slow first embed now and then,
 * routing over the real placement, matched against index v13, delivered.
 */
function withTrip(j: InboxItem): InboxItem {
  const h = seed(j.event_id);
  const r = (n: number, lo: number, hi: number) => lo + ((h >>> n) % (hi - lo + 1));
  const t0 = Date.parse(j.event.published_at) + 1000 * r(2, 20, 300);
  const embed = h % 6 === 0 ? 3400 + r(4, 0, 300) : r(4, 60, 140);
  const route = r(8, 20, 60), match = r(12, 6, 14), deliver = r(16, 30, 90);
  const place = placement();
  const calls = [0, 1, 2].map((m) => ({ worker: `matcher-${m}`, shards: Object.keys(place).map(Number).filter((sh) => place[sh][0] === `matcher-${m}`), status: "ok" as const, latency_us: r(18 + m, 3, 9) * 1000 }));
  const iso = (ms: number) => new Date(t0 + ms).toISOString();
  return {
    ...j, index_version: 13, route: { mode: "sharded", shards: Object.keys(place).map(Number), calls, degraded: false },
    hops: { published: iso(0), embedded: iso(embed), routed: iso(embed + route), matched: iso(embed + route + match), delivered: iso(embed + route + match + deliver) },
  };
}

/** What each dial adds per unit of weight, so moving a dial re-scores the sample exactly as a linear part would. */
function affinities(j: InboxItem, w: Record<string, number>, ids: string[] = DIALS): Record<string, number> {
  return Object.fromEntries(ids.map((d) => {
    const c = j.contributions[d], wd = w[d] ?? 0;
    return [d, c !== undefined && Math.abs(wd) > 1e-9 ? c / wd : (((seed(j.event_id + d) % 1000) / 1000) - 0.5) * 0.24];
  }));
}

const REMOVED: [string, string, string][] = [
  ["Staff Platform Engineer", "Halden Systems", "too senior"], ["Principal ML Engineer", "Arcwell", "too senior"],
  ["Backend Engineer", "Lumen Freight (Berlin)", "location"], ["Data Scientist", "Corvid Labs", "no visa sponsor"],
  ["Senior SRE", "Tallis Cloud", "too senior"], ["iOS Engineer", "Pebblepath", "location"],
];

/** A slice of the tech skill taxonomy (JR-19's radars/skills/tech.json): canonical name and the words that mean it. */
const SKILLS: [string, RegExp][] = [
  ["Kubernetes", /kubernetes|k8s/i], ["Go", /\bgo\b(?!-to)|golang/i], ["Python", /python/i], ["PyTorch", /pytorch/i],
  ["TypeScript", /typescript/i], ["React", /react/i], ["PostgreSQL", /postgres/i], ["SQL", /\bsql\b/i], ["Docker", /docker|container/i],
  ["Terraform", /terraform/i], ["AWS", /\baws\b/i], ["GCP", /\bgcp\b|google cloud/i], ["Kafka", /kafka/i], ["Spark", /spark/i],
  ["Airflow", /airflow/i], ["Rust", /\brust\b/i], ["gRPC", /grpc/i], ["Prometheus", /prometheus|monitoring|observability/i],
  ["Linux", /linux/i], ["CI/CD", /ci\/cd|continuous (integration|delivery)/i], ["Model evaluation", /evaluat/i], ["Data pipelines", /pipeline/i],
];
export const skillsIn = (text: string) => SKILLS.filter(([, re]) => re.test(text)).map(([n]) => n);

const SOURCES: [string, string, number][] = [
  ["greenhouse:ferrous-labs", "Greenhouse · Ferrous Labs", 0], ["greenhouse:brindle-cloud", "Greenhouse · Brindle Cloud", 2],
  ["lever:quillfeather", "Lever · Quillfeather AI", 0], ["lever:kestrel", "Lever · Kestrel Compute", 1],
  ["ashby:northwind", "Ashby · Northwind Analytics", 0], ["ashby:meridian", "Ashby · Meridian Forge", 0],
  ["workable:uk", "Workable UK feed", 6], ["hn:whoishiring", "HN Who is hiring (December)", 1],
];
const SWEEP_MIN = 15;

const ago = (h: number) => new Date(Date.now() - h * 3600e3).toISOString();
/** Two watched companies whose signals lined up in the last 30 days (JR-22's joiner needs 2+ types). */
const HIRING_SOON: InboxItem[] = [
  { name: "Tidewater Robotics", id: "tidewater-robotics", h: 5, signals: [
    { type: "funding", source: "Companies House", evidence_url: "https://find-and-update.company-information.service.gov.uk/company/00000001/filing-history", at: ago(30) },
    { type: "first_eng_post", source: "Ashby", evidence_url: "https://jobs.ashbyhq.com/tidewater-robotics", at: ago(9) },
  ] },
  { name: "Lumenlane", id: "lumenlane", h: 26, signals: [
    { type: "launch", source: "UKTN", evidence_url: "https://www.uktech.news/", at: ago(70) },
    { type: "github_spike", source: "GitHub", evidence_url: "https://github.com/lumenlane", at: ago(28) },
    { type: "funding", source: "Sifted", evidence_url: "https://sifted.eu/", at: ago(120) },
  ] },
].map((c, i): InboxItem => ({
  id: `hs-${i}`, sub_id: "sample-profile", owner_uid: "sample", event_id: `hiring-soon-${c.id}`, kind: "hiring_soon", reason: "hiring_soon",
  company: { id: c.id, name: c.name }, signals: c.signals,
  event: { title: `${c.name} is likely hiring soon`, url: c.signals[0].evidence_url, source: "signals", published_at: ago(c.h), company: { id: c.id, name: c.name } },
  score: 0, threshold: 0, contributions: {}, route: { mode: "sharded", shards: [], calls: [], degraded: false }, hops: { delivered: ago(c.h) }, index_version: 0,
}));

/** ?full's sentences start differently, so the sample reads like a letter (one opener six times did not). */
const FULL_JOINS = ["Before that, I", "Separately, I", "More recently, I", "On the same team, I", "Outside the day job, I", "Earlier on, I", "Most recently, I"];

/** A made-up cover note written from this job and the sample CV, so the sample's text fits the job it is for. */
function sampleNote(j: InboxItem | undefined, p: Profile, warmth = 0.5): { text: string; unsupported?: string }[] {
  const title = j?.event.title ?? "this role", co = j?.event.company?.name ?? "your team";
  const fit = [...(j?.requirement_fit ?? [])].sort((a, b) => b.score - a.score);
  const bullet = (k: number) => p.bullets.find((b) => b.id === fit[k]?.bullet_id)?.text ?? p.bullets[k]?.text ?? "";
  const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1).replace(/\.$/, "");
  const gap = (fit.length ? fit[fit.length - 1].requirement : "the stack you use").replace(/\s+in production$/i, "");
  // Cover feel D: the longer letters' paragraphs leave out the two bullets the opening used (the sample said "built a
  // self-hosted feature store" twice, as the owner's letter repeated itself).
  const rest = p.bullets.filter((b) => b.text !== bullet(0) && b.text !== bullet(1));
  return [
    // The opening and close follow the warmth band, as the real prompt's tone does (the dwell prefetch shows it).
    // Cover v4 C and F: no stock opener and no slop words in the sample either.
    { text: warmth < 0.34 ? `The ${title} position at ${co} matches the work I have done. ` : warmth > 0.66 ? `I was glad to see the ${title} role at ${co}: it matches what I have built so far. ` : `The ${title} role at ${co} matches what I have built so far. ` },
    { text: `In my last role I ${lower(bullet(0))}. ` },
    { text: `I also ${lower(bullet(1))}, which is close to what the ad asks for in ${fit[0]?.requirement.toLowerCase() ?? "this area"}. ` },
    { text: `I have run ${gap.toLowerCase()} in production for years. `, unsupported: `Not in your CV or the ad: "${gap.toLowerCase()} in production"` },
    // ?heavy=1 (a dense profile): a letter as long as a real one, five paragraphs of 400 to 500 words, so focus mode
    // and the fact-check boxes are seen at full length.
    ...(p.bullets.length >= 20 ? rest.slice(0, 20).map((b, i) => ({ text: `${i % 4 === 0 ? "\n\n" : ""}Alongside that, I ${lower(b.text)}. ` })) : []),
    // ?full (spaceship parity replay): a letter of about 200 words from the sample CV, so the rail and boxes are
    // compared with upstream at a real letter's length.
    ...(p.bullets.length < 20 && new URLSearchParams(globalThis.location?.search ?? "").has("full") ? rest.slice(0, 7).map((b, i) => ({ text: `${i % 4 === 0 ? "\n\n" : ""}${FULL_JOINS[i % FULL_JOINS.length]} ${lower(b.text)}. ` })) : []),
    { text: warmth < 0.34 ? `I would welcome the opportunity to discuss the role. ` : warmth > 0.66 ? `I would enjoy bringing that to ${co} and learning from your team. ` : `I would like to bring that to ${co} and learn from your team. ` },
  ];
}

/** A hit's pay sort key, as the api's: an estimate counts only with include_estimates. */
export const payKey = (h: Pick<SearchHit, "pay">, includeEstimates: boolean): number =>
  !h.pay || (h.pay.layer === "estimated" && !includeEstimates) ? -1 : (h.pay.max ?? h.pay.min ?? -1);

export function createSampleStore(): JobsApi {
  let kit: CoverKit = { prompt: "", example: "", doc_template: "" };
  let profile: Profile | null = clone(SAMPLE_PROFILE);
  let tex = SAMPLE_TEX;
  let facts: Facts = { ...NO_FACTS };
  // JR-59: phrases that fold jobs away, and skills the owner wants to learn.
  // JR-70: two sample Gmail accounts, one with a dry-run count, so the panel can be seen without a backend.
  let tries = 0;
  let accounts: EmailAccount[] = [
    { id: "acc-main", label: "Personal Gmail", address: "alex.example@gmail.com", paired_at: new Date(Date.now() - 8 * 86400e3).toISOString(), created_at: new Date(Date.now() - 9 * 86400e3).toISOString(), last_received_at: new Date(Date.now() - 3 * 3600e3).toISOString(), last_written_at: new Date(Date.now() - 5 * 3600e3).toISOString(), calendar: true,
      dry_run: { received: 14, by_rules: 11, needs_model: 3, by_label: { applied: 6, assessment: 2, interview: 1, rejected: 2 }, since: new Date(Date.now() - 5 * 86400e3).toISOString(), latest_at: new Date(Date.now() - 3 * 3600e3).toISOString() } },
    { id: "acc-uni", label: "University", address: "alex.uni@gmail.com", pairing: { expires_at: new Date(Date.now() + 11 * 60000).toISOString(), fingerprint: "VLHJ-LDTB" }, created_at: new Date(Date.now() - 4 * 86400e3).toISOString(), last_received_at: null, calendar: false, dry_run: null },
  ];
  // JR-70: what the sample mailbox suggests. Confirming applies it (a rejection sets the outcome); dismissing drops it.
  let proposals: MailProposals["proposals"] | null = null;
  const proposalList = () => (proposals ??= [
    { id: "pr-1", label: "rejected", company: jobs[5].event.company?.name ?? "", role: jobs[5].event.title, sentence: "Unfortunately we will not be taking your application further.", deadline: null, link: null, sender_domain: "recruiting.example", received_at: new Date(Date.now() - 3 * 3600e3).toISOString(), application_id: jobs[5].event_id, by: "rules", confidence: "high", reason: "outcome" },
    { id: "pr-2", label: "interview", company: "Northgate Labs", role: "Graduate Engineer", platform: "HireVue", sentence: "Please record your video interview by Friday.", deadline: new Date(Date.now() + 4 * 86400e3).toISOString(), deadline_found: true, link: "https://app.hirevue.com/x/9", link_host: "app.hirevue.com", sender_domain: "northgate.example", received_at: new Date(Date.now() - 26 * 3600e3).toISOString(), application_id: null, by: "model", confidence: "low", reason: "ambiguous", candidates: [{ id: jobs[6].event_id, company: jobs[6].event.company?.name ?? "", title: jobs[6].event.title, state: "assessment" }, { id: jobs[7].event_id, company: jobs[7].event.company?.name ?? "", title: jobs[7].event.title, state: "assessment" }] },
    { id: "pr-3", label: "assessment", company: "Brightwell", role: "Software Engineer", platform: "Codility", sentence: "Please complete your Codility test.", deadline: null, deadline_found: false, link: null, sender_domain: "brightwell.example", received_at: new Date(Date.now() - 50 * 3600e3).toISOString(), application_id: null, by: "rules", confidence: "high", reason: "no_match" },
  ]);
  let avoid: OwnSpoke[] = [];
  let learn: string[] = [];
  const avoidOf = (e: JobEvent) => { const hay = `${e.title} ${e.company?.name ?? ""} ${(e.requirements ?? []).join(" ")}`.toLowerCase(); return avoid.find((a) => a.label.toLowerCase().split(/\s+/).filter((w) => w.length > 2).every((w) => hay.includes(w.replace(/(ing|ers|er|s)$/, "")))); };
  // Pay is stated on some postings (the sample: every other one), in GBP a year.
  const payOf = (id: string): Pay | undefined => (seed(id + "pay") % 2 === 0 ? { min: 30000 + ((seed(id + "lo") >>> 7) % 8) * 2500, max: 45000 + ((seed(id + "hi") >>> 9) % 8) * 5000, currency: "GBP", period: "year" } : undefined);
  const verdictOf = (j: { event_id: string; event: JobEvent }, el: Eligibility): Verdict => { const av = avoidOf(j.event); const sk = j.event.skills ?? []; return { show: !av, ...(av ? { reason: "avoid", avoided: av.label } : {}), eligibility: el, learn: learn.filter((l) => sk.some((x) => x.toLowerCase() === l.toLowerCase())), pay_stated: !!payOf(j.event_id) }; };
  const elig = (title: string) => assess(statedFor(title), facts);
  // The calibrated bar is 0.69; the sample is scored against it like real data.
  const BAR = 0.69;
  profile.threshold = BAR;
  let jobs: InboxItem[] = clone(SAMPLE_JOBS).map((j) => withTrip({
    ...j, threshold: BAR,
    event: { ...j.event, skills: skillsIn([j.event.title, ...(j.event.requirements ?? []), ...(j.event.responsibilities ?? [])].join(" ")) },
  }));
  let sweepStart = Date.now();
  let lastCheckNow = 0;
  // Kept and shortlisted jobs auto-watch their company (JR-29a); the two hiring-soon companies are watched.
  const watched = new Set<string>(["tidewater-robotics", "lumenlane"]);
  let hiring: InboxItem[] = HIRING_SOON.map((h) => clone(h));
  // Postings the router's hard rules removed: they never reach the inbox, but search and the log show them.
  let removed = REMOVED.map(([title, co, rule], i) => ({
    event_id: `removed-${i}`, rule, score: 0.6 + (seed(title) % 200) / 1000,
    event: { title, url: `https://apply.workable.com/sample/${i}`, source: "workable", published_at: new Date(Date.now() - (i * 47 + 12) * 60e3).toISOString(),
      company: { id: co.toLowerCase().replace(/\W+/g, "-"), name: co }, requirements: [] } as JobEvent,
  }));
  const covered = (skill: string) => {
    const p = profile;
    if (!p) return { covered: false, bullet_id: null, score: null };
    const re = SKILLS.find(([n]) => n === skill)?.[1];
    const b = re ? p.bullets.find((x) => re.test(x.text)) : undefined;
    return b ? { covered: true, bullet_id: b.id, score: 0.72 } : { covered: p.skills.includes(skill), bullet_id: null, score: null };
  };
  // JR-49 mock: own spokes the owner added, and dots so the browser can re-rank. The sample's score is linear
  // (cv + target + Σ w·affinity), so the sub dots are b.b = 1 and zeros: Z = 1 and the local maths matches it.
  let own: OwnSpoke[] = [];
  const ids = () => [...DIALS, ...own.map((s) => s.id)];
  // A zero matrix: the sample's score is linear, so Z = 1 and the browser's maths gives the same numbers.
  // Own spokes are additive and count w(1+stretch) (services/api core OwnScale), as on the api.
  const isOwn = (d: string) => own.some((s) => s.id === d);
  const scale = (d: string) => (isOwn(d) ? 1 + Math.max(profile?.stretch ?? 0, 0) : 1);
  const subDots = () => ({ bb: 1, bd: ids().map(() => 0), dd: ids().map(() => ids().map(() => 0)), add: ids().map(isOwn) });
  const aff = new Map(jobs.map((j) => [j.event_id, affinities(j, SAMPLE_PROFILE.weights)]));
  const rescore = (w: Record<string, number>) => {
    jobs = jobs.map((j) => {
      const a = aff.get(j.event_id) ?? affinities(j, w);
      const parts: Record<string, number> = { cv: j.contributions.cv ?? 0, target: j.contributions.target ?? 0 };
      for (const d of ids()) if (Math.abs(w[d] ?? 0) > 1e-9) parts[d] = +((w[d] ?? 0) * (a[d] ?? 0) * scale(d)).toFixed(6);
      const score = +Object.values(parts).reduce((x, y) => x + y, 0).toFixed(6);
      return { ...j, contributions: parts, score };
    });
  };
  const dotsOf = (j: InboxItem) => ({ eb: (j.contributions.cv ?? 0) + (j.contributions.target ?? 0), ed: ids().map((d) => ((aff.get(j.event_id) ?? affinities(j, SAMPLE_PROFILE.weights, ids()))[d] ?? 0) * scale(d)) });
  let calendarOn = false;
  // Connections B in sample mode: a fake client id makes lib/gis answer without Google.
  let google: GoogleConnection[] = [];
  const labels: { eventId: string; verdict: string }[] = [];
  // A phrase "matches" the sample jobs whose title or requirements carry every word of it (loosely stemmed).
  const samplePreview = (label: string) => {
    const words = label.toLowerCase().split(/\s+/).filter((w) => w.length > 2).map((w) => w.replace(/(ing|ers|er|s)$/, ""));
    const hit = words.length ? jobs.filter((j) => { const hay = `${j.event.title} ${(j.event.requirements ?? []).join(" ")}`.toLowerCase(); return words.every((w) => hay.includes(w)); }) : [];
    return { count: hit.length, titles: hit.slice(0, 3).map((j) => j.event.title) };
  };
  const live = (p: Profile): Profile => ({ ...p, own_spokes: clone(own), avoid: clone(avoid), learn: [...learn], calendar_active: calendarOn, ...(calendarOn ? { last_fetched_at: new Date(Date.now() - 2 * 3600e3).toISOString() } : {}) });
  const tailorings: Record<string, Tailoring> = clone(SAMPLE_TAILORINGS);
  const need = () => { if (!profile) throw notFound("Profile"); return profile; };
  const find = (id: string) => { const j = jobs.find((x) => x.event_id === id); if (!j) throw notFound("Job"); return j; };
  const delay = <T,>(v: T, ms = 120) => new Promise<T>((r) => setTimeout(() => r(v), ms));

  // Spaceship batch 2: the sample's cover calls today, against the tailor default of 16, so the dwell prefetch
  // rule (only while over half is left) can be seen.
  // Cover v3: the sample meters letters like the tailor (a draft from nothing is one; rewrites and endings are not).
  // ?letters=N starts the day with N used (the limit card in shots).
  let coverLetters = Math.min(15, Number(new URLSearchParams(globalThis.location?.search ?? "").get("letters")) || 0), rewrites = 0;
  const coverCap = () => ({ left: Math.max(0, 15 - coverLetters), limit: 15 });
  const sentencesOf = (t: string) => t.match(/[^.!?]+(?:[.!?]+["')\]]*)?\s*/g)?.filter((x) => x.trim()) ?? [];
  /** Cover v2: the sample letter's frame, as tailor makes it (a fictional applicant; the body's lengths as checked). */
  const sampleFrame = (j: InboxItem | undefined, body: string, length: number) => {
    const d = new Date();
    const f = 0.75 + 0.5 * length, r = (x: number) => Math.round((x * f) / 5) * 5;
    const ranges: [string, number, number][] = [["Opening", 60, 90], ["Why this company", 140, 180], ["Why this role", 60, 80], ["Why I fit", 110, 150], ["Closing", 40, 60]];
    const paras = body.trim().split(/\n{2,}/).filter(Boolean);
    return {
      header: ["Sam Sample", "07700 900123 | sam@example.org | github.com/sam-sample", "", `${d.getDate()} ${d.toLocaleString("en-GB", { month: "long" })} ${d.getFullYear()}`, "", "Hiring Manager",
        // The tailor's shape (letter.py frame): company, then place, then the subject.
        ...(j ? draftFrame(j.event).header.slice(6) : ["", "Subject: Application for the role"])],
      salutation: "Dear Hiring Manager,", sign_off: ["Kind regards,", "Sam Sample"],
      words: body.split(/\s+/).filter(Boolean).length, lint: [],
      lengths: paras.map((p, i) => { const [name, lo, hi] = ranges[i] ?? ["Extra", 0, 0]; const n = p.split(/\s+/).filter(Boolean).length; return { para: i, name, words: n, min: r(lo), max: r(hi), ok: n >= r(lo) && n <= r(hi) }; }),
    };
  };
  // Cover v3 C2+C3: the sample's axes, as tailor axes.py makes them but with a word-overlap stand-in for the embedder:
  // themes are the job's requirements, evidence is a CV bullet sharing a word of five or more letters, a theme without
  // one is a gap, and a letter's place on an axis is how often it uses the theme's words.
  const themeWords = (t: string) => [...new Set(t.toLowerCase().match(/[a-z]{5,}/g) ?? [])];
  // The label is the requirement's own words: the window of one to three words with the most content words (five
  // letters or more, or a capitalised name) that no other requirement of the job uses (so "experience", shared by
  // several, never names one), shortest first, never starting or ending on a short lowercase joint.
  const sampleLabel = shortLabel;
  const sampleThemes = (id: string) => {
    const j = jobs.find((x) => x.event_id === id);
    const reqs = (j?.event.requirements ?? j?.requirement_fit?.map((f) => f.requirement) ?? []).slice(0, 8);
    const bullets = profile?.bullets ?? [];
    return reqs.map((r, i) => {
      const tw = themeWords(r);
      const ev = bullets.filter((b) => tw.some((w) => b.text.toLowerCase().includes(w))).slice(0, 2).map((b) => ({ bullet_id: b.id, text: b.text }));
      return { id: i, label: sampleLabel(r, reqs.filter((_, k) => k !== i)), text: r, words: tw, evidence: ev };
    });
  };
  const paragraphsOf = (text: string) => text.split(/\n\s*\n/).map((x) => x.trim()).filter(Boolean);
  const onTheme = (para: string, tw: string[]) => {
    const n = para.split(/\s+/).filter(Boolean).length || 1;
    const hits = tw.reduce((a, w) => a + (para.toLowerCase().split(w).length - 1), 0);
    return Math.min(1.5, (hits / n) * 12);
  };
  const sampleMeasure = (id: string, text: string): CoverAxes => {
    const paras = paragraphsOf(text);
    const themes = sampleThemes(id);
    const rows = themes.map((t) => {
      const per = paras.map((p) => onTheme(p, t.words));
      const body = paras.length > 1 ? per.map((_, i) => i).slice(1) : [0];
      const para = body.reduce((a, b) => (per[b] > per[a] ? b : a), body[0]);
      const value = Math.round(onTheme(paras.join(" "), t.words) * 1000) / 1000;
      // Cover v7 map: the sentences naming one of the theme's words, at most three.
      const covers = (text.match(/[^.!?\n]+[.!?]/g) ?? []).map((s) => s.trim()).filter((s) => t.words.some((w) => s.toLowerCase().includes(w))).slice(0, 3);
      return { id: t.id, label: t.label, source: "requirement", evidence: t.evidence, value, headroom: Math.round((1 - value) * 1000) / 1000,
        para, para_value: Math.round((per[para] ?? 0) * 1000) / 1000, text: t.text, covers };
    });
    sampleChosen[id] ??= rows.filter((r) => r.evidence.length).sort((a, b) => b.headroom - a.headroom).slice(0, 4).map((r) => r.id);
    const chosen = sampleChosen[id];
    return {
      axes: rows.filter((r) => chosen.includes(r.id)).sort((a, b) => b.headroom - a.headroom),
      gaps: rows.filter((r) => !r.evidence.length).slice(0, 2).map((r) => ({ id: r.id, label: r.label, source: r.source, text: r.text })),
      dead_band: 0.05,
      why_here: { text: sampleFactsFor(jobs.find((x) => x.event_id === id))[1].text },
    };
  };
  const sampleChosen: Record<string, number[]> = {};

  // Cover budget: the sample's pre-written stops and warm-ups (the tailor keeps these server-side).
  const prewritten = new Set<string>();
  let gapAnswers: GapAnswer[] = [];
  let warmed = 0;
  const stopKey = (id: string, d: Dials, kept: string) => `${id}|${JSON.stringify(snapDials(d))}|${kept}`;
  let lastKept = "";
  async function* writeNote(id: string, dials: Dials, from: number, persist: boolean, prefetch = false, fast = false): AsyncGenerator<CoverEvent> {
    // As the tailor: a letter from nothing past the day's 15 is refused before any word (a fast draft is not a letter).
    if (from === 0 && !prefetch && !fast && coverLetters >= 15) throw new ApiRequestError(429, "letters", "all 15 of today's letters are used");
    // Sample stand-in for the bge score: a sentence addresses a requirement when they share a word of 5+ letters.
    const words = (t: string) => new Set(t.toLowerCase().match(/[a-z]{5,}/g) ?? []);
    const sharesWord = (a: string, b: string) => { const w = words(a); return [...words(b)].some((x) => w.has(x)); };
    const p = need();
    // A prefetch is replayed after the writer drops the rest itself, so it leads with no cancel.
    if (from > 0 && !prefetch) yield { type: "cancel" as const, from };
    const j = jobs.find((x) => x.event_id === id);
    const all = sampleNote(j, p, dials.warmth);
    // Cover v2 part 3: the sample's company facts (made up; their links point at example.com).
    const facts = sampleFactsFor(j);
    if (from === 0 && !prefetch) yield { type: "facts" as const, facts, unverified: ["The office has a great culture."] };
    const source = fast ? "cerebras" as const : !lastKept.trim() ? "gemini" as const : prewritten.delete(stopKey(id, dials, lastKept)) ? "cache" as const : "cerebras" as const;
    yield { type: "source" as const, provider: source };
    const n = all.length > 6 ? all.length : dials.length < 0.34 ? 3 : dials.length < 0.67 ? 4 : 5; // the heavy letter is whole
    // Like the api, the finished note is saved on the tailoring (e2e-live #10).
    const save = () => {
      if (!tailorings[id]) return;
      const kept = all.slice(0, Math.min(n, all.length));
      tailorings[id].cover = { text: kept.map((s) => s.text).join(""), dials: { ...dials }, letter: { ...sampleFrame(j, kept.map((s) => s.text).join(""), dials.length), facts },
        checks: kept.map((s) => ({ text: s.text, supported: !s.unsupported, unsupported: s.unsupported ? [s.unsupported] : [] })), created_at: new Date().toISOString() };
    };
    // The sample writes at roughly the real model's pace, so the word landing can be seen.
    for (let i = from; i < Math.min(n, all.length); i++) {
      for (const w of all[i].text.split(/(?<= )/)) { await new Promise((r) => setTimeout(r, 45)); yield { type: "token" as const, text: w }; }
      yield all[i].unsupported ? { type: "claim" as const, sentence: i, ok: false, reason: all[i].unsupported } : { type: "claim" as const, sentence: i, ok: true };
      // JR-68b: which CV bullet the sentence draws on (the two it was written from); the others draw on none.
      const src = i === 1 ? p.bullets[0] : i === 2 ? p.bullets[1] : undefined;
      // S2 pins: the sentence written from a bullet addresses the requirement at the same place in the job's list.
      const reqs = (j?.event.requirements ?? j?.requirement_fit?.map((f) => f.requirement) ?? []).slice(0, 6);
      if (i === from && reqs.length) yield { type: "requirements" as const, list: reqs };
      yield { type: "draws" as const, sentence: i, bullet: src?.text ?? null, score: src ? 0.72 : 0,
        reqs: reqs.map((r) => (sharesWord(all[i].text, r) ? 0.74 : 0.3)),
        // S1 rail: the five bullets sharing the most words with the sentence, the drawn one first.
        near: p.bullets.map((b) => ({ bullet_id: b.id, text: b.text, score: b.id === src?.id ? 0.72 : Math.min(0.66, 0.3 + 0.06 * [...words(b.text)].filter((w) => words(all[i].text).has(w)).length) }))
          .sort((a, b) => b.score - a.score).slice(0, 5) };
    }
    if (persist) save();
    if (from === 0 && !fast) coverLetters += 1;
    yield { type: "done" as const, cap: coverCap(), provider: source, letter: { ...sampleFrame(j, all.slice(0, Math.min(n, all.length)).map((s) => s.text).join(""), dials.length), facts, ...(fast ? { fast_draft: true } : {}) } };
  }

  return {
    async uploadCv(t) {
      const bullets = parseBullets(t);
      if (bullets.length === 0) throw new ApiRequestError(400, "invalid", "No bullets found. Expected \\resumeItem{...} or \\item lines.");
      tex = t;
      // The first upload replays the last 7 days into the inbox, so it isn't empty on day one.
      if (!profile) {
        const cut = Date.now() - 7 * 86400e3;
        jobs = jobs.map((j) => ({ ...j, replayed: Date.parse(j.event.published_at) >= cut }));
      }
      const next: Profile = { ...(profile ?? { ...clone(SAMPLE_PROFILE), threshold: BAR }), bullets };
      profile = next;
      return delay(clone(next), 400);
    },
    async getProfile() { return delay(clone(live(need()))); },
    async patchProfile(b) {
      const next: Profile = { ...need(), ...b, rules: { ...need().rules, ...b.rules } };
      profile = next;
      if (b.weights || b.stretch !== undefined) rescore(next.weights);
      return delay({ profile: clone(live(next)), index_version: 2 });
    },
    async proposeAim(text) {
      const p = need();
      if (text.length > 500) throw new ApiRequestError(400, "invalid", "at most 500 characters");
      const parsed = parseAim(text);
      const have = new Set(own.map((s) => s.label.toLowerCase()));
      let room = 8 - own.length;
      const chips: AimChip[] = [];
      for (const c of parsed.chips) {
        const exists = have.has(c.label.toLowerCase());
        const chip: AimChip = { ...c, weight: TIERS.find((t) => t.id === c.tier)!.weight, preview: samplePreview(c.text), ...(exists ? { exists } : {}) };
        if (!exists && room-- <= 0) chip.blocked = "Remove one to add this";
        chips.push(chip);
      }
      const allowed = p.rules?.role_types ?? [];
      return delay({ chips, role_types: parsed.role_types.map((t) => ({ type: t, on: allowed.includes(t as never) })), notes: parsed.notes }, 200);
    },
    async addSpoke(label, text) {
      need();
      const l = label.trim();
      if (l.length < 2 || l.length > 40) throw new ApiRequestError(400, "bad_label", "A spoke's name is 2 to 40 characters.");
      if (own.length >= 8) throw new ApiRequestError(409, "too_many_spokes", "You can have up to 8 phrases.");
      // The api embeds the phrase against the profile's top results; here a spoke gets made-up affinities per job.
      const spoke: OwnSpoke = { id: `own:${l.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "")}`, label: l, created_at: new Date().toISOString(), ...(text && text !== l ? { text } : {}) };
      own = [...own, spoke];
      for (const j of jobs) { const a = aff.get(j.event_id) ?? {}; a[spoke.id] ??= (((seed(j.event_id + spoke.id) % 1000) / 1000) - 0.5) * 0.24; aff.set(j.event_id, a); }
      return delay({ spoke: clone(spoke), dots: subDots() });
    },
    async previewSpoke(label) {
      need();
      return delay(samplePreview(label), 150);
    },
    async addAvoid(label) {
      need();
      const l = label.trim();
      if (l.length < 2 || l.length > 40) throw new ApiRequestError(400, "bad_label", "A phrase is 2 to 40 characters.");
      if (avoid.length >= 8) throw new ApiRequestError(409, "too_many_spokes", "You can avoid up to 8 phrases.");
      const a: OwnSpoke = { id: `avoid:${l.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "")}`, label: l, created_at: new Date().toISOString() };
      avoid = [...avoid.filter((x) => x.id !== a.id), a];
      return delay(clone(a));
    },
    async removeAvoid(id) { need(); avoid = avoid.filter((a) => a.id !== id); return delay(undefined); },
    async putLearn(skills) { need(); learn = [...new Set(skills.map((x) => x.trim()).filter(Boolean))].slice(0, 20); return delay({ skills: [...learn] }); },
    async removeSpoke(id) {
      need();
      own = own.filter((s) => s.id !== id);
      if (profile) { const w = { ...profile.weights }; delete w[id]; profile = { ...profile, weights: w }; rescore(w); }
      return delay(undefined);
    },
    async getFacts() { need(); return delay(clone(facts)); },
    async putFacts(f) { need(); facts = clone({ ...NO_FACTS, ...f }); return delay(clone(facts)); },
    async deleteProfile() {
      profile = null;
      facts = { ...NO_FACTS };
      jobs = jobs.map((j) => ({ ...j, application: null }));
      for (const k of Object.keys(tailorings)) delete tailorings[k];
      return delay(undefined, 300);
    },
    async inbox() {
      const p = need();
      const allow = p.rules?.role_types ?? [];
      const inRoles = jobs.filter((j) => j.application?.state !== "skipped" && (!allow.length || (allow as string[]).includes(roleType(j.event.title, j.event.seniority))));
      // JR-59: jobs your avoid phrases match are not listed; the count says so.
      const live = inRoles.filter((j) => !avoidOf(j.event)).sort((a, b) => b.score - a.score);
      const hidden_by: Record<string, number> = inRoles.length - live.length ? { avoid: inRoles.length - live.length } : {};
      const above = live.filter((j) => j.score >= p.threshold);
      const top = above.slice(0, p.daily_cap);
      const rest = live.filter((j) => !top.includes(j));
      // Hiring-soon cards ride in today's list but are not jobs: no score, and outside the daily cap.
      const matchOf = (j: InboxItem) => {
        const hay = `${j.event.title} ${(j.event.requirements ?? []).join(" ")}`.toLowerCase();
        return own.find((s) => s.label.toLowerCase().split(/\s+/).filter((w) => w.length > 2).map((w) => w.replace(/(ing|ers|er|s)$/, "")).every((w) => hay.includes(w)))?.id;
      };
      const evidenceOf = (j: InboxItem) => {
        const hay = new Set(`${j.event.title} ${(j.event.requirements ?? []).join(" ")}`.toLowerCase().split(/\W+/).filter((w) => w.length > 3));
        const sc = need().bullets.map((b) => ({ bullet_id: b.id, score: +(b.text.toLowerCase().split(/\W+/).filter((w) => hay.has(w)).length / 10).toFixed(3) })).sort((a, c) => c.score - a.score).slice(0, 3);
        // The sample ranks by score alone, so it sends the bullets but no evidence_score to order by.
        return { evidence: sc };
      };
      const dots = (j: InboxItem): InboxItem => ({ ...j, eligibility: elig(j.event.title), verdict: verdictOf(j, elig(j.event.title)), dots: dotsOf(j), ...evidenceOf(j), ...(matchOf(j) ? { matched_spoke: matchOf(j) } : {}) });
      return delay(clone({ hidden_by, top: [...top.map(dots), ...hiring], below: { count: rest.length, items: rest.map(dots) }, spoke_ids: ids(), dots: subDots(), mix: { stretch: Math.max(need().stretch ?? 0, 0) } }));
    },
    async paste(b) {
      // The api keys pasted jobs "paste:<hash>" (core/jobs.go); the views tell them apart by it.
      const event_id = `paste:${hex(16)}`;
      const reqs = b.text.split("\n").map((l) => l.replace(/^[-*•]\s*/, "").trim()).filter((l) => l.length > 8).slice(0, 5);
      const p = need();
      const item: InboxItem = {
        ...withTrip({ ...clone(jobs[0]), event: { ...jobs[0].event, published_at: new Date(Date.now() - 4000).toISOString() } }), id: `${p.sub_id}__${event_id}`, event_id, score: 0.664, threshold: p.threshold,
        contributions: { cv: 0.47, target: 0.15, ml_ai: 0.024, platform: 0.02, frontend: 0 },
        event: {
          title: b.title, url: b.url ?? "", apply_url: b.url ?? "", source: "paste", published_at: hoursAgo(0), kind: "job",
          company: { id: b.company.toLowerCase().replace(/\W+/g, "-"), name: b.company }, location: { raw: "Not stated" },
          remote: "unknown", seniority: "unknown", salary: null, closes_at: null, sponsor: null, lifecycle: "opened",
          requirements: reqs, responsibilities: [],
        },
        requirement_fit: reqs.map((r, i) => ({ requirement: r, bullet_id: p.bullets[i % p.bullets.length]?.id ?? "", score: 0.5 + ((i * 7) % 3) / 10 })),
        application: null,
      };
      jobs = [item, ...jobs];
      return delay({ event_id }, 300);
    },
    async captureJob(b) {
      need();
      const url = b.url?.trim() ?? "";
      if (url && !/^https?:\/\//i.test(url)) throw new ApiRequestError(400, "invalid", "url must be http(s)");
      const lines = (b.text ?? "").split("\n").map((l) => l.trim()).filter(Boolean);
      const host = url ? new URL(url).hostname.replace(/^www\./, "") : "";
      // The sample has no network: a link alone stands in for a fetched posting.
      const title = b.title?.trim() || lines[0] || (host ? `Job from ${host}` : "");
      const company = b.company?.trim() || lines[1] || host;
      if (!title) throw new ApiRequestError(400, "invalid", "paste the ad text, or a Greenhouse, Lever, Ashby or Workable link");
      const state = b.state ?? "new";
      const event_id = hex(16);
      const at = b.applied_at ? new Date(b.applied_at).toISOString() : new Date().toISOString();
      const item: InboxItem = {
        ...clone(jobs[0]), id: `${need().sub_id}__${event_id}`, event_id, score: 0, replayed: false,
        event: {
          ...clone(jobs[0].event), title, url, apply_url: url, source: "capture", published_at: hoursAgo(0),
          company: { id: company.toLowerCase(), name: company }, requirements: [], responsibilities: [],
        },
        requirement_fit: [],
        application: { state, skip_reason: null, updated_at: new Date().toISOString(), closes_at: null, ...(state === "applied" ? { applied_at: at } : {}) },
      };
      jobs = [item, ...jobs];
      return delay({ event_id, application_id: `${need().sub_id}__${event_id}`, state, title, company, fetched: false }, 300);
    },
    async setApplication(id, b) {
      const j = find(id);
      const now = new Date().toISOString();
      const a: Application = {
        ...(j.application ?? {}), state: b.state, skip_reason: b.state === "skipped" ? b.skip_reason ?? "other" : null, updated_at: now,
        closes_at: j.event.closes_at ?? null,
        ...(b.state === "shortlist" && !j.application?.shortlisted_at ? { shortlisted_at: now } : {}),
        ...(b.state === "applied" ? { applied_at: now } : {}),
      };
      j.application = a;
      if (b.state === "shortlist" && j.event.company?.id) watched.add(j.event.company.id);
      // Shortlisting asks the tailor for a ladder; the sample answers after a few seconds, like the consumer would.
      if (b.state === "shortlist" && !tailorings[id]) {
        tailorings[id] = { model: "gemini-2.5-flash", status: "pending", bullets: [], created_at: now };
        const template = Object.values(SAMPLE_TAILORINGS).find((t) => t.status === "ready");
        setTimeout(() => { if (template) tailorings[id] = { ...clone(template), created_at: new Date().toISOString() }; }, 4000);
      }
      return delay(clone(a));
    },
    async applications() {
      const rows: ApplicationRow[] = jobs.filter((j) => j.application).map((j) => ({ ...clone(j.application!), event_id: j.event_id, event: clone(j.event) }));
      return delay(rows);
    },
    async tailoring(id) {
      const t = tailorings[id];
      if (!t) throw notFound("Tailoring");
      // The tailor marks which requirements each version addresses; the sample infers it from shared words.
      const reqs = jobs.find((j) => j.event_id === id)?.event.requirements ?? [];
      const words = (x: string) => new Set(x.toLowerCase().match(/[a-z][a-z0-9+#]{3,}/g) ?? []);
      const out = clone(t);
      // Tailor v2: a cosine stand-in per requirement from the share of its words a line uses (0.55 for none, about
      // 0.9 for all), for the match ring and the requirement meters.
      const near = (text: string) => { const w = words(text); return reqs.map((r) => { const rw = [...words(r)]; const hit = rw.filter((x) => w.has(x)).length;
        return Math.round((0.55 + 0.35 * (rw.length ? hit / rw.length : 0)) * 1000) / 1000; }); };
      for (const b of out.bullets) for (const step of b.ladder) {
        step.cover ??= near(step.text);
        for (const a of step.alternatives ?? []) a.cover ??= near(a.text);
        if (step.addresses) continue;
        const w = words(step.text);
        step.addresses = reqs.flatMap((r, i) => ([...words(r)].some((x) => w.has(x)) ? [i] : []));
      }
      out.requirements ??= reqs;
      const all = (profile?.bullets ?? []).map((b) => near(b.text));
      out.coverage_base ??= reqs.map((_, r) => Math.max(0.55, ...all.map((c) => c[r] ?? 0), ...out.bullets.map((b) => b.ladder[0]?.cover?.[r] ?? 0)));
      return delay(out);
    },
    // Cover v5 gap answers, kept for the session like the rest of the sample.
    async gapAnswers() { return delay(clone(gapAnswers)); },
    async putGapAnswer(b) {
      need();
      const text = b.text.trim();
      if (!text || text.length > 280 || !b.requirement.trim()) throw new ApiRequestError(400, "invalid", "an answer is 1 to 280 characters");
      const old = b.id ? gapAnswers.find((a) => a.id === b.id) : undefined;
      if (b.id && !old) throw notFound("Answer");
      const a = { id: b.id ?? Math.random().toString(16).slice(2, 10).padEnd(16, "0"), text, requirement: b.requirement.trim(),
        ...(b.section ? { section: b.section } : {}), created_at: old?.created_at ?? new Date().toISOString() };
      gapAnswers = [...gapAnswers.filter((x) => x.id !== a.id), a];
      return delay(clone(a));
    },
    async deleteGapAnswer(id) { gapAnswers = id ? gapAnswers.filter((a) => a.id !== id) : []; return delay(undefined); },
    // The sample makes no model calls: live rewrites say they are off, as a tailor without TAILOR_FAST does.
    async steer() { throw new ApiRequestError(404, "steer_off", "Live rewrites are off in the sample."); },
    async render(id, choices) {
      const t = tailorings[id];
      if (!t) throw notFound("Tailoring");
      // Roughly 95 characters to a line in Jake's template at 11pt.
      const lines = (s: string) => Math.ceil(s.length / 95);
      const over = t.bullets.reduce((n, b) => {
        const c = choices[b.bullet_id];
        const text = c === undefined ? b.original : b.ladder[c]?.text ?? b.original;
        return n + Math.max(0, lines(text) - b.lines_budget);
      }, 0);
      return delay({ pdf_url: null, pages: 1, overflow_lines: over }, 600);
    },
    async cvSource() { need(); return delay(tex); },
    async bulletDials() { const p = need(); const ids = new Set(p.bullets.map((b) => b.id)); return delay(SAMPLE_BULLET_DIALS.filter((d) => ids.has(d.bullet_id))); },
    async activity() {
      const p = need();
      const co = (j: { company?: { id: string; name: string } }) => j.company ?? { id: "", name: "" };
      const events: ActivityEvent[] = jobs.map((j): ActivityEvent => {
        const above = j.score >= p.threshold;
        return {
          event_id: j.event_id, title: j.event.title, company: co(j.event), url: j.event.url, lifecycle: j.event.lifecycle ?? "opened",
          arrived_at: j.hops?.published ?? j.event.published_at, outcome: above ? "delivered" : "below_bar",
          score: j.score, bar: p.threshold, gap: +(j.score - p.threshold).toFixed(4), ...(above ? { index_version: j.index_version } : {}),
          ...embedOf(j.hops, j.event_id),
        };
      });
      for (const r of removed) events.push({
        event_id: r.event_id, title: r.event.title, company: co(r.event), url: r.event.url, lifecycle: "opened", arrived_at: r.event.published_at,
        outcome: "removed", rule: r.rule, score: r.score, bar: p.threshold, gap: +(r.score - p.threshold).toFixed(4), ...embedOf(undefined, r.event_id),
      });
      // Sources sweep every 15 minutes, staggered; the countdown in the UI runs against next_due.
      const sources: SourceSweep[] = SOURCES.map(([id, , n], i) => {
        const period = SWEEP_MIN * 60e3, phase = (i * 97e3) % period;
        const last = sweepStart - phase;
        // One source shows ingest's close breaker holding a mass close (the Engineering view lists it first).
        const outcome: SourceSweep["outcome"] = id === "ashby:meridian" ? "held" : n ? "published" : "unchanged";
        // The last poll by lifecycle (as ingest writes it): opens and a few edits, now and then closes and refreshes.
        const counts = outcome === "held" ? { opened: 0, closed: 0, edited: 0, refreshed: 0, held: 14 }
          : { opened: Math.max(0, n - (i % 3)), closed: i % 4 === 1 ? 2 : 0, edited: i % 3 === 2 ? 1 : 0, refreshed: i % 5 === 0 && n ? 1 : 0, held: 0 };
        return { id, last_check: new Date(last).toISOString(), outcome, published: n, next_due: new Date(last + period).toISOString(), ...counts };
      });
      return delay<Activity>({ events: events.sort((a, b) => b.arrived_at.localeCompare(a.arrived_at)).slice(0, 50), sources, deliveries: [] });
    },
    // Sample mode reads nothing into the query and offers no completions.
    async searchRead(q) {
      return { read: { text: q.trim() }, suggestions: [] };
    },
    async search({ text, weights, days = 30, all = false, role_types, sort, include_estimates }) {
      const p = need();
      const w = weights ?? p.weights;
      const words = text.toLowerCase().split(/\W+/).filter((x) => x.length > 1);
      const cut = Date.now() - days * 86400e3;
      // A stand-in for the query vector: how many of the query's words the posting uses.
      const qpart = (e: JobEvent) => {
        if (!words.length) return 0;
        const body = [e.title, e.company?.name, ...(e.requirements ?? []), ...(e.skills ?? [])].join(" ").toLowerCase();
        return (words.filter((x) => body.includes(x)).length / words.length) * 0.16 - 0.05;
      };
      const r4 = (x: number) => Math.round(x * 1e4) / 1e4;
      const judge = (event_id: string, e: JobEvent, score: number, rule?: string): SearchHit => ({
        event_id, title: e.title, company: e.company ?? { id: "", name: "" }, url: e.url, published_at: e.published_at, source: e.source, skills: e.skills,
        score: r4(score), bar: p.threshold, gap: r4(score - p.threshold),
        // Rules first, as in the matcher: a removed job shows its score but is never above the bar.
        eligibility: elig(e.title), verdict: verdictOf({ event_id, event: e }, elig(e.title)), ...(payOf(event_id) ? { pay: payOf(event_id) } : {}),
        outcome: e.lifecycle === "closed" ? "closed" : rule ? "removed" : score >= p.threshold ? "above_bar" : "below_bar", ...(rule ? { rule } : {}),
      });
      const scored: SearchHit[] = [];
      for (const j of jobs) {
        const a = aff.get(j.event_id) ?? affinities(j, w);
        let score = (j.contributions.cv ?? 0) + qpart(j.event);
        for (const d of ids()) score += (w[d] ?? 0) * (a[d] ?? 0);
        scored.push({ ...judge(j.event_id, j.event, score), dots: { eb: (j.contributions.cv ?? 0) + qpart(j.event), ed: ids().map((d) => a[d] ?? 0) } });
      }
      for (const r of removed) scored.push(judge(r.event_id, r.event, r.score + qpart(r.event), r.rule));
      // As the api: rules apply unless `all`, and the window is the posting's own date.
      const results: SearchHit[] = [], older: SearchHit[] = [];
      let hidden = 0, avoided = 0;
      const byPay = (h: SearchHit) => payKey(h, !!include_estimates);
      for (const h of scored.filter((x) => x.outcome !== "closed").sort((a, b) => (sort === "pay" ? byPay(b) - byPay(a) || b.score - a.score : b.score - a.score))) {
        if (!all && h.verdict?.reason === "avoid") { avoided++; continue; }
        const allow: string[] = role_types ?? p.rules?.role_types ?? [];
        if (!all && (h.outcome === "removed" || (allow.length && !allow.includes(roleType(h.title))))) { hidden++; continue; }
        const posted = !postedKnown(h.published_at) ? "unknown" : Date.parse(h.published_at) < cut ? "old" : "recent";
        (posted === "old" ? older : results).push({ ...h, posted });
      }
      return delay<SearchResult>({ read: { text: words.join(" ") }, bar: p.threshold, days, all, results, older, hidden, ...(avoided ? { hidden_by: { avoid: avoided } } : {}), spoke_ids: ids(), dots: subDots() }, 200);
    },
    // Coverage in the sample: one fictional company no sample source covers. Found, its board's roles join the
    // archive at once, all of them removed by a rule, so the line reads "N roles · 0 match your rules".
    async discover({ q, company }) {
      need();
      const asks = company ? [company.trim()] : (q ?? "").toLowerCase().split(/\W+/).filter((w) => w.length > 2 && /^brindle?wood|^quillmere/.test(w));
      const results: DiscoverSeek[] = asks.map((n) => {
        if (!/brindlewood/i.test(n)) return { name: n, status: "not_found", roles: 0, published: 0 };
        if (removed.some((r) => r.event.company?.id === "brindlewood")) return { name: n, status: "known", company_id: "brindlewood", company: "Brindlewood", roles: 3, published: 0 };
        const roles: [string, string][] = [["Senior AI Engineer", "too senior"], ["Staff Backend Engineer", "too senior"], ["Product Designer", "field"]];
        removed = [...removed, ...roles.map(([title, rule], i) => ({
          event_id: `brindlewood-${i}`, rule, score: 0.62 + i * 0.03,
          event: { title, url: `https://jobs.ashbyhq.com/brindlewood/${i}`, source: "ashby", published_at: new Date(Date.now() - (i + 1) * 3600e3).toISOString(),
            company: { id: "brindlewood", name: "Brindlewood" }, requirements: [] } as JobEvent,
        }))];
        return { name: n, status: "added", company_id: "brindlewood", company: "Brindlewood", board: { type: "ashby", slug: "brindlewood" }, roles: roles.length, published: roles.length };
      });
      return delay<DiscoverResult>({ names: asks, results }, 600);
    },
    async checkNow() {
      need();
      const now = Date.now();
      if (now - lastCheckNow < 5 * 60e3) throw new ApiRequestError(429, "rate_limited", "One check every 5 minutes.");
      lastCheckNow = now;
      sweepStart = now;
      return delay({ started: true }, 500);
    },
    async addPushDevice(t) { need(); if (!t) throw new ApiRequestError(400, "invalid", "No token."); return delay(undefined); },
    async removePushDevice() { need(); return delay(undefined); },
    async calendarToken() { need(); calendarOn = true; const token = hex(24); return delay({ token, path: `/calendar/${token}.ics` }); },
    async deleteCalendarToken() { need(); calendarOn = false; return delay(undefined); },
    async googleConnections() { need(); return delay({ client_id: SAMPLE_GOOGLE_CLIENT, picker_app_id: "0", connections: clone(google) }); },
    async connectGoogle(code) {
      need();
      if (!code) throw new ApiRequestError(400, "invalid", "missing authorization code");
      const n = google.length + 1;
      const c: GoogleConnection = { id: `sample-google-${n}`, email: n === 1 ? "you@example.com" : `you+${n}@example.com`, calendar: true, docs: true, calendar_writer: false, template: null, connected_at: new Date().toISOString() };
      google = [...google, c];
      return delay(clone(c));
    },
    async useGoogleCalendar(id) {
      need();
      if (!google.some((g) => g.id === id)) throw new ApiRequestError(404, "not_found", "no such connected account");
      google = google.map((g) => ({ ...g, calendar_writer: g.id === id, calendar_id: g.id === id ? `${id}-wavelength@group.calendar.google.com` : g.calendar_id }));
      return delay(clone(google.find((g) => g.id === id)!));
    },
    async setGoogleTemplate(id, fileId) {
      need();
      google = google.map((g) => (g.id === id ? { ...g, template: { id: fileId, name: "CV and cover letter template" } } : g));
      const c = google.find((g) => g.id === id);
      if (!c) throw new ApiRequestError(404, "not_found", "no such connected account");
      return delay(clone(c));
    },
    async disconnectGoogle(id) { need(); google = google.filter((g) => g.id !== id); return delay(undefined); },
    async activitySummary() {
      const a = await this.activity();
      const live = a.events.filter((e) => e.outcome !== "closed");
      const gone = live.filter((e) => e.outcome === "removed");
      const by: Record<string, number> = {};
      for (const e of gone) by[e.rule ?? "a rule"] = (by[e.rule ?? "a rule"] ?? 0) + 1;
      const today = { scanned: a.events.length, passed: live.length - gone.length, above: live.filter((e) => e.outcome === "delivered" || e.outcome === "above_bar").length, picked: live.filter((e) => e.outcome === "delivered").length };
      // A fixed, believable yesterday (a quieter day) so the dock's day-on-day change has something to say.
      const yesterday = { scanned: Math.round(today.scanned * 0.8), passed: Math.round(today.passed * 0.85), above: Math.max(0, today.above - 2), picked: Math.max(0, today.picked - 1) };
      return { ...today, removed_by_reason: by, yesterday };
    },
    async label(eventId, verdict) { need(); labels.push({ eventId, verdict }); return delay(undefined); },
    async mailProposals() { need(); return delay({ proposals: clone(proposalList()), unsettled: [{ id: "un-1", label: "" as const, company: "", role: "", sentence: "", deadline: null, link: null, sender_domain: "mail.example", received_at: new Date().toISOString(), application_id: null, by: "model" as const, confidence: "", reason: "daily_budget" as const }] }); },
    async confirmProposal(id, application_id) {
      need();
      const p = proposalList().find((x) => x.id === id);
      if (!p) throw new ApiRequestError(404, "not_found", "That suggestion is gone.");
      if (p.reason === "ambiguous" && !p.candidates?.some((c) => c.id === application_id)) throw new ApiRequestError(400, "invalid", "Pick which application this is about.");
      const j = p.application_id ? jobs.find((x) => x.event_id === p.application_id) : undefined;
      if (j?.application && (p.label === "rejected" || p.label === "offer")) j.application = { ...j.application, outcome: p.label, updated_at: new Date().toISOString() };
      proposals = proposalList().filter((x) => x.id !== id);
      return delay(undefined);
    },
    async dismissProposal(id) { need(); proposals = proposalList().filter((x) => x.id !== id); return delay(undefined); },
    async emailAccounts() { need(); return delay({ max: 3, accounts: clone(accounts) }); },
    async addEmailAccount(label, address) {
      need();
      const addr = address?.trim().toLowerCase();
      if (address !== undefined && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(addr ?? "")) throw new ApiRequestError(400, "invalid", "That isn't an email address.");
      if (addr && accounts.some((x) => x.address === addr)) throw new ApiRequestError(409, "invalid", "That Gmail address is already connected.");
      const l = label.trim() || addr || "";
      if (!l) throw new ApiRequestError(400, "invalid", "Give the account a label.");
      if (accounts.length >= 3) throw new ApiRequestError(409, "too_many_spokes", "Up to 3 Gmail accounts.");
      const account: EmailAccount = { id: hex(8), label: l, ...(addr ? { address: addr } : {}), created_at: new Date().toISOString(), last_received_at: null, calendar: accounts.length === 0, dry_run: null };
      accounts = [...accounts, account];
      return delay(addr ? { account: clone(account) } : { account: clone(account), token: hex(24) + hex(24) });
    },
    async pairEmailAccount(id, code) {
      need();
      const a = accounts.find((x) => x.id === id);
      if (!a?.pairing) throw new ApiRequestError(404, "not_found", "Nothing is waiting to connect. Run setup in the script again.");
      if (code !== "123456") { tries += 1; if (tries >= 5) throw new ApiRequestError(409, "rate_limited", "Too many wrong codes. Run setup in the script again."); throw new ApiRequestError(400, "invalid", `That code is wrong. ${5 - tries} tries left.`); }
      a.pairing = null; a.paired_at = new Date().toISOString(); a.repair_until = null;
      return delay(clone(a));
    },
    async repairEmailAccount(id) {
      need();
      const a = accounts.find((x) => x.id === id);
      if (!a) throw new ApiRequestError(404, "not_found", "No such account.");
      if (!a.address) throw new ApiRequestError(400, "invalid", "Only an account added by address pairs.");
      a.repair_until = new Date(Date.now() + 15 * 60000).toISOString();
      return delay(clone(a));
    },
    async editEmailAccount(id, b) {
      need();
      if (!accounts.some((x) => x.id === id)) throw new ApiRequestError(404, "not_found", "No such account.");
      // One calendar writer: turning it on for one turns it off for the rest.
      accounts = accounts.map((x) => (x.id === id ? { ...x, ...(b.label !== undefined ? { label: b.label } : {}), ...(b.calendar !== undefined ? { calendar: b.calendar } : {}), ...(b.live !== undefined ? { live: b.live } : {}) } : b.calendar ? { ...x, calendar: false } : x));
      return delay(clone(accounts.find((x) => x.id === id)!));
    },
    async deleteEmailAccount(id) { need(); accounts = accounts.filter((x) => x.id !== id); return delay(undefined); },
    async rotateEmailAccountToken(id) { need(); if (!accounts.some((x) => x.id === id)) throw new ApiRequestError(404, "not_found", "No such account."); return delay({ token: hex(24) + hex(24) }); },
    async resetDryRun(id) { need(); accounts = accounts.map((x) => (x.id === id ? { ...x, dry_run: null } : x)); return delay(undefined); },
    async emailIngestToken() { need(); return delay({ token: hex(24) + hex(24) }); },
    async deleteEmailIngestToken() { need(); return delay(undefined); },
    async whatIf(skills) { need(); return delay(await mockWhatIf(skills), 300); },
    async taste() { need(); return delay(await mockTaste(), 200); },
    async coverKit() { need(); return delay({ ...kit }); },
    async setCoverKit(k) {
      need();
      const m = k.doc_template.match(/docs\.google\.com\/document\/d\/([\w-]{20,100})/);
      if (k.doc_template && !m && !/^[\w-]{20,100}$/.test(k.doc_template)) throw new ApiRequestError(400, "invalid", "doc_template is a Google Docs link (https://docs.google.com/document/d/...)");
      kit = { prompt: k.prompt.trim(), example: k.example.trim(), doc_template: m ? m[1] : k.doc_template, ...(kit.example_file && k.example.trim() === kit.example ? { example_file: kit.example_file } : {}) };
      return delay({ ...kit });
    },
    async setCoverExample(file) {
      need();
      const ext = file.name.split(".").pop()?.toLowerCase() ?? "";
      if (file.size > 1 << 20) throw new ApiRequestError(413, "invalid", "the example letter is at most 1 MB");
      if (!["txt", "md"].includes(ext)) throw new ApiRequestError(400, "invalid", ext === "docx" ? "the sample reads .txt and .md only" : "the example letter is a .txt, .md or .docx file");
      const text = (await file.text()).replace(/\r/g, "").trim();
      if (!text) throw new ApiRequestError(400, "invalid", "no text found in the example letter");
      kit = { ...kit, example: text, example_file: file.name };
      return delay({ ...kit });
    },
    async deleteCoverExample() { need(); kit = { ...kit, example: "", example_file: undefined }; return delay({ ...kit }); },
    async coverAxes(id, text) {
      need();
      if (!text.trim()) throw new ApiRequestError(400, "invalid", "the letter is 1 to 8000 characters");
      return delay(sampleMeasure(id, text));
    },
    async coverOutline(id) {
      need();
      const j = jobs.find((x) => x.event_id === id);
      const m = sampleMeasure(id, ".");
      const facts = j ? sampleFactsFor(j).map((f) => f.text) : [];
      const outline = m.axes.filter((a) => a.source !== "research" && a.evidence.length).slice(0, 3)
        .map((a, i) => ({ requirement: a.label, bullets: a.evidence.map((e) => ({ bullet_id: e.bullet_id, text: e.text })), fact: facts.length && i === 1 ? 0 : -1 }));
      return delay({ outline, facts });
    },
    async checkCover(_id, text) {
      need();
      if (!text.trim()) throw new ApiRequestError(400, "invalid", "the letter is 1 to 8000 characters");
      // The sample has no model: a sentence naming a company the sample CV never mentions is the one it flags.
      const checks = text.split(/(?<=[.!?])\s+/).filter(Boolean).map((t) => /Google|Meta|Amazon/.test(t)
        ? { text: t, supported: false, unsupported: [t.match(/Google|Meta|Amazon/)![0]] }
        : { text: t, supported: true, unsupported: [] });
      return delay({ checks }, 300);
    },
    cover(id, dials, shown, from, _signal, _fresh, fast) { lastKept = shown; return writeNote(id, dials, from, true, false, !!fast && from === 0); },
    async coverWarm() { warmed += 1; },
    async coverResearch(id) { return jobs.some((x) => x.event_id === id) ? "started" : "none"; },
    async *coverEdit(id, dials, edit) {
      const p = need();
      const j = jobs.find((x) => x.event_id === id);
      if (edit.mode === "prefetch") { yield* writeNote(id, dials, sentencesOf(edit.from).length, false, true); return; }
      if (edit.mode === "prewrite") {
        // A stop written ahead: no text back; the next note for this stop says it came from the cache.
        // Registered at once: like the tailor, a release that arrives mid-write is served when the write lands.
        prewritten.add(stopKey(id, dials, edit.from));
        // Cover v3 C2: the text comes back too (the margin's preview), as the tailor sends it.
        await new Promise((r) => setTimeout(r, 160));
        const rest = sampleNote(j, p, dials.warmth).slice(sentencesOf(edit.from).length).map((x) => x.text).join("").trim();
        // The sample's sentences barely change with the dials, so the stop reshapes the first paragraph the way the
        // dials read: shorter drops its last sentence, warmer and more technical add a clause.
        const [head, ...tail] = rest.split(/\n\s*\n/);
        let para = head ?? "";
        const said = para.split(/(?<=\.)\s+/);
        if (dials.length < 0.35 && said.length > 1) para = said.slice(0, -1).join(" ");
        if (dials.length > 0.75) para += " That work taught me to measure before I change anything.";
        if (dials.warmth > 0.66) para = "I enjoyed this part most. " + para;
        if (dials.technical > 0.66) para = para.replace(/\.$/, ", with p99 latency tracked on every release.");
        if (dials.warmth < 0.34) para = para.replace(/^Alongside that, I /, "In addition, I ");
        const text = [para, ...tail].join("\n\n");
        yield { type: "done" as const, prewritten: true, provider: "cerebras" as const, text: text.trim() };
        return;
      }
      const keep = (text: string) => { if (tailorings[id]?.cover) tailorings[id].cover = { ...tailorings[id].cover!, text: text.trim(), dials: { ...dials } }; };
      if (edit.mode === "variants") {
        // The scrubber in the sample: four made-up endings, one naming a company the sample CV never mentions.
        await new Promise((r) => setTimeout(r, 300));
        const endings = ["served features to models over gRPC at low latency.", "kept feature serving fast enough for live models.",
          "ran in production for two years with no data loss.", "powered recommendations at Google scale."];
        yield { type: "variants" as const, provider: "sample", variants: endings.map((t) => ({ text: t, supported: !/Google/.test(t), unsupported: /Google/.test(t) ? ["Google"] : [] })) };
        yield { type: "done" as const, cap: coverCap() };
        return;
      }
      if (edit.mode === "gist") {
        // F emphasis in the sample: the span's longest words stand in for the gist (no model).
        await new Promise((r) => setTimeout(r, 200));
        const words = (edit.para ?? "").toLowerCase().match(/[a-z]{5,}/g) ?? [];
        yield { type: "done" as const, gist: words.length ? `the value of ${[...new Set(words)].slice(0, 3).join(", ")}` : "this idea", low: 0.05, high: 0.6 };
        return;
      }
      if (edit.mode === "meter") {
        // Word overlap per paragraph, scaled like the tailor's meter.
        const bag = (t: string) => new Set(t.toLowerCase().match(/[a-z]{4,}/g) ?? []);
        const paras = edit.from.split(/\n\s*\n/).filter((p) => p.trim());
        const meters = (edit.themes ?? []).map((t) => { const b = bag(`${t.span} ${t.gist}`); return paras.map((p) => {
          const w = bag(p); const hit = [...b].filter((x) => w.has(x)).length; return Math.min(1, b.size ? (hit / b.size) * 1.6 : 0); }); });
        yield { type: "done" as const, meters };
        return;
      }
      if (edit.mode === "select") {
        // Cover v7 in the sample: an ad phrase sharing no word with any CV bullet asks the gap question; otherwise the
        // sentence(s) at the selection (or, for an ad phrase, the one sharing most words with it) are rewritten to
        // lead with the highlight, streamed word by word at the fast model's pace.
        const full = edit.from + (edit.para ?? "") + (edit.after ?? "");
        const words = (t: string) => new Set(t.toLowerCase().match(/[a-z]{3,}/g) ?? []);
        const ad = (edit.themes ?? []).find((t) => t.source === "ad");
        const mark = (edit.themes ?? [])[0]?.span.trim() ?? "";
        let ev: string | undefined;
        if (ad) {
          const want = words(ad.span);
          ev = p.bullets.map((b) => ({ b, n: [...words(b.text)].filter((x) => want.has(x)).length })).sort((x, y) => y.n - x.n).find((x) => x.n > 0)?.b.text;
          if (!ev) { yield { type: "done" as const, gap: { requirement: ad.span.slice(0, 200) } }; return; }
        }
        let a = edit.from.length, e = a + (edit.para ?? "").length;
        if (!(edit.para ?? "").trim()) {
          const want = words(ad!.span);
          const spans = [...full.matchAll(/[^\s][^\n]*?(?:[.!?](?=\s|$)|(?=\n)|$)/g)].filter((m) => m[0].trim() && !(edit.locked ?? []).includes(m[0].trim()));
          const best = spans.map((m) => ({ m, n: [...words(m[0])].filter((x) => want.has(x)).length })).sort((x, y) => y.n - x.n)[0];
          if (!best) { yield { type: "done" as const, refused: "nothing to rewrite" }; return; }
          a = best.m.index!; e = a + best.m[0].length;
        }
        yield { type: "scope" as const, start: a, end: e };
        const old = full.slice(a, e).trim();
        const lead = ev ? `${ev.replace(/\.$/, "")}, so` : `Above all, ${mark.replace(/[.!?]$/, "")}:`;
        const next = `${lead} ${old.charAt(0).toLowerCase()}${old.slice(1)}`;
        for (const w of next.split(/(?<=\s)/)) { await new Promise((r) => setTimeout(r, 25)); yield { type: "token" as const, text: w }; }
        yield { type: "done" as const, text: next, scope: { start: a, end: e }, provider: "cerebras" as const, micro_usd: 0 };
        return;
      }
      if (edit.mode === "spokes") {
        // Cover v6 in the sample: one continuation per CV bullet the letter does not use yet (at most four), at the
        // fast model's pace. Labels are the bullet's first words; the first is the one to try.
        await new Promise((r) => setTimeout(r, 250));
        const letterNow = (edit.from + (edit.para ?? "") + (edit.after ?? "")).toLowerCase();
        const unused = p.bullets.filter((b) => !letterNow.includes(b.text.toLowerCase().split(/\s+/).slice(0, 4).join(" "))).slice(0, 4);
        const spokes = unused.map((b, k) => ({ id: b.id, kind: "cv" as const, label: b.text.split(/\s+/).slice(0, 3).join(" "),
          text: `I also ${b.text.charAt(0).toLowerCase()}${b.text.slice(1).replace(/\.?$/, ".")}${(edit.para ?? "").trim() ? " " + (edit.para ?? "").trim() : ""}`, values: { 0: 0.1 * (k + 1) } }));
        yield { type: "done" as const, spokes, ...(spokes[0] ? { best: spokes[0].id } : { refused: "nothing new to bring in" }), provider: "cerebras" as const };
        return;
      }
      if (edit.mode === "alts") {
        // The bar #5 in the sample: the paragraph's sentences in other orders (no model).
        await new Promise((r) => setTimeout(r, 250));
        const ss = (edit.para ?? "").trim().split(/(?<=[.!?])\s+/).filter(Boolean);
        const alts = ss.length > 1 ? [[...ss.slice(1), ss[0]], [ss.at(-1)!, ...ss.slice(0, -1)], [...ss].reverse()].map((x) => x.join(" ")).filter((t, k, all) => all.indexOf(t) === k) : [];
        yield { type: "done" as const, alts, provider: "cerebras" as const, ...(alts.length ? {} : { refused: "empty" }) };
        return;
      }
      if (edit.mode === "aim") {
        // Cover v4 aim in the sample: the span becomes the chosen bullet (or fact), lower-cased, at the fast model's pace.
        await new Promise((r) => setTimeout(r, 250));
        const [kind, ref] = (edit.evidence ?? "").split(":");
        const src = kind === "bullet" ? p.bullets.find((b) => b.id === ref)?.text : kind === "fact" ? sampleFactsFor(j)[Number(ref)]?.text : undefined;
        if (!src) { yield { type: "done" as const, refused: "no such evidence" }; return; }
        const span = src.charAt(0).toLowerCase() + src.slice(1).replace(/\.$/, "") + (/[.!?]$/.test((edit.para ?? "").trim()) ? "." : "");
        yield { type: "done" as const, text: span, provider: "cerebras" as const, checks: [{ supported: true, unsupported: [] }] };
        return;
      }
      if (edit.mode === "lean") {
        // The sample's lean: toward adds a sentence from the axis's evidence; away drops the paragraph's sentences
        // that use the theme's words (refused when there are none, as the tailor refuses). The fast model's pace.
        await new Promise((r) => setTimeout(r, 200));
        const t = sampleThemes(id).find((x) => x.id === edit.axis);
        const para = (edit.para ?? "").trim();
        if (!t || !t.evidence.length) { yield { type: "done" as const, refused: "no CV evidence for this theme" }; return; }
        if ((edit.pull ?? 0) > 0) {
          const b = t.evidence[0].text.replace(/\.$/, "");
          const add = (edit.pull ?? 0) >= 0.75 ? ` That is the part I would build on: I ${b.charAt(0).toLowerCase() + b.slice(1)}.` : ` I ${b.charAt(0).toLowerCase() + b.slice(1)}.`;
          yield { type: "done" as const, text: para + add, provider: "cerebras" as const };
          return;
        }
        const sents = para.split(/(?<=[.!?])\s+/).filter(Boolean);
        const kept = sents.filter((x) => !t.words.some((w) => x.toLowerCase().includes(w)));
        if (kept.length === sents.length || !kept.length) { yield { type: "done" as const, refused: "nothing here to lean away from" }; return; }
        yield { type: "done" as const, text: kept.join(" "), provider: "cerebras" as const };
        return;
      }
      if (edit.mode === "restore") { keep(edit.from); yield { type: "done" as const, text: edit.from.trim(), cap: coverCap() }; return; }
      // Sentence: one sample sentence in the dial's tone, from a CV bullet, word by word; then its check.
      const co = j?.event.company?.name ?? "your team";
      const b = p.bullets[rewrites++ % Math.max(1, p.bullets.length)]?.text ?? "built things people use";
      const what = b.charAt(0).toLowerCase() + b.slice(1).replace(/\.$/, "");
      const s = dials.warmth < 0.34 ? `In my previous position I ${what}, which bears directly on this role.`
        : dials.warmth > 0.66 ? `One thing I loved doing: I ${what}, and I would be glad to do more of it with ${co}.`
        : `Recently I ${what}, and I would bring the same care to ${co}.`;
      for (const w of s.split(/(?<= )/)) { await new Promise((r) => setTimeout(r, 45)); yield { type: "token" as const, text: w }; }
      yield { type: "claim" as const, sentence: 0, ok: true };
      const gap = (a: string, c: string) => (!a || !c || /\s$/.test(a) || /^\s/.test(c) ? "" : " ");
      const text = (edit.from + gap(edit.from, s) + s + gap(s, edit.after ?? "") + (edit.after ?? "")).trim();
      keep(text);
      yield { type: "done" as const, text, cap: coverCap() };
    },
    async watchSearch(b) {
      need();
      if (!b.text.trim()) throw new ApiRequestError(400, "invalid", "Type what to watch for first.");
      return delay({ id: `sub-${hex(8)}` });
    },
    async watchCompany(id) {
      need();
      watched.add(id);
      return delay(undefined);
    },
    async unwatchCompany(id) {
      need();
      watched.delete(id);
      // Unwatching stops its signals: the hiring-soon card goes with it.
      hiring = hiring.filter((h) => h.company?.id !== id);
      return delay(undefined);
    },
    async watchedCompanies() {
      need();
      return delay([...watched]);
    },
    async companySignals() {
      need();
      // Sample: counts from the sample jobs; sizes are fictional, fixed per name.
      const out: Record<string, CompanyFacts> = {};
      const now = Date.now();
      for (const j of jobs) {
        const c = j.event.company;
        if (!c?.id) continue;
        const s = (out[c.id] ??= { id: c.id, name: c.name, open: 0, posted_30d: 0, posted_prev_30d: 0, boards: [], band: "unknown" });
        s.open++;
        const age = (now - Date.parse(j.event.published_at)) / 86400e3;
        if (age <= 30) s.posted_30d++; else if (age <= 60) s.posted_prev_30d++;
        if (j.event.source && !s.boards.includes(j.event.source)) s.boards.push(j.event.source);
      }
      const bands = ["startup", "scale-up", "large", "unknown"] as const;
      for (const s of Object.values(out)) {
        const h = [...s.name].reduce((a, ch) => (a * 31 + ch.charCodeAt(0)) >>> 0, 7);
        s.band = bands[h % 4];
        if (s.band !== "unknown") { s.employees = s.band === "startup" ? 30 : s.band === "scale-up" ? 400 : 5000; s.founded = 2000 + (h % 24); }
        if (s.posted_30d >= 2 && s.posted_30d >= 2 * s.posted_prev_30d) s.growth = "up";
      }
      return delay(out);
    },
    async loops() { need(); return delay(clone(SAMPLE_LOOPS)); },
    async baselines(days) {
      need();
      return delay({ ...clone(SAMPLE_BASELINES), days });
    },
    async cvPdf() {
      need();
      throw new ApiRequestError(404, "not_found", "The sample CV has no PDF.");
    },
    async market(scope) {
      need();
      const pool = jobs.filter((j) => scope === "seen" ? true : scope === "kept" ? !!j.application && j.application.state !== "skipped" && j.application.state !== "new" : j.application?.state === "shortlist");
      const by = new Map<string, { cos: Set<string>; ids: string[] }>();
      for (const j of pool) for (const sk of j.event.skills ?? []) {
        const e = by.get(sk) ?? { cos: new Set<string>(), ids: [] };
        e.cos.add(j.event.company?.id ?? j.event_id); e.ids.push(j.event_id); by.set(sk, e);
      }
      const skills: MarketSkill[] = [...by].map(([skill, e]) => {
        const c = covered(skill);
        return { skill, companies: e.cos.size, jobs: e.ids.length, repeat: e.cos.size >= 2, covered: c.covered, ...(c.bullet_id ? { bullet_id: c.bullet_id } : {}), best_score: c.score ?? 0.4, event_ids: e.ids };
      }).sort((a, b) => b.companies - a.companies || b.jobs - a.jobs || a.skill.localeCompare(b.skill));
      return delay({ scope, jobs: pool.length, skills });
    },
    async marketNext() {
      need();
      // Fictional numbers in the shape of GET /market/next, from the sample jobs' own skills.
      const pool = jobs.filter((j) => !j.application || j.application.state !== "skipped");
      const bar = profile?.threshold ?? BAR;
      const by = new Map<string, InboxItem[]>();
      for (const j of pool) for (const sk of j.event.skills ?? []) if (!covered(sk).covered) by.set(sk, [...(by.get(sk) ?? []), j]);
      const skills = [...by].map(([skill, js], i) => {
        const gained = js.slice(0, 6).map((j, k) => ({ event_id: j.event_id, title: j.event.title, company: j.event.company?.name ?? "", before: +(bar - 0.01 - 0.01 * k).toFixed(4), after: +(bar + 0.02 + 0.01 * ((k + i) % 3)).toFixed(4) }));
        return { wanted: learn.some((l) => l.toLowerCase() === skill.toLowerCase()), skill, asked: js.length, lifted: gained.length, dropped: 0, best_score: covered(skill).score ?? 0.3, examples: gained.slice(0, 3), gained };
      }).sort((a, b) => b.lifted - a.lifted || b.asked - a.asked || a.skill.localeCompare(b.skill)).slice(0, 10);
      return delay({ threshold: bar, jobs: pool.length, above: Math.min(8, pool.length), near_miss: new Set(skills.flatMap((s) => s.gained.map((g) => g.event_id))).size, margin: 0.08, skills });
    },
    async marketFamilies() {
      need();
      // Fictional families in the shape of GET /market/families; coverage is the sample CV's own.
      const fams: [string, number, string[], string[]][] = [
        ["Backend Engineer", 186, ["Go", "PostgreSQL", "Kubernetes", "gRPC", "Kafka", "Docker", "Terraform", "AWS"], ["Rust"]],
        ["Machine Learning Engineer", 142, ["Python", "PyTorch", "MLOps", "Kubernetes", "SQL", "Spark", "Airflow"], ["LLM evaluation", "Ray"]],
        ["Data Engineer", 118, ["SQL", "Python", "dbt", "Airflow", "Snowflake", "Spark", "Kafka"], ["Iceberg"]],
        ["Platform Engineer", 97, ["Kubernetes", "Terraform", "Go", "AWS", "Prometheus", "Linux", "CI/CD"], ["eBPF"]],
        ["Security Engineer", 64, ["Python", "AWS", "Threat modelling", "SOC 2", "Go", "Kubernetes"], ["Cryptography"]],
        ["Frontend Engineer", 58, ["TypeScript", "React", "CSS", "Testing Library", "Accessibility", "Vite"], ["Signals"]],
      ];
      let seed = 7;
      const rnd = () => { seed = (seed * 9301 + 49297) % 233280; return seed / 233280; };
      const families = fams.map(([name, jobs, must, rising], fi) => {
        const trend = Array.from({ length: 28 }, (_, d) => Math.max(0, Math.round((jobs / 28) * (0.6 + 0.5 * (d / 27) * (fi % 2 ? 0.4 : 1)) + (rnd() - 0.5) * 3)));
        const skills = [...must, ...rising].map((skill, k) => {
          const c = covered(skill).covered;
          return { skill, jobs: k < must.length ? Math.round(jobs * (0.82 - 0.08 * k)) : Math.round(jobs * 0.12), covered: c, best_score: covered(skill).score ?? 0.3, lift: c ? 0 : (fi * 3 + k * 2) % 7, rising: k >= must.length };
        });
        return { id: name.toLowerCase().replace(/\W+/g, "-"), name, jobs, week: trend.slice(-7).reduce((a, b) => a + b, 0), trend, above: Math.max(0, 14 - fi * 3), skills };
      });
      return delay({ built: new Date().toISOString(), threshold: profile?.threshold ?? BAR, families });
    },
  };
}

/** The sample's hop times, as /activity gives them for every routed job: from the job's own hops when it has them,
 *  else fixed by id (embed 280-520 ms, route 60-120, match 40-100). */
function embedOf(h: { published?: string; embedded?: string; routed?: string; matched?: string; delivered?: string } | undefined, id: string):
  { embed_ms: number; route_ms: number; match_ms: number; deliver_ms?: number } {
  let n = 0;
  for (const c of id) n = (n * 31 + c.charCodeAt(0)) % 241;
  const gap = (a?: string, b?: string) => { const d = a && b ? Date.parse(b) - Date.parse(a) : NaN; return Number.isFinite(d) && d >= 0 ? Math.round(d) : null; };
  const deliver = gap(h?.matched, h?.delivered);
  return { embed_ms: gap(h?.published, h?.embedded) ?? 280 + n, route_ms: gap(h?.embedded, h?.routed) ?? 60 + (n % 61), match_ms: gap(h?.routed, h?.matched) ?? 40 + (n % 61),
    ...(deliver !== null ? { deliver_ms: deliver } : {}) };
}

/** The sample's company facts (made up; their links point at example.com). */
function sampleFactsFor(j: { event: { company?: { name?: string } | null } } | undefined) {
  const co = j?.event.company?.name ?? "The company";
  return [
    { text: `${co} serves 4 billion feature lookups a day from its open-source feature store.`, sources: [{ title: "example.com", url: "https://example.com/engineering/feature-store" }] },
    { text: `${co} competes with Tecton and Feast, and differs by running fully self-hosted.`, sources: [{ title: "example.org", url: "https://example.org/feature-stores-compared" }, { title: "example.com", url: "https://example.com/about" }] },
  ];
}
