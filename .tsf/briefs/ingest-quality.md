# Ingest quality (owner, 2026-12-04: "the web scrape of the different job roles isn't good enough… more polished and professional")

Audit: .tsf/research/ingest-quality.md (read it in full). Build its fixes in this order, with no hand keyword tables. Prefer structured ATS fields, data files and embeddings.

1. **Location**
   - Replace the "first unknown part is the city" fallback (services/ingest/internal/jobs/attrs.go:41-76) with each ATS's structured location fields, plus a gazetteer data file of places and aliases (a checked-in data file built from an open source such as GeoNames cities over 15k, UK-weighted).
   - Work mode (remote, hybrid, onsite) becomes its own field. The cover address block and search must never print "Hybrid", "Remote", "Friendly", "Office" or "Distributed" as a place.
   - Re-derive locations for the existing packs if a backfill path exists. Otherwise new arrivals only, and say so.
2. **Level and field gate**
   - "Associate" and other level words count as junior only when the job's field is tech.
   - The field filter applies by default for a tech profile, and a job with no field is decided by embedding similarity to the field centroids, not passed blindly (services/matcher/internal/snapshot/rules.go:87; libs/go/jobclass/jobclass.go:15 and 62-100).
3. **Field tags** come from embedding similarity to field centroids, with a margin, instead of first-match regex. That cuts the 12% undecided.
4. **Families**
   - Merge the catch-all "Engineer" family into its nearest specific families.
   - Rank skill chips by lift (over-representation in the family against all jobs), not raw frequency.
5. **Sources**
   - List the missing UK employers and ATSs (Workday, SmartRecruiters, Teamtailor; Revolut, Wise, Arm, DeepMind, Starling) with what each would take.
   - Add at most one new adapter if it is a clean public JSON API. Otherwise report only.

Do not build the ROBOTICS spoke label fix. Report where it comes from (aim/parse.go:228 or the spoke similarity) for the Lead.

Constraints:
- Files: services/ingest/**, libs/go/jobclass/**, services/matcher/internal/snapshot/rules.go, families code. Lane search owns services/api/internal/search/**.
- Verify with `make test-go` plus targeted tests, and report before and after counts on today's pack: non-place cities, undecided field, non-tech in entry-level.
- Commit on your lane branch and end with a ready line.
