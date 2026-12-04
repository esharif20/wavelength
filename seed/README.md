# Seed data

`tech-companies.json` lists well-known tech employers with their ATS slug. Each
slug was checked on 2026-12-02 against the public board endpoints:

- Greenhouse: `https://boards-api.greenhouse.io/v1/boards/{slug}/jobs`
- Lever: `https://api.lever.co/v0/postings/{slug}?mode=json`
- Ashby: `https://api.ashbyhq.com/posting-api/job-board/{slug}`
- Workday (`workday`, slug `tenant.wdN.site`): POST `https://{tenant}.{wdN}.myworkdayjobs.com/wday/cxs/{tenant}/{site}/jobs`
  (needs `Accept: application/json`, and answers 429 after a few dozen calls from one address, so probe one call at a time).
  Tenants and sites come from kalil0321/ats-scrapers `ats-companies/workday.csv` (MIT) and the company's own career links.
- Workable account (`workable_board`): `https://apply.workable.com/api/v1/widget/accounts/{slug}?details=true`. An unknown
  slug answers 200 with no jobs, so check the job count. Starling Bank is the first.

Larger slug lists live in two MIT-licensed repositories. They are not copied
here; point `-slugs` at a checkout to load them (same JSON shape, or Workable
XML for `.xml` files):

- kalil0321/ats-scrapers (MIT, Copyright kalil0321)
- Riley-Dorrington/job-board-aggregator (MIT, Copyright Riley Dorrington),
  `data/*_companies.json`. Its Workable XML stream approach inspired `ParseWorkable`.

`graduate-employers.json` (same shape, tag `graduate`) adds 27 UK employers
with graduate, intern or junior tech roles on a public board: the boards in
`tech-companies.json` post almost no graduate roles (live, 2026-12-03: 907 of
913 graduate jobs in 30 days came from the Workable feed). Each slug was
checked on 2026-12-03 and returned jobs. Many are quant and trading firms,
whose graduate intake runs on these boards; DeepMind, G-Research, Citadel,
Revolut, Checkout.com, Arm, Kainos, BJSS and Softwire have no
public Greenhouse, Lever or Ashby board. Quantinuum is left out: its board
is only on Lever's EU host, which ingest does not read.

    go run ./seed -slugs ../../seed/tech-companies.json,../../seed/graduate-employers.json -dry-run

## Sponsor register

Home Office "Register of licensed sponsors: workers", Open Government Licence v3.0.
Find the current CSV link on
https://www.gov.uk/government/publications/register-of-licensed-sponsors-workers
(or via https://www.gov.uk/api/content/government/publications/register-of-licensed-sponsors-workers).
The file is about 11 MB and is not committed.

## Run

    cd services/ingest
    go run ./seed -sponsors /path/to/register.csv -slugs ../../seed/tech-companies.json -dry-run
    GOOGLE_CLOUD_PROJECT=my-project go run ./seed -sponsors /path/to/register.csv -slugs ../../seed/tech-companies.json

Workable feed (large, `Accept-Encoding: gzip` needed): save the GB-filtered XML and
pass it as an extra `-slugs` path ending in `.xml`. `-slugs` takes comma-separated paths.

## Signal handles

`github_org` (75 of 81 companies) feeds the GitHub activity-spike signal
(JR-22). Each was checked on 2026-12-03 against the org's own profile on
GitHub: the org's website field must name the company's domain. The six
with no matching org (Samsara, Ramp, Deel, Synthesia, Lovable, Harvey)
have none. `companies_house_number` is empty until there is a Companies
House key to look numbers up with; the seed writer never clears either
field when it is absent.
