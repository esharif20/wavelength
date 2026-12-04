// Made-up sample data for the public Job Radar demo. Every person, company and link here is fictional.
import type { Concept } from "./types";
import type {
  Application, Bullet, InboxItem, JobEvent, LadderStep, Profile, RequirementFit, Tailoring, TailoredBullet,
} from "./jobtypes";

export function hoursAgo(h: number): string {
  return new Date(Date.now() - h * 3600e3).toISOString();
}
const daysAhead = (d: number): string => new Date(Date.now() + d * 86400e3).toISOString();

export const SAMPLE_CONCEPTS: Concept[] = [
  { id: "startup", name: "Startup vs big company", description: "Small, fast teams where you own a lot, versus large established employers.", max_weight: 0.5 },
  { id: "research", name: "Research vs product", description: "Work close to papers and experiments, versus shipping features to customers.", max_weight: 0.5 },
  { id: "platform", name: "Infra and platform", description: "Cloud, Kubernetes, build systems and the internal platforms other engineers rely on.", max_weight: 0.5 },
  { id: "ml_ai", name: "ML and AI", description: "Training, serving and evaluating machine learning models.", max_weight: 0.5 },
  { id: "security", name: "Security", description: "Application security, detection, and keeping systems and data safe.", max_weight: 0.5 },
  { id: "frontend", name: "Frontend", description: "Web interfaces, design systems and the browser side of products.", max_weight: 0.5 },
  { id: "data", name: "Data", description: "Pipelines, warehouses, analytics and data quality.", max_weight: 0.5 },
];

export const SAMPLE_TEX: string = String.raw`\documentclass[letterpaper,11pt]{article}
\usepackage{latexsym}
\usepackage[empty]{fullpage}
\usepackage{titlesec}
\usepackage{marvosym}
\usepackage[usenames,dvipsnames]{color}
\usepackage{verbatim}
\usepackage{enumitem}
\usepackage[hidelinks]{hyperref}
\usepackage{fancyhdr}
\usepackage[english]{babel}
\usepackage{tabularx}
\pagestyle{fancy}
\fancyhf{}
\fancyfoot{}
\renewcommand{\headrulewidth}{0pt}
\renewcommand{\footrulewidth}{0pt}
\addtolength{\oddsidemargin}{-0.5in}
\addtolength{\evensidemargin}{-0.5in}
\addtolength{\textwidth}{1in}
\addtolength{\topmargin}{-.5in}
\addtolength{\textheight}{1.0in}
\urlstyle{same}
\raggedbottom
\raggedright
\setlength{\tabcolsep}{0in}
\titleformat{\section}{\vspace{-4pt}\scshape\raggedright\large}{}{0em}{}[\color{black}\titlerule \vspace{-5pt}]
\newcommand{\resumeItem}[1]{\item\small{#1 \vspace{-2pt}}}
\newcommand{\resumeSubheading}[4]{
  \vspace{-2pt}\item
    \begin{tabular*}{0.97\textwidth}[t]{l@{\extracolsep{\fill}}r}
      \textbf{#1} & #2 \\
      \textit{\small#3} & \textit{\small #4} \\
    \end{tabular*}\vspace{-7pt}
}
\newcommand{\resumeProjectHeading}[2]{
  \item
    \begin{tabular*}{0.97\textwidth}{l@{\extracolsep{\fill}}r}
      \small#1 & #2 \\
    \end{tabular*}\vspace{-7pt}
}
\newcommand{\resumeSubHeadingListStart}{\begin{itemize}[leftmargin=0.15in, label={}]}
\newcommand{\resumeSubHeadingListEnd}{\end{itemize}}
\newcommand{\resumeItemListStart}{\begin{itemize}}
\newcommand{\resumeItemListEnd}{\end{itemize}\vspace{-5pt}}

\begin{document}

\begin{center}
  \textbf{\Huge \scshape Sam Rivera} \\ \vspace{1pt}
  \small London, UK $|$ \href{mailto:sam@example.com}{sam@example.com} $|$
  \href{https://example.com/sam}{example.com/sam} $|$
  \href{https://github.com/example-sam}{github.com/example-sam}
\end{center}

\section{Education}
\resumeSubHeadingListStart
  \resumeSubheading
    {University of Eastbury}{London, UK}
    {BSc Computer Science, First Class}{Sep 2022 -- Jun 2025}
\resumeSubHeadingListEnd

\section{Experience}
\resumeSubHeadingListStart
  \resumeSubheading
    {Graduate Software Engineer}{Jul 2025 -- Present}
    {Northgate Systems}{London, UK}
    \resumeItemListStart
      \resumeItem{Built a Go service that batches and retries webhook deliveries, cutting failed deliveries by 35\% across 12 partner integrations}
      \resumeItem{Moved three internal services onto Kubernetes with Helm charts, reducing deploy time from 25 minutes to 6}
      \resumeItem{Wrote PostgreSQL migrations and query optimisations that brought p95 API latency under 120 ms}
      \resumeItem{Set up Prometheus and Grafana dashboards and alerts, used by a team of 8 engineers during on-call}
    \resumeItemListEnd
  \resumeSubheading
    {Software Engineering Intern}{Jun 2024 -- Sep 2024}
    {Halden Cloud}{London, UK}
    \resumeItemListStart
      \resumeItem{Trained a PyTorch classifier to triage support tickets, reaching 91\% accuracy on a held-out set of 2,000 tickets}
      \resumeItem{Built a Python pipeline to clean and version training data, replacing a manual spreadsheet process}
      \resumeItem{Added a React and TypeScript admin page for reviewing model predictions, adopted by the support team}
    \resumeItemListEnd
\resumeSubHeadingListEnd

\section{Projects}
\resumeSubHeadingListStart
  \resumeProjectHeading
    {\textbf{Featherstore} $|$ \emph{Go, PostgreSQL, gRPC, Kubernetes}}{2025}
    \resumeItemListStart
      \resumeItem{Built a self-hosted feature store in Go and PostgreSQL that serves features to models over gRPC}
      \resumeItem{Containerised training jobs and ran them on a small Kubernetes cluster with GPU scheduling}
    \resumeItemListEnd
  \resumeProjectHeading
    {\textbf{runlens} $|$ \emph{TypeScript, Node.js}}{2024}
    \resumeItemListStart
      \resumeItem{Wrote a TypeScript CLI that compares ML experiment runs and prints a short summary, with 40 unit tests}
    \resumeItemListEnd
\resumeSubHeadingListEnd

\section{Technical Skills}
\begin{itemize}[leftmargin=0.15in, label={}]
  \small{\item{
    \textbf{Languages}{: Go, Python, TypeScript, SQL} \\
    \textbf{Frameworks and Tools}{: PyTorch, React, Kubernetes, Docker, Helm, Prometheus, Grafana} \\
    \textbf{Databases}{: PostgreSQL, Redis}
  }}
\end{itemize}

\end{document}
`;

