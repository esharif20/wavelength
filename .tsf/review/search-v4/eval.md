# Search v4 eval (hybrid ranker, live archive)

Measured 2026-12-05 with `TestSearchEvalLive` (services/api/internal/search/search_eval_test.go) on the live archive (24,241 open jobs with vectors), queries embedded by the live embedder. Before is ed92406 (search v3) and after is lane/search. Both runs use the same harness and the same eval set (testdata/search_eval.json, 82 queries). Kinds field and unseen also run with the Graduate and Junior chips on (+lvl), which gives 123 runs. Under the chips, the corpus also includes unstated jobs that ask at most 2 essential years. The full-text level reading is not in the eval. Relevance is the query's title rule. The ranking is Search's order: the role's jobs (Related) first, then the rest, each by fused lexical and vector rank. The owner's other rules (country, field, eligibility) are not applied.

- Mean P@10: 0.71 before, 0.73 after. Mean nDCG@10: 0.79 before, 0.82 after.
- 13 runs better, 0 worse. Better: ml engineering (level) 0.4->0.6, ai engineer intern (level) 0.6->0.9, ml engineer (field+lvl) 0.4->0.6, quant developer (field+lvl) 0.9->1.0, ux (field+lvl) 0.0->0.3, sre (field+lvl) 0.4->0.5, game developer (field+lvl) 0.1->0.3, qa engineer (field+lvl) 0.4->0.7, climate tech (field) 0.0->0.2, llm engineer (unseen) 0.8->0.9, llm engineer (unseen+lvl) 0.2->0.7, applied scientist (unseen+lvl) 0.0->0.1, prompt engineer (unseen+lvl) 0.1->0.2.
- Target P@10 >= 0.8 wherever >= 10 relevant jobs exist: 75 of 93 runs meet it. Below it: graduate software engineer london (role+place, 0.1, rel 31), anthropic research engineer (role+company, 0.6, rel 37), devops (field+lvl, 0.6, rel 27), cyber security graduate (field+lvl, 0.5, rel 20), embedded c++ (field, 0.6, rel 52), nlp (field, 0.1, rel 18), game developer (field, 0.7, rel 43), qa engineer (field+lvl, 0.7, rel 21), climate tech (field, 0.2, rel 59), solutions engineer (field+lvl, 0.5, rel 11), consultant technology (field, 0.6, rel 36), technology graduate scheme (field, 0.2, rel 64), technology graduate scheme (field+lvl, 0.2, rel 21), data analyst london (field, 0.6, rel 21), llm engineer (unseen+lvl, 0.7, rel 18), prompt engineer (unseen, 0.4, rel 488), prompt engineer (unseen+lvl, 0.2, rel 11), mlops (unseen, 0.6, rel 19). Several of these are vocabulary the title alone cannot settle (nlp, climate tech, prompt engineer, technology graduate scheme). Part 2 (title vectors, learned role families) is for those.
- Where fewer than 10 relevant jobs exist (most +lvl runs), P@10 cannot reach 0.8. nDCG is the measure there: its ideal counts only the jobs that exist.
- The owner's screenshot case is "ai engineer" with Graduate+Junior. Before, the role was read as "engineer", so with only 2 AI/ML titles at graduate or junior level, the rest of the list was any engineer labelled "Title has engineer". The eval's ranking put the AI jobs first even before, so the P@10 of the +lvl AI runs moves little. The fix shows in the role reading and grouping (below), and in the unstated jobs the chips now let in.
- Live p50: not measured yet. It needs this lane deployed. Read itself takes 2 to 29 ms on 24k titles, measured locally on an M1.

## Role read as (live archive, after)

Before, the role was the query word most titles use: "ai engineer" read as "engineer", "data analyst" as "analyst", "product designer" as "designer". After:

