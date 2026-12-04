# Wavelength: architecture (draft for approval, 2026-12-02)

> Subscribe to meaning, steer it like a model, and see exactly how each item reached you.

Terms are defined in [GLOSSARY.md](../GLOSSARY.md). The research behind each choice is in `.tsf/research/*.md`, and the decision log is in `.tsf/decisions.md`.

## 1. Verdict on the original proposal

**Narrow it, and keep the core.** The research changed four things:

1. **Distribution is a measured experiment, not a necessity.** Brute-force cosine over 100k subscriptions takes about 4 ms on one laptop CPU (prior-art.md §7). DDIA p.37, Hands-On LLMs p.333 and AI Engineering p.509 all say to start simple. So Wavelength ships an *exact single-process matcher* as the baseline and ground truth, and a *partitioned cluster* behind the same interface. The Experiment Lab measures what the cluster saves and what it costs.
2. **The `mean(pos) − mean(neg)` formula is not novel.** Noetive Semantik's `CONTRAST` already does it. What is open: per-Concept **weights**, **visible thresholds**, a per-delivery **Explanation**, and **one Concept steering both matching and generation**.
3. **Activation steering has no published role in retrieval.** It steers the **Briefing writer**, where it is real and visible. It never steers matching. Live mid-stream steering from a spider control is unshipped elsewhere (steering-runtime-and-gcp.md §A2).
4. **Semantic partition routing cannot save work losslessly here, and we measured it.** On real bge-small embeddings, partitions are 25–49° wide, while realistic thresholds (cos 0.66–0.74) sit at 42–49°. The lossless bound therefore skipped **0.0%** of partitions at every P from 4 to 32 (`.tsf/research/pruning-check.md`). Nearest-k is lossy: querying 12.5% of partitions recovers only about 71% of matches, and about 95% of events miss at least one. So the **production design is the industry-standard one**, as with the Elasticsearch percolator, which hits every shard. Subscriptions are **hash-sharded with rendezvous hashing**, each shard is **replicated on 2 matchers**, and the router scatters to one replica per shard, failing over or hedging on deadline. Distribution buys capacity, parallelism and failure isolation, not less fan-out. Semantic routing (nearest-k, bounded) stays in the Experiment Lab as a **published negative result** with the data behind it.

## 2. System at a glance

```mermaid
flowchart LR
  subgraph Sources
    R[Replayer<br/>frozen 30-day snapshot] 
    P[Pollers<br/>arXiv · HN · GitHub releases]
  end
  R & P -->|Event| T1[(Pub/Sub<br/>events.raw)]
  T1 -->|push| E[embedder<br/>Python · bge-small]
  E -->|Event + vector| T2[(Pub/Sub<br/>events.embedded)]
  T2 -->|push| RT[router<br/>Go]
  RT -->|gRPC Match| W0[matcher-0<br/>Go]
  RT -->|gRPC Match| W1[matcher-1<br/>Go]
  RT -->|gRPC Match| W2[matcher-2<br/>Go]
  RT -->|Matches| T3[(Pub/Sub<br/>matches)]
  T3 -->|push| API[api<br/>Go: subscriptions · deliveries · lab]
  API --> FS[(Firestore)]
  API --> GCS[(Cloud Storage<br/>index snapshots · archive)]
  W0 & W1 & W2 -.load snapshot vN.-> GCS
  UI[Web app<br/>Firebase Hosting] -->|REST| API
  FS -.realtime listeners.-> UI
  UI <-->|WebSocket: tokens ↓ weights ↑| B[briefing<br/>Python · Qwen2.5-1.5B · L4 GPU]
  T3 -. dead letters .-> DLQ[(matches.dlq)]
```

**Asynchronous (Pub/Sub, at-least-once):** source → embedder → router → api. Ingestion never waits on matching.
**Synchronous (gRPC, unary, deadline per call):** router → matchers. This is the scatter-gather the experiments measure.
**Realtime to the browser:** Firestore listeners on `deliveries` and `runs`, so Cloud Run doesn't need a fan-out layer. The Briefing uses a WebSocket because sliders go up and tokens come down on one connection.

## 3. Services

