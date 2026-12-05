# Company research v2: deeper, sectioned, sourced (owner, 2026-12-05 ~00:30Z)
Owner: "the research can be a bit more extensive":
- pro bono and community work;
- the company's culture;
- their work;
- how specific they are to their industry;
- what differs from their competitors;
- why specifically this role at this company compared to competitors;
- more about the industry.

It is part of what beats pasting into Claude: the letter can say *why here, not a competitor*, with sources.

## Build (services/tailor/research.py; keep its rules: grounded with Google Search on Vertex EU, no CV text, no applicant data, facts kept only with an https grounding source, unverified lines never reach the writer)
1. **Sections.** The answer comes back as labelled sections, each holding 1–4 sourced facts:
   - work (products, projects, real figures);
   - industry (the market, trends, regulation);
   - competitors (named) and how this company differs;
   - culture and values (stated by the company or credible press);
   - community, pro bono and impact;
   - recent news;
   - role context (what this team does, why the role exists, from the ad and the company's own pages).

   Each fact gets {section, text, sources[]}. Raise MAX_FACTS to about 20 overall and keep MAX_FACT.
2. **Cost.**
   - At most 2 grounded calls per company per 7 days: company + work + culture + community, then industry + competitors + differentiation.
   - Cached per company (the cache key is already company-only, so it's shared and contains no user data).
   - Role context comes from the ad text already held; no extra call.
   - It counts under COVER_DAILY_RESEARCH and the Gemini monthly ceiling.
   - Log micro-USD per company.
3. **"Why here" lines.** A derived, non-model step pairs each differentiator fact with the job's requirements, as candidate "why this company, not a competitor" hooks. The outline (D1) and aim offer them as facts. Every hook cites its source, and the claim checker treats research facts as about the company, never as the applicant's experience.
4. **Web: a Company brief component** (new file web/src/components/cover/CompanyBrief.tsx) in the cover side column:
   - sections as folds (scaffold .expand, .kv, .pill), each fact with source chips, and "Use in letter" (calls the existing aim/outline path);
   - mounted with a minimal edit beside Facts used;
   - sounds via cue().
5. **Tests:** section parsing, source filtering, the two-call budget, cache reuse across jobs at the same company, and the hook pairing.

## Constraints
- Files: services/tailor/research.py and its tests, new web/src/components/cover/CompanyBrief.tsx and its test, a ≤10-line mount in the cover side column, index.css (append only).
- Lane cover (t1gk) owns the rest of cover/** and cover.py: coordinate through the existing facts list ({text, sources} plus a new optional `section`), so the writer needs no change to read it.
- Verify: make test-py test-web; a live check on 3 real companies (e2e account, research only, no letter), with the section counts and sources reported; shots under .tsf/review/research-v2/.
- Commit on lane/research and end with `lane research ready <sha>: ready.sh PASS`.
