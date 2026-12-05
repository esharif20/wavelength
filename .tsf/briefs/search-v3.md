# Search v3: "ai engineering" (owner, 2026-12-05 ~00:10Z, live screenshot)
The query was "ai engineering", with Graduate + Junior, Your rules and 30 days. The header read "1 job · 30 d · 0 ≥ 0.47 · 990 filtered · 18,857 other roles · 0.3 s". The only result was "Cloud Support Associate, Support Engineering · Amazon" (Stretch, chip "Title has engineering"), and its What happened column read "−0.00 under bar" beside a long blue bar.
"ai engineer" behaves differently (search_eval has it). The word form "engineering" seems to be read literally as a title term or role, and 18,857 jobs land in "other roles".

## Diagnose first (append to .tsf/research/search-quality.md)
- Trace Read() and the role filter for "ai engineering" vs "ai engineer" vs "machine learning engineering". Is there stemming or lemmatising in the lexicon (engineering → engineer)? Which signal turns a query into a role gate?
- Why are 18,857 jobs "other roles"? A role gate inferred from a query is a guess, and the amendment-13:00Z rule says a guess is not a filter. Check whether this path skips it.
- Check whether today's 720 Amazon UK jobs skew the df or lexicon.

## Fix
- Add failing eval cases with Graduate + Junior + rules on: "ai engineering", "ml engineering", "software engineering", "data engineering", "ai engineer intern". The top 10 should be AI/ML (or the named field) engineering roles when the archive has them. Then make them pass without lowering P@10 on the existing 26 + 10 prefix set.
- Use morphology from the archive (shared stems across title words, by df), not hand word lists.
- An inferred role gate only drops jobs when the user confirms it as a chip. Otherwise it reranks.
- **"What happened" column:** "−0.00 under bar" plus a bar is meaningless to a user. Use the 0–100 scale from QA and plain words ("Just below your bar", or the main reason it ranked).
- **The header line** "0 ≥ 0.47 · 990 filtered · 18,857 other roles" gets plain words: "1 match · 990 hidden by your rules (show) · 18,857 other roles (show)". Each count is clickable to reveal those jobs.

## Constraints
- Files: services/api/internal/search/**, services/api/internal/jobclass/**, web/src/components/jobs/SearchView.tsx and its tests, and the search result row component.
- Verify: make test-go; the vitest search tests; the eval numbers before and after; live p50 after deploy (it must stay ≤ 300 ms).
- Commit on lane/search and end with `lane search ready <sha>: ready.sh PASS`.
