# Industry patterns for semantic pub/sub (prospective search), 2026-12-02

## TL;DR
1. Web access worked (curl, arXiv/OpenAlex/Semantic Scholar/GitHub APIs). Full text was read only for Neural Router and the IVF/ANN papers; OpenPubSub and SemanticPeer (IEEE/Elsevier, 418/403) and DISPS (closed; README only) are abstract-level.
2. Nobody ships "embed subscriptions, k-means them, hash partitions to workers, scatter-gather nearest-k" for prospective search. Closest: Neural Router (k-means + centroid-threshold routing, but to LLM matchers) and OpenPubSub (semantic space partitioning, P2P).
3. Neural Router's own ablation (LLM pipeline, 19/201 subscriptions) shows cluster routing LOST recall: 0.674 (no clustering) vs 0.398 (cluster-only), F1 0.656 vs 0.443. Evidence against clustering at small scale, with caveats.
4. Classic percolators (Elasticsearch, Lucene Monitor, App Engine Prospective Search) are term-based; they prune candidate queries with an inverted index of extracted terms. No kNN/vector percolation is documented in the ES percolator docs.
5. Production distributed vector search routes to a subset of partitions (IVF-style, e.g. Google's partition+routing paper, SPFresh/SPANN) but reports TOP-K recall (e.g. ~90% 10-recall operating points). Bing replaced clustered partition-and-route with one distributed graph, citing hot partitions and availability.
6. Threshold delivery differs: a missed partition silently drops a notification. Nearest-k routing is lossy by design; a lossless variant needs a centroid-plus-radius bound [E].
7. Milvus partition key is a scalar hash with filter pruning, Qdrant fans out to "relevant shards" (narrowed only by user shard keys), Pinecone routes to "slabs"; none does semantic query-to-partition routing for filters.
8. At 100k subs, 4 ms brute force (prior measurement) beats any RPC fan-out; Vespa's own docs prefer exact streaming scan over ANN for small subsets.
9. Delivery plumbing (outbox, idempotency keys, DLQ, at-least-once) is industry standard and worth building; it matters more than the matching partition scheme.
10. Verdicts: rendezvous hashing = standard; k-means partitions + nearest-k scatter = reasonable learning choice (unusual for thresholds); gRPC scatter at this scale = overengineered.
11. Simpler design: one process, brute-force matrix multiply (batch items), threshold, outbox table, idempotent sender; add k-means pruning only after measuring need.
12. Labels: [V] verified this session, [M] memory, [E] my assessment. URLs are listed with the tool (curl unless stated).

---------------------------------------------------------------------

## 1. The four papers

### 1.1 OpenPubSub (IEEE IoT Journal 2022, doi 10.1109/JIOT.2022.3158088)
Source read: abstract via OpenAlex API and Semantic Scholar API (curl) https://api.openalex.org/works/doi:10.1109/JIOT.2022.3158088 ; PDF URL https://ieeexplore.ieee.org/ielx7/6488907/9881201/09731505.pdf returned HTTP 418 to curl. FULL TEXT NOT READ. Fields below that are not in the abstract are "not determinable".
- Architecture [V, abstract]: peer-to-peer content-based approximate semantic pub/sub for multimedia IoT. Hybrid event routing = rendezvous routing + gossiping over a structured P2P network built on a high-dimensional semantic vector space instead of logical key spaces. Methods: partition the space, build a semantic DHT by bootstrapping, approximate semantic lookup, interest-based node clustering.
- Partitioning/routing [V, abstract only]: space partitioning + rendezvous; details of how subscriptions map to partitions not determinable.
- Regions spanning, churn: not determinable (abstract silent). Evaluation setup/datasets: not determinable.
- Headline [V]: against an approximate-matching recall upper bound of 56.7%, rendezvous routing reaches up to 54% recall with 44% less messaging; hybrid reaches up to 43.8% recall with 59% less messaging.
- Borrow [E]: the rendezvous idea (subscriptions and events meet at a deterministic node) and the explicit recall-vs-messaging trade-off as the evaluation frame.
- Avoid [E]: P2P/DHT machinery and a recall that is only ~43-54% of an already-approximate bound; unacceptable for threshold delivery.

### 1.2 SemanticPeer (FGCS 2022, doi 10.1016/j.future.2022.02.016)
Source: abstract via OpenAlex (curl) https://api.openalex.org/works/doi:10.1016/j.future.2022.02.016 ; ScienceDirect PDF returned HTTP 403. FULL TEXT NOT READ.
- Architecture [V, abstract]: distributed lookup protocol replacing key-based DHT routing with a word-embedding vector space (a distributional model of word meaning) to route unstructured-content labels; "novel distributed lookup protocol and algorithm to construct a P2P network and route content".
- Headline [V]: >97% recall in routing accuracy (finding the node responsible for a data item in a few hops); >90% recall approximately matching two semantically related terms via rendezvous routing.
- Subscriptions spanning regions, churn, datasets: not determinable from the abstract.
- Borrow [E]: measure routing recall separately from matching recall. Avoid [E]: word-level (term) vectors, not sentence embeddings; it routes terms, not threshold matches on documents.

### 1.3 DISPS, "Semantic Publish/Subscribe Over Evolving Topics" (ICDE 2026)
Sources: abstract via OpenAlex (curl); code README, grid-search and dimension docs via GitHub raw/API (curl) https://github.com/yyyyyyyan7/DISPS . Paper PDF closed. README still says "(Under review)". No result numbers are in the README.
- Architecture [V, README]: dual index. ProtoIndex = low-latency proto-clustering of incoming documents using ANN search. TopicIndex = hierarchical index of topics represented by dynamically generated pivot embeddings (pivot aging, merging of close topics, pruning of obsolete ones). LocalPair Distance (distance using pairs of nearest points) for cluster assignment. "Dynamic top-k matching": each subscriber keeps its top-k relevant topics, updated as topics drift.
- So subscriptions are matched to TOPICS (clusters of the document stream), top-k per subscriber, not thresholded per-document similarity. Opposite direction from the user design: DISPS clusters documents, the user design clusters subscriptions [V README; E comparison].
- Updates/churn [V]: topic drift handled by pivot updates; subscription churn not described in what was read.
- Evaluation [V, README/doc]: tuned on a "TSet" dataset with NMI, FastMatchRate (share of documents assigned to an existing topic without second pass) and runtime; README claims short-text (tweets) and long-text (news, scientific abstracts) streams, embeddings BGE/GIST/GTE. Dimension study: 384 and 768 d (BGE-small, multilingual-e5-base) gave lower NMI/FMR than 1024 d (bge-large), 1536 d (gte-Qwen2) unstable. Grid example: alpha=0.60,beta=0.70 gave NMI 0.872, FMR 61.5%, 29.4 s on TSet.
- Headline numbers vs baselines: not verified (paper closed; abstract says only "consistently outperforms baselines in semantic similarity and processing efficiency").
- Borrow [E]: topic-first indexing of the DOCUMENT stream (cluster arriving items, match subscriptions to clusters) would fit arXiv/HN, where items are bursty and near-duplicate. Avoid [E]: pivot/drift machinery before a baseline exists; the paper's matching is top-k, not threshold. Caveat: its own doc says 384 d degrades clustering quality.

### 1.4 Neural Router (arXiv 2605.25701, May 2026)
Source: full text via curl https://arxiv.org/pdf/2605.25701 + pdftotext. Code: https://github.com/lloven/neural-router-experiments (named in paper; not opened).
- Architecture [V]: offline, subscriptions embedded (SBERT all-MiniLM-L6-v2, 384 d) and clustered with k-means; each cluster compressed by LLM-assisted cover/merge and assigned to an LLM backend by a quality-of-experience score (accuracy, cost, latency). Online, events are embedded and assigned to EVERY cluster whose centroid cosine exceeds a threshold tau (not nearest-k), queued per cluster, batched into an LLM prompt; LLM returns top-kappa matching subscriptions. Algorithms 2/3.
- Partitioning/routing [V]: k-means (sklearn), centroid cosine threshold tau; tau=0 sends every event to every cluster. Sweep: F1 plateaus above tau ~0.3 where a "centroid fallback" dominates; usable tau in [0.05, 0.2]; at tau=0 I=301 LLM invocations vs 31 at tau=0.3 (D1, A3, Qwen-7B).
- Regions/churn [V]: not handled; the paper states churning subscription sets and online/distributed operation are future work ("subscription updates" cost amortisable only offline).
- Evaluation [V]: offline multi-label retrieval on three datasets: CardiffNLP tweet topics (19 labels as subscriptions, 6,000 events), EUR-Lex (201 labels, long legal docs), CASAS smart-home sensors (19 activities). Six LLMs (Qwen 1.5B/7B/32B, Mistral 7B, Claude Haiku/Sonnet), seven baselines, 5 seeds.
- Headline numbers [V, Table 3, D1, Haiku]: raw LLM over all subscriptions (A0) precision 0.712 / recall 0.674 / F1 0.656, 450 invocations. Cluster-only (A1) 0.552 / 0.398 / 0.443, 4,679 invocations. No cosine filter (A6) F1 0.216, latency 16.2 s. Baselines: SBERT cosine precision 0.334 / recall 0.656 / F1 0.423; DistilBART-MNLI 0.434; BM25 0.082; GloVe/TF-IDF/Word2Vec about 0.10-0.11. Latency: >95% is LLM inference; embedding (<0.5 s for 11K events), clustering (<0.1 s) and cosine pre-filter (<0.01 s) are negligible. k sweep non-monotone: k=1 and k=19 beat k in {5,10,15}. Embedding models: F1 0.263-0.300 across four sentence encoders.
- Caveat [E]: the loss of recall from clustering is in an LLM pipeline with 19-201 subscriptions and label-description subscriptions, not 100k natural-language subscriptions; centroid routing of events to topic-like clusters is a hard case when labels are broad. Still, it is the only paper found that measures what routing costs in recall.
- Borrow [E]: SBERT cosine has high recall (0.656) but low precision (0.334); use embedding threshold as candidate generator and an optional LLM/cross-encoder verifier as a second stage; and the "route to all clusters above tau" rule instead of fixed nearest-k.
- Avoid [E]: LLM in the hot loop (seconds per batch); k-means with small k when subscriptions are few.

---------------------------------------------------------------------

## 2. Industry prospective search and vector routing

### 2.1 Elasticsearch / OpenSearch percolator
- Storage [V]: percolator-typed field stores each query parsed to a Lucene query (binary) plus an indexed field of terms extracted from the query. Source https://raw.githubusercontent.com/elastic/elasticsearch/main/docs/reference/query-languages/query-dsl/query-dsl-percolate-query.md (curl).
- Matching [V, same doc]: the document is put in a one-document in-memory Lucene index; a special query built from its terms selects candidate stored queries; candidates are then run for real. Queries whose terms cannot be extracted (e.g. wildcard) skip the pruning. Docs advise a dedicated index for percolator queries because "percolate queries do not scale in the same way as other queries", and a different number of primary shards.
- Sharding [V + E]: percolate is a normal `_search` query and responses carry `_shards`. Percolate queries live in a normal sharded index, so a percolate request is, per ES search semantics, executed on every shard of that index and merged [E; "broadcast to all shards" is not stated in the page; this is from ES search behaviour (M)]. There is no semantic routing.
- Vector/kNN percolation [V-absent]: the percolator mapping page (https://raw.githubusercontent.com/elastic/elasticsearch/main/docs/reference/elasticsearch/mapping-reference/percolator.md) lists limitations (no has_child/has_parent, no stored-field/_source script access, get-call-based queries) and does not mention vector or kNN queries. A GitHub issues search found nothing relevant (one unrelated issue). Conclusion: no documented kNN percolation [E]. OpenSearch percolate page (https://docs.opensearch.org/latest/query-dsl/specialized/percolate/) was fetched but my text extraction returned only navigation; not verified.
- Lucene Monitor (the open-source successor of the "Luwak" idea) [V]: package doc at https://raw.githubusercontent.com/apache/lucene/main/lucene/monitor/src/java/org/apache/lucene/monitor/package-info.java : register queries, match single docs or batches; a Presearcher extracts minimal term sets from queries into a query index and builds a disjunction from the document's terms to avoid running queries that cannot match; per-field metadata filters can restrict candidate queries; ParallelMatcher/PartitionMatcher for low-concurrency speed-up; persistent query index optional.
- Lesson [E]: the winning prospective-search trick is candidate pruning by an index over the QUERIES, not distribution. The semantic analogue of "extracted terms" is the query's partition/centroid.

### 2.2 Google App Engine Prospective Search (deprecated)
- [V] Archived doc https://web.archive.org/web/2016/https://cloud.google.com/appengine/docs/python/prospectivesearch/ (curl, HTTP 200): "Warning: the Prospective Search feature has been deprecated and is going to be removed." Described as a service that matches registered queries against real-time data streams; returns the ID of every registered query that matches a document; `subscribe()` registers (subscription id, query); `match()` matches all subscriptions within a topic and returns results through the Task Queue "to ensure that the application can scale", with a configurable number of subscription ids per task. Topics scope subscriptions; result keys retrieve stored documents.
- Lesson [E]: (a) topics = coarse pre-partition chosen by the user; (b) results delivered asynchronously through a queue in batches of subscription IDs, i.e. the outbox/queue pattern, not synchronous callbacks.

### 2.3 Vespa
- Stored queries [V]: Vespa "predicate fields" match queries to boolean constraints in a document (https://raw.githubusercontent.com/vespa-engine/documentation/master/en/schemas/predicate-fields.html). That is boolean attribute matching (ads-style), not vector subscriptions. No Vespa vector percolator was found [E].
- Streaming search [V]: https://docs.vespa.ai/en/streaming-search.html (curl): for data split into many small subsets where a query searches one subset, Vespa stores raw documents only, with no index; "attributes are only stored on disk so that the only data needed in memory is 45 bytes per document"; the page says ANN is "often unsuited" for personal data because it "doesn't surface all the most relevant documents"; large groups are auto-sharded over several content nodes and searched in parallel; mixing streaming and indexed modes in one cluster is discouraged.
- Lesson [E]: exact scan beats ANN when the searched set is small; this supports brute force for 100k subscriptions. Group-by-owner routing (Vespa `streaming.groupname`) is an exact routing key, unlike semantic partitions.

### 2.4 Redis, Qdrant, Milvus, Pinecone
- Redis Query Engine cluster routing: NOT VERIFIED (pages fetched, text extraction failed). [M] RediSearch on Redis Enterprise/OSS cluster fans a query to all shards through a coordinator and merges.
- Qdrant [V]: https://raw.githubusercontent.com/qdrant/landing_page/master/qdrant-landing/content/documentation/scaling/distributed_deployment.md (curl): "Each node that receives a request fans out the query to the relevant shards, merges the partial results"; user-defined sharding with `shard_key` (multitenancy, time-based) lets a query's shard-key selector choose which shards to read. Default placement is not semantic. [E] So: fan-out to all shards unless the caller supplies a shard key.
- Milvus [V]: https://milvus.io/docs/use-partition-key.md (curl): Partition Key = scalar field, hash then modulo partitions_num picks the partition; with a filter on the key, Milvus scans only matching partitions. Pruning by scalar filter, not by vector similarity [E]. Manu paper (arXiv 2206.13843, abstract via arXiv API): log-subscriber architecture (WAL/binlog as backbone, read components are independent subscribers), MVCC, delta consistency.
- Pinecone [V]: https://docs.pinecone.io/guides/get-started/database-architecture (curl): namespace data stored as immutable "slabs" in object storage; the query router "finds the slabs that hold relevant data" and sends the query to their executors, also searches the memtable, merges and dedups. Writes: logged with a sequence number (LSN) then returned 200 OK, i.e. durable before indexed. Pinecone does not say IVF or recall figures on that page [V-absent].

### 2.5 Is "nearest-k partitions" (IVF-style routing) used in production? Recall trade-offs
- Yes for top-k ANN, with caveats.
- Google/KIT "Unleashing Graph Partitioning for Large-Scale Nearest Neighbor Search" (VLDB 2025; arXiv 2403.01797; full text via curl). [V] Standard description: partition into shards, a lightweight router picks a small subset of shards, search within them; "known as IVF". Billion-scale DEEP, Text-to-Image, Turing; routing methods (hierarchical k-means subclustering "KRT", LSH "HRT") give up to 1.72x higher QPS at 90% 10-recall than the best competitor (geometric mean 1.27x); recall is reported as top-10 recall versus number of shards probed. The paper also reports replicating popular shards (hot partitions).
- SPFresh (arXiv 2410.14452, full text via curl) [V]: partition-based (SPANN style, posting lists) with LIRE incremental rebalancing; at 1% daily update on a billion-vector index uses 1% of the DRAM and under 10% of the cores of global rebuild, with 2.41x lower tail latency than DiskANN rebuild (intro). Fixed centroids cause recall to decline as data drifts; updating one third of vectors cost about one recall point and 4x tail latency in the baseline (Fig 2). [E] Relevance: subscriptions drift too; centroids need periodic or incremental rebalancing.
- Ada-IVF (arXiv 2411.00970, abstract): incremental IVF maintenance, up to 5x update throughput. [V]
- DistributedANN (arXiv 2509.06046, full text via curl) [V]: one 50-billion-vector DiskANN graph over >1000 machines on a distributed key-value store, 26 ms median latency, >100,000 QPS, "6x more efficient than existing partitioning and routing strategies that route the vector query to a subset of partitions"; replaced conventional scale-out for Bing. It lists clustered partitioning problems: load imbalance (popular clusters get the most traffic), availability (an unavailable partition drops a large chunk of the dataset and quality drops sharply), independent scaling of partitions.
- Harmony (arXiv 2506.14707, abstract) [V]: partitions by dimension and by vector to fix load imbalance; 4.63x throughput on four nodes, +58% under skew.
- Reading [E]: "route to nearest-k partitions" is the conventional billion-scale approach for TOP-K recall at ~90% targets, with documented hot-partition and availability costs. All sources report top-k recall. For threshold delivery no source measures what is lost. Lossless alternative: route an item to every partition whose centroid cosine plus the partition's max-member-angle can still reach tau (triangle-inequality bound on the sphere); [E, untested].

---------------------------------------------------------------------

## 3. Fan-out patterns (short)
- Fan-out on write vs read [M]: Twitter-style timelines push to follower lists on write for normal accounts and pull on read for very high-follower accounts (hybrid). Applies here as: precompute matches on item arrival (write) because subscriptions are fewer than items; a subscription with a very broad threshold may need caps. LinkedIn/Pinterest/Alex Xu notification designs [M]: ingest queue -> per-channel workers (push/email/SMS) -> third-party gateways, with retry, a template service, dedupe and rate limiting per user. Not fetched this session; treat as background.
- Pub/sub content filtering [V]: https://en.wikipedia.org/wiki/Publish%E2%80%93subscribe_pattern (curl) lists content-based filtering where subscribers define constraints on message content; at-least-once is a typical delivery guarantee [M].
- Idempotent delivery [V]: Stripe documents idempotency keys on requests (https://docs.stripe.com/api/idempotent_requests, curl 200). Pattern [E]: key = hash(subscription_id, item_id, subscription_version); receiver or sender dedupes with a unique constraint.
- Transactional outbox [V]: https://microservices.io/patterns/data/transactional-outbox.html (curl 200): write the state change and the outgoing message in one DB transaction; a relay publishes from the outbox table (also gives at-least-once).
- Dead-letter queue [V]: https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-dead-letter-queues.html (curl 200): DLQ holds messages that fail processing after a set number of receives. [E] Needed once delivery goes to external channels (webhook/email), unnecessary for in-process matching.
- Per-user rate limiting [M]: token bucket per user and channel, plus digest/batch mode (collapse N matches into one message), plus quiet hours; Alex Xu's design lists rate limiting as a notification-system component [M].
- Rendezvous hashing [V]: https://en.wikipedia.org/wiki/Rendezvous_hashing (curl 200): highest-random-weight hashing lets clients agree on a choice from n options with minimal remapping when nodes change.

---------------------------------------------------------------------

## 4. Latency and "fast" practice
- Latency budgets [M]: user-facing "alerts" are tolerated at seconds to minutes; real-time chat/push targets <1 s end to end; search-style APIs target <100-200 ms. None of the sources fetched states a budget for match-and-notify [V-absent]. [E] For arXiv/HN/RSS/GitHub, sources themselves poll at minutes to hours, so an end-to-end budget of a few seconds is ample and matching (4 ms per item at 100k) is not the bottleneck.
- Measured elsewhere [V]: in Neural Router the embedding step took <0.5 s for 11K events and cosine prefiltering <0.01 s; LLM matching dominates (>95%). Prior-art.md: one item vs 100k subscriptions 4.2 ms; batched 64 items at 1M 4.5-5.4 ms per item (measured earlier on M1 Pro).
- Batching vs per-event embedding [E, M]: embedding models are throughput-optimised on batches; for polled sources the natural unit is the poll batch. Per-event embedding only if events must be delivered individually in <100 ms.
- Where inference sits [M/E]: a separate embedding service (or in-process library for a solo build) behind a content-hash cache; keeping the router free of model weights lets it scale and restart independently. For one machine and 384 d MiniLM-class models, in-process is simplest.
- Cache by content hash [E]: key = sha256(normalised text) + model id/version; avoids re-embedding reposts, RSS re-emits and duplicate cross-posts (HN/arXiv/GitHub). Stripe-style idempotency key for the downstream.
- DISPS caution [V]: its own dimension study says 384 and 768 d embeddings blur topics compared with 1024 d (for clustering), relevant to model choice.

---------------------------------------------------------------------

## 5. VERDICT table

| Component | Verdict | Best citation |
|---|---|---|
| k-means semantic partitions of subscriptions | Reasonable learning choice (unusual for threshold matching; standard for top-k IVF) | Neural Router k-means + tau routing (arXiv 2605.25701, [V]); Google IVF routing paper (arXiv 2403.01797, [V]) |
| Rendezvous hashing of partitions to workers | Industry standard | https://en.wikipedia.org/wiki/Rendezvous_hashing [V]; OpenPubSub also uses rendezvous routing [V abstract] |
| Nearest-k partition scatter-gather via gRPC | Reasonable learning choice for top-k at scale; overengineered at 100k (4 ms brute force) and lossy for threshold delivery | DistributedANN (arXiv 2509.06046) notes hot partitions and availability costs; Neural Router A1 recall 0.398 vs 0.674 [V] |
| Threshold matching (all subs above tau) | Industry standard concept (prospective search returns every matching query) but nearly absent in vector DBs, which are top-k | App Engine Prospective Search archive [V]; Neural Router tau rule [V]; vector DB absence [E] |
| Versioned subscription updates | Reasonable and standard practice (write log with sequence numbers; MVCC) | Pinecone LSN write path [V]; Manu WAL/MVCC (arXiv 2206.13843, abstract) [V]; SPFresh on drift [V] |
| At-least-once delivery + idempotency keys | Industry standard | Stripe idempotent requests [V]; outbox pattern [V] |
| DLQ | Industry standard for queue-based delivery to external channels; optional for in-process | AWS SQS DLQ doc [V] |
| Transactional outbox for notifications | Industry standard | microservices.io [V] |
| Separate embedding service, hash cache | Reasonable | [E]/[M] no source fetched |
| LLM verifier as second stage | Reasonable research-backed option | Neural Router: SBERT precision 0.334 vs LLM A0 0.712 [V] |

Simpler or better designs the evidence points to [E]:
1. Single process: normalised float32 matrix of subscription vectors, batched matmul per poll cycle, threshold, write matches to an outbox table in the same DB transaction, a sender with idempotency keys and per-user rate limiting. Evidence: 4.2 ms/item at 100k and ~4.5-5.4 ms/item at 1M batched (prior measurement); Vespa's streaming docs prefer exact scan over ANN for small searched sets [V]; Neural Router finds embedding/clustering/prefilter cost negligible [V].
2. If pruning is wanted at 1M+: the Lucene Monitor lesson, an index over the queries used to skip impossible candidates [V]. Semantic version: route each item to all partitions whose centroid similarity plus radius bound allows a match (lossless), instead of nearest-k.
3. Scale-out without semantic routing: shard subscriptions by hash (Qdrant default behaviour, Milvus hash partition) and broadcast every item to all shards; this is what ES percolate does [E]. Cost scales with items x shards but each shard needs only 4 ms.
4. Optional later: cluster the ITEM stream (DISPS direction) to dedupe near-identical items before matching, and an LLM/cross-encoder verifier for borderline scores (Neural Router direction).
5. If the aim is learning: build the partitioned version behind the same interface and record recall loss vs brute force (items delivered / items delivered by exact scan) at several nearest-k and tau values. That measurement is what the literature lacks for threshold delivery [E].

---------------------------------------------------------------------

## Gaps and honesty notes
- OpenPubSub and SemanticPeer: abstracts only (paywalled PDFs blocked); regions, churn, datasets not determinable. DISPS: README, grid-search and dimension docs; paper numbers unverified.
- Redis routing and OpenSearch percolate text not verified; ES "broadcast to all shards" is inferred from search semantics and the docs' primary-shard advice, not quoted.
- Sections 3 and 4 industry claims (Twitter fan-out, LinkedIn/Pinterest, Alex Xu, latency budgets) are [M] and unverified; Wikipedia, Stripe, AWS and microservices.io pages returned HTTP 200 and were used only for the generic pattern definitions.
- Searches used generic terms only.
