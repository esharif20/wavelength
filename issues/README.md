# Wavelength milestones (draft for approval)

Started Wed 2026-12-02. Target: a working, deployed MVP by **Sun 2026-12-06 morning**. Acceptance criteria, verify commands and lane ownership are in `.tsf/plan.md`.

## M0: Foundations and spikes (Wed evening)
- GH-1 Repo scaffold: monorepo layout, `make up` with the Pub/Sub and Firestore emulators, proto + JSON schemas (the contract, ARCHITECTURE §6), CI running Go and Python tests.
- GH-2 Spike: briefing speed. Qwen2.5-1.5B with a per-token steering hook on MPS. Measure tok/s. Below 20 tok/s means switch the local runtime to MLX.
- GH-3 Spike: walking skeleton on GCP. One Go hello service on Cloud Run over gRPC, Firebase Hosting, keyless deploy from GitHub (WIF), and one L4 hello to confirm the quota and cold start.
- GH-4 Spike: bounded pruning check on real embeddings. **Done: it prunes 0%, so semantic routing becomes a Lab experiment (see ARCHITECTURE §1.4).**

## M1: Exact pipeline end to end, local (Thu)
- GH-5 Frozen snapshot: 30 days of arXiv (cs.LG/CL/DC) + HN + GitHub releases, with precomputed bge-small vectors in `snapshot/`.
- GH-6 `ingest` replayer: publishes Events at a set rate; stable event_id; dedupe by content_hash.
- GH-7 `embedder`: Pub/Sub push, bge-small, content-hash cache, plus a sync `/embed` endpoint for api.
- GH-8 `router` exact mode + `matcher` service (threshold matching, gRPC, versioned snapshot load). Hop timestamps.
- GH-9 `api`: subscriptions CRUD, idempotent delivery writer (`{sub}__{event}`), DLQ after 5 attempts.
- GH-10 Concepts: 8 curated Concepts with contrastive examples. Embedding directions. Steered vector maths. Per-delivery contributions (the Explanation).
- GH-11 `lab` ground truth: a synthetic subscription corpus (~3–10k) with exact match sets, plus precision/recall/nDCG tooling.

## M2: Distributed routing and the web app core (Fri)
- GH-12 Router: rendezvous hash-sharding with 2 replicas over 3 matchers, scatter-gather with deadlines, failover and hedging, degraded routes. Lab modes: exact, nearest-k, bounded.
- GH-13 Steer → rematch: version bump, lazy reload on matchers, replay endpoint. Read-your-writes test.
- GH-14 Fault injection on matchers, forwarded by the router.
- GH-24 Lab runs API: start runs, aggregate results into `runs` (p50/p95/p99, msgs/event, recall vs exact).
- GH-15 Web: shell + visual identity, Steer (radar) + live Feed + "why this matched".
- GH-16 Deploy the full pipeline to Cloud Run + Firebase (extends the GH-3 skeleton).

## M3: The showpieces (Sat)
- GH-17 `briefing`: activation directions for the curated Concepts (orthogonalised, norm-capped, calibrated max), WebSocket streaming, mid-stream weight updates; GPU spend guard.
- GH-18 Web: Network Inspector (real hops and timings from deliveries) + Experiment Lab (start runs, charts).
- GH-19 Web: Briefing panel with the spider steering text live.
- GH-20 api: Firebase token check, allowlist, ownership checks, sandbox tokens, rate limits.
- GH-23 Web: Google sign-in, sandbox flow for public visitors, recorded Lab runs.

## M4: Evidence and polish (Sun morning)
- GH-21 Benchmarks: recall vs fan-out per mode, latency percentiles, worker-kill experiment, steering vs query rewriting (Ollama rewriter). Numbers recorded, never invented.
- GH-22 README with live link, architecture diagram, measured results, "what I'd do at 10× / 1000×", demo script for the 30-second video.

## Cut line: after Sunday unless time allows
- Per-subscription RSS/Atom feeds and the scheduled *daily* Briefing (Q12. Small; first in line after Sunday).
- Live pollers on a schedule (the replayer covers the demo).
- Full OpenTelemetry → Cloud Trace (hop timestamps cover the MVP).
- User-made Concepts (curated only for Sunday), Concept sharing.
- Pinecone baseline, Terraform, NATS adapter.

If Sunday gets tight, the order to drop is GH-20 sign-in (sandbox only) → GH-19 → GH-17. The distributed core, Lab and evidence always ship.