| query | role | query | role |
|---|---|---|---|
| ai engineer | ai engineer (also ml engineer, machine learning engineer, ...) | data analyst | data analyst |
| product manager | product manager | product designer | product designer |
| quant researcher | quant researcher (also quantitative researcher) | applied scientist | applied scientist |
| frontend developer | frontend developer | ios developer | ios developer |
| security engineer | security engineer | site reliability engineer | site reliability engineer |
| swe | swe (also software engineer, software developer) | sre | sre (also site reliability engineer) |
| ai engineer startup | ai engineer | fintech software engineer | software engineer |
| rust developer | rust | backend go | backend |
| game developer | game | climate tech | climate |
| embedded c++ | embedded | engineering manager | engineering manager |

A phrase is a run of query words that at least 2 titles hold side by side, and that keeps 2% of its rarer word's titles. Words that form no phrase are separate concepts: the rarer one is the role, except a word that is also plain English ("go", "it").


| kind | query | relevant | P@10 before | P@10 after | nDCG before | nDCG after |
|---|---|---:|---:|---:|---:|---:|
| role | ai engineer | 728 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | machine learning engineer | 290 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | data engineer | 361 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | frontend developer | 85 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | backend engineer | 236 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | site reliability engineer | 213 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | product designer | 146 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | data analyst | 50 | 1.0 | 1.0 | 1.00 | 1.00 |
| role | security engineer | 388 | 1.0 | 1.0 | 1.00 | 1.00 |
| typo | ai engeineer | 728 | 1.0 | 1.0 | 1.00 | 1.00 |
| typo | machne learning engineer | 290 | 1.0 | 1.0 | 1.00 | 1.00 |
| typo | data enginer | 361 | 1.0 | 1.0 | 1.00 | 1.00 |
| typo | fronted developer | 85 | 1.0 | 1.0 | 1.00 | 1.00 |
| typo | softwre engineer | 2322 | 1.0 | 1.0 | 1.00 | 1.00 |
| role+place | ai engineer london | 199 | 0.9 | 0.9 | 0.91 | 0.91 |
| role+place | ai engeineer london | 199 | 0.9 | 0.9 | 0.91 | 0.91 |
| role+place | data engineer uk | 122 | 1.0 | 1.0 | 1.00 | 1.00 |
| role+place | software engineer remote | 385 | 1.0 | 1.0 | 1.00 | 1.00 |
| role+place | graduate software engineer london | 31 | 0.1 | 0.1 | 0.22 | 0.22 |
| role+company | stripe software engineer | 149 | 1.0 | 1.0 | 1.00 | 1.00 |
| role+company | databricks data engineer | 335 | 1.0 | 1.0 | 1.00 | 1.00 |
| role+company | anthropic research engineer | 37 | 0.6 | 0.6 | 0.69 | 0.69 |
| role+company | deliveroo backend | 30 | 0.8 | 0.8 | 0.87 | 0.87 |
| company | cloudflare | 539 | 1.0 | 1.0 | 1.00 | 1.00 |
| exact | model operations lead ai gateway | 1 | 0.1 | 0.1 | 1.00 | 1.00 |
| exact | embedded sw fw engineer bringup graphcore | 1 | 0.1 | 0.1 | 0.63 | 0.63 |
| prefix | ai eng | 728 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | machine learn | 290 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | data eng | 361 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | frontend dev | 85 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | backend eng | 236 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | site reliab | 213 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | product des | 146 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | data analy | 50 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | security eng | 388 | 1.0 | 1.0 | 1.00 | 1.00 |
| prefix | softw | 2322 | 1.0 | 1.0 | 1.00 | 1.00 |
| level | ai engineering | 19 | 0.9 | 0.9 | 0.93 | 0.93 |
| level | ml engineering | 7 | 0.4 | 0.6 | 0.70 | 0.84 |
| level | software engineering | 164 | 1.0 | 1.0 | 1.00 | 1.00 |
| level | data engineering | 13 | 0.8 | 0.8 | 0.87 | 0.87 |
| level | ai engineer intern | 36 | 0.6 | 0.9 | 0.72 | 0.93 |
| field | ml engineer | 298 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | ml engineer | 7 | 0.4 | 0.6 | 0.70 | 0.85 |
| field | machine learning | 412 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | machine learning | 15 | 1.0 | 1.0 | 1.00 | 1.00 |
| field | data scientist | 196 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | data scientist | 13 | 1.0 | 1.0 | 1.00 | 1.00 |
| field | quant researcher | 167 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | quant researcher | 37 | 0.9 | 0.9 | 0.91 | 0.93 |
| field | quant developer | 76 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | quant developer | 18 | 0.9 | 1.0 | 0.93 | 1.00 |
| field | ux | 34 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | ux | 3 | 0.0 | 0.3 | 0.00 | 1.00 |
| field | product manager | 500 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | product manager | 0 | 0.0 | 0.0 | 0.00 | 0.00 |
| field | frontend react | 84 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | frontend react | 7 | 0.6 | 0.6 | 0.90 | 0.90 |
| field | backend go | 242 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | backend go | 24 | 0.9 | 0.9 | 0.78 | 0.78 |
| field | full stack | 242 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | full stack | 17 | 1.0 | 1.0 | 1.00 | 1.00 |
| field | devops | 778 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | devops | 27 | 0.6 | 0.6 | 0.72 | 0.72 |
| field | sre | 141 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | sre | 5 | 0.4 | 0.5 | 0.84 | 1.00 |
| field | cloud engineer | 117 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | cloud engineer | 5 | 0.5 | 0.5 | 1.00 | 1.00 |
| field | cyber security graduate | 760 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | cyber security graduate | 20 | 0.5 | 0.5 | 0.64 | 0.65 |
| field | embedded c++ | 52 | 0.6 | 0.6 | 0.70 | 0.70 |
| field+lvl | embedded c++ | 4 | 0.3 | 0.3 | 0.65 | 0.65 |
| field | firmware | 9 | 0.9 | 0.9 | 1.00 | 1.00 |
| field+lvl | firmware | 0 | 0.0 | 0.0 | 0.00 | 0.00 |
| field | rust developer | 8 | 0.8 | 0.8 | 0.98 | 0.98 |
| field+lvl | rust developer | 1 | 0.1 | 0.1 | 1.00 | 1.00 |
| field | nlp | 18 | 0.1 | 0.1 | 0.22 | 0.22 |
| field+lvl | nlp | 0 | 0.0 | 0.0 | 0.00 | 0.00 |
| field | computer vision | 7 | 0.5 | 0.5 | 0.81 | 0.81 |
| field+lvl | computer vision | 0 | 0.0 | 0.0 | 0.00 | 0.00 |
| field | research scientist | 78 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | research scientist | 1 | 0.1 | 0.1 | 0.39 | 0.39 |
| field | game developer | 43 | 0.7 | 0.7 | 0.55 | 0.55 |
| field+lvl | game developer | 4 | 0.1 | 0.3 | 0.39 | 0.67 |
| field | ios developer | 105 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | ios developer | 7 | 0.3 | 0.3 | 0.59 | 0.59 |
| field | android | 115 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | android | 8 | 0.5 | 0.5 | 0.75 | 0.75 |
| field | qa engineer | 240 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | qa engineer | 21 | 0.4 | 0.7 | 0.56 | 0.78 |
| field | fintech software engineer | 2322 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | fintech software engineer | 163 | 0.8 | 0.8 | 0.69 | 0.69 |
| field | climate tech | 59 | 0.0 | 0.2 | 0.00 | 0.20 |
| field+lvl | climate tech | 2 | 0.0 | 0.0 | 0.00 | 0.00 |
| field | robotics | 77 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | robotics | 1 | 0.1 | 0.1 | 0.43 | 0.43 |
| field | platform engineer | 482 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | platform engineer | 16 | 1.0 | 1.0 | 1.00 | 1.00 |
| field | solutions engineer | 227 | 1.0 | 1.0 | 1.00 | 1.00 |
| field+lvl | solutions engineer | 11 | 0.5 | 0.5 | 0.63 | 0.63 |
| field | consultant technology | 36 | 0.6 | 0.6 | 0.65 | 0.65 |
| field+lvl | consultant technology | 8 | 0.4 | 0.4 | 0.59 | 0.59 |
| field | technology graduate scheme | 64 | 0.2 | 0.2 | 0.14 | 0.14 |
| field+lvl | technology graduate scheme | 21 | 0.2 | 0.2 | 0.14 | 0.14 |
| field | data analyst london | 21 | 0.6 | 0.6 | 0.65 | 0.65 |
| field+lvl | data analyst london | 2 | 0.1 | 0.1 | 0.61 | 0.61 |
| field | ai engineer startup | 728 | 0.8 | 0.8 | 0.86 | 0.86 |
| field+lvl | ai engineer startup | 19 | 0.9 | 0.9 | 0.92 | 0.93 |
| unseen | llm engineer | 683 | 0.8 | 0.9 | 0.79 | 0.92 |
| unseen+lvl | llm engineer | 18 | 0.2 | 0.7 | 0.31 | 0.78 |
| unseen | applied scientist | 108 | 1.0 | 1.0 | 1.00 | 1.00 |
| unseen+lvl | applied scientist | 1 | 0.0 | 0.1 | 0.00 | 0.32 |
| unseen | forward deployed engineer | 358 | 1.0 | 1.0 | 1.00 | 1.00 |
| unseen+lvl | forward deployed engineer | 24 | 1.0 | 1.0 | 1.00 | 1.00 |
| unseen | prompt engineer | 488 | 0.4 | 0.4 | 0.54 | 0.54 |
| unseen+lvl | prompt engineer | 11 | 0.1 | 0.2 | 0.08 | 0.22 |
| unseen | mlops | 19 | 0.6 | 0.6 | 0.73 | 0.73 |
| unseen+lvl | mlops | 0 | 0.0 | 0.0 | 0.00 | 0.00 |
| unseen | analytics engineer | 23 | 0.9 | 0.9 | 0.94 | 0.94 |
| unseen+lvl | analytics engineer | 1 | 0.1 | 0.1 | 1.00 | 1.00 |
| unseen | developer advocate | 58 | 1.0 | 1.0 | 1.00 | 1.00 |
| unseen+lvl | developer advocate | 2 | 0.2 | 0.2 | 1.00 | 1.00 |
| unseen | solutions architect graduate | 427 | 1.0 | 1.0 | 1.00 | 1.00 |
| unseen+lvl | solutions architect graduate | 0 | 0.0 | 0.0 | 0.00 | 0.00 |

## Title vectors (Part 2, step 1)

Every distinct title is embedded on its own (bge-small, the batch embedder). There are 17,852 titles on the live archive, and embedding them took 4 min 47 s in batches of 128. A title whose cosine to the role phrase's embedding reaches titleGate counts as the role even with no word of the role in it. It is listed after the role's word matches and labelled "Title means the role". The same eval with title vectors, against the after column above:

| gate | mean P@10 | changed runs |
|---|---:|---|
| 0.82 | 0.73 | quant researcher (+lvl) 0.9->1.0, data analyst london 0.6->0.8; ios developer 1.0->0.9, ios developer (+lvl) 0.3->0.1 |
| 0.85 | 0.73 | data analyst london 0.6->0.8; ios developer (+lvl) 0.3->0.1 |
| 0.88 (chosen) | 0.73 | data analyst london 0.6->0.8 |

Below 0.88 the gate takes Android titles for "ios developer". At 0.88, title meaning adds little on its own, because the curated synonyms already cover most phrasings. Part 2's learned role families are for roles no list names.