/** What GET /profile/bullet-dials returns for the sample CV: measured with bge-small and the tech radar's directions
 *  (radars/vectors/tech), bullets centred on the mean of the radar's own ad lines, floor 0.15. Two bullets (webhook
 *  retries, dashboards) are near no dial and get none. */
export const SAMPLE_BULLET_DIALS: { bullet_id: string; dial: string; name: string; cos: number }[] = [
  { bullet_id: "5e08f7a2c91b", dial: "platform", name: "Infrastructure and platform", cos: 0.306 },
  { bullet_id: "c37d1b9e40f6", dial: "platform", name: "Infrastructure and platform", cos: 0.208 },
  { bullet_id: "7b2e45c0a1d9", dial: "ml_ai", name: "Machine learning and AI", cos: 0.242 },
  { bullet_id: "e4d93a16bf70", dial: "data", name: "Data engineering and analytics", cos: 0.236 },
  { bullet_id: "2f6c80b7d3e5", dial: "frontend", name: "Frontend and web", cos: 0.342 },
  { bullet_id: "d815a9e2c64f", dial: "data", name: "Data engineering and analytics", cos: 0.249 },
  { bullet_id: "63b0f4d79a1c", dial: "platform", name: "Infrastructure and platform", cos: 0.386 },
  { bullet_id: "b9e71c35084a", dial: "research", name: "Research vs product", cos: 0.195 },
];

export const SAMPLE_BULLETS: Bullet[] = [
  { id: "a1c94e07b3d2", section: "Experience", text: "Built a Go service that batches and retries webhook deliveries, cutting failed deliveries by 35% across 12 partner integrations" },
  { id: "5e08f7a2c91b", section: "Experience", text: "Moved three internal services onto Kubernetes with Helm charts, reducing deploy time from 25 minutes to 6" },
  { id: "c37d1b9e40f6", section: "Experience", text: "Wrote PostgreSQL migrations and query optimisations that brought p95 API latency under 120 ms" },
  { id: "09fa62d8e5a4", section: "Experience", text: "Set up Prometheus and Grafana dashboards and alerts, used by a team of 8 engineers during on-call" },
  { id: "7b2e45c0a1d9", section: "Experience", text: "Trained a PyTorch classifier to triage support tickets, reaching 91% accuracy on a held-out set of 2,000 tickets" },
  { id: "e4d93a16bf70", section: "Experience", text: "Built a Python pipeline to clean and version training data, replacing a manual spreadsheet process" },
  { id: "2f6c80b7d3e5", section: "Experience", text: "Added a React and TypeScript admin page for reviewing model predictions, adopted by the support team" },
  { id: "d815a9e2c64f", section: "Projects", text: "Built a self-hosted feature store in Go and PostgreSQL that serves features to models over gRPC" },
  { id: "63b0f4d79a1c", section: "Projects", text: "Containerised training jobs and ran them on a small Kubernetes cluster with GPU scheduling" },
  { id: "b9e71c35084a", section: "Projects", text: "Wrote a TypeScript CLI that compares ML experiment runs and prints a short summary, with 40 unit tests" },
];
const B = SAMPLE_BULLETS;

