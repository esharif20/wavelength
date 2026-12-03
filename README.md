# Wavelength

Two Radars on one distributed matching engine. **Job Radar** is the first: it watches tech job boards, matches new postings to your CV, and tailors your CV bullets for the ones you shortlist. **Research Radar** is the second (below).

## Job Radar

- **Finds jobs for you.** A Scheduler tick polls Greenhouse, Lever, Ashby, the Workable UK feed and HN "Who is hiring"; each posting is cleaned, deduplicated and matched against your CV and target role with hard rules (seniority, country, visa, field) applied before scoring.
- **Shows why.** Each match in the inbox carries its score, the exact contribution of each dial (your CV, your target role, each job Concept), which of the job's requirements your CV bullets cover, and how long the posting took to reach you.
- **Tailors, safely.** Shortlist a job and Gemini (on Vertex AI) writes a five-step Me ↔ Job ladder for your top bullets in the background. A truth guard rejects new numbers, tools and names, and the PDF is compiled from your own `.tex` by an isolated LaTeX service. Your CV is private and deletable.

Live: the deployed site at https://wavelength-es01.web.app serves Research Radar today; Job Radar is not deployed to it yet (cloud deploy waits on a measured cold search, see [docs/results.md](docs/results.md#not-measured-yet)). Everything below runs locally.

### One path, and what the 2026-12-03 push added

1. **Add a job.** One box on Jobs takes a job link or the pasted ad. Greenhouse, Lever, Ashby and Workable links are read through each board's public API (a fixed host list; the pasted URL itself is never fetched). Any other link, such as LinkedIn or Trackr, is stored and the pasted text supplies the ad. A bookmarklet (Profile > More) and the Android share sheet open the same box. The job opens straight in Tailor.
2. **Inbox.** Jobs posted in the last 30 days by the posting's own date, with your hard rules on. **Role types** are an allow-list (internship, placement, graduate, junior, unstated; graduate by default). **Own spokes:** type any phrase and it becomes a direction on the Dials radar; dragging any spoke re-ranks the inbox and search in the browser with no request, and saves on release.
3. **Tailor.** The centre is your compiled PDF, with Download PDF, Download .tex and Mark applied. A requirement spider picks among the already-checked ladder steps; no model call on drag.
4. **Cover letter.** Copy one packet (your saved prompt, your example letter as style only, your CV, the ad and what we hold on the company) and paste it into your own Claude or ChatGPT; the packet is built in the browser and goes nowhere else. Paste the finished letter back: one Gemini call checks every sentence against your CV and the ad and lists the ones they do not back. Then open a copy of your Google Docs template and paste it formatted (no Google permission). The in-app writer is still there and uses the same prompt and example for style only.
5. **Market: what to learn next.** Skills ranked by how many near-miss jobs (within 0.08 of your bar) would clear it if your CV had a bullet naming that skill, minus picks that would drop, with the jobs it lifts.
6. **Vs LinkedIn and Trackr.** Forward your LinkedIn alert emails (Gmail Apps Script) and capture Trackr jobs by hand. Each becomes a *sighting*: did Wavelength have the job first, and by how long. Alert jobs that pass your rules reach you even below the bar, in a "From LinkedIn" group that never pushes. Companies a baseline showed and we missed get their public ATS board probed and, if found, followed (learned boards) and polled every 5 minutes with conditional GETs.

**Three loops, one number each.**
- *First to know:* lead over LinkedIn alerts and captures (median and p90), counting only jobs posted after our first sweep of that source.
- *Right for you:* kept / shown, and the wrong-level rate (skip reasons feed a labelled set with a held-out part).
- *Never invents:* fabrications caught and honest rewrites wrongly refused; every refusal and correction joins the set (kept in private storage, never in repo fixtures).

**Replay-diff rule.** No ranking, rule, prompt or model change ships without a replay diff in its hand-off: the top 20 before and after on a fixed fictional profile, plus counts. UI-only changes are exempt.

### 30-second demo (mock data, no backend)

The mock build uses made-up companies and a made-up CV, so it shows the whole UI with nothing private.

```sh
cd web && npm install && npm run dev      # then open the URL it prints, with /mock.html?as=owner#/jobs
```

1. **Jobs.** The left list is today's top picks (up to 8 a day, filter by 24 h, 3 days, 7 days). Each card says "first seen 3 h ago, reached you in 3.7 s".
2. **Why.** Select a job: the right panel splits the score into your CV, your target role and each Concept, and shows the margin over your bar.
3. **Fit to your CV.** Switch tabs to see each requirement joined to the CV bullet that covers it, and the ones nothing covers.
4. **Tailor.** Drag the Me ↔ Job slider over five steps per bullet (instant, no network); added facts are flagged, then accept a step or keep your original.
5. **Trip and event log.** Replay the posting's measured route from the board to your inbox, with each hop's time.
6. **Search and Market.** Search recent postings with your dials, including jobs that never reached you and the rule or bar gap that stopped them; the Market panel ranks skills by how many companies ask for them and whether your CV covers each.

