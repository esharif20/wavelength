# Ingest v2: pay you can trust, wider reach, a pipeline that heals (owner, 2026-12-04)

The owner wants:
- "a reliable way to get the salary… a good indicator";
- "the scraping part as polished, extensive and reliable as we can get, using PubSub semantics a lot";
- "search the careers websites themselves… not all companies use Workday".

Read in full:
- .tsf/research/salary-and-ingest-prior-art.md (pay layers, ATS params, pipeline patterns, licences);
- .tsf/research/careers-coverage.md (41 employers probed, classes A to D);
- .tsf/research/ingest-quality.md (the location and field fixes already landed).

Borrow concepts, not code, unless the licence allows and you attribute. No hand keyword tables. Use a polite generic User-Agent with no personal contact.

Build in this order, one commit per issue, each with its tests.

## I1 Pay, stated
- Fix first: Lever `salaryRange.interval` is ignored (services/ingest/internal/sources/ats.go), so hourly or monthly pay is stored as yearly.
- Read structured pay:
  - Greenhouse: `?content=true&pay_transparency=true` → `pay_input_ranges`.
  - Ashby: `includeCompensation=true` → `compensationTiers[].components[]`, Salary component only.
  - Lever: `salaryRange` with its interval.
  - JSON-LD: `baseSalary`.
- Upgrade the text grammar in reqs/pay.go:
  - ranges, "up to", "from", OTE, pro rata, day rates;
  - "competitive" or "DOE" → disclosed=false;
  - annualise, keeping the original period.
- Pay record: layer (stated_structured | stated_text | estimated | none), min, max, currency, period, annual_min, annual_max, source, confidence.
- Show it where pay is shown today: "£32–38k", with an "est." badge and its range for estimates.
- Report the before and after share of today's jobs with pay.

## I2 Reach
- Add the 3 verified class-A boards from careers-coverage.md (Paddle, Octopus Energy, Checkout.com) to seed/graduate-employers.json.
- Verify the two Workday tenants (Darktrace, Accenture) with spaced calls and add them if they return jobs. Report the new rows; the Lead seeds them.
- **Careers resolver** (a tool, run on demand): given company domains, find the careers page, detect the ATS (supported → a seed row) or JSON-LD JobPosting via sitemap (→ a `jsonld` source row), else record class and reason. Output a reviewable JSON file and seed nothing automatically.
- **Generic `jsonld` adapter**: sitemap → job URLs → JobPosting JSON-LD (title, hiringOrganization, jobLocation, applicantLocationRequirements, jobLocationType, datePosted, validThrough, baseSalary). It honours robots.txt, uses conditional GET (ETag/Last-Modified) and a per-host token bucket. Test it from recorded fixtures (BT SuccessFactors or a Phenom site).
- **Oracle Cloud adapter** (JPMorgan, REST without auth) and the **Amazon** `search.json` source, if both are clean, with UK filtering and fixtures.

## I3 Pipeline (Pub/Sub semantics; extend what exists, don't rewrite)
- Map the current ingest → embedder → router → matcher topics first (docs/ARCHITECTURE.md plus the code), then add:
  - **Idempotent upsert** keyed by a stable job id (source|board|ats_id), skipped when the content hash is unchanged. Only changed jobs publish downstream, so the embedder does no repeat work.
  - **Ordering key** source|job_ref where order matters.
  - **Dead-letter topic** plus a replay command for failed fetches and parses, with raw payloads kept in GCS for replay and backfill.
  - **Source health**: per-source success rate, latency, last good fetch and job count delta. A circuit breaker opens on repeated failure and half-opens later. A **mass-vanish guard** stops a broken parser from closing a whole board when more than 50% of a board disappears in one run.
  - **Closed-job detection**: absent from 2 consecutive full runs, a 404/410, or validThrough has passed. Publish `job.closed` so the inbox and search drop the job.
  - **Cross-source dedupe**: canonical URL, then a company/title/city fingerprint, then embedding cosine ≥ 0.95 within a company. The ATS wins over the company site.
- Expose per-source health in the api for the Search page's Sweep panel (sources, freshness, open breakers, new and closed today). Keep the UI change minimal, in the existing Sweep component only.
- Cost guard: count what the country and field gates drop before embedding, and report embedding volume per day before and after against the £5 ceiling.

## I4 Pay, estimated
- When no pay is stated: kNN over the job's embedding among postings with stated pay in the same family, level and region (n ≥ 8), giving the 20th to 80th percentile interval with n and confidence.
- Fallback: ONS ASHE by SOC 2020 and region (OGL v3, attribute it; use lower percentiles for graduate level). Estimates are always labelled and never mixed into stated-pay sorting unless "include estimates" is on.

## Constraints
- Files:
  - services/ingest/** and libs/go/** (shared lib changes must stay additive);
  - the pay display component and its tests in web;
  - the Sweep component in web;
  - the api's sources/health route;
  - deploy/ for new topics and subscriptions (the Lead deploys);
  - docs/ARCHITECTURE.md for the pipeline section.
- Lane search owns services/api/internal/search/**. Coordinate before editing it.
- Verify: `make test-go test-web`, targeted fixture tests, and a dry run against 5 live boards with spaced calls.
- Commit on lane/ingest. Send `lane ingest ready <sha>` after each of I1 to I4 so they land and deploy in stages.
