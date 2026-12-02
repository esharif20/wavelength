# Signal: prior-art and evidence review (2026-12-02)

## TL;DR (design-relevant findings)
1. [FACT] **Closest competitor is Noetive Semantik (hosted, 2026)**: subscribe by meaning over SSE, with SemQL clauses `DISTANCE`, `DIRECTION` (cone), `CONTRAST` = `normalize(mean(embed(attract)) - mean(embed(repel)))`, plus AND/OR/NOT. Signal's "direction = mean(pos) - mean(neg)" is NOT novel. [ASSESS] Differentiators must be per-concept weights (no weight or boost syntax appears in the full SemQL grammar I read), steering UX, explanations, and a content-feed focus.
2. [FACT] Semantik sets the relevance bar itself ("closer than general reference text"), exposes no threshold, and gives no per-delivery explanation, only message ID and score. [ASSESS] Explanations plus calibrated thresholds are open ground.
3. [FACT] The cited academic pub/sub papers verify (OpenPubSub 2022, SemanticPeer 2022, DISPS ICDE 2026, Neural Router May 2026). The first two are P2P/DHT designs, DISPS is a centralised topic-index design, and Neural Router uses LLM matching. None does user steering or explanation. [ASSESS] Rendezvous-hashing plus semantic partitioning is close to OpenPubSub's "partition the space, rendezvous routing" idea, so cite it.
4. [FACT] `cortex-bus` on PyPI: NOT FOUND (JSON API and simple index return 404). Do not cite it.
5. [FACT+ASSESS] Negation is the weak point of "mean(pos) - mean(neg)": NevIR (2023) shows bi-encoders are at or below random on negation pairs, and ExcluIR (2024) shows the same for exclusion queries. Subtracting a negative direction is a topical-distance operation, not logical exclusion. Newer training-free work (E-SENS, Aug 2026) subtracts trap-query SIMILARITY at score level, not at vector level. Test both.
6. [FACT] Rocchio-style feedback in embedding space is an old, well-supported idea (PRF for dense retrievers 2021 to 2026). No work found that directly compares user-specified concept-vector steering against LLM query rewriting. [ASSESS] That head-to-head would be a real, cheap evaluation for Signal.
7. [FACT] No credible use of real (residual-stream) activation steering for retrieval, routing or recommendation was found. What exists is SAE feature editing on EMBEDDING vectors (music retrieval, Aug 2026; SAE on sentence embeddings, 2024 to 2026). "Activation steering" for Signal is embedding-space vector arithmetic, and should be described as such to avoid overclaiming.
8. [FACT, measured by me] Scale: measured on an M1 Pro, 8 cores, NumPy float32 384-d, one item against N subscriptions: 0.3 ms at 10k, 4.2 ms at 100k, 43 ms at 1M (same with threads limited by env vars, which Accelerate may ignore). Batched 64 items: 4.5 to 5.4 ms/item at 1M. [ASSESS] One laptop CPU is adequate to roughly 100k to 1M subscriptions for a feed of a few items per second; for a solo portfolio, partitioning is for demonstration, not necessity.
9. [FACT+ASSESS] Reverse-kNN / threshold ("all subscriptions with cos >= tau") is a range search, not top-k. No pub/sub-specific vector literature was found beyond CapCover (Nov 2026, threshold membership) and DISPS. Caveat: absence is from a weak search, not proof.
10. [FACT] Artifact (personalised news) shut down Jan 2024 for lack of market, then went to Yahoo. [ASSESS] Positioning Signal as a developer tool and portfolio piece is safer than as a consumer reader.

---------------------------------------------------------------------

## Method and labels
Method: all fetching was done with `curl` and small Python scripts through the Bash tool (HTTP fetch, no browser, no JavaScript).
Search was done with Bing HTML (poor quality), the arXiv API, the OpenAlex API, the Crossref API, the GitHub search API and the PyPI JSON API.
Labels: **[FACT]** = read in a fetched source. **[ASSESS]** = my judgement. **[SPEC]** = speculation. **[MEMORY]** = not re-fetched this session, unverified.
Tool names are given per source as (fetch: ...).

---------------------------------------------------------------------

## 1. Reference verification

