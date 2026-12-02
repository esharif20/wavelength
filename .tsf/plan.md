lane go: GH-8 GH-12 GH-14 GH-3 GH-16 GH-25
lane api: GH-6 GH-9 GH-13 GH-24 GH-20
lane ml: GH-5 GH-7 GH-10 GH-11 GH-21
lane brief: GH-2 GH-17 GH-22 (done; README.md + docs/results.md now Lead-owned)
lane web: GH-15 GH-18 GH-19 GH-23 (done)
lane ui: UI-1 (redesign per .tsf/research/ui-redesign.md §6-§9, steps 0-10, on the existing views = Research Radar; owns web/**)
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
- At most 3 builder sessions at once on this machine.
- Only one lane at a time runs a heavy local job: the compose stack, the Briefing model on MPS, or an Ollama model. Stop it (`make down`, Ctrl-C the briefing, `ollama stop <model>`) as soon as the run is done.
- Docker Desktop is capped at 5 GiB RAM + 1 GiB swap; compose services keep their mem_limit.
- Ollama keeps at most 1 model loaded and unloads it after 2 minutes idle.
