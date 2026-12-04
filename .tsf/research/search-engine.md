# Search engine selection (retrieval only), 2026-12-04

Facts marked [gh] come from `gh api` today. Everything marked (est) is my estimate from architecture and docs
knowledge, not measured, and not fetched this session. Treat (est) as spike hypotheses. Scoring stays in Go.

## Comparison

| | Meilisearch | Tantivy (+Quickwit) | Qdrant | LanceDB | Typesense (C++, comparison) |
|---|---|---|---|---|---|
| Stars [gh] | 60.1k | 16.5k (Quickwit 11.8k) | 35.9k | 12.0k | 27.2k |
| Last push [gh] | 2026-12-03 | 2026-12-04 | 2026-12-04 | 2026-12-04 | 2026-11-27 |
| Latest release [gh] | v1.59.0, 2026-11-30 | 0.26.1, 2026-05-10 (Quickwit: no recent release checked) | v1.20.3, 2026-12-01 | v0.42.1, 2026-11-30 | n/c |
| Licence [gh] | MIT core; GitHub says NOASSERTION. `enterprise_editions/` is BSL 1.1 (non-production only). Fine if we skip EE features (sharding/replication) | MIT (Quickwit Apache-2.0) | Apache-2.0 | Apache-2.0 | GPL-3.0 (copyleft, avoid) |
| BM25 + vector in one engine | Yes, hybrid search | Lexical only. No vectors in Tantivy or Quickwit | Vectors yes. Sparse vectors give BM25-like scoring but you supply tokenisation and IDF. Full-text index has no typo tolerance | Yes, FTS (BM25) and vector | Yes |
| Fusion | Weighted `semanticRatio` blend (0 to 1), not RRF. Vectors are supplied by us (user-provided embedder), so no embedding service is needed. Query vector goes in the `vector` param | None built in. We would do RRF in Go (~20 lines) | Query API with prefetch and RRF or DBSF fusion, server-side | RRF reranker built in | Rank fusion built in |
| Typo tolerance | Built in, default on, configurable | `FuzzyTermQuery` (Levenshtein), manual per-term wiring | None for the text index (prefix and ngram tokenisers only) | FTS fuzziness option | Built in |
| Prefix / as-you-type | Built in (last word is prefix by default) | `PhrasePrefix` or regex queries, manual | Prefix tokeniser in the text index, basic | Ngram tokeniser | Built in |
| Filters / facets | Strong. Filterable attributes, facets, numeric/date ranges | Fast fields and range/term queries. Facets are manual | Strong payload filters on indexed fields | SQL-style `where` | Strong |
| How Go talks to it | HTTP/JSON. Official `meilisearch-go` [gh]: 684 stars, MIT, pushed 2026-11-26 | Options: (a) `anyproto/tantivy-go` cgo bindings [gh]: 43 stars, MIT, thin traction, needs a Rust staticlib in the build. (b) Our own small Rust HTTP wrapper. (c) `tantivy-py` is Python only [gh]: 437 stars. (d) Quickwit REST, but it is built for logs and has no vectors | gRPC or REST. Official `qdrant/go-client` [gh]: 349 stars, Apache-2.0, pushed 2026-11-30 | No official Go SDK (Rust, Python, TS). Would need a Rust or Node sidecar | HTTP. Community Go client |
| RAM for ~12k x 384d (est) | Raw vectors are 12k x 384 x 4 B = ~18 MB. Process RSS roughly 150-400 MB while idle and serving. Indexing spikes higher. Allocate 1 GiB on Cloud Run, try 512 MiB in the spike | Index is a few MB. Process under 100 MB. Vector side is separate: brute-force cosine over 12k x 384 is ~5M FLOPs, under 5 ms in Go with no ANN needed | Roughly 100-300 MB for this size. HNSW is nearly irrelevant at 12k vectors | Under 150 MB embedded (est) | ~200-400 MB (all in RAM) |
| Persistence | LMDB directory (mmap). `snapshot` (raw copy) and `dump` (portable, re-indexes) | Directory of segment files. Mmap or RAM directory | Storage dir. Snapshots via API | Lance files, can sit directly on GCS | RAM index plus snapshot |
| Cold start from GCS (est) | Snapshot restore: copy ~50-150 MB to local disk (2-5 s), process start 1-2 s. Full rebuild of 12k docs with vectors from the day-pack: ~10-40 s (indexing is async and CPU-bound). Docs claim fast imports but I found no benchmark for this size. Spike measures it | Rebuild 12k docs: ~1-2 s (est). Fastest of all | Process start 1-3 s. Snapshot restore or upsert 12k points (~5-15 s). Image is 100 MB+ | Open directly from a local copy, near-instant | Load from snapshot or rebuild ~10-30 s |
| Managed free tier | Meilisearch Cloud: trial/paid only. I did not verify a permanent free tier. New vendor account | n/a | Qdrant Cloud free: 1 GB RAM, 4 GB disk, 1 node, no HA, free forever [pricing page]. I recall suspension after inactivity (verify terms). New vendor account | LanceDB Cloud: not evaluated | Cloud paid only |