### 1.1 OpenPubSub: VERIFIED
- URL: https://research.universityofgalway.ie/en/publications/openpubsub-supporting-large-semantic-content-spaces-in-peer-to-pe/ (fetch: curl, HTTP 200, same URL).
- Title: "OpenPubSub: Supporting Large Semantic Content Spaces in Peer-to-Peer Publish/Subscribe Systems for the Internet of Multimedia Things".
- Authors: Tarek Zaarour, Anuraag Bhattacharya, Edward Curry. IEEE Internet of Things Journal vol 9 no 18, pp 17640-17659, 15 Sep 2022. DOI 10.1109/JIOT.2022.3158088 (page and OpenAlex). [FACT]
- Contribution [FACT]: a P2P content-based approximate semantic pub/sub system. Hybrid routing combines rendezvous routing and gossiping over a structured network built on a high-dimensional semantic vector space (not logical keys). Proposes space partitioning, semantic-DHT bootstrapping, approximate semantic lookup, and interest-based node clustering.
- Reported numbers [FACT, abstract as fetched]: for an approximate-matching recall upper bound of 56.7%, rendezvous routing reaches up to 54% recall with 44% less messaging; the hybrid approach reaches up to 43.8% recall with 59% less messaging (as printed in the abstract; the hybrid recall is lower than rendezvous-only, with greater overhead saving). Recall is far from 100%.
- Limitations [ASSESS]: P2P/DHT setting, multimedia IoT, word-embedding (distributional) vector space, approximate recall in the 40 to 55% range. No user steering, no explanations, no threshold semantics.
- Relevance [ASSESS]: nearest academic ancestor of "semantic partitioning of subscriptions plus rendezvous". Cite and contrast: Signal uses a managed worker set with modern sentence embeddings, and aims at exact threshold matching, not approximate P2P lookup.

### 1.2 SemanticPeer: VERIFIED
- DOI https://doi.org/10.1016/j.future.2022.02.016 redirects to Elsevier (linkinghub, HTTP 200). Metadata from Crossref and OpenAlex (fetch: curl API) [FACT].
- Title: "SemanticPeer: A distributional semantic peer-to-peer lookup protocol for large content spaces at internet-scale". Authors: Tarek Zaarour, Edward Curry. Future Generation Computer Systems, July 2022 (published online 2022-02-23).
- Contribution [FACT]: replaces exact-match DHT keys with a high-dimensional vector space from a distributional word-meaning model, with a novel lookup/routing protocol. Abstract claims >97% routing recall (locating the responsible node in few hops).
- Limitations [ASSESS]: lookup/routing protocol over word vectors, not a subscription-matching system with thresholds. Only the abstract was read.
- Relevance [ASSESS]: supports the claim that routing in embedding space is an established idea; a related-work citation, not a design source.

### 1.3 Semantic Publish/Subscribe Over Evolving Topics (DISPS): VERIFIED
- DOI https://doi.org/10.1109/ICDE65706.2026.00103 resolves to ieeexplore.ieee.org/document/11629459 (HTTP 202, JS shell, no text). Verified via Crossref (published 2026-05-01) and OpenAlex abstract (fetch: curl API) [FACT].
- Authors: Yiming Yao, Lisi Chen, Shuo Shang. IEEE ICDE 2026. Code: https://github.com/yyyyyyyan7/DISPS (named in abstract; not opened).
- Contribution [FACT]: DISPS (Dual-Index Semantic Pub/Sub). Transformer embeddings, real-time topic discovery over streams, collaborative hierarchical indexing for matching massive subscriptions against evolving topics, and a pivot-based representation with "LocalPair Distance" to track topic drift. Claims better processing efficiency than baselines.
- Limitations [ASSESS]: only the abstract was read; no numbers verified. Centralised, topic-centric. No user steering or explanation.
- Relevance [ASSESS]: the best-matched recent academic work on embedding-based pub/sub matching and the right baseline to cite for "subscriptions against streaming documents". Its code could be used as a comparison.

### 1.4 Neural Router: VERIFIED
- https://arxiv.org/abs/2605.25701 (fetch: curl, HTTP 200). Submitted 25 May 2026, cs.DC.
- Title: "Neural Router: Semantic Content Matching for Agentic AI". Authors: Lauri Loven, Abhishek Kumar, Alexander Engelhardt, Alaa Saleh, Roberto Morabito, Xiaoli Liu, Naser Hossein Motlagh, Sasu Tarkoma. 35 pages [FACT].
- Contribution [FACT]: LLMs as the matching engine of a content-based pub/sub broker, evaluated as offline multi-label retrieval on three public datasets (social media, legal, smart-home sensors; six LLMs, seven baselines). Main result is a "two-crossover" cost/accuracy characterisation: an analytical context-window crossover below which a CoverAndMerge compression pipeline cuts LLM calls, and an empirical discrimination-capacity crossover above which accuracy collapses regardless of context budget. Only frontier-scale models handle large subscription sets; backend choice dominates configuration.
- Limitations [ASSESS]: offline evaluation, LLM-in-the-loop cost, not embedding threshold matching; it argues embedding filters have vocabulary and modality gaps.
- Relevance [ASSESS]: the counter-position. Signal's cheap embedding path could use an LLM only as an optional second-stage verifier or explainer (the "discrimination capacity" finding bounds how many subscriptions an LLM can disambiguate). Cite as the LLM alternative.

