# Ingest data quality audit (2026-12-04, read-only)

Sample: gs://demo1-ff0f7-wavelength/jobs/vectors/2026-12-04.pack.json.gz (11,791 jobs, 199 companies) plus 2,000
raw objects from archive/jobs/ and families/latest.json. NB archive/jobs/{id}.json are RAW ingest events
(title, company, text, requirements only; no location/attrs). Parsed fields (location, attrs, skills) exist only in
jobs/vectors/DAY.pack.json.gz and snapshot.json.gz (search/pack.go:50, snapshot.go:25, archive.go:131).
Not verified: Visualsoft (Workable feed) is absent from today's pack (0 Workable URLs), so that job was not inspected.

## 1. Location parsing
Code: services/ingest/internal/jobs/attrs.go:41-76 ParseLocation. Callers: sources/ats.go:42 (Greenhouse), :104 (Lever),
:166-172 (Ashby/Workable-type, postal locality overrides), sources/feeds.go:74 (Workable XML), :183 (HN).
Root causes:
- attrs.go:70-72: the first part that is not a known country/city becomes the city. Any unknown token becomes a "city".
  There is no allow-list, no "is this a place" test.
- Splitter (attrs.go:43) breaks on '-', so "Remote-Friendly (Travel Required) | San Francisco" -> city "Friendly";
  "In-Office" -> "Office"; "N/A" -> "N"; "DE-Germany-Remote" -> "Remote".
- Only "remote"/"hybrid" exact tokens are skipped (attrs.go:50); "Distributed", "Global", "In-Office", "AMER/APAC/EMEA", "N/A" are not.
- countryNames/cityCountry (attrs.go:13-33) are small hand tables (about 45 countries, about 70 cities); unmapped cities
  and countries (Taiwan, Brazil, Greece, Mexico, Poland states) fall through to city, and country stays nil.
- Raw stays in location.raw, so the fix can be re-derived without refetching.
Pack stats: 528 distinct cities; 2,555 jobs (21.7%) have no city; 1,770 (15%) have no country.
Top cities: San Francisco 1783, London 911, New York 764, Dublin 288, Bengaluru 285, Chicago 277, Tokyo 223.
Duplicates of one place: "New York"/"New York City"/"Nyc", "San Francisco"/"Sf"/"San Francisco Bay Area", "Bangalore"/"Bengaluru", "São Paulo"/"Sao Paulo".
Non-places stored as city (count, source, raw):
- Distributed 78 (greenhouse; raw "Distributed")
- Office 62 (greenhouse; "In-Office", "Hybrid; In-Office")
- Remote 58 (ashby; "US, Remote", "DE-Germany-Remote", "BR-Brazil-Remote")
- Global 49 (ashby; "Remote, Global")
- Friendly 45 (greenhouse; "Remote-Friendly (Travel-Required) | San Francisco, CA | ...")
- N 19 (stripe careers; "N/A"); "LOCATION" 6 (stripe); "On" 3 / "EU" 4 (HN)
- Regions: AMER 16, APAC 12, EMEA 11, North America 4 (ashby/greenhouse/lever)
- Phrases: "Remote United States" 10, "US Remote" 9, "Remote Ireland" 8, "Remote in the US" 4, "San Francisco Bay Area or Remote" 6
- US state codes as city: AZ 17, TX 7, FL 7, DC 10, NY 4, MA 4, AL 3 (samsara careers; "City, ST" order not matched)
- States/countries as city: California 57, Mexico 35, Brazil 25, Greece 23, Texas 17, Ontario 28, Taiwan 5, Michigan 4
- Company names: none seen in the sample. "Intern": none today (see below).
"Intern" as city: no pack job today has it. It is consistent with the same fallback (attrs.go:70) if a posting's location
string was e.g. "AI Engineer Intern", or with the SEARCH query parser reading "ai engineer intern" as a place (search side
not traced; aim/parse.go has no city handling, so check the place-word extraction in search/hybrid.go or candidates.go).
Likely also: "Hybrid" in the cover-letter address block comes from location.raw/city of a source whose location field is a work-mode word
(Workable: j.Location in ats.go:166 feeds ParseLocation, and feeds.go:74 uses raw City+Country straight from the XML with no check).

