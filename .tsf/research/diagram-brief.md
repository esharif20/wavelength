# Job: six Excalidraw architecture diagrams (Lead-assigned; docs/architecture/** is yours for this job)

Do not modify application code. Write only docs/architecture/**. Commit on your lane branch as "Docs: architecture diagrams".

Resume from the earlier attempt (stopped when the disk filled): scratch tools in
/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/diagrams/
(render.py = PNG + SVG via Excalidraw exportToSvg; tpl-0.18.0.html pins Excalidraw 0.18.0 because the unpinned esm.sh bundle 404s; lib.py = palette, legend, service/topic/store/zone/arrow primitives; d01.py = diagram 01 hand-placed, second-pass fixes written but not rendered; build.sh <script> <name>). Copy what you use into docs/architecture/src/ so the diagrams are reproducible.

Method: read /Users/eshansharif/.claude/skills/excalidraw-diagram/SKILL.md and references/color-palette.md, and follow its render-view-fix loop (at least 2 passes per diagram, look at each PNG). Readable at 1600 px wide, about 25 boxes max, insets instead of cramming.

Source of truth: docs/ARCHITECTURE.md, GLOSSARY.md, .tsf/plan.md "Shared contract", .tsf/research/pruning-check.md, and the code now on main (services/router, services/matcher, deploy/, firestore.rules). Use real names: topics events.raw, events.embedded, matches, matches.dlq, lab.runs; services ingest, embedder, router, matcher-0/1/2, api, briefing, web; Matcher.Match/SetFault/Health; 12 hash shards, rendezvous placement, 2 replicas; index/meta.json + index/v{N}/shard-K.{f32,ids.json} in GCS; Firestore collections. Placement: label it "computed from the contract formula" (fnv1a64 "%d:%s", top 2), which gives uneven replica counts (matcher-0 10, matcher-1 10, matcher-2 4); show it honestly.

Style: ByteByteGo / Alex Xu. Left-to-right flow, rounded service boxes with Go/Py/TS badges, cylinders for stores, queue shapes for topics, dashed zone containers for responsibilities and the GCP project boundary, numbered steps on flow arrows, a legend on every diagram.
Arrows: solid = synchronous (gRPC/HTTP2, REST/HTTPS, WebSocket); dashed = async Pub/Sub push (at-least-once); dotted = store read/write. Label every arrow with its protocol.

Reconciliations to show as small notes: no separate API gateway/LB (a global LB forwarding rule is ~$18/month, over the £5 budget), so Firebase Hosting is the web entry and Cloud Run's built-in front end does load balancing; Pinecone is greyed and dashed as "benchmark baseline, deferred, not deployed"; delivery is the api's idempotent writer of deliveries/{sub}__{event} and browser notification is Firestore listeners; RSS/Atom and daily briefing are "planned".
Show data ownership (who writes which store), scaling boundaries (scale to zero; max-instances 1 on each matcher and on the briefing L4 GPU) and failure boundaries (each matcher its own Cloud Run service; DLQ after 5 attempts; degraded routes).

Diagrams (each docs/architecture/NN-name.excalidraw + .svg + .png):
1. 01-high-level
2. 02-ingestion-processing (snapshot/pollers -> ingest -> events.raw -> embedder with content-hash cache -> events.embedded -> router -> matches -> api delivery writer -> Firestore -> browser; hop timestamps; DLQ; idempotency key)
3. 03-semantic-routing (shard map, scatter to one replica per shard, hedge after 50 ms (p95-based), failover, gather, threshold matching = every match not top-k; matcher reload is singleflight on a detached context; inset: measured negative result, lossless bounded pruning skipped 0% of partitions, nearest-k k=2 of 16 recovered ~71% of matches, so those are Lab modes, simulated in-router)
4. 04-subscription-steering (radar drag -> PATCH /subscriptions/{id} -> api -> embedder /embed -> steered = normalize(base + sum w_i*d_i) -> shard file v(N+1) + meta.json written last -> matcher lazy reload -> read-your-writes; plus Briefing: same Concept's activation direction steers the LLM over WebSocket mid-stream)
5. 05-worker-failure-recovery (sequence/timeline: matcher-1 unavailable -> timeout -> failover to replica -> route.calls status failover -> no lost matches; both replicas down -> degraded; Pub/Sub redelivery + idempotent writes; cold start reload from GCS)
6. 06-gcp-deployment (project boundary, europe-west1, Cloud Run services with scaling settings, Cloud Run L4 briefing, Pub/Sub with OIDC push, Firestore + TTL, GCS, Artifact Registry with cleanup policy, Secret Manager, Firebase Hosting + Auth, GitHub Actions with Workload Identity Federation, £5 budget alert). Match what deploy/ on main actually does.
Then docs/architecture/README.md: one plain sentence per diagram, the legend, the reconciliation notes, how to open/edit (excalidraw.com -> Open, or the VS Code Excalidraw extension), and which tool made the SVGs. No em dashes, no hype words.