### 1.5 Noetive Semantik: VERIFIED (and a direct competitor)
- https://www.noetive.io/semantik (fetch: curl, HTTP 200); docs at https://docs.noetive.io/semantik/query-language [FACT].
- Not a paper: a commercial hosted "message broker for AI agents where agents subscribe by meaning". HTTP API with four calls (publish, search, subscribe, lint); subscriptions delivered as server-sent events; matches carry message ID and score; messages up to 32 KB; example model Qwen3-Embedding-4B at 1024 dims; EU hosting; flat monthly fee per namespace plus usage; no ordering guarantee and no replay for new subscriptions; SDKs in Go, Python, Rust and JS; MCP server. Company: Noetive AB, Sweden (footer 2026).
- SemQL [FACT; full docs page read incl. grammar, anchors, limits: at most 32 anchors per query, 8 per list; anchors may be raw float vectors; no weight or boost syntax in the EBNF]: `DISTANCE` (sphere around an anchor), `DIRECTION` (cone around the normalised mean of concept embeddings, default half-angle 0.3 rad), `CONTRAST` (attract and repel lists, composite = normalize(mean(embed(attract)) - mean(embed(repel)))), combined with AND, OR, and NOT (NOT only under an AND with a positive clause). The system fixes the relevance bar: a clause holds when the message is closer than "general reference text"; no user threshold; `WITHIN` is refused.
- Limitations [ASSESS]: no per-concept weights, no explanation beyond a score, no feed ingestion (it is a broker, not a content source), no user-facing steering UI. Threshold calibration is opaque.
- Relevance [ASSESS]: invalidates "mean(pos) - mean(neg)" as a novelty claim. It is the main thing to differentiate from (see section 2.6).