export const SAMPLE_PROFILE: Profile = {
  radar_id: "tech",
  skills: ["Go", "Python", "TypeScript", "PostgreSQL", "Kubernetes", "PyTorch", "Docker", "React", "Prometheus", "gRPC"],
  seniority: "junior",
  locations: ["London, GB"],
  visa_needed: false,
  remote_ok: true,
  target_role: "ML platform engineer",
  stretch: 0.3,
  weights: { ml_ai: 0.3, platform: 0.2, frontend: -0.15 },
  threshold: 0.6,
  daily_cap: 8,
  sub_id: "sample-profile",
  bullets: B,
  rules: { country: "GB", seniority_max: "mid", visa_needed: false, remote_ok: true },
};

type Sen = "grad" | "junior" | "mid" | "senior";
type Rem = "onsite" | "hybrid" | "remote";
interface Row {
  title: string; company: string; score: number; h: number; city: string; rem: Rem; sen: Sen;
  sal: [number, number] | null; closes: number | null; sponsor: boolean | null;
  t: number; ml: number; infra: number; fe: number; reqs: string[]; resp: string[];
}

const ROWS: Row[] = [
  { title: "ML Platform Engineer", company: "Ferrous Labs", score: 0.83, h: 3, city: "London", rem: "hybrid", sen: "junior", sal: [55000, 70000], closes: 9, sponsor: true, t: 0.17, ml: 0.05, infra: 0.04, fe: 0.0,
    reqs: ["Kubernetes in production", "Go or Python", "Experience running model training jobs", "Feature stores or data pipelines", "Good communication"],
    resp: ["Run the training and serving platform for research teams", "Improve GPU scheduling and cost", "Write tooling other engineers use daily"] },
  { title: "Backend Engineer (Go)", company: "Brindle Cloud", score: 0.79, h: 7, city: "London", rem: "hybrid", sen: "junior", sal: [52000, 65000], closes: 2, sponsor: false, t: 0.12, ml: 0.0, infra: 0.05, fe: 0.0,
    reqs: ["Go services in production", "PostgreSQL and query tuning", "Kubernetes basics", "Monitoring and on-call habits"],
    resp: ["Build and run APIs for the billing platform", "Keep latency and error rates low", "Review code and share on-call"] },
  { title: "Graduate Software Engineer, ML", company: "Quillfeather AI", score: 0.76, h: 11, city: "London", rem: "onsite", sen: "grad", sal: [45000, 52000], closes: 14, sponsor: true, t: 0.16, ml: 0.06, infra: 0.0, fe: -0.01,
    reqs: ["Python", "PyTorch or similar", "Clean data pipelines", "Comfortable with TypeScript", "Degree in computer science"],
    resp: ["Help train and evaluate language models", "Build data tooling for the research team", "Pair with senior engineers"] },
  { title: "Infrastructure Engineer", company: "Kestrel Compute", score: 0.74, h: 5, city: "Manchester", rem: "hybrid", sen: "mid", sal: [60000, 75000], closes: null, sponsor: null, t: 0.1, ml: 0.0, infra: 0.06, fe: 0.0,
    reqs: ["Kubernetes and Helm", "Prometheus and Grafana", "Go or Python scripting", "CI and deploy automation"],
    resp: ["Operate the shared cluster", "Reduce deploy times", "Improve alerting for service owners"] },
  { title: "Machine Learning Engineer", company: "Northwind Analytics", score: 0.72, h: 18, city: "London", rem: "hybrid", sen: "mid", sal: [62000, 78000], closes: 12, sponsor: false, t: 0.15, ml: 0.05, infra: 0.0, fe: 0.0,
    reqs: ["PyTorch", "Model evaluation", "Python data pipelines", "Production ML experience", "SQL"],
    resp: ["Ship ranking models to production", "Own evaluation dashboards", "Work with analysts on features"] },
  { title: "Platform Engineer", company: "Meridian Forge", score: 0.7, h: 22, city: "Remote UK", rem: "remote", sen: "junior", sal: [50000, 62000], closes: null, sponsor: null, t: 0.13, ml: 0.0, infra: 0.04, fe: 0.0,
    reqs: ["Docker and Kubernetes", "Infrastructure as code", "Go", "Observability tooling"],
    resp: ["Build internal developer tooling", "Maintain build and release pipelines", "Support product teams"] },
  { title: "Data Engineer", company: "Harrowgate Data", score: 0.68, h: 2, city: "Edinburgh", rem: "hybrid", sen: "junior", sal: [48000, 58000], closes: 18, sponsor: false, t: 0.11, ml: 0.01, infra: 0.02, fe: 0.0,
    reqs: ["Python and SQL", "Data pipelines", "PostgreSQL", "Cloud warehouse experience"],
    resp: ["Maintain batch and streaming pipelines", "Improve data quality checks", "Document datasets"] },
  { title: "Graduate Software Engineer", company: "Oakline Systems", score: 0.66, h: 30, city: "London", rem: "onsite", sen: "grad", sal: [42000, 48000], closes: 7, sponsor: true, t: 0.12, ml: 0.0, infra: 0.01, fe: 0.0,
    reqs: ["Any modern language", "Degree or equivalent", "Interest in distributed systems", "Team player"],
    resp: ["Rotate across two product teams", "Ship small features in week one", "Learn on-call with a buddy"] },
  { title: "Software Engineer, Developer Tools", company: "Pebblecraft", score: 0.64, h: 9, city: "London", rem: "hybrid", sen: "junior", sal: [50000, 60000], closes: null, sponsor: null, t: 0.1, ml: 0.0, infra: 0.03, fe: 0.01,
    reqs: ["TypeScript and Node.js", "CLI tooling", "Testing habits", "Git workflows"],
    resp: ["Build CLIs and editor plugins", "Keep the test suite fast", "Talk to users inside the company"] },
  { title: "ML Infrastructure Engineer", company: "Tamsin Robotics", score: 0.62, h: 40, city: "Manchester", rem: "onsite", sen: "mid", sal: [58000, 72000], closes: 3, sponsor: null, t: 0.14, ml: 0.04, infra: 0.03, fe: 0.0,
    reqs: ["Kubernetes with GPUs", "PyTorch", "Go or C++", "Data versioning", "Linux"],
    resp: ["Schedule training on a GPU cluster", "Speed up data loading", "Support robotics researchers"] },
  { title: "Full Stack Engineer", company: "Lantern Row", score: 0.61, h: 14, city: "Remote UK", rem: "remote", sen: "junior", sal: [48000, 60000], closes: 16, sponsor: false, t: 0.1, ml: 0.0, infra: 0.0, fe: -0.02,
    reqs: ["React and TypeScript", "PostgreSQL", "REST or gRPC APIs", "Product sense"],
    resp: ["Build customer-facing features end to end", "Own small services", "Join the weekly design review"] },
  { title: "Site Reliability Engineer", company: "Thistle Networks", score: 0.6, h: 50, city: "Edinburgh", rem: "hybrid", sen: "junior", sal: [52000, 64000], closes: null, sponsor: true, t: 0.1, ml: 0.0, infra: 0.05, fe: 0.0,
    reqs: ["Linux and networking", "Prometheus", "Kubernetes", "Scripting in Python or Go"],
    resp: ["Join the on-call rotation", "Write runbooks and fix root causes", "Automate capacity checks"] },
  { title: "Security Engineer", company: "Sablewood Security", score: 0.58, h: 21, city: "London", rem: "hybrid", sen: "mid", sal: [65000, 80000], closes: 10, sponsor: false, t: 0.12, ml: 0.0, infra: 0.02, fe: 0.0,
    reqs: ["Application security", "Python or Go", "Cloud security basics", "Threat modelling"],
    resp: ["Review code for vulnerabilities", "Build detection tooling", "Run internal security training"] },
  { title: "Frontend Engineer", company: "Fenwick Pay", score: 0.57, h: 4, city: "London", rem: "hybrid", sen: "junior", sal: [50000, 62000], closes: null, sponsor: null, t: 0.1, ml: 0.0, infra: 0.0, fe: -0.04,
    reqs: ["React and TypeScript", "Accessible interfaces", "Design systems", "Testing with Playwright"],
    resp: ["Own the checkout interface", "Grow the design system", "Fix accessibility issues"] },
  { title: "Analytics Engineer", company: "Ivywell", score: 0.55, h: 80, city: "London", rem: "remote", sen: "junior", sal: [46000, 56000], closes: 5, sponsor: null, t: 0.1, ml: 0.0, infra: 0.0, fe: 0.0,
    reqs: ["SQL", "dbt or similar", "Dashboards", "Stakeholder communication"],
    resp: ["Model clinical data for analysts", "Maintain dashboards", "Document metrics"] },
  { title: "Game Services Engineer", company: "Driftwood Games", score: 0.54, h: 120, city: "Manchester", rem: "onsite", sen: "junior", sal: null, closes: null, sponsor: false, t: 0.1, ml: 0.0, infra: 0.02, fe: 0.0,
    reqs: ["Go or Java", "Redis", "Matchmaking or realtime systems", "Load testing"],
    resp: ["Build backend services for live games", "Tune performance", "Support launch events"] },
  { title: "Data Scientist", company: "Marlowe Energy", score: 0.53, h: 26, city: "Edinburgh", rem: "hybrid", sen: "mid", sal: [55000, 68000], closes: 20, sponsor: null, t: 0.13, ml: 0.03, infra: 0.0, fe: 0.0,
    reqs: ["Python and pandas", "Forecasting models", "Statistics", "Communicating results", "SQL"],
    resp: ["Forecast demand for the grid", "Present findings to planners", "Validate models with engineers"] },
  { title: "Senior Staff ML Platform Engineer", company: "Copperleaf Health", score: 0.52, h: 160, city: "London", rem: "hybrid", sen: "senior", sal: [110000, 140000], closes: null, sponsor: true, t: 0.14, ml: 0.05, infra: 0.04, fe: 0.0,
    reqs: ["8+ years in ML infrastructure", "Leading a platform team", "Kubernetes at scale", "Roadmap ownership"],
    resp: ["Set platform strategy across teams", "Mentor senior engineers", "Own reliability targets"] },
];