## 2. Title / family / tag
- Per-job field (software/data/ml/security/infra/other_engineering/non_tech/"") comes from regex tables in
  libs/go/jobclass/jobclass.go:62-100 (fieldRules, categoryRules, Field()). First match wins; ordering is load-bearing.
  Today's pack: non_tech 5765 (49%), software 1890, none 1417 (12%), ml 830, infra 741, data 546, security 408, other_eng 183.
- "ROBOTICS": there is no robotics tag in ingest. The only robotics code is the search-phrase expansion aim/parse.go:228
  (hand map "robotics" -> "robotics software, autonomy, perception, control systems") and web SpokeChips placeholders.
  So a ROBOTICS chip on a QA analyst role is an embedding-nearest-neighbour label of a profile spoke, not a stored tag; an
  unrelated job passes because spoke match is a similarity threshold, not a gate. The Shopify QA role itself should be field=software
  via jobclass.go:66 (quality assurance analyst) but Field() sees title only if the title contains that phrase; "Shopify Quality
  Assurance Analyst" matches, so the wrong tag is downstream (verdict/spoke matching), not field.
- Rated Good at 0.71 while off-topic: verdict calibration (search/calibrate.go, verdict) accepts a cosine score with no
  title/field agreement check against the user's target role.
- Families: families/build.go:126-190 clusters tech-field jobs (k-means on embeddings, K=10, per field via Cluster) and
  names each cluster from its titles (Name()); clusters from different fields with the same name merge (build.go:150-158).
  Today's set: Software Engineer 507, Solutions Architect 159, AI Engineer 158, Data Scientist 155, Security Engineer 144,
  Engineer 139, Engineering Manager 133, ML Engineer 131, Systems Engineer 118, Java Engineer 79.
  "Engineer" (139) is a naming fallback for a catch-all cluster whose titles share only the word Engineer; "Software Engineer"
  (507) is the mega-cluster. They overlap in skills (Python/AWS/SQL...) so chips look duplicated. "Solutions Architect" and
  "Engineering Manager" are not entry-level families for a graduate and dilute the strip.
- Skill chips (families skills at build.go:209) are model-picked from ads; top skills are generic (Python 2036, ML 1413, AWS 1070,
  Distributed Systems 986, Observability 826): high-frequency boilerplate rather than distinguishing.

## 3. Level detection
- Seniority tags: jobclass.go:15 rule `(junior|jr|associate) -> junior`. "Associate" is treated as junior with no field check.
  roletype.go:30-40 RoleType() then uses the title rules; graduate/junior/internship from title words only.
- Today: 421 entry-level jobs (internship 267, graduate 86, junior 68). Of those, 186 (44%) are field non_tech or unknown:
  junior+non_tech 54, internship+non_tech 53, graduate+non_tech 20, internship+none 38.
- 62 "Associate" titles are junior; 48 are non_tech, 10 undecided. Examples: Fraud Operations Associate (Stripe),
  Customer Success Associate (Datadog), Restaurant Marketing Associate (Deliveroo), Compliance Investigations Associate (Coinbase),
  Associate Legal Engineer x3 (Harvey), Associate, Marketing Technology (Elastic), Surveillance Associate (Point72).
  Others: Junior Executive Assistant (Schonfeld), Sales Development Representative Intern (Snowflake), Account Development Rep (New Grad, Samsara).
- Filter exists but is leaky: matcher/internal/snapshot/rules.go:87 only drops a job when r.Fields is non-empty AND the job's field
  is set and not "unknown". If the profile has no rules.fields (search "ai engineer London" with Graduate+Junior) non-tech
  associates pass; undecided field ("") always passes (jobclass.go:93 comment "unknown never hides a job"). Search's own
  path (search/rules.go uses verdict.RuleField) should default the allowed fields from the searched role. The Faculty/Lendable/Plaid
  results fit: all three are junior-by-"Associate" and field non_tech or "".

## 4. Source coverage
- Today's pack: 199 companies, but heavily skewed: top 12 hold 5,300+ of 11,791. 145 of 199 companies have under 5 jobs.
  OpenAI 889, Databricks 871, Stripe 768, Anthropic 666, Cloudflare 558, MongoDB 433, Snowflake 412, Datadog 402, Elastic 380, Harvey 377.
