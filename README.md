# Wavelength

Subscribe to meaning, steer it like a model, and see exactly how each item reached you.

You write a subscription in plain words ("efficient inference for small language models"). Wavelength embeds it,
lets you steer it along eight named Concepts (practical, systems, beginner, substance, open code, efficiency,
security, frontier) with a spider control, and delivers every new arXiv paper, Hacker News story or GitHub release
whose similarity crosses your threshold. Each delivery shows why it matched: the base score plus the exact
contribution of each Concept, the shards and matchers it went through, and the measured time of every hop.
A Briefing writer (Qwen2.5-1.5B) summarises your recent matches, and the same spider steers its activations
while it writes: drag a spoke and the next tokens change.

Live: not deployed yet.

## 30-second demo

1. Open the app. It sends a wake ping, so cold services start while you read (the Network Inspector labels cold starts).
2. Type a subscription and press Save. The Feed fills from the replayed event stream.
3. Drag the "practical" spoke out. The Feed reorders: the replay preview re-scores the last 7 days against the new vector.
4. Click a delivery. "Why this matched" shows, for example, "Matched 0.71 ≥ threshold 0.62" with base and per-Concept contributions that add up to the score.
5. Open the Network Inspector. The delivery animates along its real route with its measured hop times.
6. Start a Briefing, then drag a spoke while it writes. The text is marked at the token where the new weights applied.
7. In the Experiment Lab, start a run with one matcher set to unavailable. The router fails over to the other replica of each shard, and the run reports its recall against exact matching.

## Architecture

```mermaid
flowchart LR
  R[ingest<br/>replayer · pollers] -->|Event| T1[(Pub/Sub<br/>events.raw)]
  T1 -->|push| E[embedder<br/>Python · bge-small]
  E -->|Event + vector| T2[(Pub/Sub<br/>events.embedded)]
  T2 -->|push| RT[router<br/>Go]
  RT -->|gRPC Match| W0[matcher-0<br/>Go]
  RT -->|gRPC Match| W1[matcher-1<br/>Go]
  RT -->|gRPC Match| W2[matcher-2<br/>Go]
  RT -->|Matches| T3[(Pub/Sub<br/>matches)]
  T3 -->|push| API[api<br/>Go]
  API --> FS[(Firestore)]
  API --> GCS[(Cloud Storage<br/>index snapshots)]
  W0 & W1 & W2 -.load snapshot vN.-> GCS
  UI[web<br/>Firebase Hosting] -->|REST| API
  FS -.realtime listeners.-> UI
  UI <-->|WebSocket: tokens down, weights up| B[briefing<br/>Python · Qwen2.5-1.5B · L4 GPU]
  T3 -. dead letters .-> DLQ[(matches.dlq)]
```

- Ingestion is asynchronous over Pub/Sub (at-least-once; every handler is idempotent, and a delivery is written
  create-if-absent on `{sub_id}__{event_id}`, so redelivery is a no-op).
- Matching is a synchronous scatter-gather: subscriptions are hash-sharded (12 shards) with rendezvous placement on
  2 of 3 matchers. The router calls one replica per shard with a deadline, hedges or fails over to the other, and
  marks a route degraded only if both replicas of a shard fail.
- Steering a subscription writes a new index version; the next event after the PATCH returns is matched against
  the new vector (read-your-writes), and each delivery records the version it used.
- The Briefing adds Σ wᵢ·vᵢ to the residual stream at one decoder layer from a tensor owned by that stream, so
  slider changes apply from the next token and concurrent streams never share weights.

Full design: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). Terms: [GLOSSARY.md](GLOSSARY.md).

## Results

Every number here is measured; the method is next to it. Anything not yet measured says so.
Details: [docs/results.md](docs/results.md) and `lab/out/results/`.

| Question | Result |
|---|---|
| Recall vs fan-out per routing mode | not measured yet (GH-21) |
| p50 / p95 / p99 per hop | not measured yet (GH-21) |
| Kill one matcher mid-run | not measured yet (GH-21) |
| Steering vs LLM query rewriting | not measured yet (GH-21) |
| Briefing decode speed, M1 Pro | PyTorch MPS fp16 24.6 tok/s with the steering hook, 24.9 without; MLX 4-bit 64.2 / 75.7 (measured under heavy machine load; see docs/results.md) |
| Briefing on Cloud Run L4 | not measured yet |

### The negative result: semantic routing doesn't save work here

The original idea was to route each event only to the matchers whose subscriptions could plausibly match, by
clustering subscriptions and skipping clusters that are provably too far away. On real bge-small embeddings it
skips nothing. Clusters are 25-49° wide and realistic thresholds (cosine 0.66-0.74) sit at 42-49°, so the
lossless bound skipped 0.0% of partitions at every partition count from 4 to 32 (3000 synthetic subscriptions,
1350 real arXiv and HN events; method and tables in [.tsf/research/pruning-check.md](.tsf/research/pruning-check.md)).
Lossy nearest-k routing does save work but loses matches: querying 12.5% of partitions recovered 70.8% of matches,
and 94.6% of events missed at least one. So production routing is hash sharding with replicas, the same shape as
the Elasticsearch percolator, and semantic routing stays in the Experiment Lab as a measured negative result.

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
| `web` | React: Steer, Feed, Network Inspector, Experiment Lab, Briefing |
| `lab`, `concepts`, `snapshot` | evaluation, curated Concepts, the frozen event snapshot |
| `proto`, `schemas` | the shared contract |
