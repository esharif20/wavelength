// In-browser stand-in for the Job Radar api: the M5 contract's behaviour on made-up data. Used for public
// visitors (who must never see a real CV), for owners with ?jobs=sample, and by mock.html's msw handlers.
import { ApiRequestError } from "./api";
import type { JobsApi } from "./jobsapi";
import type { Activity, ActivityEvent, Application, ApplicationRow, InboxItem, MarketSkill, Profile, SourceSweep, Tailoring } from "./jobtypes";
import { parseBullets } from "./tex";
import { placement } from "./placement";
import { SAMPLE_JOBS, SAMPLE_PROFILE, SAMPLE_TAILORINGS, SAMPLE_TEX, hoursAgo } from "./jobsample";

const clone = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T;
const notFound = (what: string) => new ApiRequestError(404, "not_found", `${what} not found.`);
const hex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join("");

const DIALS = ["startup", "research", "infra", "ml", "security", "frontend", "data"];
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
function affinities(j: InboxItem, w: Record<string, number>): Record<string, number> {
  return Object.fromEntries(DIALS.map((d) => {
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

export function createSampleStore(): JobsApi {
  let profile: Profile | null = clone(SAMPLE_PROFILE);
  let tex = SAMPLE_TEX;
  // The calibrated bar is 0.69; the sample is scored against it like real data.
  const BAR = 0.69;
  profile.threshold = BAR;
  let jobs: InboxItem[] = clone(SAMPLE_JOBS).map((j) => withTrip({
    ...j, threshold: BAR,
    event: { ...j.event, skills: skillsIn([j.event.title, ...(j.event.requirements ?? []), ...(j.event.responsibilities ?? [])].join(" ")) },
  }));
  const sweepStart = Date.now();
  const covered = (skill: string) => {
    const p = profile;
    if (!p) return { covered: false, bullet_id: null, score: null };
    const re = SKILLS.find(([n]) => n === skill)?.[1];
    const b = re ? p.bullets.find((x) => re.test(x.text)) : undefined;
    return b ? { covered: true, bullet_id: b.id, score: 0.72 } : { covered: p.skills.includes(skill), bullet_id: null, score: null };
  };
  const aff = new Map(jobs.map((j) => [j.event_id, affinities(j, SAMPLE_PROFILE.weights)]));
  const rescore = (w: Record<string, number>) => {
    jobs = jobs.map((j) => {
      const a = aff.get(j.event_id) ?? affinities(j, w);
      const parts: Record<string, number> = { cv: j.contributions.cv ?? 0, target: j.contributions.target ?? 0 };
      for (const d of DIALS) if (Math.abs(w[d] ?? 0) > 1e-9) parts[d] = +((w[d] ?? 0) * a[d]).toFixed(6);
      const score = +Object.values(parts).reduce((x, y) => x + y, 0).toFixed(6);
      return { ...j, contributions: parts, score };
    });
  };
  const tailorings: Record<string, Tailoring> = clone(SAMPLE_TAILORINGS);
  const need = () => { if (!profile) throw notFound("Profile"); return profile; };
  const find = (id: string) => { const j = jobs.find((x) => x.event_id === id); if (!j) throw notFound("Job"); return j; };
  const delay = <T,>(v: T, ms = 120) => new Promise<T>((r) => setTimeout(() => r(v), ms));

  return {
    async uploadCv(t) {
      const bullets = parseBullets(t);
      if (bullets.length === 0) throw new ApiRequestError(400, "invalid", "No bullets found. Expected \\resumeItem{...} or \\item lines.");
      tex = t;
      const next: Profile = { ...(profile ?? clone(SAMPLE_PROFILE)), bullets };
      profile = next;
      return delay(clone(next), 400);
    },
    async getProfile() { return delay(clone(need())); },
    async patchProfile(b) {
      const next: Profile = { ...need(), ...b, rules: { ...need().rules, ...b.rules } };
      profile = next;
      if (b.weights) rescore(b.weights);
      return delay({ profile: clone(next), index_version: 2 });
    },
    async deleteProfile() {
      profile = null;
      jobs = jobs.map((j) => ({ ...j, application: null }));
      for (const k of Object.keys(tailorings)) delete tailorings[k];
      return delay(undefined, 300);
    },
    async inbox() {
      const p = need();
      const live = jobs.filter((j) => j.application?.state !== "skipped").sort((a, b) => b.score - a.score);
      const above = live.filter((j) => j.score >= p.threshold);
      const top = above.slice(0, p.daily_cap);
      const rest = live.filter((j) => !top.includes(j));
      return delay(clone({ top, below: { count: rest.length, items: rest } }));
    },
    async paste(b) {
      const event_id = hex(16);
      const reqs = b.text.split("\n").map((l) => l.replace(/^[-*•]\s*/, "").trim()).filter((l) => l.length > 8).slice(0, 5);
      const p = need();
      const item: InboxItem = {
        ...withTrip({ ...clone(jobs[0]), event: { ...jobs[0].event, published_at: new Date(Date.now() - 4000).toISOString() } }), id: `${p.sub_id}__${event_id}`, event_id, score: 0.664, threshold: p.threshold,
        contributions: { cv: 0.47, target: 0.15, ml: 0.024, infra: 0.02, frontend: 0 },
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
      return delay(clone(t));
    },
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
    async activity() {
      need();
      const now = Date.now();
      const p = profile!;
      const events: ActivityEvent[] = jobs.map((j): ActivityEvent => ({
        at: j.hops?.published ?? j.event.published_at, event_id: j.event_id, title: j.event.title, company: j.event.company?.name, source: j.event.source,
        kind: j.event.lifecycle === "edited" ? "edited" : "arrived",
        outcome: j.score >= p.threshold ? { kind: "delivered", score: j.score, index_version: j.index_version } : { kind: "below_bar", score: j.score, gap: +(p.threshold - j.score).toFixed(3) },
      }));
      REMOVED.forEach(([title, co, rule], i) => events.push({
        at: new Date(now - (i * 47 + 12) * 60e3).toISOString(), event_id: `removed-${i}`, title, company: co, source: "workable", kind: "arrived", outcome: { kind: "removed", rule },
      }));
      // Sources sweep every 15 minutes, staggered; the countdown in the UI runs against next_due.
      const sources: SourceSweep[] = SOURCES.map(([id, name, n], i) => {
        const period = SWEEP_MIN * 60e3, phase = (i * 97e3) % period;
        const last = sweepStart - phase;
        return { id, name, last_check: new Date(last).toISOString(), result: n ? { new: n } : { unchanged: true }, next_due: new Date(last + period).toISOString() };
      });
      return delay<Activity>({ events: events.sort((a, b) => b.at.localeCompare(a.at)).slice(0, 50), sources });
    },
    async market(scope) {
      need();
      const pool = jobs.filter((j) => scope === "seen" ? true : scope === "kept" ? !!j.application && j.application.state !== "skipped" && j.application.state !== "new" : j.application?.state === "shortlist");
      const by = new Map<string, { cos: Set<string>; n: number }>();
      for (const j of pool) for (const sk of j.event.skills ?? []) {
        const e = by.get(sk) ?? { cos: new Set<string>(), n: 0 };
        e.cos.add(j.event.company?.id ?? j.event_id); e.n += 1; by.set(sk, e);
      }
      const skills: MarketSkill[] = [...by].map(([skill, e]) => ({ skill, companies: e.cos.size, repeats: e.n, ...covered(skill) }))
        .sort((a, b) => b.companies - a.companies || b.repeats - a.repeats || a.skill.localeCompare(b.skill));
      return delay({ scope, skills });
    },
  };
}