const SOURCES = ["greenhouse", "lever", "ashby", "workable", "hn_hiring"] as const;
const hex8 = (n: number): string => (n >>> 0).toString(16).padStart(8, "0");
const eventId = (i: number): string => hex8(Math.imul(i + 1, 0x9e3779b1)) + hex8(Math.imul(i + 7, 0x85ebca6b) ^ 0x5bd1e995);
const slug = (name: string): string => name.toLowerCase().replace(/[^a-z0-9]+/g, "-");
const r6 = (x: number): number => Math.round(x * 1e6) / 1e6;

function contributions(score: number, r: Row): Record<string, number> {
  const c: Record<string, number> = { cv: 0, target: r.t, ml_ai: r.ml, platform: r.infra, frontend: r.fe };
  c.cv = r6(score - r.t - r.ml - r.infra - r.fe);
  // Step cv by single float increments until the in-order sum equals score exactly.
  const f = new Float64Array(1);
  const u = new BigInt64Array(f.buffer);
  const base = c.cv;
  for (let k = 0; k < 40; k++) {
    f[0] = base;
    u[0] += BigInt((k % 2 ? 1 : -1) * Math.ceil(k / 2));
    c.cv = f[0];
    if (c.cv + c.target + c.ml_ai + c.platform + c.frontend === score) return c;
  }
  c.cv = base;
  return c;
}

