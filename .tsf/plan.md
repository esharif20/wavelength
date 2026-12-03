lane go: GH-8 GH-12 GH-14 GH-3 GH-16 GH-25
lane api: GH-6 GH-9 GH-13 GH-24 GH-20
lane ml: GH-5 GH-7 GH-10 GH-11 GH-21
lane brief: GH-2 GH-17 GH-22 (done; README.md + docs/results.md now Lead-owned)
lane web: GH-15 GH-18 GH-19 GH-23 (done)
# (UI-1 redesign landed 4c971ad; lane ui continues in M5 below)
skills web: frontend motion ui-proof
skills ui: frontend motion polish ui-proof
seat ui: lane-builder (owner rejected the last UI as AI slop; design quality is the issue)
seat go: lane-builder (concurrent scatter-gather, hedging/failover, versioned reload)
seat api: lane-builder (auth + allowlist, data deletion cascade, idempotent delivery)
seat brief: lane-builder (activation steering hooks, GPU spend guard = money)
review: GH-20 GH-9 GH-12

# Wavelength build plan (approved 2026-12-02, deadline Sun 2026-12-06 morning)

Read first: docs/ARCHITECTURE.md (design), GLOSSARY.md (terms, use them in code names), issues/README.md (milestones, cut line).
Research you may need: .tsf/research/ui-references.md (web), steering-runtime-and-gcp.md (brief), cost-data-infra.md (brief, ml), pruning-check.md (go, ml), books.md.
Scaffold already on main (GH-1): proto/, gen/go (generated, run `make proto` after proto edits, Lead-owned), schemas/, docker-compose.yml, deploy/local/pubsub-init.sh, Makefile, go.work, services/*/go.mod.
Shared files owned by the Lead: proto/**, gen/**, schemas/**, go.work, Makefile, docker-compose.yml, .gitignore. Need a change? Send the Lead one line; do not edit them. Exception: lane go may edit docker-compose.yml and Makefile from GH-16 on.
GCP prerequisite (person, in progress): gcloud + firebase CLI + project with billing. GH-3 and GH-16 are blocked until the Lead says it's ready; skip ahead and come back.
Budget: hard ceiling £5/month total.

## Lanes: files owned (globs)

- go: services/router/**, services/matcher/**, deploy/** (except deploy/local/pubsub-init.sh), .github/**, firebase.json, .firebaserc, firestore.rules, firestore.indexes.json
- api: services/api/**, services/ingest/**
- ml: services/embedder/**, lab/**, concepts/**, snapshot/**
- brief: services/briefing/**, README.md, docs/** (except docs/ARCHITECTURE.md and docs/architecture/** which stay Lead-owned; add docs/adr/*, docs/results.md)
- web: web/**, docs/architecture/** (diagrams job, .tsf/research/diagram-brief.md)

## Shared contract

### Ports and env (local)
api :8000, embedder :8001, router :8002, ingest :8003, briefing :8004, matchers gRPC :9000 each, web :5173.
Env from compose: PUBSUB_EMULATOR_HOST, FIRESTORE_EMULATOR_HOST, STORAGE_EMULATOR_HOST, GOOGLE_CLOUD_PROJECT=wavelength-local, GCS_BUCKET=wavelength-local, AUTH_MODE=dev|firebase, MATCHERS="matcher-0=host:9000,...", WORKER_ID, EMBEDDER_URL.
Every service: GET /healthz → 200 {"ok":true}; reads PORT env (Cloud Run) with the default above.

### Pub/Sub (topics created by deploy/local/pubsub-init.sh)
events.raw → push embedder:8001/push · events.embedded → push router:8002/push · matches → push api:8000/push/matches (DLQ matches.dlq after 5 attempts, backoff 1s..30s) · lab.runs → push ingest:8003/push/lab-run.
Push body is the standard {"message":{"data":base64(JSON),"messageId":...},"subscription":...}. Return 2xx to ack; 5xx to retry. Handlers must be idempotent.
Payloads: schemas/event.json (Event), schemas/matches.json (Matches). lab.runs payload: {"run_id","mode","k","rate_per_s","count"}.

### gRPC
proto/wavelength/v1/match.proto, Go package github.com/esharif20/wavelength/gen/go/wavelength/v1 (wavelengthv1). Router sets a per-call deadline (default 150 ms). Matcher returns codes.Unavailable when fault KIND_UNAVAILABLE is set.

### Index snapshot (GCS bucket $GCS_BUCKET; written by api, read by router + matchers)
- index/meta.json: {"version":N,"dim":384,"embed_model":"bge-small-en-v1.5","shards":S,"replication":2,"workers":["matcher-0","matcher-1","matcher-2"],"placement":{"0":["matcher-2","matcher-0"],...},"shard_files":{"0":"index/v12/shard-0",...},"created_at":RFC3339}
- <shard_file>.f32: row-major little-endian float32, n×384, unit-normalised steered vectors.
- <shard_file>.ids.json: [{"sub_id":"...","threshold":0.7}, ...] same row order.
- Shard of a subscription: fnv1a64(sub_id) % S, S=12. Placement: rendezvous, i.e. for each shard rank workers by fnv1a64(fmt.Sprintf("%d:%s", shard, worker)) descending, take the top 2. Go package services/api/internal/index owns writing; router and matchers each implement the read side (copy the 40-line reader, don't import across modules).
- Version bump writes only changed shard files (new path under index/v{N+1}/) and then meta.json last. Readers that see a request with index_version > theirs reload meta + changed shard files before answering.
- Lab-only: index/partitions.json written by the ml lane's tooling for nearest-k/bounded modes: {"version":N,"P":16,"centroids":[[...]],"radii_rad":[...],"min_threshold":[...],"members":{"0":["sub_id",...]}} (router reads it; computed against the same index version).

### Steering maths (golden vectors in concepts/golden.json from GH-10; Go in api must match to 1e-5)
d_i = normalize(mean(E(positives_i)) − mean(E(negatives_i))) stored as concepts/vectors/{id}.embed.f32 (384 float32 LE).
steered = (base + Σ w_i·d_i) / ‖base + Σ w_i·d_i‖, base = E(subscription text), w_i ∈ [−max_weight_i, +max_weight_i].
Explanation: score = e·steered = e·base/Z + Σ_i (w_i · e·d_i / Z), Z = ‖base + Σ w_i d_i‖. contributions[i] = w_i·(e·d_i)/Z, plus "base" = e·base/Z. These add exactly to the score.
concepts/curated.json: [{"id":"practical","name":"Practical implementation","description":"...","positives":[≥12 texts],"negatives":[≥12 texts],"max_weight":0.6}, ...] (8 Concepts).
Activation vectors (GH-17): concepts/vectors/{id}.act.qwen2.5-1.5b.L{layer}.f32 (hidden_size float32 LE).

### Embedder HTTP
POST /embed {"texts":[...]} → {"model":"bge-small-en-v1.5","dim":384,"vectors":[[...]]} (unit-normalised). POST /push (Pub/Sub). Cache key content_hash; cache pre-seeded from snapshot/vectors.

### api REST (JSON; errors {"code","message"} with code ∈ not_found|forbidden|unauthenticated|invalid|rate_limited|stale_index)
Auth: Authorization: Bearer <Firebase ID token> (AUTH_MODE=firebase) or X-Dev-User: <uid> (AUTH_MODE=dev). Sandbox: X-Sandbox-Token.
- POST /wake → 204 (pings embedder, router, matchers)
- GET /concepts → [{id,name,description,max_weight}]
- GET /subscriptions · POST /subscriptions {text, threshold?=0.62, weights?} → Subscription
- GET|PATCH|DELETE /subscriptions/{id}. PATCH {text?, threshold?, weights?} → {subscription, index_version}. DELETE cascades to its deliveries.
- POST /subscriptions/{id}/replay?days=7 → {matches:[{event, score, contributions}]} (preview, exact mode over the archive, not persisted)
- GET /subscriptions/{id}/deliveries?limit=50 → [Delivery]
- POST /deliveries/{delivery_id}/feedback {value: 1|-1|0}
- POST /sandbox → {subscription, token} (ephemeral sub, 1 h TTL, not saved in `subscriptions`)
- POST /lab/runs {mode, k?, rate_per_s, count, faults?: {"matcher-1":{"kind":"delay|unavailable|none","delay_ms":100}}} (allowlist) → Run · GET /lab/runs · GET /lab/runs/{id}
- POST /admin/faults {worker, kind, delay_ms} (allowlist) · POST /admin/load-synthetic (allowlist; loads lab/out/synthetic-subs into the index, owner "synthetic", not Firestore)
- POST /push/matches (Pub/Sub)
Subscription = {id, owner_uid, text, threshold, weights{}, index_version, created_at, updated_at}
Delivery = Firestore deliveries doc (below).

### Firestore (approved schema; ARCHITECTURE §5)
users/{uid} {email, allowlisted, created_at} · subscriptions/{sub_id} {owner_uid, text, weights, threshold, base_vector_uri, index_version, created_at, updated_at} · concepts/{id} (mirror of curated.json, optional) · events/{event_id} {source, source_id, url, title, summary, published_at, content_hash, embed_model, vector_uri, expires_at (TTL 30 d)} · deliveries/{sub_id}__{event_id} {sub_id, owner_uid, event_id, event{title,url,source,published_at}, score, threshold, contributions{base, concept_id: Δ}, route{mode, shards, calls, degraded}, hops{published, embedded, routed, matched, delivered}, index_version, feedback, sandbox?, expires_at?} · runs/{run_id} {config, status: pending|running|done, started_at, finished_at, results{events, p50_ms, p95_ms, p99_ms, msgs_per_event, recall_vs_exact, throughput_per_s, degraded_events, per_hop_ms{...}}}
The web app reads deliveries (where owner_uid == me, or sub_id == X and sandbox == true) and runs (ordered by started_at desc; api sets started_at when it creates the run) via Firestore listeners; firestore.rules (lane brief) allow owner reads, public reads of sandbox == true deliveries (random sub ids, 1 h TTL via expires_at), and public reads of runs. Hop timestamps are RFC3339Nano strings.

### Briefing WebSocket (ws://:8004/ws)
client→server: {"type":"start","sub_id","weights":{concept_id: w},"max_tokens":300} then any number of {"type":"weights","weights":{...}} and {"type":"stop"}.
server→client: {"type":"token","text":"...","i":n} · {"type":"weights_applied","at_token":n} · {"type":"done","tokens":n,"tok_per_s":x} · {"type":"budget","remaining_s":x} · {"type":"error","code","message"}.
budget_exhausted error frames carry "text": the last cached briefing (optional). Weights apply from the next token (per-stream tensor; never global state). GPU guard: ≤10 GPU-min/day and ≤180 GPU-min/month (Firestore counter), max 1 instance, sandbox 3 briefings/visitor/day; when spent, send error code budget_exhausted plus the last cached briefing text.

## Issues: acceptance and verify

GH-8 (go) router exact mode + matcher service. Matcher: loads meta + its placed shards from GCS at start, threshold matching over requested shards (every match, not top-k), lazy reload on newer index_version, Health, hop timestamps; table test on a tiny index. Router: /push consumes events.embedded, mode exact (router loads all shards, scans in-process) publishes Matches with trace.routed_at/matched_at. Verify: `cd services/matcher && go test ./... && cd ../router && go test ./...`
GH-12 (go) sharded mode: placement from meta.json, scatter to the primary replica of each shard in parallel with deadline, on timeout/unavailable fail over to the second replica, hedge after p95-based delay (start: 50 ms) to the other replica, first answer wins; route.calls records each call; degraded only if both replicas of a shard fail. Lab modes broadcast (all workers, all their shards), nearest-k and bounded (read index/partitions.json). Each Lab-run event also computes exact in-process and sets exact_count + recall_vs_exact. Tests: fake matchers with injected delay/failure; killing one matcher keeps recall 1.0. Verify: `cd services/router && go test ./...`
GH-14 (go) fault injection: SetFault on matcher (delay, unavailable, none); router exposes POST /admin/faults → forwards to the worker; Lab run faults applied at run start and cleared at the end. Verify: `cd services/matcher && go test ./... -run Fault && cd ../router && go test ./... -run Fault`

GH-6 (api) ingest replayer (Go, services/ingest): reads snapshot/events.jsonl (from GH-5; until then a 20-line fixture in its testdata), publishes Events to events.raw at rate_per_s with stable event_id (sha256(source:source_id)[:16]) and trace.published_at; /push/lab-run runs a Lab replay with run{} set; POST /replay {rate_per_s, count} for demos; dedupe by content_hash per run. Verify: `cd services/ingest && go test ./...`
GH-9 (api) api service core: subscriptions CRUD (Firestore), steered vector via embedder /embed + concepts vectors, index writer (services/api/internal/index: shard, placement, meta-last write, version bump), /push/matches writes deliveries with create-if-absent on {sub}__{event} (redelivery = no-op, test it), contributions per the steering maths, hops.delivered, DLQ semantics via 5xx only for transient errors; DELETE subscription removes its deliveries and index entry. Golden test vs concepts/golden.json. Verify: `cd services/api && go test ./...`
GH-13 (api) steer → rematch: PATCH recomputes steered vector, writes index v(N+1); read-your-writes test (the next event after PATCH returns matches against the new vector); replay endpoint (exact over last N days of archived event vectors). Verify: `cd services/api && go test ./... -run 'Steer|Replay'`
GH-24 (api) Lab runs: POST /lab/runs writes runs/{id} pending, applies faults via router /admin/faults, publishes lab.runs; /push/matches aggregates Lab-run Matches into runs/{id}.results (latency histograms, not averaged percentiles; msgs_per_event = len(route.calls); recall_vs_exact mean; degraded count); status done after count events. Verify: `cd services/api && go test ./... -run Lab`
GH-20 (api) auth: AUTH_MODE=firebase verifies Firebase ID tokens (firebase admin SDK), allowlist from users/{uid}.allowlisted, ownership checks on every subscription route, Lab/admin routes allowlist-only, /sandbox issues a signed token (HMAC, 1 h) bound to one ephemeral subscription, rate limits (sandbox: 10 PATCH/min, 1 sandbox/IP/10 min). Tests for every route's 401/403. Verify: `cd services/api && go test ./... -run 'Auth|Sandbox'`

GH-5 (ml) frozen snapshot: script lab/snapshot.py builds snapshot/events.jsonl (Events per schemas/event.json, ~30 days: arXiv cs.LG/cs.CL/cs.DC via the API at ≤1 req/3 s, HN top/show stories via the Algolia or Firebase API, GitHub releases of ~40 curated AI/infra repos listed in lab/repos.txt, unauthenticated or GITHUB_TOKEN) and snapshot/vectors.f32 + snapshot/vectors.ids.json (bge-small, row order = events.jsonl). Commit the snapshot if under ~40 MB, else commit a 3-day slice and document the rebuild command. Verify: `cd lab && uv run pytest -q tests/test_snapshot.py`
GH-7 (ml) embedder service (Python, FastAPI, sentence-transformers or ONNX, bge-small-en-v1.5): POST /embed, POST /push (events.raw → events.embedded with vector, embed_model, trace.embedded_at), content_hash cache pre-seeded from snapshot vectors, Dockerfile under 1 GB image if possible (CPU torch wheels). Verify: `cd services/embedder && uv run pytest -q`
GH-10 (ml) Concepts: concepts/curated.json (8 Concepts relevant to AI/infra engineering readers, e.g. practical vs theoretical, systems vs modelling, beginner vs expert, hype vs substance, open-source code vs paper-only, hardware/efficiency, security, research frontier vs production; ≥12 positives and ≥12 negatives each), lab/concepts.py writes concepts/vectors/*.embed.f32 and concepts/golden.json (base vector, weights, steered vector, an event vector, expected score and contributions). Verify: `cd lab && uv run pytest -q tests/test_concepts.py`
GH-11 (ml) Lab ground truth: lab/synthetic.py builds lab/out/synthetic-subs.{f32,ids.json} (3k and 10k sizes, thresholds per pruning-check method) and lab/partitions.py writes index/partitions.json-compatible output for nearest-k/bounded; lab/metrics.py precision/recall/nDCG vs exact sets. Verify: `cd lab && uv run pytest -q tests/test_synthetic.py tests/test_metrics.py`
GH-21 (ml) Benchmarks and evaluation: lab/bench.py drives Lab runs through the api (or reads runs/) and writes docs-ready tables + charts to lab/out/results/: recall vs fan-out per mode, p50/p95/p99 per hop, worker-kill experiment, steering vs LLM query rewriting (Ollama qwen3.5:4b as the rewriter) on a small hand-labelled set (lab/labels/*.jsonl, label ~100 items for 3 subscriptions; mark it as the author's labels). Never invent numbers. Verify: `cd lab && uv run pytest -q tests/test_bench.py`

GH-2 (brief) speed spike: services/briefing/spike.py, Qwen2.5-1.5B-Instruct on MPS, forward hook adding a mutable steering tensor at one residual layer; measure tok/s with and without the hook, and mid-stream weight change visible; write results to docs/results.md "Briefing speed". If < 20 tok/s, try MLX (mlx-lm) and record both. Verify: `cd services/briefing && uv run python spike.py --tokens 100`
GH-17 (brief) briefing service: lab-quality activation directions for the 8 curated Concepts (mean-diff over contrastive prompts at layer chosen by a small sweep; orthogonalise; cap total norm; calibrate max per Concept so text stays coherent), WebSocket protocol above, per-stream steering, prompt built from the subscription's recent deliveries (Firestore) with a fallback fixture, GPU guard. Tests with a tiny model (sshleifer/tiny-gpt2 or similar) for protocol + per-stream isolation. Verify: `cd services/briefing && uv run pytest -q`
GH-3 (brief) GCP walking skeleton (blocked on person's GCP setup): deploy/ scripts + .github/workflows/deploy.yml with Workload Identity Federation; one service on Cloud Run reachable over gRPC/HTTP2; Firebase Hosting with PR preview channels; an L4 hello on Cloud Run GPU to confirm quota + cold start (record in docs/results.md); Artifact Registry cleanup policy; budget alert £5. Verify: `bash deploy/smoke.sh` (curls the deployed /healthz endpoints)
GH-16 (brief) full deploy: every service on Cloud Run (europe-west1, scale to zero; matchers as 3 services max-instances 1; briefing on L4 max 1), Pub/Sub topics + push subscriptions with OIDC auth, Firestore rules + TTL policies, GCS bucket, Firebase Hosting for web, secrets in Secret Manager. Verify: `bash deploy/smoke.sh --full`
GH-22 (brief) README: what it is, live link, 30-second demo script, architecture diagram (from ARCHITECTURE), measured results from lab/out/results and docs/results.md only, the negative result on semantic routing, "what changes at 10× and 1000×", local quickstart (`make up`, `make briefing`, `make web`). Verify: `test -s README.md && grep -q "make up" README.md`

GH-15 (web) shell + visual identity + Steer + Feed: Vite + React + TS + Tailwind v4, palette/type from .tsf/research/ui-references.md (#E9ECE7 / #0F1412, vermilion #E8431F for matches, Schibsted Grotesk + Geist Mono), single-screen workbench layout; radar control with 8 Concept spokes (drag, keyboard accessible) → PATCH weights (debounced 150 ms); live feed via Firestore listener (emulator locally) with "why this matched" panel showing base + per-Concept contributions vs threshold, route and hop timings; replay preview. Mock api via MSW in tests. Verify: `cd web && npm test -- --run && npm run build`
GH-18 (web) Network Inspector + Experiment Lab: inspector draws the real services and animates each delivery along its route using its measured hops (no invented timings; label cold starts); Lab form (mode, k, rate, count, faults) → POST /lab/runs, live run status, charts (uPlot) of p50/p95/p99, msgs/event, recall vs exact, and recorded runs for public visitors. Verify: `cd web && npm test -- --run && npm run build`
GH-19 (web) Briefing panel: WebSocket client per the protocol, tokens stream in, spider drags send weights mid-stream, mark where weights changed in the text (weights_applied.at_token), budget/error states. Verify: `cd web && npm test -- --run`
GH-23 (web) sign-in + sandbox: Firebase Auth Google sign-in button, allowlisted vs public views, public visitors get POST /sandbox flow, recorded Lab runs, budget notices. Verify: `cd web && npm test -- --run && npm run build`

## Code map
Greenfield. Existing: proto/wavelength/v1/match.proto (Matcher: Match, Health, SetFault), gen/go/wavelength/v1/{match.pb.go, match_grpc.pb.go} (wavelengthv1.NewMatcherClient, RegisterMatcherServer, UnimplementedMatcherServer), schemas/event.json, schemas/matches.json, docker-compose.yml (all services, emulators), deploy/local/pubsub-init.sh, Makefile (up, down, proto, test, briefing, web), go.work, services/{router,matcher,api,ingest}/go.mod (replace gen/go => ../../gen/go).
Go Dockerfiles build from the repo root context: COPY go.work gen/ services/<svc>/ then `go build ./services/<svc>`. Python services: uv projects (pyproject.toml + uv.lock), FastAPI + uvicorn.

structure:
- Each service is one deployable with main wiring in cmd-free main.go (Go) or app.py (Python); logic lives in internal/<area> packages (Go) or modules (Python) with explicit inputs and returned structs, no package-level mutable state except the steering tensor registry keyed by stream id.
- Pub/Sub push handlers are thin: decode → call one service function → map errors to 2xx (permanent, logged) or 5xx (transient, retried).
- Shared maths (steering, rendezvous, shard id) is specified once in this plan and has golden tests in each language; never import across service modules.
- Use the GLOSSARY names in code: Event, Subscription, Concept, Weight, Match, Threshold, Delivery, Explanation, Briefing, Feed, shard, replica.
- No speculative options: build what the issue says, configuration via env with the defaults above.
prose:
- Commit messages: imperative subject under 72 chars naming the issue, e.g. "GH-12 Hedge matcher calls after 50 ms and fail over on Unavailable"; body says what changed and how it was tested.
- README and docs/results.md state measured numbers with how they were measured; anything not measured says "not measured". No adjectives standing in for numbers.
- Comments explain why (the invariant or trade-off), not what the next line does. No em dashes.
- UI copy is plain and specific: "Matched 0.71 ≥ threshold 0.62", not "Great match!".
- Plain words: use, not utilize/leverage; is, not serves as.

GH-25 (go) local end-to-end smoke: `make e2e` runs deploy/local/e2e.sh: compose up, wait for healthz, load a fixture index, publish 3 fixture Events to events.raw, assert deliveries in the Firestore emulator carry route + hops, kill matcher-1 and assert no lost matches. Verify: `make e2e`

## Machine limits (16 GB M1 Pro; added after swap filled on 2026-12-02)
- At most 4 builder sessions at once (Claude sessions are ~200 MB each); the binding limit is heavy local jobs below.
- Only one lane at a time runs a heavy local job: the compose stack, the Briefing model on MPS, or an Ollama model. Stop it (`make down`, Ctrl-C the briefing, `ollama stop <model>`) as soon as the run is done.
- Docker Desktop is capped at 5 GiB RAM + 1 GiB swap; compose services keep their mem_limit.
- Ollama keeps at most 1 model loaded and unloads it after 2 minutes idle.

# M5 Job Radar (approved 2026-12-02: schema + CV rule + frozen slice; Gemini only). Product brief: .tsf/job-radar-plan.md
Research to read only when an issue points at it: .tsf/research/job-sources.md, repos-to-steal.md, steering-spike.md, ui-redesign.md.

lane jobs: JR-1 JR-2 JR-3 JR-4 JR-15 JR-16 JR-21 JR-18 JR-19 JR-20 JR-17 JR-9a JR-20b JR-22 JR-29 JR-26 JR-27
lane profile: JR-5 JR-8 JR-6 JR-7 JR-9 JR-24
lane ui: UI-1 (done) JR-10 JR-11 JR-12 JR-13 JR-14 JR-23
lane ui2: JR-28 JR-25
skills ui2: frontend motion
seat ui2: lane-builder-standard (panels and a writer screen inside an established design system)
review: JR-5 JR-8 JR-9
skills jobs: backend
skills profile: backend
seat jobs: lane-builder (dedupe/lifecycle idempotency, routing filter)
seat profile: lane-builder (CV data deletion, isolated LaTeX compile = security, truth guard)
Lead owns: deploy/**, docker-compose.yml, deploy/local/pubsub-init.sh, firestore.rules, README.md, docs/**, GLOSSARY.md, schemas/** (lanes ask the Lead for changes; say what you need in your ready line).

## M5 files owned
- jobs: services/ingest/**, services/router/**, services/matcher/**, proto/**, gen/**, radars/**, seed/**, services/api/internal/index/** (placement), deploy/**, docker-compose.yml, deploy/local/** (moved from Lead 2026-12-03)
- profile: services/api/**, services/tailor/** (new, Python), services/latex/** (new)
- ui: web/** except the ui2 paths
- ui2 (added 2026-12-03 to unblock the UI queue): web/src/components/whatif/**, web/src/components/taste/**, web/src/components/cover/**, web/src/lib/whatif.ts, web/src/lib/cover.ts and their tests. Exports components; lane ui mounts them (one route/tab line each). Reuses existing tokens, components and, for JR-25, lane ui's stream component from JR-23 (import, don't edit).

## M5 shared contract
Ports: tailor 8005, latex 8006. New topic tailor.requests → push tailor:8005/push/tailor (DLQ tailor.dlq, 5 attempts). Gemini: Vertex AI only (GOOGLE_CLOUD_PROJECT, VERTEX_LOCATION=europe-west1, GEMINI_MODEL=gemini-3.8-flash (2.5-flash retired 2026-10-20; check price)); no API keys, never the AI Studio free tier for CV text.
Event (schemas/event.json) gains, for source ∈ greenhouse|lever|ashby|workable|hn_hiring|paste: kind "job", company {id,name}, location {raw,country,city}, remote onsite|hybrid|remote|unknown, seniority intern|grad|junior|mid|senior|unknown, salary {min,max,currency}|null, closes_at|null, apply_url, ats {type,slug,job_id}, sponsor true|false|null, canonical_key, lifecycle opened|edited|closed, requirements [string], responsibilities [string]. kind defaults to "research" for old sources. `text` = title + responsibilities + requirements (the cleaned embed text; boilerplate dropped). event_id for jobs = first 16 hex of sha256("job:" + canonical_key), stable across edits; canonical_key = "{ats.type}:{ats.slug}:{ats.job_id}" when known, else "simhash:" + 64-bit SimHash of normalised company|title|city.
gRPC: MatchRequest gains `map<string,string> attrs = 5` (country, seniority, remote, sponsor); router copies them from the Event. Index ids.json rows gain optional "rules": {"country":"GB","seniority_max":"junior","visa_needed":true,"remote_ok":true}. Matcher filter, applied before scoring: seniority order intern<grad<junior<mid<senior, drop if attr seniority > seniority_max; drop if country known and != rules.country unless remote_ok and remote=="remote"; drop if visa_needed and sponsor=="false"; unknown attrs pass. Rows without rules (research subs) never filter.
Firestore (approved): profiles/{uid} {radar_id, skills[], seniority, locations[], visa_needed, remote_ok, target_role, target_vector_uri, stretch 0..1, weights{}, threshold, daily_cap=8, sub_id, bullets[{id, section, text}], cv_uri, last_active_at} · subscriptions gain kind profile|research and rules{} · companies/{company_id} {name, domain, ats{type,slug}, stage, sponsor, tags[], watched_by[]} · events (job fields above) · deliveries gain kind and requirement_fit [{requirement, bullet_id, score}] · applications/{uid}__{event_id} {state new|shortlist|tailoring|ready|applied|interview|skipped, skip_reason too_senior|wrong_stack|location|company|other|null, shortlisted_at, applied_at, closes_at, updated_at} · tailorings/{uid}__{event_id} {model, status pending|ready|failed, bullets[{bullet_id, original, ladder[5]{text, why, adds_facts, guard{ok, new_tokens[], claim_ok}, fit}, lines_budget}], created_at} · GCS private/{uid}/cv.tex, private/{uid}/tailored/{event_id}.pdf.
Bullet id = first 12 hex of sha1(normalised bullet text). Profile subscription = one Subscription (kind profile) whose base = normalize((1−stretch)·C + stretch·E(target_role)), C = normalize(mean of the bullet vectors) (bge-small truncates at 512 tokens, so the whole CV text cannot be embedded at once); Concept steering then applies as before. Explanation contributions gain "cv" and "target" (base split) and still sum exactly to the score.
api REST additions (auth as before; profile endpoints owner-only, never sandbox):
- POST /profile/cv {tex} → Profile (api calls tailor POST /parse; stores tex in GCS private; creates/updates the profile subscription with rules)
- GET /profile · PATCH /profile {target_role?, stretch?, weights?, threshold?, daily_cap?, rules?} → {profile, index_version} · DELETE /profile → 204 and cascades: cv + tailored PDFs in GCS, subscription + its deliveries, applications, tailorings, profile
- GET /inbox → {top:[InboxItem], below:{count, items:[InboxItem]}}: deliveries for the profile sub from the last 24 h, rules applied, ordered by score, top = daily_cap; InboxItem = Delivery + {application state}
- POST /jobs/paste {title, company, text, url?} → {event_id} (publishes a job Event, source paste)
- POST /applications/{event_id} {state, skip_reason?} → Application; state shortlist publishes tailor.requests {uid, event_id}
- GET /applications → [Application with event summary]
- GET /tailorings/{event_id} → Tailoring · POST /tailorings/{event_id}/render {choices:{bullet_id: 0..4}} → {pdf_url (signed, 10 min), pages, overflow_lines}
- POST /admin/expire (scheduler) deletes profiles with last_active_at older than 90 days, same cascade as DELETE
Delivery writer: for kind job deliveries to a profile sub, computes requirement_fit by embedding requirements (embedder /embed, cached) against the profile's bullet vectors (best bullet per requirement).
tailor (Python FastAPI, 8005): POST /parse {tex} → {bullets[], skills[], seniority, locations[], visa_needed|null} (pylatexenc/TexSoup, never runs TeX; Gemini extracts the profile fields from bullet text) · POST /push/tailor → ladder per bullet via Gemini (5 steps Me→Job, output {text, why, adds_facts}), guards (posting guard on the job text first; mechanical new number/tool/name check ported from Resume-Matcher Apache-2.0 with attribution; Gemini claim check vs the source bullet), lines_budget from latex /measure; writes tailorings.
latex (8006, isolated): POST /compile {tex} → application/pdf · POST /measure {tex, bullet_ids[]} → {pages, lines{bullet_id: n}, overflow}. pdfLaTeX with -no-shell-escape, openin_any=p, openout_any=p, 10 s timeout, non-root, no network egress, no credentials; Cloud Run ingress all but IAM-only: no allUsers invoker; only the tailor and api service accounts hold run.invoker (internal ingress would need VPC egress; a Serverless VPC connector has an always-on cost).
Web reads: GET endpoints above; inbox may also listen to deliveries (owner_uid == me, kind == job). firestore.rules (Lead): profiles, applications, tailorings owner-read only; no client writes.

## M5 issues (acceptance; verify)
JR-1 (jobs) Sources: ingest polls Greenhouse, Lever, Ashby boards for companies in `companies` (watched_by non-empty or seeded tech list), the Workable UK XML feed, and HN "Who is hiring" (current month, Algolia); POST /tick (Cloud Scheduler every 15 min) picks due sources, per-host politeness (≥1 s between calls, ETag/If-Modified-Since, 304 = no writes), publishes job Events to events.raw. Verify: `cd services/ingest && go test ./...` with recorded fixtures for each source (no live calls in tests).
JR-2 (jobs) Clean, guard, dedupe, lifecycle: HTML → text; requirements/responsibilities extracted by headings and bullet lists; boilerplate (benefits, about us, EEO) dropped; posting guard (hidden text, zero-width chars, injection lines; port ai-job-search posting_guard.py MIT with attribution) strips and flags; canonical_key + SimHash dedupe; lifecycle opened/edited/closed by content hash vs the stored events doc; unchanged jobs publish nothing. Verify: go test with fixtures incl. the same job from two sources → one event_id, an edit → lifecycle edited, a removal → closed.
JR-3 (jobs) Seed: radars/tech.json (sources, Concept dials for tech jobs: startup↔big company, research↔product, infra/platform, ML/AI, security, frontend, data; each with ≥12 positive and negative job-ad lines) + a seed command loading tech companies with their ATS slugs (from the Workable feed and MIT slug lists in repos-to-steal.md) and the Home Office sponsor register CSV (OGL) into `companies` (sponsor true/false). Verify: go test for the CSV and slug parsers; concept vectors built with the existing lab tooling (`cd lab && uv run python -m concepts build --radar tech` or equivalent; coordinate the command in your ready line).
JR-4 (jobs) Hard-rule filter: proto attrs, router copies Event attrs, matcher filter per contract. Verify: matcher + router go tests incl. a table test of every rule.
JR-5 (profile) CV → profile: tailor /parse (fixtures: a Jake's Resume .tex, a messy one, an injection attempt in a bullet), api POST/GET/PATCH/DELETE /profile, profile subscription with rules and stretch base, DELETE cascade, /admin/expire. Verify: tailor pytest + api go test incl. a cascade test that every collection and GCS object for the uid is gone.
JR-8 (profile) latex service per contract (Dockerfile with TeX Live basic + Jake's packages). Verify: pytest compiles Jake's template, measure returns line counts, and rejects \write18, \input{/etc/passwd}, \openout and a 20 s loop (timeout).
JR-6 (profile) Inbox, applications, paste, requirement_fit. Verify: api go test: inbox top/below split by daily_cap, skip reasons stored, shortlist publishes tailor.requests once (idempotent), requirement_fit best-bullet per requirement.
JR-7 (profile) Stretch: base mix + contributions cv/target that sum to the score (golden test to 1e-5). Verify: api go test.
JR-9 (profile) Tailoring consumer: ladder, guards, budgets, render endpoint; Gemini mocked in tests; one opt-in live test (skipped without credentials). Verify: tailor pytest incl. a fabricated number and a fabricated employer both rejected, a claim-check failure kept as the original, a bullet over budget shortened or rejected.
JR-10 (ui) Radar switch (Job | Research) in the shell; onboarding: upload .tex, see parsed bullets and profile fields, set target role + Stretch slider, delete my data. Verify: vitest + build.
JR-11 (ui) Inbox: top N cards with score, one-line why, requirement ↔ bullet fit, keep/skip with one-tap reasons, "below the line" fold, posted-within filter (24 h / 3 d / 7 d), paste-a-job dialog. Verify: vitest + build.
JR-12 (ui) Apply queue board: columns per state, drag or keys to move, closes_at nudge. Verify: vitest + build.
JR-13 (ui) Tailor editor: .tex source (read-only view with changed bullets highlighted) | PDF preview; per-bullet Job ↔ Me slider over the 5-step ladder (instant, no network), why + guard flags + fit change, accept/reject, render and download. Verify: vitest + build; axe 0 on the new views.
JR-15 (jobs) Sponsor rule safety: sponsor=true only on a register match (normalise legal suffixes: ltd, limited, plc, llp, bank, group, uk, holdings), otherwise null; never false until legal names are filled. Verify: go test with Monzo / Monzo Bank Ltd style cases.
JR-16 (jobs) Bounded-load placement: today's rendezvous puts 10/10/4 shard replicas on matcher-0/1/2. Keep rendezvous ranking but cap each worker at ceil(S*R/W) replicas (next worker in rank when full) in services/api/internal/index; meta.json placement stays the format readers use. Verify: go test asserts 8/8/8 for S=12,R=2,W=3 and that adding a 4th worker moves at most ceil(S*R/W) replicas.
JR-17 (jobs) M5 local stack and deploy: compose + pubsub-init gain tailor (8005), latex (8006), topic tailor.requests (+DLQ); deploy scripts for tailor, latex (permissionless runtime SA, ingress internal, no egress), ingest Scheduler job POST /tick every 15 min and its Firestore IAM, Vertex AI user role for tailor; e2e: a fixture job through events.raw reaches a profile delivery in the emulator. Verify: `make e2e` (run once profile's JR-5/JR-6 land; until then build the parts that don't need them).
Concept vectors for radars: `cd lab && uv run python ../radars/build_vectors.py tech` writes radars/vectors/tech/*.embed.f32.
JR-18 (jobs) Field tag: ingest sets attrs/Event field software|data|ml|security|infra|other_engineering|non_tech from title + category (calibration: 14-20% of 'tech-looking' titles were mechanical, civil, sales, support); rules.fields is an allow-list: when set, the matcher keeps only jobs whose field is in it (unknown field passes); the profile default is [software, data, ml, security, infra], so non_tech and other_engineering drop. Verify: go test table of titles.
JR-19 (jobs) Skills: ingest extracts skills[] (canonical names) from requirements with a curated tech taxonomy + aliases in radars/skills/tech.json (deterministic, no LLM), stored on the Event. Verify: go test on fixture ads (k8s → Kubernetes, PyTorch, Go vs "go-to-market").
JR-20 (jobs) api read endpoints in new packages (services/api/internal/search, internal/activity, internal/market) registered from one new file httpapi/jobs_routes.go (profile lane owns the rest of httpapi): POST /search {text, weights?, days?=7} → exact scores over recent job vectors with the bar and, for jobs below it or removed, the hard rule or "below bar"; GET /activity → last 50 job events (arrived, lifecycle) + ingest_sources sweep status (last check, unchanged / N new, next due) + the user's last deliveries; GET /market?scope=seen|kept|shortlist → skills ranked by number of distinct companies asking, repeats across companies, and whether a CV bullet covers each (best bullet score ≥ 0.6); POST /check-now (owner, 1 per 5 min) → triggers an ingest tick. Profile-scoped, owner-only, never sandbox. Verify: go test per endpoint. Tick cost: measure CPU per tick on the 81 seeded sources; must average under 20 s, else make the Scheduler interval 60 min (free tier is 50 vCPU-hours/month).
JR-14 (ui) Search, sweep and market panels in the existing design system (no new tokens, fonts or raw colours; reuse panel, table, chip, Counter, StatusMark): search = the Steer workbench pointed at jobs (text box + radar + ranked table incl. jobs that never reached you with their bar gap or rule; "Watch this" saves it); sweep panel from GET /activity (per-source last check, countdown, "check now" for the owner); market panel from GET /market (skill bars by companies asking, repeat badge, covered/not covered by your CV, click → the jobs asking); each job card shows "first seen N min ago, reached you in M min" from hop times; on first CV upload the last 7 days replay into the inbox labelled "replayed". Before landing: before/after screenshots of all views in light and dark at 1440 and 1916. Verify: vitest + build + axe 0.
Calibration (owner CV vs 511 live UK tech jobs, 2026-12-03, results private): bullet-mean scores p50 0.674, p90 0.721; default profile threshold 0.69; senior titles are 58% of the top 50, so seniority_max from the parsed CV is on by default.
JR-21 (jobs, before JR-18) Router matches payload: route EventInfo carries the job fields by schemas/event.json names (kind, lifecycle, company, location, remote, seniority, salary, closes_at, apply_url, sponsor, requirements, field, skills); the router publishes a Matches message for every kind=job lifecycle=closed event even with no matches (api retires by event_id). Verify: router go test for both.
JR-9 additions (2026-12-03, after .tsf/research/spaceship.md): tailor only the top requirement-matched bullets, max 8 per job; GEMINI_DAILY_CALLS cap (default 300) in Firestore, fail closed; skip when a ready tailoring exists for the same CV hash + job content hash; pin the full model version and record its retirement date; ladder steps carry addresses [requirement indexes]. Parking: cover note with Spaceship-style live writing (needs a streamed-Vertex latency test and a claim check on prose first); scrub several candidates per step; "Rewrite for this requirement" button.
JR-9a (jobs, split from JR-9 at a contract; owns services/tailor/tailor/guard/** and its tests only): truth guard module guard.check(source_bullet, rewrite, job_text) -> {ok, new_tokens[], reasons[]}: new numbers (incl. unit/format changes judged equivalent: "under a day" vs "24 hours" allowed), new tool/library names (radars/skills/tech.json taxonomy), new proper nouns, copied runs of 5+ job-ad words (echo trap), posting-guard flags; port Resume-Matcher fact_violations/_novel_numbers (Apache-2.0, attribution in the file header and NOTICE). Claim check stays in JR-9 (profile). Verify: pytest with the steering-spike fabrication examples as fixtures (.tsf/research/steering-spike/ outputs; no owner CV text).
JR-22 (jobs) Company signals and "likely hiring soon": ingest polls YC directory (UK), Sifted/UKTN RSS, and Companies House filings (free key, SH01 share allotments) for watched companies; publishes kind signal Events; a joiner keeps a 30-day window per company and emits one hiring_soon Event when 2+ distinct signal types line up (funding, launch, first engineering post, GitHub activity spike via the public events API); the delivery writer treats it like a job card with the signals listed. Verify: go test with fixtures and a windowed-join table test.
JR-23 (ui, after JR-14; time-box 3 h) Spaceship feel where text streams or changes, in our tokens and dark theme (owner wants the UI kept as is; Spaceship's black bare look is not copied): port Spaceship's Web Audio sound engine (github.com/chuanqisun/spaceship src/text/sound/engine.ts + sounds.ts, MIT, attribution in file header + NOTICE): synthesized, no audio files, voice cap, off until switched on, visible remembered toggle; sounds only on real events (job arrives, ladder ready, rewrite rejected, words landing in streamed text). Briefing: the streamed text gets Spaceship's word-landing motion and a status strip; tailor slider: animate only the words that change between ladder steps, ready cue; dock status strip of real numbers (index version, last hop ms, ladders ready, sweep due). Not on inbox, queue or Market tables. Verify: vitest + build + axe 0; reduced-motion and sound-off paths tested.
JR-20b (jobs, blocks cloud deploy) Search at backfill scale: time a cold /search over the 12k backfill objects; if over 2 s, pack each day's vectors into one object at tick end (jobs/vectors/DAY.pack.json.gz, idempotent rewrite) and read packs first. Verify: go test + the measured cold time in the ready line.
Cover note writer (first after Sunday, owner approved): Spaceship-style live writing on the Briefing stream component; needs a streamed first-word latency measurement on the chosen Gemini model, a claim check on paragraphs, and its own daily cap.
2026-12-03 owner: build the parking lot now, target end of 2026-12-04. Sound ON by default (it starts at the first user gesture, since browsers block audio before one; toggle still visible and remembered).
JR-24 (profile, after JR-9) Cover note backend: tailor POST /cover/stream {event_id, dials{warmth, technical, length}} → SSE of tokens from Gemini (streamed), written ahead in 1-2 sentence chunks; a dial change cancels text not yet shown and continues from the last shown sentence; claim check per finished paragraph against CV bullets + job text (unsupported sentences marked, not silently kept); own daily cap COVER_DAILY_CALLS; api proxies GET /cover/{event_id}/stream (owner) and stores the final note in tailorings. Measure streamed first-token latency on the chosen model and report it. Verify: pytest with Gemini mocked + one opt-in live test.
JR-25 (ui, after JR-23) Cover note writer on the Briefing stream component: dials (warmth, technical, length) re-steer the text ahead while it writes, unsupported sentences underlined with the reason, copy / download .txt and .tex snippet. Verify: vitest + build + axe 0.
JR-26 (jobs, after JR-22) What-if skills + Taste Mirror endpoints (new api packages via jobs_routes.go): POST /whatif {skills[]} → per skill, count of current jobs that would cross the bar if the profile gained one bullet mentioning it (re-score in vector space with an added synthetic bullet), split by Stretch direction; GET /taste → from keep/skip events: per Concept dial, the mean contribution of kept vs skipped jobs, and a proposed weight change with the jobs it would add/drop (add/drop preview). Verify: go test.
JR-27 (jobs) Deadlines ICS: GET /calendar/{token}.ics (owner's secret token) with closes_at of shortlisted/applied jobs and "shortlisted 3 days, not applied" nudges. Verify: go test.
JR-28 (ui, after JR-25) What-if and Taste Mirror panels (Market tab: add skills, see +N roles; Profile: proposed dial changes with add/drop preview, accept). Verify: vitest + build.
JR-29 (jobs) POST /companies/{id}/watch and DELETE /companies/{id}/watch (owner): add/remove uid in companies.watched_by; the next tick polls that company's board. Search "Watch this" uses the existing POST /subscriptions {text, weights, threshold}.
