# Search v4: understand the query the way real job search engines do (owner, 2026-12-05 ~04:00Z)
Owner: "ai engineer" with Graduate+Junior on. "Surely the scraper got AI engineering roles. Why can't it find stuff like this? Be more intelligent with how it searches strings." Then: "Not just AI/ML. I don't want the same issue with general things. Look at how companies do intelligent search, that accurate. Not just for the specific problem we have."

## The bug in the screenshot (live)
- READ AS showed **"role engineer"**. The query lost "ai".
- Results: IT Engineer, Junior iOS Engineer, Junior QA Engineer, Front-end Engineer, Amazon apprenticeships, every row "Title has engineer". "Research Engineer/Scientist" was the only plausible hit.
- Cause:
  - `Lexicon.Read` (services/api/internal/search/hybrid.go:402) picks `p.Role` as the single term with the highest document frequency. So the common word "engineer" becomes the role gate, and the discriminating word "ai" becomes a soft term the ranking barely weighs.
  - Same failure for "data analyst" (analyst), "product designer" (designer), "quant researcher" (researcher), "frontend engineer", "security engineer", "rust developer" and so on.
- Also: the owner's rules hide 19,769 jobs and only about 46 pass. Search must say plainly how many matching jobs the rules hide, with a one-click "show them".

## Research first (≤10 min; a sonnet subagent writes .tsf/research/search-intel.md, with sources)
How LinkedIn, Indeed, Google Cloud Talent Solution, Elastic/OpenSearch job search and recent papers do:
- query understanding: segmentation and tagging into title, skill, seniority, place and company; title normalisation to a taxonomy (ESCO/O*NET);
- synonym expansion;
- BM25F with field boosts, plus dense hybrid with RRF;
- rare-term (IDF) weighting;
- cross-encoder or LLM re-ranking;
- LLM query rewriting, and its cost and latency.

Pick what fits: a ~25k-job archive, p50 ≤300 ms, the cost cap (Cerebras ≈ £2.40/month shared with Cover; Gemini under its monthly ceiling).

## Build: general, not AI-specific
1. **The role is a phrase, not a word.**
   - Segment the query into a title phrase plus modifiers, skills, seniority, place and company.
   - Learn title phrases from the archive's title n-grams ("ai engineer", "machine learning engineer", "data analyst", "site reliability engineer", "product designer", "quantitative researcher"), so the gate is the phrase or its synonyms, never the most common single word.
2. **Synonyms and abbreviations, data-driven plus a small curated seed.**
   - ai ↔ artificial intelligence / machine learning / ml / llm / genai; swe ↔ software engineer; sre; pm ↔ product manager; frontend ↔ front-end/front end; devops; qa ↔ test; quant ↔ quantitative.
   - Grow the seed from title-phrase embedding neighbours and title co-occurrence, checked by the eval, not by hand-tuning one query.
3. **Rank so rare discriminating words dominate.**
   - BM25F: title boosted over description, IDF-weighted, fused with the dense vector (RRF), so "ai", "quant", "rust" and "security" outweigh "engineer", "graduate" and "junior".
   - Order:
     1. jobs matching every concept in the title;
     2. then title + description evidence (e.g. "Software Engineer, ML Platform", or a description mainly about ML);
     3. then partial matches, labelled honestly ("Engineer, not AI").
4. **READ AS shows the real reading**, e.g. "role: AI engineer (also ML engineer, machine learning engineer)", and each part can be removed or confirmed as now.
5. **Optional and only if the eval needs it:** one cached Cerebras rewrite for long natural-language queries. Report the cost in pence per 1,000 queries before enabling it.

## Eval (the gate)
- Extend the eval set to ≥40 queries across fields, not just AI. For example: ai engineer, ml engineer, machine learning, data analyst, data engineer, data scientist, quant researcher, quant developer, product designer, ux, product manager, frontend react, backend go, full stack, devops, sre, cloud engineer, cyber security graduate, security engineer, embedded c++, firmware, rust developer, nlp, computer vision, research scientist, game developer, ios developer, android, qa engineer, fintech software engineer, climate tech, robotics, platform engineer, solutions engineer, consultant technology, technology graduate scheme, data analyst london, ai engineer startup.
- Each query is labelled by a title rule as now; run with and without the Graduate+Junior chips.
- Report P@10 and nDCG per query, before and after, in .tsf/review/search-v4/eval.md.
- Target: P@10 ≥0.8 wherever ≥10 relevant open jobs exist, no query worse than before, and live p50 ≤300 ms.
- Live check: the owner's screenshot case, "ai engineer" with Graduate+Junior, on the e2e account in both Your rules and Everything. Shots under .tsf/review/search-v4/.

## Files
- Lane search owns services/api/internal/search/**, its eval and tests, the Search page components (web/src/components/search/**) and web/src/lib/fit.ts.
- make test-go test-web.
- Commit on lane/search and send small ready lines.

## Part 2 (owner, 04:55Z): "a way stronger, more intelligent approach… if a new role comes up it should pick it out"
Hand-written phrases and synonyms don't generalise. Make role understanding semantic, the way LinkedIn and Indeed standardise titles:
1. **Title vectors.**
   - Embed every job TITLE on its own (bge-small, the existing embedder; batch at pack time, ~24k titles once, then new jobs on upsert).
   - Store them next to the job vectors.
   - The role gate becomes: title vector close to the query's role-phrase vector (threshold set by the eval), OR the lexical phrase/synonym match.
   - So "AI engineer" also finds "Applied ML Engineer", "LLM Engineer", "GenAI Developer" and "Forward Deployed Engineer (AI)", with no list.
2. **Role map, learned.**
   - Cluster the title vectors (e.g. HDBSCAN or k-means on ~24k) into role families, named by their most common title phrase.
   - Re-run daily in the packer.
   - New clusters, or ones growing fast, are "emerging roles". Show them as suggestions under the search box ("New: AI Engineer, Forward Deployed").
   - The synonym seed then comes from cluster membership, not hand-typing.
3. **Query → role family.** A query maps to the nearest families: READ AS shows "AI engineer · also: ML engineer, LLM engineer" from the cluster, and each can be removed.
4. **Description evidence.** For titles outside the family, the description vector + requirement terms decide the "also relevant" band.
5. **Optional LLM enrichment at ingest:** a structured role, skills and seniority per job, via Gemini Flash-Lite in the EU. It's a money decision: estimate £/month for the backfill and ~1–2k new jobs a day, and write it to .tsf/research/search-intel.md. Do NOT enable it. The Lead asks the owner.
6. **Eval** adds unseen-role queries (titles held out from any list): "llm engineer", "applied scientist", "forward deployed engineer", "prompt engineer", "mlops", "analytics engineer", "developer advocate", "solutions architect graduate". The pass mark is the same.
