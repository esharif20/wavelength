# Search quality (owner, 2026-12-04)

The owner says search is "not accurate enough". Two live cases, both with the Graduate and Junior chips on, Your rules, and 30 days:

1. **"ai engineer intern"**: 0 jobs, read "in Intern". Fixed on main in 946f6d1: a city that titles use more often than locations is no longer a place. Re-check it once that deploy is live.
2. **"ai engineer London"**: "4 jobs · 30 d · 1 ≥ 0.56 · 704 filtered · in London". The results were:
   - Associate (Education) · Faculty, 0.54, stretch
   - Associate · Faculty, 0.59, good fit
   - Associate, CEO Office · Lendable, 0.47
   - New Business Associate · Plaid, 0.48

   None of these is an AI engineer job.

## Diagnose first (write findings to .tsf/research/search-quality.md)
- Run case 2 with `All` set, using the e2e account. See how lanes signed in as wl-e2e before; the password lives only in Secret Manager `wl-e2e-password`, so never print it. Tally the 704 removals by reason. If most are level mismatches or "no level stated", the filter picks the pool and the embedding only orders the leftovers. Fix that path.
- **Order vs score**: under Best match, 0.54 sits above 0.59 and 0.47 above 0.48. Either the order is a bug, or the row must show why.
- **Moving bar**: the header said ≥ 0.60 on one search and ≥ 0.56 on the other, and a 0.59 "Associate" was tagged Good fit. Check whether calibrate.go sets the bar from the post-filter pool.
- **Level words in the query**: "intern" typed with Internship unticked. Read the query's level with jobclass (no hand word lists) and light the matching chip in the response, so the UI can show it.
- **Query relevance**: a role named in the query ("ai engineer") must dominate. A non-engineering title must not rank for an engineering query just because it is graduate-level and in London. Use the archive's own signals (title embedding similarity, the lexicon), not keyword tables.

## Then fix
- First add both owner queries, with Graduate + Junior and rules on, to search_eval_test.go as failing cases. The existing eval may skip the filter path.
- Make the smallest change that makes them pass without lowering the existing eval's P@10. Report before and after numbers.
- Any UI change (a lit chip, the row's reason) goes in web/src/components/jobs/SearchView.tsx only, kept minimal.

## Constraints
- Files: services/api/internal/search/**, services/api/internal/jobclass/** if needed, web/src/components/jobs/SearchView.tsx and its tests.
- No owner data in fixtures or commits.
- Verify: `make test-go`, plus `cd web && npx vitest run` on the search tests. Commit on lane/search and end with `lane search ready <sha>: ready.sh PASS` or a blocked line.

## AMENDMENT 13:00Z (owner: "think smarter: how do Elasticsearch and browsers do it")
The "smallest change" line no longer applies to the read and rank path. Build what production engines do:
1. **A guess is not a filter.** Read() returns each inferred reading (place, company, level, remote) as a removable chip in the response (`read.chips[]` with kind, value and source "inferred"). When an inferred filter would empty or nearly empty the results, drop it, run without it, and say so ("no London AI engineer roles; showing all places"). Only an explicit pattern such as "in London" or "at Acme", or a user-confirmed chip, filters hard.
2. **A typed query ranks on the query.** Fuse a title-weighted lexical rank (BM25 over title and company, using the df and avgLen already in hybrid.go) with the query-embedding rank via reciprocal rank fusion, then apply CV fit as a secondary signal shown beside it. Check how the two combine today before adding anything. A non-engineering title must not beat an engineering one on an engineering query.
3. **Show the reading before Enter** (the browser omnibox lesson). Add a cheap `GET /search/read?q=` (Read() only, no embedding), called debounced from SearchView. It shows the chips plus up to 5 archive-derived suggestions: completions from frequent title n-grams and company names, with typo tolerance from the existing correct().
Gate: search_eval_test.go P@10 does not drop, and the owner's two queries pass (with Graduate+Junior on, "ai engineer London" returns AI/ML engineering roles first; "ai engineer intern" lights Internship instead of a place). Report the before and after numbers.
