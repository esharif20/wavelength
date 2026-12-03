# Architecture diagrams

Seven diagrams of how Wavelength is built. Each one is an editable `.excalidraw` file with an exported `.svg` and `.png` next to it.

| Diagram | What it shows |
|---|---|
| [01 High-level](01-high-level.png) | Every service, topic and store in one GCP project, who writes which store, and where it scales and fails. |
| [02 Ingestion and processing](02-ingestion-processing.png) | One Event from the frozen snapshot to a Delivery in the browser, with the hop timestamps, the dead-letter topic and the idempotency keys. |
| [03 Semantic routing](03-semantic-routing.png) | The 12-shard map, the scatter to one replica per shard, hedging, failover, gather, matcher reload, and the measured negative result for semantic pruning. |
| [04 Subscription steering](04-subscription-steering.png) | A spoke drag becomes a new index version, the next Event matches against it, and the same Concept steers the Briefing writer over a WebSocket. |
| [05 Worker failure and recovery](05-worker-failure-recovery.png) | What happens when matcher-1 is down, when both replicas of a shard are down, and when a publish fails or a message arrives twice. |
| [06 GCP deployment](06-gcp-deployment.png) | The project as `deploy/` and the GitHub Actions workflow create it: Cloud Run settings, Pub/Sub push with OIDC, data stores, build pipeline and budget. |
| [07 Job Radar](07-job-radar.png) | The second Radar: Scheduler tick to job Events, matching with hard rules on the shared shards, and the tailor and LaTeX path. The signal joiner is drawn as planned; it is now built (README, "Windowed signal join"). |

## Legend

The same legend is drawn at the bottom of every diagram.

- Solid arrow: synchronous call (gRPC over HTTP/2, REST over HTTPS, WebSocket).
- Dashed arrow: asynchronous Pub/Sub push, at-least-once.
- Dotted arrow: read or write to a data store.
- Red arrow: failure path (timeout, failover, dead letter).
- Rounded box: a service. Go, Py and TS badges give the language. Violet is the Python ML services.
- Box with queue slots: a Pub/Sub topic. Cylinder: a data store.
- Dashed box: a zone or boundary. A grey dashed box is planned or deferred.
- Numbered circle: the order of steps in the flow.

Diagram 03 also colours matcher-0, matcher-1 and matcher-2 differently so the shard map can be read at a glance. That key is on the diagram.

## Reconciliations

These notes explain where the diagrams differ from earlier drafts of the design.

- **No API gateway or load balancer.** A global load balancer forwarding rule costs about $18 a month, which is over the £5 budget. Firebase Hosting is the web entry, and Cloud Run's built-in front end balances each service's instances.
- **Pinecone is a benchmark baseline.** It is drawn grey and dashed as deferred and not deployed. Firestore and Cloud Storage are the real stores.
- **Delivery and notification.** Delivery is the api's idempotent writer of `deliveries/{sub}__{event}`. The browser is notified by Firestore realtime listeners, so there is no push service.
- **Planned.** RSS/Atom feeds, live pollers and the daily briefing are planned and not built.
- **Shard placement is computed, not tuned.** It comes from the contract formula (`fnv1a64("%d:%s", shard, worker)`, top 2), which gives matcher-0 10 replicas, matcher-1 10 and matcher-2 4. Primaries are 4 shards each. The diagrams show this as it is.
- **Semantic routing is a Lab mode.** Lossless bounded pruning skipped 0.0% of partitions, and nearest-k with k = 2 of 16 recovered 70.8% of matches at a 2% match rate (`.tsf/research/pruning-check.md`). Production routing is hash sharding.
- **Job Radar shard placement is bounded.** Diagram 07 shows 8 / 8 / 8 shard replicas (cap of ceil(12 x 2 / 3) per matcher); diagrams 03 and 05 predate that and show the plain rendezvous 10 / 10 / 4, which is what they were computed from.
- **`ingest` is a Cloud Run service** in `deploy/services.sh`, not a job. Diagram 06 follows the scripts.

## Open and edit

- Go to [excalidraw.com](https://excalidraw.com), choose Open, and pick a `.excalidraw` file.
- Or install the Excalidraw extension in VS Code and open the file there.

The `.excalidraw` files are generated, so for large changes edit the script and rebuild (below). Small edits made by hand in Excalidraw are fine, but a rebuild overwrites them.

## Rebuild

The diagrams are built by small Python scripts in `src/`.

- `src/lib.py` holds the palette and the shapes (service, topic, cylinder, zone, arrow, legend).
- `src/d01.py` to `src/d07.py` place every element by hand, one diagram each.
- `src/render.py` exports the PNG and SVG with Excalidraw's `exportToSvg` (version 0.18.0, pinned in `src/tpl-0.18.0.html`), run in headless Chrome through Playwright. The page loads Excalidraw from esm.sh, so rendering needs network access. The SVGs embed their font.

```sh
# from anywhere; RENDER_PY must be a Python with playwright and Chrome installed
RENDER_PY=/path/to/python docs/architecture/src/build.sh d03 03-semantic-routing
```

`d03.py` recomputes the shard placement and asserts the 10, 10 and 4 replica counts, so the map cannot drift from the formula.
