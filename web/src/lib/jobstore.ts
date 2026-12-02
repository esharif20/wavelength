// In-browser stand-in for the Job Radar api: the M5 contract's behaviour on made-up data. Used for public
// visitors (who must never see a real CV), for owners with ?jobs=sample, and by mock.html's msw handlers.
import { ApiRequestError } from "./api";
import type { JobsApi } from "./jobsapi";
import type { Application, ApplicationRow, InboxItem, Profile, Tailoring } from "./jobtypes";
import { parseBullets } from "./tex";
import { SAMPLE_JOBS, SAMPLE_PROFILE, SAMPLE_TAILORINGS, SAMPLE_TEX, hoursAgo } from "./jobsample";

const clone = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T;
const notFound = (what: string) => new ApiRequestError(404, "not_found", `${what} not found.`);
const hex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join("");

export function createSampleStore(): JobsApi {
  let profile: Profile | null = clone(SAMPLE_PROFILE);
  let tex = SAMPLE_TEX;
  let jobs: InboxItem[] = clone(SAMPLE_JOBS);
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
        ...clone(jobs[0]), id: `${p.sub_id}__${event_id}`, event_id, score: 0.664, threshold: p.threshold,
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
  };
}