const BULLET_KEYS: [RegExp, number][] = [
  [/kubernetes|helm|gpu|cluster/i, 1], [/feature store|versioning/i, 7], [/postgres|sql|query|warehouse/i, 2],
  [/prometheus|grafana|monitor|observab|on-call|alert/i, 3], [/pytorch|model|ml |evaluation|forecast/i, 4],
  [/pipeline|data|pandas|dbt/i, 5], [/react|frontend|interface|design|accessib/i, 6], [/typescript|cli|node/i, 9],
  [/go|rest|grpc|api|service|backend/i, 0],
];
function fitFor(reqs: string[], i: number): RequirementFit[] {
  return reqs.map((requirement, j) => {
    const hit = BULLET_KEYS.find(([re]) => re.test(requirement));
    const bi = hit ? hit[1] : (i + j) % B.length;
    return { requirement, bullet_id: B[bi].id, score: Math.round((0.35 + ((i * 7 + j * 13) % 51) / 100) * 1000) / 1000 };
  });
}

// index -> application
const APPS: Record<number, (closes: string | null) => Application> = {
  0: (c) => ({ state: "shortlist", shortlisted_at: hoursAgo(2), updated_at: hoursAgo(2), ...(c ? { closes_at: c } : {}) }),
  1: (c) => ({ state: "shortlist", shortlisted_at: hoursAgo(5), updated_at: hoursAgo(5), ...(c ? { closes_at: c } : {}) }),
  2: (c) => ({ state: "ready", shortlisted_at: hoursAgo(20), updated_at: hoursAgo(6), ...(c ? { closes_at: c } : {}) }),
  3: (c) => ({ state: "shortlist", shortlisted_at: hoursAgo(1), updated_at: hoursAgo(1), ...(c ? { closes_at: c } : {}) }),
  4: (c) => ({ state: "interview", shortlisted_at: hoursAgo(120), applied_at: hoursAgo(96), updated_at: hoursAgo(10), ...(c ? { closes_at: c } : {}) }),
  5: (c) => ({ state: "applied", shortlisted_at: hoursAgo(30), applied_at: hoursAgo(12), updated_at: hoursAgo(12), ...(c ? { closes_at: c } : {}) }),
  // JR-70: an assessment found in the owner's mail, with its deadline and the sentence that said so.
  6: (c) => ({ state: "assessment", shortlisted_at: hoursAgo(70), applied_at: hoursAgo(60), updated_at: hoursAgo(8), ...(c ? { closes_at: c } : {}),
    mail: { label: "assessment", platform: "HackerRank", deadline: daysAhead(2), deadline_found: true, deadline_sentence: "Please complete the test within 48 hours of this email.", link: "https://www.hackerrank.com/test/abc123", link_host: "hackerrank.com", sentence: "You have been invited to complete an online coding assessment.", at: hoursAgo(8) } }),
  7: (c) => ({ state: "assessment", shortlisted_at: hoursAgo(90), applied_at: hoursAgo(80), updated_at: hoursAgo(20), ...(c ? { closes_at: c } : {}),
    mail: { label: "assessment", platform: "Codility", deadline: null, deadline_found: false, link: null, link_host: "", sentence: "We would like you to take a short Codility challenge.", at: hoursAgo(20) } }),
  17: (c) => ({ state: "skipped", skip_reason: "too_senior", updated_at: hoursAgo(40), ...(c ? { closes_at: c } : {}) }),
};