### Screenshots

Mock build, 1440 px wide. Light, then dark.

| Job workbench: tailor | Fit to your CV | Search and market |
|---|---|---|
| ![Tailor editor in light theme](docs/img/job-tailor-light.png) | ![Fit to your CV in light theme](docs/img/job-fit-light.png) | ![Search and market in light theme](docs/img/job-search-market-light.png) |
| ![Tailor editor in dark theme](docs/img/job-tailor-dark.png) | ![Fit to your CV in dark theme](docs/img/job-fit-dark.png) | ![Search and market in dark theme](docs/img/job-search-market-dark.png) |

### How Job Radar is built

![Job Radar architecture: sources to Events, matching on the shared shards, and the tailor path](docs/architecture/07-job-radar.svg)

Each distributed piece, in plain words. "Measured" means a number in [docs/results.md](docs/results.md); otherwise it says not measured.

- **Pub/Sub topics and their consumers.** `events.raw` is consumed by the embedder, which writes vectors and publishes `events.embedded`. That topic has two consumers: the router (matching) and the api (job vector store for search). The router publishes `matches`, consumed by the api's delivery writer. `tailor.requests` is consumed by the tailor. Push delivery is at-least-once with a dead-letter topic (`matches.dlq`, `tailor.dlq`) after 5 attempts. So a slow stage never blocks the one before it.
- **Semantic matching.** A job and your profile are 384-d bge-small vectors; the score is cosine similarity against your steered vector (CV and target role mixed by the Stretch dial, then moved by job Concepts). Language work (parsing, rewriting) is left to Gemini; vectors only match, rank and explain. Measured: bullet-mean scores on a real CV against 511 live UK jobs (p50 0.674, p90 0.721) set the default bar at 0.69.
- **Shards, replicas and bounded-load placement.** Profiles are hash-sharded into 12 shards, each held by 2 of 3 matchers. Plain rendezvous hashing gave the matchers 10, 10 and 4 replicas; bounded-load placement caps each at ceil(12 x 2 / 3) = 8, so 8 / 8 / 8 (asserted by a Go test). Adding a 4th matcher moves at most 8 replicas.
- **Hedging and failover.** The router calls one replica per shard in parallel with a deadline, hedges to the other replica after a delay, and fails over on error. A route is marked degraded only if both replicas of a shard fail. Measured locally: with matcher-1 stopped, no Delivery was lost (`make e2e`). Latency under failure on the cloud: not measured.
- **Idempotent delivery.** A Delivery is written create-if-absent on `{sub}__{event}`, and an Event's id is a hash of its canonical key, stable across edits, so redelivery and the same job from two sources both collapse to one.
- **Index versions.** Changing a dial or your target role writes a new index version; the next Event is matched against it, and each Delivery records the version it used. Matchers reload lazily.
- **Scheduler ticks.** Cloud Scheduler calls `POST /tick` every 15 minutes; ingest polls only sources that are due, one second apart per host, and a 304 writes nothing. Between ticks nothing runs. Measured on Cloud Run: the first full pass of 81 boards took 4 ticks (each under the 4-minute budget) and published 12,205 jobs with no dead letters; later ticks fetch only changed boards, so the interval stays at 15 minutes. One tick runs at a time (a Firestore lease), and a second ingest instance serves Lab replays during a tick.
- **Windowed signal join.** Funding (Sifted/UKTN RSS; Companies House once a key is set), YC launches, GitHub org activity spikes and first-engineering-post signals travel on their own `signals` topic. A 30-day join per company emits one `hiring_soon` per window when two different signal types land, delivered only to people watching that company (keeping or shortlisting a job watches its company).
- **Scale to zero.** Every Cloud Run service has min instances 0, and Firebase Hosting serves the web app, so idle cost is storage only. Measured: the Briefing GPU service now loads its weights in about 1.3 s (it was 81 s when weights were memory-mapped over the GCS mount); a full cold start is about 70 s.

- **Push to your devices.** The installable web app gets an FCM push only when the delivery writer's create-if-absent actually created the Delivery, so a redelivered match never buzzes twice. Triggers: an above-bar job inside the daily cap, likely hiring soon, tailoring ready, and a kept job closing within 24 h.

#### What the distribution buys one user, honestly

