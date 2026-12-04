# Careers-site coverage probe (2026-12-04)

Method: robots.txt + careers page per company, UA "Mozilla/5.0 (compatible; job-radar-probe)", 1 s sleep, <=3 requests/host,
ATS detected from links/embeds/redirects. Read-only. Existing seeds already cover Deliveroo, Graphcore, Jane Street, Cleo,
Thought Machine, Ocado Group, Palantir, so those were skipped; Checkout.com, Softwire, BJSS/CGI, Capgemini, EY, KPMG added instead.
The last step (sitemap + job-detail JSON-LD sweep for class B) was blocked by the tool permission classifier, so B is only
partly verified. "(u)" = unverified. Workday API was 429/HTML on first call (README warns of this), so Workday slugs come
from page links, not from a live job count.

| Company | Careers URL | ATS | Class | Slug / note |
|---|---|---|---|---|
| Paddle | paddle.com/careers | Ashby | A | `paddle` (14 jobs, API ok) |
| Octopus Energy | octopus.energy/careers | Lever | A | `octoenergy` (156 jobs, API ok) |
| Checkout.com | checkout.com/careers | Ashby | A | `checkout.com` (163 jobs, API ok) |
| Darktrace | darktrace.com/careers | Workday | A (u) | `darktrace.wd3.DarktaceExternal` (site name is spelled that way in their link) |
| Accenture UK | accenture.com/gb-en/careers | Workday | A (u) | `accenture.wd103.AccentureCareers`; global tenant, filter to GB |
| BT | jobs.bt.com | SuccessFactors (Career Site Builder) | B (partial) | sitemap.xml lists /BTGroup/job/... URLs; robots allows them; JobPosting string seen on page, detail page not fetched |
| Vodafone | jobs.vodafone.com | Eightfold | C | /api/apply/v2/jobs -> "Not authorized for PCSX"; careers site is server-rendered with JobPosting text |
| Microsoft UK | apply.careers.microsoft.com | Eightfold | C | same PCSX 401-style answer; JobPosting text on page |
| HSBC | portal.careers.hsbc.com | Eightfold | C | /api/apply/v2/config answers publicly (domain hsbc.com); jobs endpoint not tested |
| AstraZeneca | careers.astrazeneca.com | Eightfold (branded) | C | api path returned HTML, not JSON |
| Morgan Stanley | morganstanley.com/careers/career-opportunities-search | Eightfold | C | embedded; board host not confirmed |
| GSK | jobs.gsk.com | Phenom | C | /gb/en; Phenom widgets API (phenompeople) |
| BAE Systems | jobs.baesystems.com | Phenom | C | /global/en |
| Just Eat Takeaway | careers.justeattakeaway.com | Phenom | C | /global/en; sitemap.xml in robots; Disallow */jobcart only |
| Arm | careers.arm.com | iCIMS (+Radancy) | C | `experienced-arm.icims.com`, `earlycareers-arm.icims.com`; robots Disallow /search-jobs/ |
| JP Morgan | jpmorganchase.com/careers | Oracle Cloud HCM | C | `jpmc.fa.oraclecloud.com` site `CX_1001`; public REST `hcmRestApi/.../recruitingCEJobRequisitions` returned JSON |
| Bloomberg | bloomberg.com/company/what-we-do/careers | Avature | C | `bloomberg.avature.net` (host did not resolve for curl; link seen in page) |
| Sky | careers.sky.com | Comcast portal (Radancy + Workday) | C (u) | jobs.comcast.com links Workday; Sky board itself not resolved |
| Amazon UK | amazon.jobs/en-gb | custom | C | public JSON `/en-gb/search.json?country[]=GBR` returned jobs (10,000 hits cap); no auth |
| Rightmove | rightmove.co.uk/careers.html | Jibe (iCIMS) hint only | D (u) | careers.rightmove.co.uk does not resolve; no board found |
| Revolut | revolut.com/careers | custom (Jibe hint) | D | 403 to non-browser UA; Greenhouse guess `revolut` 404 |
| Google DeepMind | deepmind.google/careers | Google Careers | D | JS app at google.com/about/careers; no GH board `deepmind` |
| Meta London | metacareers.com/jobsearch | custom GraphQL | D | JS-only; sitemap is .xml.gz |
| Goldman Sachs | higher.gs.com | custom (GraphQL) | D | 8 KB JS shell; goldmansachs.com page also mentions Avature |
| Citadel | citadel.com/careers | custom | D | 403 to non-browser UA |
| Sage | sage.com/en-gb/company/careers | unknown | D | 403 to non-browser UA |
| Experian | experian.com/careers | unknown | D | 403 to non-browser UA |
| PwC UK | pwc.co.uk/careers | unknown | D | 403 to non-browser UA |
| Deloitte UK | apply.deloitte.co.uk | unknown | D | connection fails (000) |
| IBM UK | careers.ibm.com | custom | D | HTTP 202 empty body |
| Jaguar Land Rover | jlr.com/careers | unknown | D | 404 on /careers; no board located |
| Trainline | thetrainline.com/careers | unknown | D | 404; GH guess `trainline` 404 |
| Skyscanner | skyscanner.net/jobs/current-jobs | unknown | D | no ATS markers; GH guess 404 |
| Snyk | snyk.io/careers | unknown | D | open-roles 404; GH guess `snyk` 404 |
| G-Research | gresearch.com/vacancies | custom WordPress | D | no ATS markers, no JobPosting on listing; GH guess 404 |
| Softwire | softwire.com/careers/open-roles | custom | D | no markers; Workable `softwire` 0 jobs |
| BJSS (now CGI) | cgi.com/uk/en-gb/careers | CGI portal | D | BJSS redirects to CGI |
| Capgemini UK | capgemini.com/gb-en/careers | custom (cg-jobstream-api.azurewebsites.net) | D | job-search page is an XHR feed |
| EY UK | ey.com/en_uk/careers | Beamery (hint) | D (u) | |
| KPMG UK | kpmgcareers.co.uk | custom | D | separate graduate/experienced sites |
| Nationwide | nationwide.co.uk/careers | unknown | D | 404 |