### 1.6 cortex-bus on PyPI: NOT FOUND
- https://pypi.org/project/cortex-bus/ returned HTTP 200 but only a JavaScript "Client Challenge" page with no package content. https://pypi.org/pypi/cortex-bus/json and https://pypi.org/simple/cortex-bus/ both returned 404 `{"message": "Not Found"}` (fetch: curl) [FACT].
- A GitHub repository search for "cortex-bus" found only unrelated Arm Cortex-M/bus repos (and "synapseholding/CortexBus-bench", no description, not opened) [FACT].
- Verdict [ASSESS]: package does not exist on PyPI under that name (the 404s are on the registry's own API). Do not cite. If it existed under a different name, I cannot say.

### 1.7 Activation Addition (ActAdd): VERIFIED
- https://arxiv.org/abs/2308.10248 (fetch: curl, HTTP 200). Submitted 20 Aug 2023, v5 revised 10 Oct 2024.
- Title: "Steering Language Models With Activation Engineering" (the ref label "Activation Addition" is the technique name, not the title). Authors: Alexander Matt Turner, Lisa Thiergart, Gavin Leech, David Udell, Juan J. Vazquez, Ulisse Mini, Monte MacDiarmid [FACT].
- Contribution [FACT]: contrasts intermediate activations on a prompt pair ("Love" vs "Hate") to get a steering vector, then adds it during the forward pass. Reports state-of-the-art on negative-to-positive sentiment shift and detoxification (LLaMA-3 and OPT) with inference-time control.
- Limitations [ASSESS]: acts on generative LM residual streams, not on frozen embedding outputs; reliability varies (see 2604.15557 "Predicting Where Steering Vectors Succeed", 2024 "Analyzing the Generalization and Reliability of Steering Vectors").
- Relevance [ASSESS]: the intellectual source of "difference of means as a direction". In Signal the vectors are applied to an embedding of a query, so it is analogy, not the same technique. Describe it as "inspired by".

### 1.8 Neuronpedia: VERIFIED
- https://www.neuronpedia.org/ (fetch: curl, HTTP 200). Open-source interpretability platform to "explore, visualize, and steer the internals of AI models"; pages list SAE features, Gemma Scope 2, circuit tracer, "Assistant Axis", a Nov 2026 blog post ("8.6M neurons for 9 models, 1.3M community explanations") [FACT]. No authors or date for the site as a whole.
- Limitations/relevance [ASSESS]: a tool, not a paper, aimed at LM internals. Useful only as a source of the term "steering" and of SAE-feature descriptions; no retrieval or pub/sub use seen.

### 1.9 Latent Manipulator: VERIFIED
- https://www.kevindunnell.com/projects/latent-manipulator/ (fetch: curl; redirected to the same path without trailing slash, HTTP 200). Dated "2026" on the page; a project page, not a paper. Author of site: Kevin Dunnell; "built with Shivam Raval" [FACT].
- Contribution [FACT]: the user types a concept; an LLM generates positive and negative synthetic exemplar sets; both are embedded with the corpus model (SentenceBERT); the concept direction is the mean-difference unit vector; each item's embedding is shifted along it by a user scalar alpha (alpha = -1 removes the linear contribution); UMAP then re-projects. Tested on 1,055 CHI 2024 abstracts and a second corpus. Coloring by cosine to the concept is offered to show "why".
- Limitations [ASSESS]: visualisation, not retrieval or filtering; no evaluation numbers seen on the page; one embedding model.
- Relevance [ASSESS]: the closest precedent for "direction = mean(pos) - mean(neg)" with LLM-generated exemplars on text embeddings. Signal could generate exemplars the same way when a user types one concept word.

---------------------------------------------------------------------

## 2. Competitors and adjacent products

Status notes: pages were fetched with curl; JS-rendered sites often returned only a shell. Anything marked [MEMORY] was not re-verified this session and should be checked before it is relied on.

### 2.1 AI feed and RSS readers
- **Feedly AI / Leo** (feedly.com/ai, fetch: curl). [FACT] Feedly AI is described as "a collection of machine learning models" that gather, analyse and prioritise information; the page showcases threat intel, market intel and company models, with claims of "speed up your research by 70%". [MEMORY] Leo's mute filters, "AI Feeds" and priority rules are keyword/concept classifiers trained by Feedly. Problem: triage in analyst workflows. Overlap: concept-level subscription. Open: the user cannot see a vector or steer by example; explanations are weak; enterprise-priced.
- **Readwise Reader** (readwise.io/read, fetch: curl). [FACT] Read-it-later app with RSS, newsletters, PDFs, YouTube, highlights. [MEMORY] has an LLM assistant ("Ghostreader") and some feed filtering. Problem: reading and retention. Overlap: low (RSS ingest only). Open: no standing semantic subscriptions.
- **Inoreader** (inoreader.com, fetch: curl, search result snippet only). [FACT] RSS reader and news aggregator with "custom feeds" and filtering. [MEMORY] rule-based filters, AI summaries, and keyword monitoring. Not verified: any embedding-based filter. Open: semantic rules.
- **Particle** (particle.news, fetch: curl). [FACT] "Personalized news, summarized" from Mina Labs, Inc.; the 2026 homepage promotes "Radar" (search across 165,000+ podcasts) and topic tags (Machine Learning, Foundation Models, etc.). Problem: AI-summarised news with topic follows. Overlap: topic subscriptions, but over mainstream news and with fixed tag taxonomy. Open: arXiv/GitHub sources, natural-language subscriptions, steering.
- **Artifact** (Wikipedia, fetch: curl). [FACT] Launched 31 Jan 2023 by Nokto, Inc. (Systrom, Krieger); ML-personalised news; final release 1.98 on 4 Oct 2023; shut down Jan 2024 because "the market opportunity isn't big enough to warrant continued investment"; acquired by Yahoo in April 2024 for use in Yahoo News. Lesson [ASSESS]: a consumer personalised-news reader struggled commercially; a niche, technical audience is more defensible.

### 2.2 Research discovery
- **Scholar Inbox** [FACT] (arXiv 2504.08385, 11 Apr 2025; fetch: arXiv API): open-access platform with personalised recommendations trained on user ratings, continuous updates from arXiv, bioRxiv etc., visual summaries, semantic search, and a map of science used for cold-start. Problem: keeping up with the literature. Approach: learned recommender on ratings. Overlap: arXiv stream plus personalised relevance. Open: no free-text standing subscription, no steering by concepts, no cross-source (GitHub, HN) matching, limited explanation.
- **alphaXiv** (fetch: Bing snippet and a GitHub org result; site not rendered). [FACT] "Discuss, discover, and read arXiv papers; trending papers; follow authors"; GitHub org alphaXiv/OpenResearch ("turn your coding agents into research agents"). [MEMORY] arXiv-overlay with comments and an AI assistant. Overlap: arXiv discovery. Open: custom semantic alerts.
- **ResearchRabbit** (researchrabbit.ai, fetch: curl). [FACT] "analyzes papers you love and finds the research you've been missing"; promotes literature reviews with a partner (Jenni). Approach: seed-paper collections and citation-graph exploration. Open: no streaming alerts by free-text meaning.
- **Connected Papers** (fetch: curl returned only a JS shell). [MEMORY] graph of related papers for one seed paper. Open: static, seed-based, no feed.
- **Elicit** (elicit.com, fetch: curl). [FACT] AI research assistant; user types a question, it searches "millions of academic papers" and generates a structured report with citations; "trusted by over 5 million researchers". Approach: LLM-driven systematic review. Open: not a monitoring or pub/sub tool.
- **Semantic Scholar feeds / arXiv Sanity**: not fetched. [MEMORY] Semantic Scholar offers research feeds trained on user-rated papers and alerts; arXiv Sanity (Karpathy) ranks arXiv by TF-IDF/SVM per user. Treat as unverified.

### 2.3 Natural-language alerting
- **Google Alerts** (Wikipedia, fetch: curl). [FACT] Launched 6 Aug 2003, still active in 2026 ("Current status Active"); emails when new results match search terms. Keyword matching only; [MEMORY] long-standing complaints about missed coverage. Open: concept-level matching, steering, explanations.
- **Exa Websets and Monitors** (docs.exa.ai, fetch: curl). [FACT] Websets build "verified, enriched datasets from the web"; a Monitor is attached to a webset with a cron cadence and timezone, and runs a "search" behaviour with a query, result count, criteria (natural-language descriptions), and entity type (e.g. company), appending new items. Problem: recurring, criteria-checked web search on a schedule. Approach: scheduled search plus LLM criteria verification, usage-priced. Overlap: natural-language standing queries. Differences: polling cron search, not push matching of a stream; no weighted steering; no sub-second routing.
- **Perplexity tasks** (help page fetch returned 404). Not verified. A Bing snippet noted "Perplexity Computer" launched in Feb 2026 (agent). [MEMORY] Perplexity has scheduled tasks / alerts. Treat as unverified.
- **Noetive Semantik** (see 1.5): "Alerts on meaning: describe the meaning once, any wording fires the alert". This is the only product found that is a true push, embedding-threshold subscription system.

### 2.4 User-controllable recommenders
- **Bluesky custom feeds** (github.com/bluesky-social/feed-generator README, fetch: curl). [FACT] Feed Generators are services that provide custom algorithms through the AT Protocol: the user's server calls `app.bsky.feed.getFeedSkeleton` and the generator returns a list of post URIs; any developer can host one and users pick feeds. Problem: pluggable, user-selected ranking. Approach: open protocol, arbitrary algorithm per feed. Overlap: user choice of ranking, a publish/subscribe-like firehose. Open: feeds are author-defined, not per-user natural-language, and carry no explanation or steering by the end user. [ASSESS] A Signal feed could be exposed as a Bluesky feed generator as a distribution channel [SPEC].

### 2.5 Semantic/content-based pub/sub in message brokers
- [FACT] Semantik is the only commercial one found, and it explicitly positions against Kafka ("A topic broker such as Kafka delivers to whoever subscribed to a topic name... Semantik is for when the topics are the thing you do not have") and says it is not a vector DB.
- [MEMORY] Classic brokers (Kafka, NATS, RabbitMQ, MQTT) are topic- or attribute-based; Solace and some JMS brokers do content-based selectors on attributes, not embeddings. Vector databases (Pinecone, Qdrant, Weaviate) are pull-based top-k. I did not verify any vendor claims of "semantic subscriptions" in these.
- [FACT] Academic: OpenPubSub, SemanticPeer, DISPS (above); a 2026 ACM survey "Publish/Subscribe for Edge Intelligence: Systematic Review and Future Prospects" (Saleh, Tarkoma; doi 10.1145/3849800, fetch: OpenAlex) cites AI-driven pub/sub as an underexplored direction. "Federation of Agents" (arXiv 2509.20175, Sep 2025) does semantic routing of tasks to agents over sharded HNSW indices with cost-biased optimisation (fetch: arXiv API); it routes tasks to agent profiles, not documents to user subscriptions.

### 2.6 What is left unexplored (the gap) [ASSESS]
- Weighted multi-concept steering per subscription with an inspectable direction, over technical sources (arXiv, GitHub, HN) rather than generic news.
- Per-delivery explanations (which concept direction, which positive and negative exemplars, contribution to the score). Semantik returns only a score; Latent Manipulator colours by cosine but is not a delivery system.
- Threshold calibration the user can see and tune, with measured precision and recall. Semantik hides it.
- Evaluating steering against plain re-embedded rewritten queries (section 3).
- Distribution: semantic partitioning with rendezvous hashing over modern embeddings, with measured load and recall. Probably over-engineered for the data volume (section 4), so make the evaluation of the trade-off the point.

---------------------------------------------------------------------

## 3. Evidence on embedding arithmetic for steering a retrieval query

### 3.1 Rocchio and modern embedding versions
- Rocchio (1971 relevance feedback: q' = a*q + b*mean(relevant) - c*mean(non-relevant)). [MEMORY], not fetched. Signal's `mean(pos) - mean(neg)` is the Rocchio form with the query term moved elsewhere. Say so explicitly.
- ANCE-PRF, arXiv 2108.13454 (Yu, Xiong, Callan, Aug 2021) [FACT, fetch: arXiv API]: a learned query encoder that consumes the query and top-retrieved documents to produce better query embeddings; significantly beats ANCE; index unchanged. Shows embedding-space feedback helps but learns the fusion instead of doing arithmetic.
- "Pseudo-Relevance Feedback for Multiple Representation Dense Retrieval", arXiv 2106.11251 (Wang, Macdonald, Tonellotto, 2021) [FACT] first study of PRF for multiple-representation (ColBERT) dense retrieval: KMeans-selected feedback embeddings are added to the query representation; reports up to 26% MAP gain (TREC 2019) and 10% (TREC 2020) on MSMARCO.
- "How does Feedback Signal Quality Impact PRF for Passage Retrieval?", arXiv 2205.05888 (2022) [FACT, abstract only]: PRF assumes top results are relevant; quality of that signal matters. Relevant because user-chosen exemplars are a higher-quality signal than pseudo-relevant documents. [ASSESS]
- "Directional Posterior Feedback Fusion for Query Reformulation in Dense Retrieval", arXiv 2610.29464 (Tu, Pan, Su et al., 21 Oct 2026) [FACT, abstract]: argues that existing embedding-space PRF aggregates or interpolates feedback vectors "pointwise" and so suppresses corrections along directions not expressed by individual feedback items; proposes a directional fusion. Reading: naive interpolation is known to be suboptimal; consider projecting or fusing per direction. [ASSESS]
- "Optimizing Test-Time Query Representations for Dense Retrieval" (TOUR), arXiv 2205.12680 (2022) [FACT, abstract]: optimises the query vector at test time.
- "flexvec: SQL Vector Retrieval with Programmatic Embedding Modulation", arXiv 2603.22587 (Delmas, Mar 2026) [FACT]: exposes the embedding matrix and score array so callers can compose arithmetic on both before selection ("PEM"). On a 240k-chunk corpus, three composed modulations run in 19 ms end-to-end on a desktop CPU without approximate indexing. Closest published work to "arithmetic on query vector and score array".
- "When Does Mixing Help? Analyzing Query Embedding Interpolation in Multilingual Dense Retrieval" (ACL 2026, Zhu et al.) [FACT, title/venue only, abstract not read]: studies interpolation of query embeddings.

### 3.2 Vector arithmetic vs LLM query rewriting
- No head-to-head comparison between user-specified concept vector steering and LLM query rewriting was found in the arXiv API or OpenAlex searches I ran (several phrasings). Absence of evidence from a limited search, not evidence of absence. [ASSESS]
- Related [FACT]: "Tracing Query Expansion Effects through Sparse Autoencoder Features", arXiv 2609.06968 (Sep 2026): LLM query expansion is "often unreliable in modern dense retrieval, especially for strong off-the-shelf retrievers without retraining"; the authors trace its effects via SAE latents. That supports the idea that a controlled vector edit could beat free-text expansion, but they do not test arithmetic. [ASSESS]
- "Test-Time Compute for Frozen Embedding Models through Agentic Program Search", arXiv 2605.11374 (May 2026) [FACT, abstract start only]: shows test-time effort can help frozen small embedding models.
- Suggested experiment [SPEC]: on a labelled set of arXiv and HN items, compare (a) raw query, (b) query + k positive exemplars (Rocchio), (c) mean(pos)-mean(neg), (d) LLM-rewritten query, (e) score-level subtraction (E-SENS style); report precision at fixed recall and false-delivery rate.

### 3.3 Negation and exclusion in dense retrieval
- **NevIR**, arXiv 2305.07614 (Weller, Lawrie, Van Durme; May 2023) [FACT, abstract]: benchmark of two documents differing only by negation; cross-encoders do best, then late-interaction, with bi-encoders and sparse neural models last; "most IR models (including SOTA ones) do not consider negation, performing the same or worse than a random ranking"; continued fine-tuning on contrastive negation data and larger model size help, but a large gap to human performance remains. The replication "Reproducing NevIR" (arXiv 2502.13506, Feb 2025) exists [FACT].
- **ExcluIR**, arXiv 2404.17288 (Zhang et al., Apr 2024) [FACT, full abstract]: benchmark of 3,452 manually annotated exclusionary queries plus a 70,293-query training set. Findings: existing retrieval models of different architectures struggle with exclusionary queries; the training data helps but a gap to human performance remains; generative retrieval models have a natural advantage. No per-model numbers were read.
- **E-SENS**, arXiv 2608.30130 (Kim, Myung, Han; Aug 2026) [FACT]: training-free reranking that extracts a compact "trap query" for the excluded concept and SUBTRACTS trap-query similarity from the original-query score; shows a recall-versus-violation trade-off across four embedding models on ExcluIR. Dense retrievers give high similarity to documents about the excluded concept because the concept appears in the query text.
- **CoDeR**, arXiv 2606.13204 (Jun 2026) [FACT, abstract start]: semantic similarity is a poor proxy when a document is topically close but supports the opposite constraint.
- "On the Theoretical Limitations of Embedding-Based Retrieval", arXiv 2508.21038 (Weller et al., Aug 2025) [FACT]: single-vector embeddings have dimension-dependent limits on which top-k sets they can represent, shown in realistic settings with simple queries. Implication for Signal [ASSESS]: a subscription with several steered concepts as a single vector has a capacity ceiling; multi-vector or OR-of-vectors subscriptions may be needed.
- "When Negation Is a Geometry Problem in Vision-Language Models", arXiv 2603.20554 (Mar 2026) [FACT, abstract start]: negation failure in CLIP-style spaces treated as geometry; there is a directional treatment, but text-only evidence is limited.
- Implication [ASSESS]: subtracting mean(neg) works as topic repulsion (move away from a theme), not as logical negation ("not about X"). For routing, prefer a post-filter or score-level penalty (as in E-SENS) with an explicit "excluded because ... similarity to negative concept = 0.62" explanation, and test whether vector subtraction degrades recall on the positive concept.

### 3.4 Real activation steering in retrieval, routing or recommendation (2024 to 2026)
- Found [FACT, arXiv API]: activation steering applied INSIDE generative LLMs in retrieval-adjacent settings, e.g. ContextFocus (arXiv 2601.04131, Jan 2026: steering LLMs to follow retrieved context faithfully), "Extracting Unlearned Information from LLMs with Activation Steering" (2411.02631), "Neural Procedural Memory ... Implicit Activation Steering" (2606.29824), "What Survives When Activation Steering Is Used as Memory" (2610.14958, Oct 2026), and "Don't Lose Focus: Activation Steering via Key-Orthogonal Projections" (2605.06342; says steering often degrades reasoning and retrieval performance). None steers a retrieval query, a router or a recommender.
- Closest: embedding-space SAE editing for retrieval. "Steering dense music retrieval with open-vocabulary concept discovery", arXiv 2608.08757 (Aug 2026): controllable retrieval ("more ambient, less distorted, without guitar") by editing sparse features in a shared embedding space while preserving the seed query's other content; training-free. "Disentangling Dense Embeddings with Sparse Autoencoders", arXiv 2408.00657 (2024) on 420k scientific abstracts. "Aligning Sentence Embeddings to Human Concepts via Sparse Autoencoders", arXiv 2607.00023 (Jun 2026). "Xetrieval: Explaining Dense Retrieval through Feature Elicitation", arXiv 2605.29507 (May 2026).
- Verdict [ASSESS]: no credible use of residual-stream activation steering for routing or recommendation was found; embedding-space concept arithmetic and SAE feature editing are the credible analogues. SAE features on text embeddings are a possible route to the "explain every delivery" requirement [SPEC].

---------------------------------------------------------------------

## 4. Evidence on threshold matching at scale

### 4.1 Measured by me (not from the web): NumPy brute force
Setup [FACT, measured this session]: Apple M1 Pro (8 cores; default NumPy threading, so these are MULTI-THREAD numbers; I re-ran with VECLIB_MAXIMUM_THREADS=1 OMP_NUM_THREADS=1 and got nearly the same: 1M single item 42.7 ms, 1M batch-64 5.4 ms/item, 100k batch-64 0.51 ms/item, 10k batch-64 0.049 ms/item. Because the env vars may be ignored by Apple Accelerate, I cannot claim a true one-core number), Python 3.13, NumPy 2.1.2, float32, 384-d, unit-normalised random vectors, `S @ Q.T` then `(scores > 0.5).nonzero()`; one subscription matrix, items as queries. FAISS was not installed, so no FAISS numbers were produced by me.

| subscriptions N | one item per call | 64 items per call (per item) |
|---|---|---|
| 10,000 | 0.31 ms (3.2k items/s) | 0.042 ms (23.7k items/s) |
| 100,000 | 4.2 ms (238 items/s) | 0.43 ms (2.3k items/s) |
| 1,000,000 | 43.7 ms (23 items/s) | 4.5 ms (224 items/s) |

Memory: 1M x 384 x 4 B = 1.5 GB for the subscription matrix [FACT, arithmetic].
Caveats: random vectors; the nonzero extraction is cheap only when few matches pass; one machine; the timing of a real worker with Python overhead, locking and updates will be worse.

### 4.2 Sources
- FAISS wiki "Faiss indexes" (fetch: curl, edited 28 Jul 2025) [FACT]: IndexFlatIP is exact, uses 4*d bytes per vector, and "also for cosine (normalize vectors beforehand)". The wiki page "Indexing 1M vectors" (fetch: curl) has a table with "Flat-CPU: search time 9.100 s, 1-R@1 1.0000, index size 512 MB" (512 MB = 1M x 128 floats, so a 128-d, 1M-vector set, probably SIFT1M with its query set; my read did not show the number of queries, so the per-query time is not stated). Same table: IVF16384,Flat 0.538 s, nmslib HNSW 0.081 s, Flat on a Titan X GPU 0.753 s. Hardware is old and unspecified for that table, and elsewhere on the page the benchmark machine is a 2.2 GHz Xeon E5-2698. The page also states a 1-thread run is 5x to 12x slower than multi-thread on one of its benchmarks. I found no published 384-d flat-search throughput; treat 384-d numbers as measured-by-me only.
- FAISS wiki, same benchmark page [FACT]: for uniformly random unit-sphere data "for most operating points, doing a brute-force computation is the best we can do". Real text embeddings are more clusterable than random.
- Not found: a third-party benchmark of flat search on 384-d vectors. [MEMORY] Flat inner-product search at 1M x 384 on a multi-core CPU usually takes a few ms per query batched, close to memory bandwidth, consistent with the ~4.5 ms per item above; unverified.

### 4.3 Assessment and thresholds [ASSESS]
- Rule of thumb from 4.1: a laptop CPU handles ~100k subscriptions at ~2k items/s batched (multi-thread; single-core not verified), so the feed (arXiv ~hundreds to a few thousand papers a day, HN ~hundreds posts a day, GitHub releases a few thousand a day [MEMORY] orders of magnitude only) is far below the limit even at 1M subscriptions. Brute force stops being adequate when (a) updates to subscription vectors (steering) must be visible in under a second at high rate, (b) N exceeds a few million, (c) sub-ms latency per item is needed, or (d) dimension rises (1024-d Qwen3 vectors, as Semantik uses, cost ~2.7x).
- Consequence [ASSESS]: partitioning and rendezvous hashing are a systems-design exercise; justify them with load balancing, failure handling and memory ceilings, not with a CPU wall. A fair experiment is to show the crossover and be explicit that it is synthetic.

### 4.4 Reverse kNN and range search for pub/sub
- What is needed [ASSESS]: for each incoming item, find all subscriptions with similarity >= tau_i (per-subscription threshold). That is a reverse range query (the data points are subscriptions, the query is the item, thresholds vary per point), not top-k and not classical reverse kNN. If thresholds differ per subscription, a plain range search with one global tau is not enough; filter after retrieving a candidate set at the minimum tau.
- Found [FACT, fetch: arXiv API]: "CapCover Filter: Semantic Approximate Membership Queries over Embeddings" (arXiv 2611.20132, Biton et al., 15 Nov 2026): summarises a set of embeddings with spherical caps so a query can be rejected when no stored vector meets a given similarity threshold, with no false negatives and threshold-independent representation. Useful as a pre-filter per worker [SPEC]. Not read in full.
- Found [FACT, OpenAlex hit]: range-filtering ANN (SeRF, 2024) is about attribute-range filters, not similarity thresholds. Not relevant.
- Not found: papers specifically on reverse kNN or similarity-threshold matching of embedding streams for pub/sub (several phrasings tried on arXiv and OpenAlex). [MEMORY] classical reverse-nearest-neighbour literature (Korn and Muthukrishnan 2000 and followers) exists for low dimensions; high-dimensional RkNN is known to be hard. I did not verify this.
- Practical options [SPEC]: (1) brute-force matmul per partition (adequate per 4.1); (2) cluster subscriptions into centroids with radii (cap/bounding-sphere pruning, same geometry as CapCover) and only scan clusters whose cap can contain the item at tau; (3) IVF over subscriptions with `range_search` in FAISS [FACT: the FAISS wiki "Special operations on indexes" says `range_search` returns all vectors within a radius, results as lims, D, I arrays; supported on CPU for IndexFlat and others (list cut off in my read)]. Semantic partitioning of subscriptions is effectively option (2), and its recall cost (items near partition boundaries) should be measured, which is the main honest result Signal can report.

---------------------------------------------------------------------

## 5. Unverified, weak or missing (read before relying on this file)
- Not fetched or unrenderable: Connected Papers (JS), Scholar Inbox site (JS; paper verified via arXiv), alphaXiv site, Perplexity tasks help page (404), Inoreader AI page (404), Feedly Leo docs (404). Their product details above marked [MEMORY] are from my training knowledge only.
- DuckDuckGo blocked automated queries; Bing results were largely noise. The paper searches used the arXiv API and OpenAlex, so a miss there is weak evidence of absence.
- NevIR/ExcluIR abstracts were read; the numbers inside the papers were not.
- OpenPubSub recall/overhead figures should be checked in the PDF (the abstract was split in my two fetches).
- Several 2026 arXiv items (E-SENS, Directional Posterior Feedback Fusion, CapCover, SAE music steering) are recent preprints with one version in my read; their claims are unreviewed.