- **Real for one person:** queues absorb flaky job boards and a 12k-job backfill without losing or blocking anything; work happens while you are away (jobs arrive in seconds and tailoring is done before you open them); each service sleeps on its own, so the heavy model and LaTeX only wake when used and idle cost is storage; LaTeX runs in its own IAM-only sandbox; idempotent writes mean retries never double-deliver, double-charge Gemini or double-buzz.
- **Not yet earning its keep:** the 3 sharded, replicated matchers. They exist so one job can be matched against many people's profiles at once. With one user a single matcher would be as fast; they cost nothing while asleep. They become the point if the Radar is shared (for example with a university society).
- **Privacy note:** the deadline calendar link is a secret URL; Cloud Run's own request log records request URLs, so rotate the link if you share logs.

Full diagram set: [docs/architecture/README.md](docs/architecture/README.md).

## Research Radar, the second Radar

Same engine, pointed at papers instead of jobs: subscribe to meaning, steer it like a model, and see exactly how each item reached you.

You write a subscription in plain words ("efficient inference for small language models"). Wavelength embeds it,
lets you steer it along eight named Concepts (practical, systems, beginner, substance, open code, efficiency,
security, frontier) with a spider control, and delivers every new arXiv paper, Hacker News story or GitHub release
whose similarity crosses your threshold. Each delivery shows why it matched: the base score plus the exact
contribution of each Concept, the shards and matchers it went through, and the measured time of every hop.
A Briefing writer (Qwen2.5-1.5B) summarises your recent matches, and the same spider steers its activations
while it writes: drag a spoke and the next tokens change.

Live (both Radars): https://wavelength-es01.web.app (services scale to zero, so the first visit wakes them; the Briefing GPU takes about 70 s cold).

### 30-second demo (Research Radar)

1. Open the app. It sends a wake ping, so cold services start while you read (the Network Inspector labels cold starts).
2. Type a subscription and press Save. The Feed fills from the replayed event stream.
3. Drag the "practical" spoke out. The Feed reorders: the replay preview re-scores the last 7 days against the new vector.
4. Click a delivery. "Why this matched" shows, for example, "Matched 0.71 ≥ threshold 0.62" with base and per-Concept contributions that add up to the score.
5. Open the Network Inspector. The delivery animates along its real route with its measured hop times.
6. Start a Briefing, then drag a spoke while it writes. The text is marked at the token where the new weights applied.
7. In the Experiment Lab, start a run with one matcher set to unavailable. The router fails over to the other replica of each shard, and the run reports its recall against exact matching.

### Architecture of the engine

![Wavelength high-level architecture: services, Pub/Sub topics and stores in one GCP project](docs/architecture/01-high-level.svg)

- Ingestion is asynchronous over Pub/Sub (at-least-once; every handler is idempotent, and a delivery is written
  create-if-absent on `{sub_id}__{event_id}`, so redelivery is a no-op).
- Matching is a synchronous scatter-gather: subscriptions are hash-sharded (12 shards) with rendezvous placement on
  2 of 3 matchers. The router calls one replica per shard with a deadline, hedges or fails over to the other, and
  marks a route degraded only if both replicas of a shard fail.
- Steering a subscription writes a new index version; the next event after the PATCH returns is matched against
  the new vector (read-your-writes), and each delivery records the version it used.
- The Briefing adds Σ wᵢ·vᵢ to the residual stream at one decoder layer from a tensor owned by that stream, so
  slider changes apply from the next token and concurrent streams never share weights.

Seven diagrams (high level, ingestion, routing, steering, failure and recovery, GCP deployment, Job Radar) with a legend: [docs/architecture/README.md](docs/architecture/README.md). Full design: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). Terms: [GLOSSARY.md](GLOSSARY.md).

## Results

Every number here is measured; the method is next to it. Anything not yet measured says so.
Details: [docs/results.md](docs/results.md) and `lab/out/results/`.