## Tallies (41 probed)
- A: 5 (3 verified live: Paddle, Octopus, Checkout.com; 2 Workday unverified: Darktrace, Accenture)
- B: 1 partial (BT)
- C: 13 (Eightfold 5, Phenom 3, iCIMS 1, Oracle Cloud 1, Avature 1, Comcast/Radancy 1, Amazon custom JSON 1)
- D: 22 (8 of them are bot-blocked 403/connect errors, so the real ATS is unknown, not absent)

## Unsupported ATSs, ranked by companies using them
1. Eightfold (5: Vodafone, Microsoft, HSBC, AZ, Morgan Stanley). Public `/api/apply/v2/jobs` is disabled on Vodafone and
   Microsoft ("Not authorized for PCSX"); HSBC's config endpoint is open. The server-rendered HTML pages carry JobPosting
   text, so a JSON-LD fallback is the realistic route. Needs a per-tenant spike.
2. Phenom (3: GSK, BAE, JET). No documented public API; sites are server-rendered with sitemaps, so JSON-LD from sitemap is the
   likely route (detail pages not verified).
3. Single-company platforms: Oracle Cloud HCM (JPM; open REST, but also used by many banks and Sky-style employers so reuse
   is high), iCIMS (Arm; has /sitemap.xml and JSON-LD on detail pages, to verify), Avature (Bloomberg), SuccessFactors (BT),
   Amazon (public JSON).
4. SmartRecruiters, Teamtailor, Taleo, Beamery: none confirmed among these 41, so their public APIs (SmartRecruiters has a
   public postings API) are lower priority for this list. Beamery appeared only as an EY hint.

## Recommended build order
1. Seed now (no code): add Paddle, Octopus (`octoenergy`), Checkout.com to seed/graduate-employers.json or tech-companies.json
   (about 333 live jobs). Verify Darktrace and Accenture Workday one call at a time, then seed.
2. Careers resolver: given a company domain, fetch the careers URL, regex for the ATS patterns used in this probe
   (greenhouse, lever, ashbyhq, workable, myworkdayjobs, oraclecloud, icims, eightfold, phenom, smartrecruiters,
   teamtailor), then validate the slug via the public API before saving. Send a browser-like UA only if the site's terms
   permit; 8 of 41 sites returned 403 to a generic UA and should be left alone, not worked around.
3. Generic JSON-LD adapter (sitemap -> job URLs -> JobPosting): one adapter serves BT (SuccessFactors), Phenom sites
   (GSK, BAE, JET) and likely Eightfold and iCIMS pages. Highest reuse. Build a spike to confirm detail-page JSON-LD first.
4. Oracle Cloud HCM adapter: open REST, JPM (large graduate intake). Then Amazon `search.json` (UK graduate roles) as a
   small bespoke source.
5. Skip for now: Meta, Goldman, DeepMind, Revolut, Citadel (JS-only or blocked); check their graduate pages manually.
Expected volume if all of 1-4 work: A about 333 plus Workday tenants (hundreds, mostly non-UK), Oracle/JPM and Amazon in the
hundreds for GB, the Phenom/Eightfold group in the low thousands before any UK graduate filter. Counts are not verified.
