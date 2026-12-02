# Signal: cost, data and infrastructure research (2026-12-02)
Tags: [V] verified on the cited page today, [E] estimate/arithmetic, [M] from memory (unverified). Method and sources are below the TL;DR.

## TL;DR (what most constrains the architecture)
1. Cloud Run request-based billing only gives CPU while a request is in flight. A long-lived gRPC streaming worker or an SSE connection is a request, capped at 60 min, and keeps the instance billed as active the whole time. "Always-on subscriber" workers are therefore not free on Cloud Run. [V]
2. One always-on 1 vCPU/512 MiB Cloud Run instance: Google's own worked example prices a worker pool at $11.61/month in europe-west1 after the free tier [V]. My rate arithmetic gives about $4.50 (min-instance idle, request-based) and about $45 (instance-based service), and the sources disagree, so use the pricing calculator [E]. Either way one always-on service consumes or exceeds the whole £5 budget.
3. Free tiers that fit: Pub/Sub 10 GiB/month, Firestore 1 GiB with 50k reads and 20k writes per day, GCS 5 GB (only in us-west1, us-central1 or us-east1), Secret Manager 6 versions, Artifact Registry only 0.5 GB, Scheduler 3 jobs. The 0.5 GB Artifact Registry limit is the likeliest surprise bill (a CPU torch/ONNX image is 0.5-2 GB). [V]
4. Pinecone Starter is free but AWS us-east-1 only, 2 GB, 2M writes, 1M reads/month, 5 indexes, and usage past the cap is blocked, not billed. The cheapest paid plan is the new Builder at $20/month flat (about £15). Standard has a $50/month minimum. [V]
5. Pinecone is unnecessary at this scale: Signal's corpus (tens of thousands of 384-d vectors) fits in an in-process index (numpy/FAISS/sqlite-vec) or Neon/Supabase free pgvector. Subscription matching is "item vs N stored subscription vectors", which is tiny. [E]
6. Pub/Sub and NATS JetStream differ (Pub/Sub has native DLQ and seek; JetStream has no DLQ, only a max-deliveries advisory). The Pub/Sub emulator officially supports ordering, replay, dead-letter forwarding and retry policies, but not seek-to-timestamp on ordered subscriptions, retention config or UpdateTopic/UpdateSnapshot. Hide both behind a broker interface. [V]
7. Data is cheap and legal: arXiv metadata is CC0 (Kaggle dump 1.7M+ papers, 5.7 GB, CC0), OpenAlex is CC0 with a free key ($1/day), HN Firebase is open, GitHub unauthenticated is only 60 requests/hour (use a token: 5,000/hour). Reproducible demo: freeze a slice of the Kaggle arXiv snapshot plus an HN dump into a JSONL file in the repo or a GCS bucket. [V]
8. Embedding default: bge-small-en-v1.5 (MIT, 384-d, MTEB retrieval 51.68 [V]); arctic-embed-xs (50.15 [V], 22.6M params, faster) as the low-CPU fallback. all-MiniLM-L6-v2 is faster but roughly 10 points lower (its 41.95 is [M]). ONNX int8 means quantising bge-small yourself; arctic repos ship int8 ONNX. Speeds are [E].
9. Cheapest realistic cloud: local plus static frontend plus recorded data at about $0 (a). Serverless GCP (b) can stay $0-5 only if workers are request-driven (Pub/Sub push or Scheduler), not long-lived. A VPS (c) is about EUR 5.49 plus VAT and runs Compose unchanged.
10. Hidden-cost traps: Cloud NAT ($0.0014/VM-hr plus $0.045/GiB), global LB forwarding rule ($0.025/hr, about $18/month), Premium internet egress $0.12/GiB beyond free, Artifact Registry over 0.5 GB, Cloud Build minutes. Cloud Run's budget spend cap pauses workloads (5xx) rather than just alerting. [V]