| Question | Result |
|---|---|
| Local end to end, one matcher stopped | Passed: `make e2e` on the Docker Compose stack loads a fixture index, publishes 3 Events and checks every expected Delivery; it then stops matcher-1 and checks again. No Delivery was lost before or after the stop. |
| Semantic routing, offline (3,000 synthetic subscriptions, P = 16 partitions) | Nearest-k recall vs exact: 56.8% at k = 1, 75.3% at k = 2, 88.3% at k = 4. At k = 2, 94.1% of Events miss at least one match. Lossless bounded pruning skips 0% of partitions. |
| Briefing decode speed, M1 Pro, Qwen2.5-1.5B | PyTorch MPS fp16: 24.6 tok/s with the steering hook, 24.9 without. MLX 4-bit: 64.2 / 75.7. The service end to end with sampling: 17.2-18.0 tok/s. All measured under heavy machine load. |
| Mid-stream steering | Weights sent after token 40 applied at token 42; the text before the switch is identical to an unsteered run. |
| Steering directions | Layer 17 of 28 chosen by a sweep judged with bge-small; 8 Concepts orthogonalised, each calibrated to the largest strength that stays coherent (0.35-0.5 of the residual norm). |
| Experiment Lab runs on the deployed system (latency per hop, msgs/event, worker kill) | pending |
| Steering vs LLM query rewriting | Not established. The local judge (qwen3.5:4b) failed a blind cross-check: it scored 27 of 30 sampled items fully relevant, and agreed with a stronger second judge (Claude) on only 4 of 30 exact grades and 13 of 30 relevant/not calls. Its table is kept in `lab/` but not claimed. See [docs/results.md](docs/results.md#steering-vs-llm-query-rewriting). |
| Briefing on a Cloud Run L4 | pending |
| Job Radar scores, one real CV vs 511 live UK jobs | Bullet-mean cosine median 0.674, 90th percentile 0.721; default bar 0.69; 58% of the top 50 were senior titles. One CV, one day: it shows score scale, not ranking quality. |
| Job lens (activation steering) for tailoring CV bullets, 1.5B model | No benefit: won 0 of 30 relevance comparisons; stronger settings lowered fidelity. Job Radar uses a cloud model for language instead. See [docs/results.md](docs/results.md#steering-spike-a-job-lens-on-the-15b-model). |
| Job Radar tick CPU, cold search at backfill scale, Gemini latency | not measured |

### The negative result: semantic routing doesn't save work here

The original idea was to send each Event only to the matchers whose subscriptions could plausibly match, by
clustering subscriptions and skipping clusters that are provably too far away. On real bge-small embeddings the
lossless version skips nothing: clusters are 25-49° wide and realistic thresholds (cosine 0.66-0.74) sit at 42-49°,
so no Event is far enough from any cluster to rule it out. The lossy version, nearest-k, saves work only by losing
matches: on 3,000 synthetic subscriptions in 16 partitions, querying the 2 nearest partitions (12.5% of the work)
recovers 75.3% of matches, and 94.1% of Events miss at least one. So production routing is hash sharding with 2
replicas per shard, the same shape as the Elasticsearch percolator, and semantic routing stays in the Experiment
Lab as a measured negative result. Method and numbers: [docs/results.md](docs/results.md#semantic-routing).

## What changes at 10× and 1000×

Brute-force cosine over 100k subscriptions takes about 4 ms on one laptop CPU (`.tsf/research/prior-art.md` §7),
so the current design has headroom.

- **10× (tens of thousands of subscriptions, ~10 events/s):** nothing structural. Raise the shard count, keep
  replication at 2, and let matchers scale past one instance once each owns a fixed shard set. The Pub/Sub push
  path and Firestore writes are far below their quotas.
- **1000× (millions of subscriptions, ~1k events/s):** a matcher's shards no longer fit one instance's memory, and
  re-writing whole shard files per PATCH becomes the bottleneck. Changes: quantised vectors (int8) and a SIMD scan;
  per-subscription deltas in a log instead of shard rewrites; a matcher fleet on GKE with stable identities
  instead of one Cloud Run service per matcher; deliveries batched per user; and a fan-out layer (or Firestore
  bundles) because per-delivery listeners stop being cheap. The Briefing moves from one L4 to a batched server
  that applies per-row steering (vLLM forks such as EasySteer do this per request).

## Run it locally

Needs Docker, Go 1.26, uv and Node 20+. On a Mac the Briefing runs natively on the GPU (MPS), because Docker on a
Mac has no GPU.

```sh
make up          # emulators (Pub/Sub, Firestore, GCS) + all services in Docker Compose
make briefing    # the Briefing writer on :8004 (downloads Qwen2.5-1.5B-Instruct, about 3 GB, on first run)
make web         # the web app on :5173
make test        # Go, Python and web tests
make e2e         # end-to-end smoke on the Compose stack, including a stopped matcher
```

Briefing on its own, without the rest of the stack (uses a fixture prompt):

```sh
cd services/briefing
uv run python -m briefing &
uv run python try_ws.py --at 60 --weights practical=0.6
```

## Repository

| Path | What |
|---|---|
| `services/router`, `services/matcher` | Go: scatter-gather routing, hedging, failover; threshold matching |
| `services/api`, `services/ingest` | Go: subscriptions, steering maths, index writer, deliveries, Lab runs; replayer |
| `services/embedder` | Python: bge-small embeddings |
| `services/briefing` | Python: activation-steered Briefing over WebSocket, GPU spend guard |
| `web` | React: Job views (Jobs, Search, Queue, Profile), Research views (Steer, Feed, Network Inspector, Experiment Lab, Briefing) |
| `services/tailor`, `services/latex` | Python: CV parsing, tailoring ladder and truth guard; isolated pdfLaTeX compile |
| `radars` | Radar packs: job Concepts, skills taxonomy, vectors |
| `lab`, `concepts`, `snapshot` | evaluation, curated Concepts, the frozen event snapshot |
| `proto`, `schemas` | the shared contract |
