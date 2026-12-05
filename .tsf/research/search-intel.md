# Job search query understanding: intel

Provenance: written from prior knowledge of the cited sources. No live fetch was done in this session (no web tool),
so treat URLs as pointers to verify and claims as recollection, not quotes.

## 1. Query segmentation, tagging, title normalisation
- LinkedIn: query tagging (CRF/neural) into title, company, skill, location, seniority; then maps entities to
  standardised IDs (title, skill, geo taxonomies). Their "Learning to retrieve for job matching" and
  "Deep NLP for search at LinkedIn" posts cover it.
  https://engineering.linkedin.com/blog/2019/04/ai-behind-linkedin-recruiter-search-and-recommendation-systems
  https://arxiv.org/abs/1907.09708 (DeText: deep text ranking framework, LinkedIn)
- Indeed: title normalisation to canonical job titles, query classification (title vs company vs location),
  location parsed out first. https://engineering.indeedblog.com/ (search "title normalization", "query understanding")
- Google Cloud Talent Solution: server-side job title/skill/location extraction, "commute", "job levels" enum,
  occupation/category classification, synonym handling built in.
  https://cloud.google.com/talent-solution/job-search/docs
- Taxonomies: ESCO (https://esco.ec.europa.eu/en/classification/occupation_main, has altLabels = free synonyms),
  O*NET (https://www.onetcenter.org/database.html, "Alternate Titles" and "Reported Titles" files).
  Both are useful as seed vocab; neither covers new roles (prompt engineer, quant dev) well.
- Typical pipeline order: strip location -> strip seniority tokens (junior/senior/lead/intern) -> match remaining
  span to known title phrase -> remaining tokens are skills/company/free text.
- Seniority is a soft filter/boost, not a gate; it is the most common token and carries least information.

## 2. Synonym and abbreviation expansion
- Data-driven: co-click / co-apply sessions (LinkedIn, Indeed), query reformulation logs, word2vec/fastText
  neighbours over job titles, embedding nearest neighbours of title phrases. Risk: neighbours drift
  (java ~ javascript, analyst ~ associate), so need thresholds and human review.
- Curated: abbreviations (swe, sre, ml, ai, qa, ba, pm, devops), spelling/UK-US variants, plurals/stems.
  Elastic guidance: prefer synonym sets applied at query time (search_analyzer) so they can update without reindex.
  https://www.elastic.co/guide/en/elasticsearch/reference/current/analysis-synonym-graph-tokenfilter.html
  https://www.elastic.co/search-labs/blog/elasticsearch-synonyms-api (Synonyms API, updatable at runtime)
  OpenSearch equivalent: https://opensearch.org/docs/latest/analyzers/token-filters/synonym-graph/
- Expansion should be weighted below the literal term (e.g. 0.5-0.7x) and should expand to phrases, not words.
- Paper: "Query rewriting for e-commerce/job search using embeddings" family; for jobs see
  https://arxiv.org/abs/2006.02975 (query understanding in job search survey-style work; verify id).

## 3. BM25F, field boosts, hybrid with RRF
- BM25F (Robertson, Zaragoza 2004): combine per-field term frequencies with field weights *before* saturation,
  rather than summing per-field BM25. https://www.staff.city.ac.uk/~sbrp622/papers/foundations_bm25_review.pdf
- Elastic: multi_match type best_fields/cross_fields with `title^3`, `skills^2`, `description`; combined_fields
  query implements BM25F properly.
  https://www.elastic.co/guide/en/elasticsearch/reference/current/query-dsl-combined-fields-query.html
- Typical boosts reported in practice: title 3-5x description; short fields get length-norm advantage already.
- Hybrid: BM25 + kNN fused by Reciprocal Rank Fusion, score = sum 1/(k + rank_i), k=60 (Cormack et al. 2009).
  https://plg.uwaterloo.ca/~gvcormac/cormacksigir09-rrf.pdf
  Elastic RRF: https://www.elastic.co/guide/en/elasticsearch/reference/current/rrf.html
  OpenSearch hybrid + normalisation processor: https://opensearch.org/docs/latest/search-plugins/hybrid-search/
- RRF is rank-only so needs no score calibration; weak spot: a dense list full of "semantically near" but wrong-role
  jobs can outvote an exact title match, so apply role gating/tiering before or after fusion.

## 4. Rare-term (IDF) weighting
- BM25 IDF already gives "rust"/"quant" more weight than "engineer"/"junior" *if* IDF is computed over the right
  corpus. In a job archive "engineer" is in a large share of docs, so IDF is near zero; good.
- Failure modes: (a) short queries where all terms are common, (b) a rare token that is only a modifier
  ("fintech") out-weighing the role, (c) OR-semantics letting one rare hit beat a doc matching all concepts.
  Fix: concept-level coverage (count of matched concepts) as a primary ordering signal, IDF within it.
- Use IDF with a floor, e.g. idf = max(log((N-df+0.5)/(df+0.5)), 0.1)?; stopword-ish seniority terms get capped weight.
- Reference: Robertson, "Understanding inverse document frequency" 2004.
  https://www.staff.city.ac.uk/~sb317/idfpapers/ID

## 5. Cross-encoder / LLM re-ranking
- Standard: retrieve top 50-200, re-rank with cross-encoder (MiniLM/bge-reranker) on title+snippet.
  Latency on CPU: ~5-20 ms per pair for MiniLM-L6 at short length, so top-50 is ~100-300 ms batched. Too heavy for a
  300 ms p50 budget on small boxes without a GPU or ONNX quantisation.
  https://www.sbert.net/examples/applications/cross-encoder/README.html
  https://arxiv.org/abs/1901.04085 (monoBERT passage re-ranking)
- LLM listwise re-rank (RankGPT https://arxiv.org/abs/2304.09542, RankZephyr https://arxiv.org/abs/2312.02724):
  strong but seconds of latency and per-query tokens; not viable at our budget.
- LinkedIn LLM-era job search (2024-25) distils LLM relevance judgements into a small ranker; the LLM is the
  offline teacher, not the online path. https://www.linkedin.com/blog/engineering (search "job search LLM")

## 6. LLM query rewriting: cost and latency
- Papers: Query2doc https://arxiv.org/abs/2303.07678, HyDE https://arxiv.org/abs/2212.10496,
  LLM query expansion "Query Expansion by Prompting LLMs" https://arxiv.org/abs/2305.03653. Gains are largest on
  short/ambiguous queries; can hurt precision when the LLM hallucinates related-but-wrong roles.
- Latency: 200-800 ms for a small model via hosted fast inference (Cerebras is at the low end, ~100-300 ms for
  short outputs); too slow for every query if p50 target is 300 ms total.
- Cost sketch: ~150 tokens in + 60 out per query. At typical small-model prices (~$0.1-0.6 / M tokens), that is
  ~ $0.00005-0.0002 per query. £2.40/month buys on the order of 10k-50k queries; fine for offline/cached use,
  tight for every live query.
- Pattern that fits: LLM only on cache miss + normalised-query cache; or batch offline over the top-N
  logged queries and the archive's title vocabulary, writing results into the curated synonym table.

## Fit for us (25k-job Go archive, in-memory lexicon + dense embedder, p50 <= 300 ms, ~£2.40/month LLM)

1. Role gate = learned title phrase, not a word.
   - Offline at load: count title 1-4-grams over the archive; keep phrases with df >= ~3 and a high
     "title-ness" ratio (df_in_titles / df_in_descriptions). Drop n-grams made only of stop/seniority/generic words.
   - Query: strip location and seniority tokens, then longest-match against the phrase set ("machine learning
     engineer" beats "engineer"). If a phrase matches, it is the role concept. Never choose the single most
     frequent word as the role (that is how "engineer" swallows "ai engineer").
   - If no phrase matches, fall back to the highest-IDF token that appears in titles; never gate on a token with
     df above ~5% of the archive.
2. Synonyms: curated seed + embedding growth.
   - Seed ~100-200 entries by hand (swe/software engineer, ml/machine learning, sre, devops, qa/test, ba, pm,
     quant, UK/US spellings), plus ESCO altLabels for common titles.
   - Grow: embed each learned title phrase, take neighbours with cosine above a high threshold AND shared head
     noun, queue as candidates with weight 0.6x. Promote only after a quick review or when co-occurring in the
     same archive titles. Store as phrase to phrase, not word to word.
3. Lexical scorer: BM25F in the Go lexicon, fields title (x3-4), skills/tags (x2), description (x1), with IDF
   floored and a cap on seniority/generic tokens. Use combined-field semantics (field-weighted TF before
   saturation), not summed per-field BM25.
4. Fusion: RRF (k=60) of BM25F list and dense list, taking top ~100 of each. Dense list should be built
   from query text + matched title phrase, so it stays anchored to the role.
5. Tiered ordering applied after fusion (stable, RRF order inside a tier):
   - Tier 1: all query concepts (role, skills, place, etc.) present in the title.
   - Tier 2: role in title, other concepts evidenced in description/skills.
   - Tier 3: partial coverage (some concepts missing), then dense-only hits.
   Seniority and place are tie-breakers/soft boosts within tiers, not tier definers.
6. Rerank: skip cross-encoder by default (CPU latency risk). If added later, rerank only the top 20 of tier 1/2
   with a quantised MiniLM-sized model and a 60 ms deadline, falling back to the RRF order.
7. LLM budget use (~£2.40/month): do not call per query. (a) Offline: once per release, ask the LLM to
   validate/label the embedding-neighbour synonym candidates and expand abbreviations; (b) online: only on
   zero/low-result queries (tier 1 empty and fewer than N results), result cached by normalised query, with a
   daily call cap and a 150 ms timeout that falls through silently.
8. Evaluate: build ~100 labelled queries (ai, quant, rust, "junior data analyst london", "ml engineer") with
   must-have-in-title judgements; track precision@10 per tier and p50/p95 latency. Regression gate on
   "engineer"-only and "junior"-only queries to prove the common word no longer dominates.

## LLM enrichment at ingest: cost estimate (search v4 Part 2, item 5; NOT enabled)

This would give each job a structured role, role family, skills and seniority, using Gemini 3.1 Flash-Lite on Vertex in the EU. This section is the estimate only. The owner decides.

Inputs, with how each was got:
- Price: $0.275 per 1M input tokens, $1.65 per 1M output, Vertex non-global (EU) endpoint. Source: .tsf/research/realtime-ai-2027.md, marked verified against https://cloud.google.com/vertex-ai/generative-ai/pricing.
- Ad length: measured on 40 jobs/text objects sampled evenly from the live bucket (2026-12-05). Mean 5,912 characters, median 5,260, p90 10,011. At about 4 characters a token, the mean is about 1,480 tokens.
- Prompt: about 250 tokens of instructions plus the ad, so about 1,730 input tokens a job. Output is a small JSON (role, family, about 12 skills, seniority, years) of about 150 tokens. Both are estimates, not measured.
- Volume: backfill of 24,981 archived jobs. New jobs at 1,000 to 2,000 a day (the brief's figure, not measured here).
- £ at $1 = £0.79.

| | per job | backfill (24,981) | per month at 1,000/day | per month at 2,000/day |
|---|---:|---:|---:|---:|
| full ad | $0.00072 | $18 (£14) | $22 (£17) | $43 (£34) |
| first 3,000 characters of the ad | $0.00052 | $13 (£10) | $16 (£12) | $31 (£25) |
| full ad, batch mode at half price (assumed, not verified for this model) | $0.00036 | $9 (£7) | $11 (£9) | $22 (£17) |

Per job: 1,730 × $0.275/M = $0.00048 in, 150 × $1.65/M = $0.00025 out. Output is a third of the cost, so a tighter JSON schema matters as much as a shorter ad.

For comparison, the Cerebras budget shared with Cover is about £2.40 a month. Even the cheapest row is several times that. The title vectors and learned role families now in search (titlevec.go, families.go) cost nothing per job beyond the batch embedder, and they cover role normalisation. An LLM would add per-job skills and a seniority read for the "unstated" jobs, where the regex reading (level.go) finds entry level in only 3.5% of ads that state no years.
