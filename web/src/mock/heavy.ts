// ?heavy=1 on the mock build: a dense fictional profile (26 bullets, 41 skills, own spokes, long requirements and
// titles), so layout is checked against what real accounts carry rather than the tidy sample.
import type { JobsApi } from "../lib/jobsapi";
import { SAMPLE_JOBS, SAMPLE_PROFILE, SAMPLE_TAILORINGS } from "../lib/jobsample";

const VERBS = ["Built", "Designed", "Migrated", "Led", "Shipped", "Cut", "Automated", "Rewrote", "Scaled", "Owned", "Profiled", "Introduced", "Ran"];
const THINGS = [
  "a Go ingestion service that deduplicates partner webhooks across 14 regions, cutting duplicate deliveries by 41%",
  "the GPU scheduling layer for three research teams, raising cluster utilisation from 38% to 71% over two quarters",
  "a PostgreSQL to Spanner migration for the billing ledger with zero downtime and a dual-write verification window",
  "an on-call rotation of 9 engineers with runbooks, SLOs and an alert budget that halved pages per week",
  "a TypeScript design system of 60 components adopted by 4 product teams, with visual regression tests",
  "a feature store serving 2,000 features to online models at p99 under 12 ms over gRPC",
];
const tex = (n: number) => String.raw`\begin{document}\section{Experience}\begin{itemize}` +
  Array.from({ length: n }, (_, i) => String.raw`\item ${VERBS[i % VERBS.length]} ${THINGS[i % THINGS.length]}${i >= THINGS.length ? `, phase ${Math.floor(i / THINGS.length) + 1}` : ""}`).join("\n") +
  String.raw`\end{itemize}\end{document}`;

const SKILLS = ["Go", "Python", "TypeScript", "Rust", "C++", "Java", "Kotlin", "SQL", "PostgreSQL", "MySQL", "Redis", "Kafka", "Pub/Sub", "Spanner", "BigQuery",
  "Kubernetes", "Docker", "Terraform", "Helm", "Argo CD", "GitHub Actions", "GCP", "AWS", "Linux", "eBPF", "gRPC", "GraphQL", "React", "Next.js", "Tailwind",
  "PyTorch", "JAX", "CUDA", "Ray", "MLflow", "Airflow", "dbt", "Spark", "Prometheus", "Grafana", "OpenTelemetry"];

const LONG_REQS = [
  "Five or more years building and operating distributed systems in production at meaningful scale, including on-call ownership",
  "Deep experience with Kubernetes internals: schedulers, operators, custom resources and multi-tenant cluster isolation",
  "Strong Go or Rust, with a track record of performance work measured by profiling rather than guesswork",
  "Experience with GPU workloads, CUDA or accelerator scheduling for training and inference",
  "Comfort writing design documents and leading reviews across teams with competing priorities",
  "Familiarity with data pipelines (Kafka, Spark or Beam) and the trade-offs of exactly-once delivery",
  "Right to work in the UK; hybrid three days a week in central London",
];

/** Rewrites the sample profile's skills and the sample jobs in place before the store is created: longer titles and requirements. */
export function heavyJobs() {
  heavyTailorings();
  SAMPLE_PROFILE.skills = SKILLS;
  SAMPLE_PROFILE.locations = ["London, GB", "Cambridge, GB", "Remote, GB", "Berlin, DE"];
  SAMPLE_JOBS.forEach((j, i) => {
    if (i % 2 === 0) j.event.title = `${j.event.title}, Distributed Training Infrastructure and Developer Platform`;
    j.event.requirements = [...(j.event.requirements ?? []), ...LONG_REQS.slice(0, 3 + (i % 5))];
  });
}

/** Tailor v2: every ready tailoring at the tailor's ceiling, 8 bullets of long fictional versions, so a Me ↔ Job drag
 *  re-diffs as many rows as a real account shows. */
function heavyTailorings() {
  for (const t of Object.values(SAMPLE_TAILORINGS)) {
    if (t.status !== "ready" || !t.bullets.length) continue;
    const seed = t.bullets;
    t.bullets = Array.from({ length: 8 }, (_, i) => {
      const b = seed[i % seed.length]!;
      if (i < seed.length) return b;
      const long = (x: string) => `${x.replace(/\.$/, "")}, then ${THINGS[i % THINGS.length]}`;
      return { ...b, bullet_id: `${b.bullet_id}-h${i}`, original: long(b.original),
        ladder: b.ladder.map((l) => ({ ...l, text: long(l.text), alternatives: l.alternatives?.map((a) => ({ ...a, text: long(a.text) })) })) };
    });
  }
}

/** Fills the store's profile once it exists. */
export async function heavyProfile(api: JobsApi) {
  await api.uploadCv(tex(27)); // the first \item sits outside the parsed list, so 27 lines give 26 bullets
  // The aim is interest phrases with weights (target_role is no longer used).
  const w: Record<string, number> = {};
  for (const [s, x] of [["robotics software", 0.35], ["compilers", 0.25], ["data platforms", 0.15]] as const) {
    const r = await api.addSpoke(s).catch(() => null);
    if (r) w[r.spoke.id] = x;
  }
  const cur = await api.getProfile();
  await api.patchProfile({ weights: { ...cur.weights, ...w }, stretch: 0.3 });
  await api.putLearn(["Rust", "CUDA", "Ray", "eBPF"]).catch(() => {});
}

// Ten families (the build's most) of 14 skills, long names, so the Families grid is traced at its ceiling.
const FAMILY_NAMES = ["Backend Engineer", "Machine Learning Engineer", "Site Reliability and Platform Engineer", "Data Engineer", "Security Engineer",
  "Forward Deployed Engineer", "Frontend Engineer", "Data Scientist", "Engineering Manager", "Research Engineer, Large Language Models"];
export function heavyFamilies(api: JobsApi) {
  const have = new Set(SKILLS.slice(0, 20).map((s) => s.toLowerCase()));
  api.marketFamilies = async () => ({
    built: new Date().toISOString(), threshold: 0.62,
    families: FAMILY_NAMES.map((name, f) => {
      const trend = Array.from({ length: 28 }, (_, d) => 4 + ((d * 7 + f * 5) % 11) + Math.round(d / (3 + f)));
      return {
        id: `fam-${f}`, name, jobs: 420 - f * 31, week: trend.slice(-7).reduce((a, b) => a + b, 0), trend, above: Math.max(0, 25 - f * 3),
        skills: Array.from({ length: 14 }, (_, k) => {
          const skill = SKILLS[(f * 5 + k * 3) % SKILLS.length];
          const covered = have.has(skill.toLowerCase());
          return { skill, jobs: 300 - k * 17, covered, best_score: covered ? 0.81 : 0.3, lift: covered ? 0 : (f + k) % 9, rising: k >= 11 };
        }),
      };
    }),
  });
}