## Reading the table

- Tantivy and Quickwit lack vectors. Choosing Tantivy means building the whole stack ourselves
  (fuzzy, prefix, facets, fusion), and its Go story is weak (43-star cgo binding). It is the fastest and
  smallest engine, but the least "off the shelf".
- LanceDB: strong Rust engine, but no Go client. Dropped unless we add a non-Go sidecar.
- Qdrant is the strongest vector engine and has the best Go client of the Rust options. But it has no typo
  tolerance on text, and as-you-type is weak. That is exactly what we need from the lexical side. At 12k docs
  its ANN and quantisation strengths do not matter. Dropped for the lexical side, unless typo tolerance
  is handled in Go.
- Meilisearch is the only Rust candidate with typo tolerance, prefix search, filters/facets, hybrid and a
  maintained Go client in one binary. Its licence is fine for a public repo if we avoid EE code. We would
  ship the official binary or image, not modify it.
- Null hypothesis to include in the spike: at 12k docs, current Go hybrid.go (lexicon + BM25-ish) plus
  brute-force vectors in-process is already fast. The engine must beat it on P@10 or on typo/prefix UX,
  not just on latency.

## (a) Spike plan, on our own data

Build day-pack to index loader once (Go test or `cmd/`), reuse for each engine. Not a production change.

1. Load one real day-pack (~12k jobs, bge-small vectors) into Meilisearch. Set `filterableAttributes` to
   place, country, work_mode, level, field and posted date. Set `searchableAttributes` to title, company
   and description. Use a user-provided embedder with 384 dims.
2. Quality: run all 31-line `services/api/internal/search/testdata/search_eval.json` queries. Use the
   existing relevance rules (title patterns, company/country/remote). Report P@10 per query `kind` for:
   current Go path, Meili lexical only (`semanticRatio` 0), 0.3, 0.5, 0.7, and a Go-side RRF over Meili lexical
   plus Go brute-force vectors. Add 10 typo queries ("machin learning enginer") and 10 prefix queries
   ("data sci") as an extra set. Gate: P@10 not worse than the current path, and typo and prefix recall clearly better.
3. Latency: p50 and p95 over the eval queries x 20 repeats, warm, with filters on and off, on a Cloud Run
   instance with 1 vCPU. Also measure localhost sidecar versus cross-service.
4. Cold start: from zero instances, time to first successful search for (i) snapshot restore from GCS,
   (ii) full rebuild from the day-pack, (iii) dump import. Include container start. Gate: api cold
   start plus engine ready under about 10 s to first query, or the search path falls back to the Go path while the engine warms.
5. Memory: peak RSS during indexing and at idle, at 512 MiB and 1 GiB limits. Check for OOM during the rebuild.
6. Rebuild cadence: how long a new day-pack takes to reindex, and whether searches stay served while it runs.
   Snapshots must be produced once per day (CI or a scheduled job), not on cold start.
7. If Meili misses a gate, run the same harness with Tantivy (via a small Rust HTTP wrapper) plus Go brute-force vectors.

## (b) Likely winner and deployment shape

Winner (likely): Meilisearch, MIT core, official Go client, no EE features.
Fallback: Tantivy behind a thin wrapper, with vectors in Go.

Shape: sidecar container in the same Cloud Run service as the api (multi-container, localhost).
- Why not a separate service: a second scale-to-zero service adds a second cold start in series, an
  auth hop, and a second thing to deploy. Why not embedded: Meili is a standalone binary (cgo is not available),
  and Tantivy-via-cgo has weak Go traction.
- Index source: the daily pack in GCS, with Meili's snapshot restored to local disk (in-memory
  `/tmp` or container filesystem) on start. Do not run LMDB on a GCS FUSE mount.
  Fall back to a rebuild from the day-pack if the snapshot is missing or its version is
  incompatible (Meili snapshots are version-pinned, so pin the image tag).
- Cloud Run: 1 vCPU, 1 GiB total, CPU allocated only during requests, min-instances 0.
  The api calls the sidecar when ready and falls back to the existing Go path if not (gives graceful cold start).

Monthly cost (est, vs ~£5 ceiling):
- Cloud Run: search traffic for one owner is tiny, so within the free tier (180k vCPU-s, 360k GiB-s,
  2M requests per month): about £0. Even 10x heavier use would be a few pence.
- GCS: one snapshot of ~100 MB per day, retained 7 days, plus the existing packs: under £0.05.
- Artifact Registry for the extra image (~100 MB): about £0 to £0.05.
- Total engine delta: about £0 to £0.15 a month. Qdrant Cloud free would also be £0 but adds a vendor
  account, inactivity suspension risk and a network hop, and has no typo tolerance anyway. Meilisearch
  Cloud is not needed.

Open risks: Meili indexing is async and CPU-heavy, so a 0.25 to 1 vCPU limit may make rebuild slow. Snapshot
size and version pinning need to be checked in the spike. The BSL EE parts must stay unused.