export const SAMPLE_JOBS: InboxItem[] = ROWS.map((r, i) => {
  const event_id = eventId(i);
  const source = SOURCES[i % SOURCES.length];
  const closes_at = r.closes === null ? null : daysAhead(r.closes);
  const country = r.city === "Remote UK" ? "GB" : "GB";
  const event: JobEvent = {
    title: r.title,
    url: `https://example.com/jobs/${event_id}`,
    apply_url: `https://example.com/jobs/${event_id}`,
    source,
    published_at: hoursAgo(r.h),
    kind: "job",
    company: { id: slug(r.company), name: r.company },
    location: r.city === "Remote UK"
      ? { raw: "Remote, UK", country }
      : { raw: `${r.city}, UK`, country, city: r.city },
    remote: r.rem,
    seniority: r.sen,
    salary: r.sal ? { min: r.sal[0], max: r.sal[1], currency: "GBP" } : null,
    closes_at,
    ats: { type: source, slug: slug(r.company), job_id: String(4000 + i * 37) },
    sponsor: r.sponsor,
    lifecycle: i === 9 ? "edited" : "opened",
    requirements: r.reqs,
    responsibilities: r.resp,
  };
  return {
    id: `sample-profile__${event_id}`,
    sub_id: "sample-profile",
    owner_uid: "sample",
    event_id,
    kind: "job",
    score: r.score,
    threshold: 0.6,
    contributions: contributions(r.score, r),
    route: { mode: "sharded", shards: [1, 5], calls: [], degraded: false },
    hops: {},
    index_version: 1,
    sample: true,
    event,
    requirement_fit: fitFor(r.reqs, i),
    application: APPS[i] ? APPS[i](closes_at) : null,
  } as InboxItem;
});

// ---- Tailorings ----
const FITS = [0.5, 0.57, 0.63, 0.69, 0.75];
function ladder(bi: number, texts: string[], whys: string[]): TailoredBullet {
  const steps: LadderStep[] = texts.map((text, k) => ({
    text, why: whys[k], adds_facts: false, guard: { ok: true, new_tokens: [], claim_ok: true }, fit: FITS[k],
  }));
  return { bullet_id: B[bi].id, original: B[bi].text, ladder: steps, lines_budget: B[bi].text.length > 110 ? 2 : 1 };
}