- By ATS (URL host): Ashby 3045, Greenhouse 2980, Lever 304, Workable 0 today, HN ~60; the rest are custom company career sites
  (databricks, stripe, mongodb, datadog, elastic, okta, sumup, samsara, coinbase, ...) shown as hosts, so they are Greenhouse/Ashby-backed
  boards on own domains. Seeded kinds: greenhouse, lever, ashby, workable feed, HN (sources/sources.go:21-27). Absent: Workday,
  SmartRecruiters, Teamtailor, Personio, Recruitee, iCIMS, Eightfold/Phenom, Oracle, Civil Service/UK gov.
- UK jobs: 1,213 (10%) country=GB. UK-heavy: Deliveroo 130, Faculty 92, SumUp 81, Jane Street 63, Lendable 51, Monzo 51, Palantir 43, Wayve 40.
  Present in sample: Monzo, Palantir, Deliveroo, Faculty, Lendable, Plaid, Cloudflare. NOT in the sample: Revolut, Wise, Arm, DeepMind,
  Graphcore, Darktrace, Starling, Checkout.com, Improbable. Big UK graduate employers (banks, consultancies, defence, civil service,
  BT/Vodafone/Sky, BBC, Bloomberg, Microsoft/Amazon/Google UK) mostly sit on Workday/Oracle/Taleo/own sites, not covered.
  The Workable XML feed is the only UK-wide board (ats.go:134-184 / feeds.go:37-81).
- Exact 114 vs 199: UI counts configured sources; pack shows 199 companies, so counting differs (not reconciled).

## 5. Prioritised fixes
1. City not a place. Replace "first unknown part = city" (attrs.go:70) with structured data first: Ashby `address.postalAddress`
   and Greenhouse `offices[].location`/`locations`, Lever `categories.allLocations`, Workable `city`/`country` fields (ats.go:166 already
   reads AddressLocality for one ATS; extend to all). Fall back to raw only when a geocode/gazetteer (GeoNames cities>15k, bundled
   as data file, not hand table) confirms it; else city=nil, keep raw. Effect: removes about 600 junk cities (Friendly, Office, N, Distributed, Remote, state codes) and fills the 22% empty.
2. Split work mode from place. Parse remote/hybrid/onsite/region words into attrs.remote and drop them from city; do not split on
   '-' inside words (attrs.go:43). Cover-letter address must come from city+country only, never raw. Effect: no "Hybrid" in letters.
3. Alias/normalise via the same gazetteer (alternate names: NYC, SF, Bangalore, Sao Paulo) instead of cityCountry (attrs.go:24); also fills country (15% nil).
4. Search: never read role words as a place. Extract places only by gazetteer match in the query (search side), so "ai engineer intern" cannot become city "Intern". Effect: removes the reported search defect.
5. Level x field gate. Make "associate" level only count when field is tech (or drop it from jobclass.go:15 and let stated-years/embedding decide);
   when a search/profile role is tech, default rules.fields to tech fields and treat undecided ("") as excluded for entry-level searches
   (matcher/snapshot/rules.go:87). Effect: removes about 44% of entry-level hits that are non_tech/unknown.
6. Field classification by embedding, not regex. Classify field (and a 'role cluster') by nearest labelled centroid of the job vector
   (vectors already stored), with regex only as seed labels; reduces the 12% undecided and mis-tags (replace jobclass.go:62-100 first match tables).
7. Verdict gate: require agreement between job field and the user's target field before a "Good" band; cap score otherwise (search/calibrate.go, verdict).
   ROBOTICS on a QA analyst arises from a spoke similarity with no gate.
8. Families: merge or drop catch-all "Engineer" cluster (name from the dominant cluster title tokens with at least 2 words), split the 507-job
   Software cluster by sub-cluster, and rank skill chips by lift over the archive base rate (families/build.go:209 skills, :150 merge) rather than raw frequency. Hide manager/solutions families for entry-level users.
9. Coverage: add Workday/SmartRecruiters/Teamtailor/Personio/Recruitee adapters (sources/sources.go:21 kinds) and seed UK grad employers
   via discover/ (discover.go) crawling; reconcile the 114-vs-199 source count. Effect: more UK graduate postings (currently 10% GB).
