# Search precision 5 (Lead, 2026-12-07)

**Now:** 2 of 17 shown role jobs are the wrong role on the 12 health queries (`.tsf/research/search-health-1206.md` §1, §3.2). Shown precision is 0.67. Eval: P@10 0.75, nDCG 0.84, MRR 0.90 (DONE.md, dc56e94). The role gate is in `services/api/internal/core/hybrid.go` (`relatedTop` around :756) and `radar_eval_test.go`.

## Do
1. **Re-measure live.** Re-run the 12 health queries on the live API (the e2e account or the public search endpoint, read only).
   - For each shown role job, record whether it is the right role.
   - Add every wrong-role case you find, plus 10 more hard negatives (Data Engineer for "data analyst", ServiceNow Developer for "devops", Frontend for "backend Go", "Intelligence Analyst" for "embedded engineer", and so on), to the eval set as labelled fixtures. Use real job titles; no personal data.
2. **Tighten the role decision on titles,** not on vector rank alone.
   - Use a deterministic role-family map (title head noun plus qualifiers: data engineer ≠ data analyst ≠ data scientist; frontend ≠ backend; developer for a platform such as ServiceNow or Salesforce ≠ devops).
   - A job reaches the role section only when its title family matches the query's family, or when it has no clear family and its vector rank is strong.
   - Keep recall: synonyms (SRE ~ platform ~ infrastructure, ML engineer ~ AI engineer, graduate/new grad/junior) must still match.
   - Failing tests first.
3. **Gate.**
   - `radar_eval_test.go` shows P@10 and nDCG at or above the current values, and zero hard negatives in the role section.
   - Recall of labelled positives must not drop.
   - The live re-run shows wrong-role jobs at 0 or 1 of the shown role jobs.
   - Write the before and after to `.tsf/research/search-precision-1207.md`.

## Rules
- Read-only against live.
- No new model calls on the search path.
- Verify: `make test-go`.