const T0: TailoredBullet[] = [
  ladder(1, [
    "Moved three internal services onto Kubernetes using Helm charts, cutting deploy time from 25 minutes to 6",
    "Migrated three internal services to Kubernetes with Helm charts, cutting deploy time from 25 minutes to 6",
    "Migrated three internal services to Kubernetes with Helm charts, so deploys now take 6 minutes instead of 25",
    "Ran three internal services on Kubernetes through Helm charts, bringing deploys from 25 minutes down to 6",
    "Operated three services on Kubernetes with Helm-based releases, cutting deploy time from 25 to 6 minutes",
  ], [
    "Light edit, same facts and order.", "Swaps in the posting's word migrate.", "Leads with the result, as the posting does.",
    "Puts Kubernetes first, which the posting asks for first.", "Uses the posting's platform wording throughout.",
  ]),
  ladder(8, [
    "Containerised training jobs and ran them on a small Kubernetes cluster with GPU scheduling",
    "Containerised model training jobs and ran them on a small Kubernetes cluster with GPU scheduling",
    "Packaged model training jobs as containers and scheduled them on GPUs in a small Kubernetes cluster",
    "Built a GPU-aware ML training platform on Kubernetes that other engineers could submit jobs to",
    "Built an ML training platform on Kubernetes with GPU scheduling, used to run and track training jobs",
  ], [
    "Light edit, same facts and order.", "Adds the word model, which the posting uses.", "Moves GPUs earlier, where the posting stresses them.",
    "Calls it a platform, but the project had no other users.", "Echoes the platform and job tracking language.",
  ]),
  ladder(0, [
    "Built a Go service that batches and retries webhook deliveries, cutting failed deliveries by 35% across 12 partner integrations",
    "Wrote a Go service that batches and retries webhook deliveries, cutting failures by 35% across 12 partner integrations",
    "Wrote a Go service that batches and retries webhook deliveries, cutting failures by 35% for 12 partner integrations",
    "Wrote a production Go service for webhook delivery with batching and retries, cutting failures by 35% for 12 partners",
    "Wrote a Go service for webhook delivery with batching and retries, cutting failed deliveries by 40% for 12 partners",
  ], [
    "Light edit, same facts and order.", "Shortens failed deliveries to failures.", "Reads more like the posting's service language.",
    "Names Go and service up front, as the posting does.", "Matches the posting's tone, but 40% is not in your CV.",
  ]),
  ladder(7, [
    "Built a self-hosted feature store in Go and PostgreSQL that serves features to models over gRPC",
    "Built a self-hosted feature store using Go and PostgreSQL, serving features to models over gRPC",
    "Built a feature store in Go and PostgreSQL that serves model features over gRPC",
    "Built a Go and PostgreSQL feature store that serves features to training and inference over gRPC",
    "Built a feature store in Go and PostgreSQL that feeds training and inference pipelines over gRPC",
  ], [
    "Light edit, same facts and order.", "Smoother phrasing, same meaning.", "Trims words to fit one line.",
    "Mentions training and inference, which the posting lists.", "Closest to the posting's feature store and pipeline wording.",
  ]),
];
// Refused rungs as the tailor stores them: your original text, the reasons, and (for a claim-check refusal)
// what the check found new. The editor shows the nearest rung that passed instead (e2e-live #8).
T0[2].ladder[4] = { ...T0[2].ladder[4], text: T0[2].original, why: "kept your original", adds_facts: true,
  guard: { ok: false, new_tokens: ["40%"], claim_ok: true, reasons: ["new_number:40%"] } };
T0[1].ladder[3] = { ...T0[1].ladder[3], text: T0[1].original, why: "kept your original",
  guard: { ok: false, new_tokens: [], claim_ok: false, reasons: ["claim_check"], unsupported: ["led the migration"] } };

const T1: TailoredBullet[] = [
  ladder(0, [
    "Built a Go service that batches and retries webhook deliveries, cutting failed deliveries by 35% across 12 partner integrations",
    "Built a Go service that batches and retries webhook deliveries, cutting failures by 35% across 12 partner integrations",
    "Built a Go API service that batches and retries webhook deliveries, cutting failures by 35% for 12 partners",
    "Built a Go service for reliable webhook delivery, with batching and retries that cut failures by 35% for 12 partners",
    "Built a reliable Go service for webhook delivery, with batching and retries that cut failures by 35% for 12 partners",
  ], [
    "Light edit, same facts and order.", "Shortens failed deliveries to failures.", "Calls it an API service, as the posting does.",
    "Leads with reliability, which the posting stresses.", "Closest to the posting's reliable services wording.",
  ]),
  ladder(2, [
    "Wrote PostgreSQL migrations and query optimisations that brought p95 API latency under 120 ms",
    "Wrote PostgreSQL migrations and tuned queries, bringing p95 API latency under 120 ms",
    "Tuned PostgreSQL queries and wrote migrations, bringing p95 API latency under 120 ms",
    "Tuned PostgreSQL queries and wrote safe migrations, keeping p95 API latency under 120 ms",
    "Tuned PostgreSQL queries and wrote schema migrations to keep p95 API latency under 120 ms",
  ], [
    "Light edit, same facts and order.", "Uses tuned, the posting's verb.", "Puts query tuning first, as the posting does.",
    "Adds the word safe, a mild stretch of the original.", "Closest to the posting's schema and latency language.",
  ]),
  ladder(1, [
    "Moved three internal services onto Kubernetes with Helm charts, reducing deploy time from 25 minutes to 6",
    "Moved three internal services to Kubernetes with Helm charts, cutting deploy time from 25 minutes to 6",
    "Moved three internal services to Kubernetes using Helm, cutting deploy time from 25 minutes to 6",
    "Deployed three internal services on Kubernetes using Helm, cutting release time from 25 minutes to 6",
    "Deployed three services on Kubernetes using Helm, cutting release time from 25 minutes to 6",
  ], [
    "Light edit, same facts and order.", "Shorter verb phrase, same meaning.", "Drops the word charts to save space.",
    "Says release time, which the posting uses.", "Closest to the posting's deploy and release wording.",
  ]),
  ladder(3, [
    "Set up Prometheus and Grafana dashboards and alerts, used by a team of 8 engineers during on-call",
    "Set up Prometheus and Grafana dashboards and alerts that a team of 8 engineers used during on-call",
    "Set up Prometheus alerts and Grafana dashboards that 8 engineers relied on during on-call",
    "Built Prometheus alerts and Grafana dashboards that 8 engineers relied on while on-call",
    "Built monitoring with Prometheus alerts and Grafana dashboards that 8 engineers relied on while on-call",
  ], [
    "Light edit, same facts and order.", "Reads a little more smoothly.", "Puts alerts first, which the posting does.",
    "Uses built, matching the posting's tone.", "Names monitoring, the posting's own word.",
  ]),
];