Method: all pages fetched live on 2026-12-02 with `curl` via the Bash tool (no WebSearch/WebFetch tool existed in this session; a DuckDuckGo search attempt returned nothing). HTML was stripped to text and grepped. Hugging Face data came from `huggingface.co/api/models/*`, Kaggle from `kaggle.com/api/v1/datasets/view/...`.
Tags: **[V]** verified on the cited page today; **[E]** estimate or arithmetic from verified figures; **[M]** from memory/unverified, treat with suspicion.
Prices are USD as published. Assumed £1 = about $1.30 **[E]**, so the £5 cap is about $6.50.

---------------------------------------------------------------------
## 1. Google Cloud free tiers and prices

### Cloud Run (https://cloud.google.com/run/pricing, curl; https://cloud.google.com/free/docs/free-cloud-features, curl)
- Request-based billing free tier per month: 2,000,000 requests, 180,000 vCPU-s, 360,000 GiB-s (the free-features page also says 1 GB outbound from North America). [V]
- Instance-based billing free tier: 240,000 vCPU-s, 450,000 GiB-s (no request charge). [V]
- Free tier is "based on us-central1 pricing", aggregated across projects by billing account, applied as a spend discount at Tier 1 pricing. So it is not region-locked, but the discount is worth only the Tier 1 dollar value; Tier 2 regions (e.g. europe-west2 London) have higher rates so the free tier covers fewer seconds. [V; Tier 2 rate not extracted]
- Request-based rates (Tier 1): active CPU $0.000024/vCPU-s; active memory $0.0000025/GiB-s; idle (min instance) CPU $0.0000025/vCPU-s; idle memory $0.0000025/GiB-s; requests $0.40/million. [V]
- Instance-based rates: CPU $0.000018/vCPU-s; memory $0.000002/GiB-s. Billed for the whole instance lifetime, minimum 1 minute. [V]
- Min-instance idle cost, 1 vCPU/0.5 GiB, 30 days (2.592M s): CPU $6.48 + memory $3.24 = $9.72, minus up to $5.22 free-tier value = about $4.50/month if the free tier can offset idle time (not confirmed; the free tier is stated for active time). [E]
- Instance-based always-on service, same size, at the rates above: about $49 minus about $5 = about $44/month. [E]
- Cloud Run docs say idle instances (including min-instances) can be shut down at any time, and service instances scale down after at most 15 minutes of idle (https://cloud.google.com/run/docs/configuring/billing-settings, curl). For one long-lived instance, docs point to a "Cloud Run instance" that can run up to 7 days. [V]
- gRPC: all types, unary and streaming, supported. Configure the service for HTTP/2 for streaming. gRPC client connections terminate at Google's edge load balancer; during scale-in the LB sends GOAWAY to backends; each stream counts once against max concurrent requests (https://cloud.google.com/run/docs/triggering/grpc, curl). [V]
- Request timeout: default 5 min, max 60 min (3600 s); above 15 min Google recommends retries and reconnect tolerance (https://cloud.google.com/run/docs/configuring/request-timeout, curl). [V]
- WebSockets and other streaming (SSE is an HTTP response stream) work with no extra config but are still subject to the request timeout; docs say raise timeout, make clients reconnect, consider session affinity (best effort), "don't enable HTTP/2 end-to-end" for WebSockets, and synchronise state between instances (https://cloud.google.com/run/docs/triggering/websockets, curl). [V]
- Cloud Run **worker pools** (pull-style background workers, no request/ingress) have their own table: CPU $0.000011244/vCPU-s and memory $0.000001235/GiB-s in the table I read, and Google's worked example 6 prices one always-on 1 vCPU/512 MiB worker pool in europe-west1 at $11.61/month with the free tier ($16.83 without). Examples 4 and 5 (10M requests/month at 0.167 vCPU: $7.25; hourly 1-minute job: $0.00) are also on the pricing page [V]. My table arithmetic does not reproduce $16.83 (I get about $30), so treat the example as authoritative and re-check in the calculator. Worker pools suit Pub/Sub pull subscribers. [V/E]
- Budget spend caps: on hitting a cap Google pauses Cloud Run workloads and services return 5xx. [V]
- Source deploys use Cloud Build plus Artifact Registry; if you exceed the AR free tier you pay even if Cloud Run is in the free tier. Cloud Build free: 2,500 build-min/month on e2-standard-2 (free-features page). [V]

### Pub/Sub (https://cloud.google.com/pubsub/pricing, curl)
- Message delivery basic: first 10 GiB/month free per billing account, then $40/TiB. Minimum 1 KB assessed per publish request and per delivery, so tiny messages are billed as 1 KB (batch publishes). [V]
- Retention storage $0.27/GiB-month (topic retention, retained acked messages, snapshots, backlog older than 1 day). [V]
- Estimate: 100k items/month x 1 KB x (1 publish + 3 subscriber deliveries) is about 0.4 GB/month, far inside the 10 GiB free tier; even 100k/day is about 12 GB, about $0.08 over. [E]
- Push to Cloud Run: Pub/Sub initiates HTTPS requests, adjusts rate by success responses, ack = 2xx response (https://cloud.google.com/pubsub/docs/push, curl). Works with scale-to-zero. Fan-out to "several matching workers" = one subscription per worker type. [V]
- Pull / StreamingPull needs a long-lived process, so it does not suit request-based Cloud Run unless instance-based billing or min-instances. [E from V]
- Ordering keys: enabled per subscription; within-key order; redelivery of one message triggers redelivery of all later messages with that key; 1 MBps limit per key (https://cloud.google.com/pubsub/docs/ordering, curl). [V]
- Exactly-once: pull subscriptions only (not push/export); guarantee holds only within one region; adds publish-to-subscribe latency (https://cloud.google.com/pubsub/docs/exactly-once-delivery, curl). [V]
- Dead-letter topics: max delivery attempts 5-100 (default 5), counting is approximate and best-effort, can reset to zero (https://cloud.google.com/pubsub/docs/dead-letter-topics, curl). [V]
- Seek/replay: snapshots live at most 7 days (7 days minus oldest unacked age); minimum 1 hour; seek to timestamp or snapshot (https://cloud.google.com/pubsub/docs/replay-overview, curl). [V]

### Firestore (https://cloud.google.com/firestore/pricing, curl)
- Free quota, one free database per project, resets about midnight Pacific: 1 GiB stored, 50,000 reads/day, 20,000 writes/day, 20,000 deletes/day, 10 GiB/month egress. Named (non-default) databases get no free quota. [V]
- Paid: reads $0.03/100k, writes $0.09/100k, deletes $0.01/100k. [V]
- Region/mode restriction on free quota not stated on the page beyond "one free database"; check that the free DB is the `(default)` one. [V/E]

### Cloud Storage (https://cloud.google.com/storage/pricing, curl)
- Always Free: 5 GB-months Standard storage, 5,000 Class A ops, 50,000 Class B ops, 100 GB/month NA egress, **only in us-west1, us-central1, us-east1** (aggregated across the 3). A bucket in London/EU gets no free storage. [V]

### Artifact Registry (https://cloud.google.com/artifact-registry/pricing, curl)
- Free: first 0.5 GB-month storage per billing account; above that $0.000136986 per GiB-hour (about $0.10/GiB-month). Data in is free; egress within the same location to Google services is free; cross-region US/Canada $0.01/GB, Europe $0.02/GB, Asia $0.05/GB. [V]

### Secret Manager (https://cloud.google.com/secret-manager/pricing, curl)
- Free per billing account/month: 6 active secret versions, 10,000 access operations, 3 rotation notifications. Over: $0.03 per 10,000 accesses; active versions $0.06/version-month (rate on page $0.000082192/hr). [V]

### Cloud Trace, Logging (https://cloud.google.com/stackdriver/pricing, curl)
- Trace ingestion $0.20/million spans, first 2.5 million spans/month free. Spans auto-generated by Cloud Run are non-chargeable. [V]

### Cloud Scheduler (https://cloud.google.com/scheduler/pricing, curl)
- 3 jobs/month free per billing account (not per project); $0.10 per job-month after. Scheduler HTTP target default timeout 3 min (request-timeout page). [V]

### Other free-tier notes
- Cloud Run 1 GB/month NA egress free; GCS 100 GB/month NA; Firestore 10 GiB/month. Beyond: Premium-tier internet egress $0.12/GiB (https://cloud.google.com/vpc/network-pricing, curl). [V]

---------------------------------------------------------------------
## 2. Pinecone (https://www.pinecone.io/pricing/, curl, "Updated November 2026")
| Item | Starter (free) | Builder | Standard |
|---|---|---|---|
| Price | $0 | $20/month flat | $50/month minimum usage (3-week trial, $300 credit) |
| Cloud/region | AWS us-east-1 only | any cloud/region (AWS, Azure, GCP) | any |
| Indexes | up to 5 | 10 per project | 20 per project |
| Namespaces/index | 100 | 1,000 | 100,000 |
| Storage | 2 GB | 10 GB | unlimited, $0.33/GB-mo |
| Write units | 2M/month | 5M/month | $4-4.50/M |
| Read units | 1M/month | 2M/month | $16-18/M |
| Egress | 1 GB/month | 10 GB/month | $0.10/GB, 100 GB included |
| Projects/users | 1 / 2 | 5 / 5 | 20 / unlimited |
- Starter/Builder: usage past a monthly allowance is blocked until reset or upgrade, not billed. [V]
- Read unit = 1 per GB of namespace searched (minimum 0.25); write unit = 1 per KB upserted with a minimum of 5 per request, so batch upserts. [V]
- Inactivity pausing/archiving: not found on the pricing page nor on docs.pinecone.io database-limits, object-limits, rate-limits or understanding-indexes (all fetched .md). Not claiming any policy; verify before leaving a demo idle for weeks. [V that absent from those pages]
- Region matters: Starter is AWS-only, so a GCP-hosted app crosses clouds (latency, egress). [V]
- Promo: double included embedding tokens through 2026-12-31. [V]
- Cheapest paid = Builder $20/month (about £15), which already blows the £0-5 budget. [V]
- Alternative noted by Pinecone: pg_pinecone Apache-2.0 extension. [V]

---------------------------------------------------------------------
## 3. Alternatives at about £0 (one line each)
- **Fly.io** (https://fly.io/docs/about/pricing/, curl): Free plan = $1 credit with no card, $5 usage/month once a card is added, up to 3 Machines. Cheapest always-on shared-cpu-1x 256 MB = $2.19/30 days plus egress $0.02/GB (NA/EU). Managed Postgres Developer plan $4. Machines can auto-stop. Supports TCP/gRPC natively. [V]
- **Render** (https://render.com/pricing, curl): Free web service ($0, 512 MB, "limitations apply" and I did not follow the link; spin-down on idle is [M]); Starter $7/month 512 MB; Free Postgres 256 MB ($0) vs $6/month paid. Web services support HTTP/2. [V partly]
- **Railway** (https://docs.railway.com/reference/pricing/plans, curl): Free plan $1 free usage/month, no card, 1 replica, 0.5 GB RAM, 1 vCPU, "can sleep when idle"; Hobby $5/month. [V]
- **Oracle Cloud Always Free** (https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm, curl): Ampere A1 first 1,500 OCPU-hours and 9,000 GB-hours/month = equivalent to **2 OCPU / 12 GB** for Always Free tenancies (lower than the older 4 OCPU/24 GB folklore); also 2 AMD micro VMs. Idle instances may be reclaimed (7 days with 95th-percentile CPU, network and memory all under 20%). Needs a card; capacity often unavailable [M]. [V]
- **Hetzner Cloud** (https://www.hetzner.com/cloud/regular-performance, curl): CPX02 1 vCPU AMD, 1 GB, 20 GB NVMe EUR 5.49/month excl. VAT (EUR 0.0088/hr), 20 TB traffic in EU; page shows "currently unavailable" for that listing and the Cost-Optimized line "currently not available" on 2026-12-02; next CPX12 2 GB 40 GB EUR 9.99 (EUR 0.0160/hr). Bill capped at monthly price. Not free, but cheapest sane VPS. [V]
- **Neon** (https://neon.com/pricing, curl): Free $0, no card, 100 projects, 100 CU-hrs/month/project, 1 GB storage/project, up to 2 CU (8 GB), scale-to-zero; pgvector availability is [M] (it was supported historically). [V partly]
- **Supabase** (https://supabase.com/pricing, curl): Free: 500 MB database, shared CPU 500 MB RAM, "Free projects are paused after 1 week of inactivity"; Pro $25/month. pgvector support [M]. [V partly]
- **Static frontend:** Cloudflare Pages free: 500 builds/month, 5 concurrent builds (https://developers.cloudflare.com/pages/platform/limits/, curl). Vercel Hobby: first 100 GB Fast Data Transfer (https://vercel.com/docs/plans/hobby, curl); Hobby being non-commercial-only is [M]. [V partly]

---------------------------------------------------------------------
## 4. Architecture-relevant semantics

### Cloud Run scale-to-zero, cold start, gRPC and SSE
- Scale-to-zero (min-instances 0) means the first request after idle pays container start plus model load. A CPU embedding model (ONNX, 30-140 MB) typically adds seconds to tens of seconds [E]; cold-start numbers are not published on the pricing/docs pages I fetched.
- A gRPC server-stream or SSE response is one open request: bounded by the request timeout (max 60 min) and holds the instance active (billed at active rates) for that time. Clients must reconnect with backoff, and server logic must resume from a cursor (e.g. Last-Event-ID, last offset). [V for limits; E for pattern]
- Because the edge LB, not your container, terminates the client connection, gRPC keepalive tuning does not reach your instance, and scale-in sends GOAWAY (reconnect expected). [V]
- Implication: model workers as push-driven, stateless request handlers (Pub/Sub push to Cloud Run, idempotent), not as persistent gRPC subscribers. Keep a "gRPC fan-out" demo local (Compose) or on a VPS; on GCP run it as unary or short stream calls. [E]
- SSE to browsers: works on Cloud Run within the 60-min cap if the browser reconnects; a min-instance=1 service or instance-based billing makes SSE reliable (cost above). With multiple instances, an SSE client connected to instance A never sees events consumed on instance B, so fan out via Pub/Sub, Firestore listeners or Redis, not memory. [V WebSockets doc says synchronise between instances; E for SSE]

### NATS JetStream vs Google Pub/Sub (semantic differences that complicate tests)
| Aspect | Pub/Sub | JetStream |
|---|---|---|
| Delivery model | Subscriptions are server-side durable objects, one per consumer group | Stream plus durable consumers (pull or push) |
| Ack deadline | Default 10 s, min 10 s, max 600 s, per subscription [V: subscription-properties page] | `AckWait` per consumer: server waits this long then redelivers; default value not on the page I read (30 s is [M]); ignored when BackOff is set [V: nats.docs consumers.md] |
| Redelivery | Until acked or retention ends (default 7 days, max 31 [V]); retry/backoff policy optional | `MaxDeliver` default -1 (redeliver until acked); `BackOff` delay list overrides AckWait but not applied to nak [V] |
| Ordering | Only per ordering key, opt-in per subscription; redelivery of one replays later ones in key [V] | Per-stream sequence order; redeliveries can interleave with newer messages unless MaxAckPending=1 [M]; ordered consumers exist for replay [V] |
| DLQ | Native dead-letter topic, 5-100 attempts, approximate [V] | No DLQ: messages hitting MaxDeliver "stay in the stream" and an advisory notification is emitted [V]; republish from the advisory yourself |
| Replay/seek | Seek to timestamp/snapshot, snapshots max 7 days [V] | DeliverPolicy: DeliverAll, DeliverLast, DeliverNew, DeliverByStartSequence, DeliverByStartTime, DeliverLastPerSubject, set at consumer creation [V] |
| Exactly once | Pull only, single region [V] | Stream Duplicate Window (2m0s in the docs example) with `Nats-Msg-Id` [V window; header name M] plus double-ack [M] |
| Delivery default | at-least-once | at-least-once |
- Test risk: DLQ attempt counts are approximate in Pub/Sub, so tests asserting an exact count are flaky. Ordering is per key only. Hide both behind a small `Broker` interface (publish, subscribe, ack, nack, dead-letter, replay) and test the contract on each backend. [E]
- Pub/Sub emulator (https://cloud.google.com/pubsub/docs/emulator, curl, page updated 2026-11-10) [V]: "Supported features" lists publishing, push and pull receive, **ordering messages, replaying messages, forwarding to dead-letter topics, retry policies**, Avro schemas and filtering. "Known limitations": UpdateTopic and UpdateSnapshot RPCs, IAM, configurable message retention (everything kept forever), subscription expiry, protobuf schemas not supported; BigQuery subscriptions and SMTs are accepted but inert; **seek to a timestamp for ordered subscriptions is not supported**. Also no console/gcloud pubsub commands, port 8085, state lives only for the emulator session.
- Test implication: DLQ, ordering and snapshot replay can be tested in the emulator, but retention expiry, exact DLQ attempt counting and timestamp-seek on ordered subscriptions cannot be trusted there. [E]

---------------------------------------------------------------------
## 5. Data sources

### arXiv
- API terms (https://info.arxiv.org/help/api/tou.html, curl): metadata is CC0 ("You are free to use descriptive metadata ... under CC0"); rate limit for legacy APIs (OAI-PMH, RSS, arXiv API): no more than one request every 3 seconds, single connection; limits apply to all machines under your control together. Full-text content is NOT CC0: licences vary by submitter. [V]
- OAI-PMH (https://info.arxiv.org/help/oa/index.html, curl): new papers appear around 10:30 pm ET Sunday-Thursday; resumption tokens expire daily; formats include an arXiv-specific format with category and licence info. Good for incremental harvest since a datestamp. [V]
- Bulk (https://info.arxiv.org/help/bulk_data.html, curl): metadata via OAI-PMH; full text via Kaggle and Amazon S3. [V]
- Kaggle "arXiv Dataset" (https://www.kaggle.com/datasets/Cornell-University/arxiv, via kaggle.com/api/v1/datasets/view, curl): "1.7M+ scholarly papers across STEM", 5,744,291,988 bytes, licence **CC0: Public Domain**. [V] Downloading needs a free Kaggle login/token. [M]

### OpenAlex (https://docs.openalex.org/how-to-use-the-api/rate-limits-and-authentication, redirects to https://help.openalex.org/api/authentication/, curl; page dated 2026-11-29)
- Data is CC0. Keyless use allowed; a free key raises the daily budget 10x to **$1/day** (so keyless is about $0.10/day [E]); keys are required for cursor paging past the first page. [V]
- Per-second limits: no key 10 rps, free key 30 rps. Costs per call: singleton free, list $0.0001, search $0.001. So $1/day is about 10,000 list calls/day. Budget resets midnight UTC. [V]
- One app gets one free key; do not rotate multiple free accounts. [V]
- New free accounts are paced to $0.10 per 5 minutes for the first $1. [V]

### Hacker News
- Firebase API (https://github.com/HackerNews/API, curl): `https://hacker-news.firebaseio.com/v0/...` (item, topstories, newstories, updates, maxitem); the page I fetched states no explicit rate limit. [V]
- Algolia HN search (https://hn.algolia.com/api): page is JS-rendered; the `/api/v1/search_by_date` endpoint returned HTTP 200 with no rate-limit headers. The documented limit (about 10,000 requests/hour/IP) is [M]. Use `search_by_date` with `numericFilters=created_at_i>X` for backfill.

### GitHub REST (https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api, curl)
- Unauthenticated: 60 requests/hour per IP; authenticated user: 5,000/hour; GITHUB_TOKEN in Actions: 1,000/hour/repo; secondary limits: max 100 concurrent requests. [V]
- Events (https://docs.github.com/en/rest/activity/events, curl): public events timeline up to 300 events, last 30 days only; ETag with 304 not counting toward the limit; `X-Poll-Interval` 60; "not built to serve real-time use cases ... event latency anywhere from 30s to 6h". So for new releases use per-repo `/repos/{o}/{r}/releases` or the releases Atom feed with ETag polling, not the events firehose. [V]
- Metadata licence: GitHub Terms of Service section H (API Terms) applies; abuse or excessively frequent requests can suspend API access (https://docs.github.com/en/site-policy/github-terms/github-terms-of-service, curl) [V]. No CC0-style metadata grant found; repository content carries each repo's own licence [M]. Store titles, URLs, short descriptions and link back.

### RSS legality
- No primary source fetched. Practical position [M/E]: RSS/Atom feeds are published for syndication; ingest headline, summary and link (as the feed gives them) and link out, honour robots.txt and feed ETag/Last-Modified, do not republish full article bodies, and respect each site's terms. This is not legal advice. Prefer feeds from sites that state permissive terms (arXiv, GitHub Atom, HN).

### Recommended reproducible demo dataset
- A frozen slice of the Kaggle arXiv metadata (CC0), e.g. cs.* categories for a chosen date range (about 100-300k abstracts), stored as JSONL/Parquet, plus an HN story dump from Algolia `search_by_date` for the same range, and a handful of saved GitHub release Atom feeds. Pre-compute embeddings once (ship the .npy, about 150 MB for 100k x 384 float32; int8 or float16 halves it) so the demo works with no live API and no model download. Replay with original timestamps compressed. [E]

---------------------------------------------------------------------
## 6. Small CPU embedding models
Retrieval scores = mean nDCG@10 over the 15 standard MTEB retrieval tasks (CQADupstack subsets averaged first), computed from each model card's `model-index` via huggingface.co/api (verified for those 6 models; all-MiniLM-L6-v2 card has no embedded MTEB results, 41.95 is [M]). Params from HF safetensors totals.
| Model | Dim | Params | MTEB retr. nDCG@10 | Licence | ONNX on HF repo | CPU speed (est.) |
|---|---|---|---|---|---|---|
| all-MiniLM-L6-v2 | 384 | 22.7M | about 41.95 [M] | Apache-2.0 [V] | yes: fp32, O1-O4, qint8 arm64 [V] | fastest: 6 layers, about 1x [E] |
| bge-small-en-v1.5 | 384 | 33.4M | 51.68 [V] | MIT [V] | model.onnx [V] | about 2x slower than MiniLM (12 layers) [E] |
| e5-small-v2 | 384 | 33.4M | 49.04 [V] | MIT [V] | fp32, O4, qint8 avx512_vnni [V] | about 2x [E]; needs "query:"/"passage:" prefixes [M] |
| gte-small | 384 | 33.4M | 49.46 [V] | MIT [V] | fp32, O4, qint8 avx512_vnni [V] | about 2x [E] |
| nomic-embed-text-v1.5 | 768 (Matryoshka, can truncate) | 136.7M | 53.01 [V] | Apache-2.0 [V] | fp32, fp16, int8, q4, bnb4 [V] | about 5-8x slower than bge-small [E]; needs "search_query:" prefix [M] |
| snowflake-arctic-embed-s | 384 | 33.2M | 51.98 [V] | Apache-2.0 [V] | fp32, fp16, int8, q4, quantized [V] | about 2x [E] |
| snowflake-arctic-embed-xs | 384 | 22.6M | 50.15 [V] | HF metadata blank; model card says Apache-2.0 [M] | fp32, fp16, int8, q4, quantized [V] | about 1x-1.3x (6 layers) [E] |
- CPU throughput was not benchmarked (no verified numbers; the "x" figures come from layer count and width). A 5-minute local benchmark with onnxruntime on the target CPU is recommended.
- Recommendation: **snowflake-arctic-embed-xs** (best speed/quality for short text, 22.6M params, ONNX int8 available) or **bge-small-en-v1.5** if you want MIT licence certainty. Use int8 ONNX (about 25-35 MB). Nomic only if you want Matryoshka and 768-d flexibility and accept the cost. Use max_len 128-256 for titles and abstracts to cut compute. [E]
- Whatever you choose, pin model revision and store the model id with each vector; re-embedding on swap is cheap at demo scale.

---------------------------------------------------------------------
## 7. Monthly cost estimates (USD; about £0.77 per $1) [E]
Assumptions: light demo traffic (under 5k page views, under 100k items/month, fewer than 20 subscriptions), one region.
| Line | (a) Local + static frontend + recorded data | (b) GCP serverless, scale-to-zero | (c) Single small VPS, Compose |
|---|---|---|---|
| Compute | $0 (laptop) | Cloud Run within free tier if request-driven: $0; one always-on 1 vCPU/512 MiB instance: $4.50-$44 by my arithmetic, $11.61 by Google's worker-pool example [E/V] | Hetzner CPX02 about EUR 5.49 (about $6) + VAT; unavailable at listing time, use CPX12 EUR 9.99 for 2 GB; Oracle 2 OCPU/12 GB free (if capacity) |
| Messaging | NATS container $0 | Pub/Sub $0 (under 10 GiB) | NATS container $0 |
| Metadata DB | SQLite / local Postgres $0 | Firestore $0 (within 50k reads/20k writes per day) | SQLite/Postgres in Compose $0 |
| Vector index | in-process / pgvector $0 | in-process on Cloud Run with index snapshot in GCS $0; Pinecone Starter $0 (AWS-only) or Builder $20 | in-process / pgvector $0 |
| Frontend | Cloudflare Pages / Vercel free $0 | same, or Cloud Run $0-1 | same or Caddy on the VPS $0 |
| Registry/secrets/scheduler | $0 | AR $0 under 0.5 GB then about $0.10/GiB-mo (a 1.5 GB image about $0.10); Secret Manager $0; Scheduler 3 jobs $0 | $0 (use .env) |
| Egress | $0 | 1 GiB free on Cloud Run, then $0.12/GiB | included 20 TB (EU) |
| **Total** | **about $0** | **about $0-6 (request-driven), about $5-12 with one always-on instance, up to about $45 per always-on gRPC service** | **about $6-12 (about £5-9)** |
- Hidden costs list for (b): (1) Artifact Registry over 0.5 GB (torch images are large, and each tag counts; add a cleanup policy); (2) min-instances (idle CPU and memory billed continuously); (3) Cloud NAT if you use VPC egress for fixed IP or Pinecone allowlist: $0.0014/VM-hr plus $0.045/GiB; (4) global external Application LB: first 5 forwarding rules $0.025/hr (about $18/month) plus data processing, needed only for custom domain with Cloud Armor/CDN (Cloud Run domain mappings and run.app avoid it); (5) Premium egress $0.12/GiB; (6) cross-cloud Pinecone traffic (Starter is AWS us-east-1 only, so egress from GCP plus latency); (7) Cloud Build minutes after 2,500; (8) logging beyond free allotment, so lower log verbosity; (9) Pub/Sub 1 KB minimum per message, retained messages $0.27/GiB-mo; (10) Firestore named DBs have no free quota. [V rates for NAT, LB, AR, egress, Firestore; E for the totals]
- Set a Cloud Billing budget with the Cloud Run spend cap, noting it pauses services (5xx) rather than merely alerting. [V]

## Open items for verification before committing
1. Pinecone Starter inactivity-pause policy (not on pricing page).
2. Pub/Sub emulator: confirm DLQ forwarding and ordered redelivery behave like production in a spike.
3. Local CPU benchmark of the shortlisted models.
4. Cloud Run Tier 2 (europe-west2) per-second rates and whether to pick us-central1 to maximise the free tier and the GCS free region.
5. Algolia HN rate limit (page is JS-rendered).
6. Neon/Supabase pgvector on free tiers (not found on the fetched pricing text).
7. JetStream default AckWait value (not on the consumers doc page I read).