| Service | Language | Owns | Scales |
|---|---|---|---|
| `ingest` | Go | Replayer (rate-controlled replay of the frozen snapshot, used by the Lab) and scheduled pollers. Stable `event_id` = hash of (source, source id). Dedupe by `content_hash`. | Cloud Run service (push from `lab.runs`; scheduled pollers planned) |
| `embedder` | Python | bge-small-en-v1.5 (384-d, normalised), one model everywhere. Caches by `content_hash`. Also embeds subscription text and Concept examples for `api`. | Cloud Run, 0→1 |
| `router` | Go | Shard map: S hash shards, each placed on its top-2 matchers by rendezvous hashing (replication factor 2). Default mode `sharded`: scatter to one replica per shard, with a deadline, then fail over or hedge to the other replica. Lab modes: `exact` (single process, ground truth), `nearest-k` and `bounded` (semantic partitions, the measured negative result). Stamps hop times. | Cloud Run, 0→1 |
| `matcher-{0,1,2}` | Go | The subscription vectors of the shards it replicates, in memory. Threshold matching (every match, not top-k). Lazily reloads snapshot vN from GCS when a request carries a newer version. Fault injection (delay / UNAVAILABLE) for the Lab. | 3 separate Cloud Run services, each max 1 instance |
| `api` | Go | Subscriptions and Concepts CRUD, steering maths (steered vector = normalise(base + Σ wᵢ·dᵢ)), index rebuild and version bump, idempotent delivery writer (consumer of `matches`), Lab runs, RSS/Atom. | Cloud Run, 0→1 |
| `briefing` | Python | Activation steering: a forward hook adds Σ wᵢ·vᵢ at one layer from a **per-stream** mutable tensor, so slider changes apply from the next token. Same code on MPS (local) and CUDA L4 (cloud). | Cloud Run GPU, 0→1 |
| `web` | TS/React | Steer · Feed + "why this matched" · Network Inspector · Experiment Lab · Briefing. Visual identity in `.tsf/research/ui-references.md`. | Firebase Hosting |
| `lab` | Python | Offline evaluation: synthetic subscription corpus with exact ground truth, precision/recall/nDCG, recall vs fan-out curves, steering vs query-rewriting (with Ollama as the rewriter). | CLI / Cloud Run job |

Why the matchers are three separate Cloud Run services rather than one service with three instances: Cloud Run load-balances instances anonymously, so a router can't address "the worker that owns partition 5". Separate services give stable addresses for rendezvous hashing. Each service is capped at one instance so its in-memory index can't fork.

## 4. Key flows

**Event → delivery**
1. `ingest` publishes an Event to `events.raw` with `trace.published_at`.
2. `embedder` embeds it (or reuses the cached vector for the same `content_hash`), then publishes to `events.embedded`.
3. `router` calls `Match(vector, index_version, shard_ids)` on one replica per shard, in parallel and with a deadline. If a replica fails or is slow, it retries or hedges on the other replica. It records a **degraded** route only if both replicas of a shard fail; it never pretends to be complete. It publishes `Matches` with the route and hop times.
4. `api` writes `deliveries/{sub_id}__{event_id}` with a create-if-absent check, so redelivery is a no-op (effectively-once: Xu p.205, DDIA p.680). The browser listener shows it within a second.
5. Poison messages go to `matches.dlq` after 5 attempts with exponential backoff.

**Ingest sweep → events (job sources, 2026-12-04)**

Topics as built: `ingest` → `events.raw` → `embedder` → `events.embedded` → `router` → `matches` → `api`; `api` also archives every `events.embedded` vector. Ingest v2 adds `job.upserted`, `job.closed` (for the search index, each with a `.dlq`) and `ingest.dlq`.