const T2: TailoredBullet[] = [
  ladder(4, [
    "Trained a PyTorch classifier to triage support tickets, reaching 91% accuracy on a held-out set of 2,000 tickets",
    "Trained a PyTorch classifier to triage support tickets, reaching 91% accuracy on 2,000 held-out tickets",
    "Trained and evaluated a PyTorch classifier for support tickets, reaching 91% accuracy on 2,000 held-out tickets",
    "Trained and evaluated a PyTorch model that triages support tickets, with 91% accuracy on 2,000 held-out tickets",
    "Trained and evaluated a PyTorch language model that triages support tickets, with 91% accuracy on 2,000 held-out tickets",
  ], [
    "Light edit, same facts and order.", "Shorter, same numbers.", "Adds evaluated, which the held-out set supports.",
    "Says model, the posting's word.", "Says language model, but the bullet only says classifier.",
  ]),
  ladder(5, [
    "Built a Python pipeline to clean and version training data, replacing a manual spreadsheet process",
    "Built a Python pipeline that cleans and versions training data, replacing a manual spreadsheet process",
    "Built a Python data pipeline that cleans and versions training data in place of a manual spreadsheet process",
    "Built a Python data pipeline for cleaning and versioning training data, replacing manual spreadsheet work",
    "Built a Python data pipeline for cleaning and versioning model training data, replacing manual spreadsheet work",
  ], [
    "Light edit, same facts and order.", "Present tense, easier to scan.", "Says data pipeline, the posting's phrase.",
    "Uses for cleaning and versioning, as the posting words it.", "Adds model, tying it to the posting's focus.",
  ]),
  ladder(9, [
    "Wrote a TypeScript CLI that compares ML experiment runs and prints a short summary, with 40 unit tests",
    "Wrote a TypeScript CLI that compares ML experiment runs and prints a short summary, tested with 40 unit tests",
    "Wrote a tested TypeScript CLI that compares ML experiment runs and prints a short summary, with 40 unit tests",
    "Wrote a TypeScript CLI for comparing ML experiment runs, with short summaries and 40 unit tests",
    "Wrote a TypeScript CLI for comparing ML experiments, with clear run summaries and 40 unit tests",
  ], [
    "Light edit, same facts and order.", "Reorders testing to the end.", "Highlights testing, which the posting asks about.",
    "Trims to fit one line.", "Closest to the posting's experiment tooling wording.",
  ]),
  ladder(7, [
    "Built a self-hosted feature store in Go and PostgreSQL that serves features to models over gRPC",
    "Built a self-hosted feature store in Go and PostgreSQL, serving features to models over gRPC",
    "Built a feature store in Go and PostgreSQL that serves features to ML models over gRPC",
    "Built a Go and PostgreSQL feature store that serves features to ML models over gRPC",
    "Built a Go and PostgreSQL feature store that serves features to ML models through a gRPC API",
  ], [
    "Light edit, same facts and order.", "Smoother phrasing, same meaning.", "Says ML models, the posting's term.",
    "Leads with the stack, as the posting does.", "Mentions a gRPC API, the posting's wording.",
  ]),
];

// The bullet says classifier; "language model" claims more than it supports, so the claim check fails.
T2[0].ladder[4] = { ...T2[0].ladder[4], text: T2[0].original, why: "kept your original", guard: { ok: true, new_tokens: [], claim_ok: false, reasons: ["claim_check"] } };

const mkT = (bullets: TailoredBullet[], h: number, status: Tailoring["status"] = "ready"): Tailoring => ({
  model: "gemini-2.5-flash", status, bullets, created_at: hoursAgo(h),
});

export const SAMPLE_TAILORINGS: Record<string, Tailoring> = {
  [eventId(0)]: mkT(T0, 2),
  [eventId(1)]: mkT(T1, 5),
  [eventId(2)]: mkT(T2, 18),
  [eventId(3)]: mkT([], 1, "pending"),
};
