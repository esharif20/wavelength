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

## Spike result and verdict (lane search, 2026-12-04, local only, no deploy)

**Verdict: do not adopt Meilisearch now.** It is faster and better at prefixes, but its quality gain is one query's worth, and the Go path can close both gaps for less than a sidecar, a snapshot pipeline and a second cold start. Revisit if the Go fixes below miss their targets, or the archive grows past about 100k jobs.

### Live baseline, re-sampled (api 18d0619, contains the hot-stage fix e40eff1)
32 uncached queries as wl-e2e, 8 s apart; stages from Server-Timing.

| | Before (2105b95) p50 / p95 | Now p50 / p95 |
|---|---|---|
| took (server) | 551 / 654 ms | **358 / 617 ms** |
| judge (+ dedupe) | 192+118 / 284+172 | 51 / 84 |
| collect | 84 / 142 | 121 / 232 (Results are built here now) |
| profile, embed | 74, 45 | 75, 68 (network) |

### Same queries, same archive: Go hybrid against local Meilisearch 1.59.0
- **Setup:**
  - Corpus: 22,475 open jobs, the live archive's 30 days, read from GCS.
  - Meilisearch: the official binary, on localhost.
  - Documents: title, company, city, country and work mode, plus the job's own 384-dim vector as a userProvided embedder.
- **Queries:** the 26 queries of search_eval.json, plus 6 extra typo and 10 prefix queries (scored by their base query's rule).
- **Measurement:** P@10 uses the eval's relevance rules. Latency is retrieval only, warm, 5 repeats per query, on an M1 Pro, client side.
- **"read" rows:** Go's query read (lexicon terms, company and place chips) feeds Meilisearch the terms and filters, which is how it would be wired.

| Ranker | eval P@10 (26) | role+place | role+company | typo | x-typo (6) | x-prefix (10) | p50 | p95 |
|---|---|---|---|---|---|---|---|---|
| **Go hybrid (live path)** | **0.865** | 0.80 | 0.82 | 1.00 | 0.83 | **0.64** | **44.5 ms** | 47.8 ms |
| Meili raw, lexical only | 0.846 | 0.70 | 0.85 | 0.98 | 0.82 | 0.94 | 0.9 ms | 1.3 ms |
| Meili raw, semanticRatio 0.3 | 0.823 | 0.72 | 0.85 | 0.84 | 0.82 | 0.94 | 1.1 | 3.0 |
| Meili raw, 0.5 | 0.781 | 0.76 | 0.88 | 0.56 | 0.68 | 0.94 | 1.2 | 2.7 |
| Meili raw, 0.7 | 0.650 | 0.42 | 0.60 | 0.54 | 0.68 | 0.68 | 2.3 | 2.7 |
| Go read + Meili, 0.0 | 0.862 | 0.72 | 0.90 | 1.00 | 0.83 | 0.93 | 1.0 | 1.7 |
| **Go read + Meili, 0.3** | **0.885** | 0.82 | 0.93 | 1.00 | 0.83 | **0.93** | **1.3** | 3.1 |
| Go read + Meili, 0.5 | 0.885 | 0.82 | 0.93 | 1.00 | 0.83 | 0.84 | 1.2 | 3.0 |
| Meili with descriptions, 0.5 | 0.781 | 0.76 | 0.88 | 0.56 | 0.68 | 0.94 | 1.2 | 2.9 |

The "exact" kind is 0.10 for every ranker. Descriptions add noise.

### Cost of running it (measured where possible)
- **Index build:** 22,475 documents with vectors took 12.0-12.5 s on an M1 Pro (all cores). On a 1 vCPU Cloud Run instance, expect several times that (est). A cold start therefore needs a snapshot restored from GCS, with the Go path serving until it is ready.
- **Size:** RSS 325 MB after indexing two indexes; the DB directory is 165 MB. A 1 GiB sidecar would be needed alongside the api.

### Reading it
1. **Quality:** the best Meili setup beats Go by +0.020 P@10 on the eval set, about half a query's worth over 26 queries. The gains are role+company (+0.11) and role+place (+0.02); typo is the same.
2. **Prefix:** Meili's real win is as-you-type, 0.93 against 0.64. Go matches the last word only as a whole word.
3. **Speed:** Go's retrieval is 45 ms locally. It splits into Hybrid 22 ms and Related 16 ms; Read is 0.2 ms. Both of the big steps rank every job by vector separately, the same order twice, plus full sorts. Live, that is most of collect's 121 ms p50. Meili's 1.3 ms would save about 100 ms of the live 358 ms p50.
4. **What stays the same either way:** profile (75), embed (68) and judge (51) do not change with an engine.

### Next steps instead (Go, in-process)
1. **One vector ranking per query:** Hybrid and Related share a single vector ranking with partial selection (top 200 plus the fused prefix). Target: retrieval under 10 ms locally, and collect under 50 ms live.
2. **Prefix on the last word:** the last query word also matches title words starting with it (the lexicon already has the vocabulary). The gate is x-prefix P@10 of at least 0.9 in this harness.
3. **Re-run this harness after both.** Adopt Meilisearch only if Go still trails on P@10 or the latency target. Then use the shape in section (b): sidecar in the same Cloud Run service, snapshot in GCS, Go fallback while warming.

Probe: `services/api/internal/search/zz_meili_test.go`, kept out of the repo and saved in the lane's scratchpad. Query vectors are cached in the scratchpad.

### Re-run after the Go fixes (lane search 2f971f9, ceb854f; local, not yet deployed)
- **What changed:**
  - 2f971f9: Hybrid and Related share one pass of dot products (`Lexicon.Retrieve`) with four running sums, split across the CPUs. Related's top-200 floor comes from a heap. Hybrid merges the lexical hits into the vector order instead of sorting every job. The output matches the old code exactly: same ids, scores and related sets on all 26 eval queries, each also with "london" and "remote" added.
  - ceb854f: the last query word, typed in part, completes to the most common title word it begins. A word already in 5 or more titles stays as typed. The eval set gains these 10 prefix queries (kind `prefix`).
- **Same harness, 22,461 open jobs, M1 Pro:**

| | eval P@10 (26) | prefix (10) | x-typo (6) | Retrieval p50 / p95 |
|---|---|---|---|---|
| Go before (live path) | 0.865 | 0.63 | 0.83 | 44.5 / 47.8 ms |
| **Go now** | **0.865** | **1.00** | 0.83 | **8.2 ms** (Retrieve); 10.8 / 14.1 ms with Hybrid and Related called apart |
| Meili raw, lexical only | 0.846 | 0.94 | 0.82 | 1.0 / 1.5 ms |
| Go read + Meili, 0.3 | 0.885 | 0.99 | 0.83 | 1.1 / 2.7 ms |

- **Where the 8.2 ms goes:** dot products 1.4 ms (was 12.7 ms each, twice), hybrid ranking 5.3 ms, related 1.5 ms.
- **Verdict stands: do not adopt.**
  - The Meilisearch setup that wins on the core set (Go read + Meili, 0.3) wins by 0.02 P@10, and only on role+company and role+place.
  - Go now leads on prefix queries.
  - What is left between the two is about 7 ms a query, against a sidecar, a daily snapshot and a second cold start.
- **To do:** re-sample live p50/p95 once the lane deploys. Expect collect (121 ms live p50) to drop by most of its retrieval share.