1. Cloud Scheduler calls `POST /tick`. The ticker polls each due source (an ATS board, the Workable feed, HN, a `jsonld` careers site, Oracle Cloud HCM, Amazon), oldest first, within a time budget. Calls are spaced per host; HTML sites go through a per-host token bucket (1 page per 2 s), honour robots.txt and send conditional GETs.
2. **Idempotent upsert.** Each posting has a stable id (`event_id` from the canonical key `ats:board:job_id`). Ingest compares its `content_hash` with the stored `events/{id}` doc. It publishes only an opened or edited job, or a one-off `refreshed` card fix. An unchanged job publishes nothing, so the embedder does no repeat work. The stored doc must round-trip every field it is compared on: on 2026-12-04 three were not written, and every poll republished every open job (11,956 of 12,244 events that day).
3. **Search index contract.** An opened or edited job also goes to `job.upserted` with `job_id = sha1(source|board|ats_id)` and ordering key `source|job_ref`. A close goes to `job.closed`.
4. **Closing.** A job closes when 2 complete polls in a row miss it, its own page answers 404/410, or its `validThrough` has passed. Closed Events carry `close_reason`.
5. **Mass-vanish guard.** A complete poll that would remove more than the source's limit (at most 50% of its open jobs) publishes nothing and is held; a parser break never closes a board.
6. **Source health.** Each `ingest_sources/{id}` doc keeps latency, an EWMA success rate, the last good poll, the job count and its change, and the jobs opened and closed per day. After 3 failed polls in a row a breaker skips the source for its interval, doubling up to 24 h; then one trial poll closes or reopens it. The api serves these at `GET /sources/health`, and the Search page's Sweep panel shows them.
7. **Dead letters and backfill.** A failed fetch or parse publishes a DeadLetter to `ingest.dlq`; `POST /dlq/replay` polls those sources again. A poll that published keeps its parsed postings in GCS at `raw/ingest/{source}/{date}/`; `POST /backfill?source=&since=` replays them as incomplete listings, so nothing closes.
8. **Cross-source dedupe.** First, the same canonical key or apply URL within a listing (re-keys). Then a company|title|city SimHash across listings. The first listing to see a job owns it, except that an ATS board takes over a job first seen on a careers site, the Workable feed or HN. Embedding cosine dedupe is not built: vectors exist only after the embedder.
9. **Cost guard.** Each tick reports the events it sends to the embedder and how many a country gate (outside the UK, not remote) or a field gate (`non_tech`) would drop. On 2026-12-04 those were 7,059 and 5,941 of 12,244. Nothing is dropped yet.

**Steer → rematch**
1. The user drags a spoke, and the UI sends `PATCH /subscriptions/{id}` with the weights.
2. `api` recomputes the steered vector. Its shard (rendezvous hash of sub_id) doesn't change. It writes snapshot v(N+1) to GCS and bumps `index/meta.version`.
3. The next router call carries v(N+1). A matcher with an older version reloads before answering. Consistency: **read-your-writes for the next event after the PATCH returns**. Events already in flight may match against vN, and each Delivery records the version it used.
4. **Replay:** `POST /subscriptions/{id}/replay?days=7` re-runs archived event vectors against the new vector in `api` (exact mode), so the feed preview changes immediately.

**Briefing**
1. The browser opens a WebSocket to `briefing` with the subscription id and weights.
2. The service fetches the recent deliveries, builds a prompt and streams tokens.
3. Each `{"weights":…}` frame overwrites the stream's steering tensor, so the next tokens are steered differently. Concept activation vectors are orthogonalised, the total norm is capped, and each Concept has a calibrated max weight.

## 5. Data (Firestore + GCS). Schema needs your approval

| Collection / object | Key | Fields |
|---|---|---|
| `users` | uid | email, allowlisted, created_at |
| `subscriptions` | sub_id | owner_uid, text, weights {concept_id: w}, threshold, base_vector_uri, index_version, created_at, updated_at |
| `concepts` | concept_id | name, positives[], negatives[], embed_dir_uri, act_dir_uri, act_layer, max_weight, curated (bool) |
| `events` | event_id | source, source_id, url, title, summary, published_at, content_hash, embed_model. TTL 30 days |
| `deliveries` | `{sub_id}__{event_id}` | sub_id, event_id, score, threshold, contributions {concept_id: Δscore}, route {mode, partitions[], workers[], degraded}, hops {published, embedded, routed, matched, delivered}, index_version, feedback (+1/−1/null) |
| `runs` | run_id | Lab config (mode, k, rate, faults, partitions) and measured results (p50/p95/p99, msgs/event, recall vs exact, throughput) |
| GCS `index/meta.json` + `index/v{N}/shard-{s}.{f32,ids.json}` | version | shard → matchers placement, subscription vectors by shard (Lab: k-means partitions) |
| GCS `snapshot/` | | frozen events plus precomputed vectors, for reproducible replay |

