# Search precision 5, 2026-12-07

The role gate now decides by title role family before vector rank. Wrong-role jobs among the visible role jobs of the 12 health queries go from 3 of 9 to 0 of 8, measured live on the deployed build (248930d, revision api-00137-clv) at 12:54Z. The live eval goes from P@10 0.75 / nDCG 0.84 / MRR 0.90 to 0.76 / 0.85 / 0.90, and no query drops.

## How it was measured

- **Live before:** the 12 queries of search-health-1206 were sent to `POST /search` on api-ohtclqn7eq-ew.a.run.app as wl-e2e (`{days: 30, role_types: ["graduate","junior"]}`, 8 s apart, read-only). The api image was 7243493, which already had SR-2b. There were two runs, at about 12:10Z and 12:40Z. The tables use the 12:40Z run, because the after numbers replay its rows.
- **After, projected (before deploy):** each row of the 12:40Z responses (role and other-role, 2,832 rows) was put through the new gate (`Lexicon.RetrieveNear`) on the live archive. That run used the query and role-phrase embeddings from embedder-live and title vectors for every title of the archive (23,993 open jobs). Every row was found in the archive. This is the page the new code would show for the same rows under the same rules. Rows the live page left out (other roles past `otherShown`) were not checked, so a job the new gate newly admits from outside them is not counted.
- **Live after (deployed):** the same 12 queries, same body, 8 s apart, as wl-e2e, read-only, at about 12:54Z. The api was at 248930d (it includes this lane's merge, 9768171). Revision api-00137-clv took 100% of traffic. Its image digest was sha256:ec2cd35d…, the image tagged 248930d.
- **Eval:** `TestSearchEvalLive` (hybrid ranker, 104 runs: 82 queries plus their level-chip runs), on the live archive, with the same title-vector file for both. "Before" is de2b786 and "after" is lane/search5.
- **Right role:** my reading of each title against the query, as in search-health-1206.

## Visible role jobs (the 30-day window)

| Query | Before: shown (wrong) | After, projected: shown (wrong) | Live after: shown (wrong) | Wrong jobs removed |
|---|---|---|---|---|
| software engineer London | 0 | 0 | 0 | |
| data analyst | 1 (1) | 0 | 0 | Data Engineer (Discord) |
| ml engineer | 1 | 1 | 1 | |
| ai engineer | 1 | 1 | 1 | |
| frontend developer | 3 (1) | 2 | 2 | ServiceNow Developer (Infotel) |
| devops | 0 | 1 | 1 | |
| cyber security | 2 | 3 | 3 | |
| quant developer | 0 | 0 | 0 | |
| product manager graduate | 0 | 0 | 0 | |
| backend Go | 0 | 0 | 0 | |
| data scientist Manchester | 0 | 0 | 0 | |
| embedded engineer | 1 (1) | 0 | 0 | Software Engineer, Data Primitives (new since 12:10Z) |
| **Total** | **9 (3 wrong, precision 0.67)** | **8 (0 wrong, precision 1.0)** | **8 (0 wrong, precision 1.0)** | |

New right-role jobs: Cyber Defense & Response Engineer (cyber security), and "Turn Your Technical Skills into an SRE Career | Site Reliability Engineer" (devops; a training scheme for the role).

## Older, still open fold

| | Before | After, projected | Live after |
|---|---|---|---|
| Role jobs shown | 44 | 48 | 45 |
| Wrong role | 5: Data Engineer (data analyst); Full Stack Software Engineer - Application Development and Full Stack Technical Developer (frontend developer); Full Stack Engineer, Enterprise Engineering and Graduate EICA Design Engineer (embedded engineer) | 1: Threat Intelligence Platform Engineer (devops), admitted by the platform engineer run | 0 |
| Borderline | Forward Deployed Engineer at CloudFactory (ai engineer) | same; the title names no family, so vector rank still decides | same |

The live run matched the projection for the visible jobs, job for job. In the fold, three projected rows were not in the live response: Threat Intelligence Platform Engineer (devops), Web Developer (frontend developer) and Software Developer - Market Data Integration (software engineer London). I did not check why; the archive and the rules' pool move between runs.

Devops gains 6 right jobs in the fold by family: Site Reliability Engineer, three infrastructure software engineers, and Forward Deployed Infrastructure Engineer, New Grad.

## The change

- **Role families:** `rolefamily.go` is a curated map from title words to families. Data engineer, data analyst and data scientist are separate families (a data word takes its family from the head noun). So are frontend, backend and full stack, iOS, Android and mobile (mobile counts as either of the other two), devops (SRE, platform, infrastructure and cloud engineer), ML/AI, embedded, electrical, security, quant, QA, network and analytics engineer. Platform developers (ServiceNow, Salesforce, SAP and others) are their own family, and support replaces every other family a title has. The families are read once per title when the lexicon is built.
- **The gate (`relatedNear`):**
  - A title whose families share none with the query's is never admitted by title meaning or vector rank. A title holding the role's own words still is.
  - A title of the query's family is admitted when it holds a head noun of the query's kind ("ML Engineer" for "ai engineer"; not "AI Product Manager" or "Tax AI Expert").
  - A title with no family keeps the earlier word, meaning and rank paths.
  - The title-meaning path now also checks the head noun. Live, Data Engineer had passed for "data analyst" that way: its title cosine to the role phrase was at least 0.88.
- **Why:** the 12:40Z responses show the two remaining leaks. Data Engineer was `title_near` (meaning). ServiceNow Developer matched only "developer", with a title cosine of 0.70 or more to the role phrase (head plus meaning).

## Eval

| | Before (de2b786) | After |
|---|---|---|
| All 104 runs: P@10 / nDCG / MRR | 0.75 / 0.84 / 0.90 | 0.76 / 0.85 / 0.90 |
| field+lvl (33) | 0.51 / 0.71 / 0.77 | 0.54 / 0.73 / 0.77 |
| level (5) | 0.86 / 0.90 / 1.00 | 0.88 / 0.91 / 1.00 |
| unseen (8) | 0.85 / 0.89 / 1.00 | 0.86 / 0.90 / 1.00 |
| role, typo, prefix, exact, company, role+place, role+company | unchanged | unchanged |

Queries that moved (P@10, nDCG), none down:

- devops+lvl: 0.6 / 0.72 to 0.9 / 0.92
- cyber security graduate+lvl: 0.7 / 0.78 to 1.0 / 1.00
- ios developer+lvl: 0.3 / 0.59 to 0.6 / 0.88
- android+lvl: 0.5 / 0.74 to 0.7 / 0.92
- qa engineer+lvl: 0.7 / 0.77 to 0.8 / 0.85
- mlops: 0.6 / 0.73 to 0.7 / 0.79
- nlp: 0.1 / 0.22 to 0.2 / 0.31
- ai engineer intern: 0.9 / 0.93 to 1.0 / 1.00
- frontend react+lvl: nDCG 0.99 to 1.00

A first version of the change dropped three queries: sre+lvl 0.7 to 0.6, cloud engineer+lvl 0.5 to 0.4 and game developer+lvl (nDCG 1.00 to 0.75). Support outranking every other family cut Cloud Support Engineer and an "SRE/SWE ... Technical Support" title, and "tester" as a head noun cut game testers. The final version keeps word matches across families and has no tester head.

## Fixtures

`testdata/search_eval.json` `never`/`keep`, checked by `TestEvalNeverShownTitlesAreNotRelated`. Each title sits among the query's nearest vectors, and the check runs once without title vectors and once with every title within titleGate in meaning.

- **Never (29, 17 new):**
  - Wrong roles seen live today: the two Full Stack titles for frontend developer; Full Stack Engineer, Enterprise Engineering and Graduate EICA Design Engineer for embedded engineer.
  - 13 hard negatives: Data Scientist for data analyst; Quantitative Researcher for quant developer; Backend Developer for frontend developer; Salesforce Developer and SAP ABAP Developer for devops; iOS Engineer for backend go; Data Analyst for data scientist; Intelligence Analyst for embedded engineer; Data Engineer and AI Product Manager for ml engineer; Data Engineer for ai engineer; Frontend Engineer for backend engineer; Technical Support Engineer for sre.
- **Keep (34):** synonyms and level forms that must still match, for example Platform Engineer and Infrastructure Engineer for sre and devops, ML Engineer for ai engineer, BI Analyst for data analyst, React Developer and UI Engineer for frontend developer, Firmware Engineer and Android BSP Engineer for embedded engineer, and Graduate, New Grad and Junior Software Engineer for software engineer.
- The gate at de2b786 fails 40 of these checks; the new gate passes all of them.

## Gate

- P@10 and nDCG at or above before: yes (0.76 ≥ 0.75, 0.85 ≥ 0.84).
- Zero hard negatives among role jobs: yes, in the fixture test.
- Recall of labelled positives: all 34 keep titles admitted, and no eval query lost a relevant job from its top 10.
- Live wrong-role jobs at 0 or 1 of the shown role jobs: 0 of 8 visible, measured live on the deployed build (12:54Z). The projection gave the same 0 of 8.