Retention: events 30 days; deliveries and feedback until the user deletes their subscription (delete cascades to its deliveries).

## 6. Contract (built first, shared by every lane)

- `proto/wavelength/v1/match.proto`: `Matcher.Match(MatchRequest{event_id, vector[384], index_version, shard_ids[], deadline_ms}) → MatchResponse{matches[{sub_id, score}], worker_id, index_version, matched_at, compute_us}`.
- `schemas/event.json`: the Event envelope on Pub/Sub {event_id, source, source_id, url, title, text, published_at, content_hash, vector?, embed_model?, trace{…hop timestamps}}.
- `schemas/matches.json`: {event_id, route, hops, matches[]}.
- The REST surface for `api` is listed in the milestone issues. Error codes are JSON `{code, message}` with codes `not_found`, `forbidden`, `invalid`, `rate_limited`, `stale_index`.

Hop timestamps live in the envelope for the MVP, which is enough for the Inspector. Full OpenTelemetry spans to Cloud Trace (free up to 2.5M spans/month) come later.

## 7. Deployment: Google Cloud with Vercel-speed deploys

- **One command locally:** `make up` runs Docker Compose with the Pub/Sub emulator (supports push, DLQ, retry and ordering), a Firestore emulator, fake GCS, all services, and memory limits. The briefing runs natively on MPS, because Docker on a Mac has no GPU.
- **Push-to-deploy:** GitHub Actions authenticates with Workload Identity Federation (no keys). Each service runs `gcloud run deploy --source`. Firebase Hosting gives a preview URL per PR, the same workflow as Vercel.
- **Region:** europe-west1 (it has L4 GPUs). Everything scales to zero. Artifact Registry has cleanup policies to stay under 0.5 GiB free. Budget alert at £5.
- **Cold starts:** opening the web app sends a `wake` ping to the router, matchers, api and embedder. The Inspector shows cold starts as measured hops. That isn't hidden; it's part of the lesson.
- **Who can do what (approved Q13):** Google sign-in with an allowlist gives saved subscriptions, the Lab and fault injection. Public visitors get a sandbox: one unsaved subscription, the live feed, recorded Lab runs and rate-limited Briefings.

## 8. Cost (estimates; see cost-data-infra.md and steering-runtime-and-gcp.md)

| Item | Monthly |
|---|---|
| Cloud Run CPU services, Pub/Sub, Firestore, GCS, Scheduler (all scale-to-zero, within free tiers) | ~£0 |
| Cloud Run L4 GPU at $0.0001867/s, ~1–3 h of use | ~£1–4 |
| Firebase Hosting (Spark) | £0 |
| **Total** | **~£1–5, capped by the GPU rules in §9** |

## 9. Decisions still open (in round 4)

- **GPU spend rule (money, your call):** max 1 GPU instance, a daily GPU-minute budget enforced by `briefing`, and what the sandbox shows when it runs out.
- **Firestore schema (§5):** approve or change.
- **The Sunday cut line:** see `issues/README.md`.
- **Lead decision (open to veto):** routing is rendezvous hash-sharding with 2 replicas (the default), plus exact, nearest-k and bounded as Lab modes. Changed after the M0 pruning check showed lossless semantic pruning skips 0% on real embeddings.

## 10. Job Radar (M5)

The main product since 2026-12-02: a personal tech-job radar on the same pipeline. New sources (company ATS feeds, Workable UK, HN Who is hiring, pasted jobs) enter `events.raw`; hard rules filter inside the matchers; deliveries to a profile carry requirement-to-bullet fit; shortlisting publishes `tailor.requests`, and the tailor service writes guarded rewrite ladders with Gemini on Vertex AI; an isolated LaTeX service compiles the user's own CV. Schema, contract and the reasons behind each choice: `.tsf/plan.md` (M5) and `.tsf/job-radar-plan.md`.
