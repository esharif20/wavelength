# Cerebras writing bake-off (2026-12-03)

Spec used (one line): a UK graduate cover letter as plain text with full header, salutation, 5 body paragraphs with set word ranges (60-90 / 140-180 / 60-80 / 110-150 / 40-60), 400-500 body words, UK English with -ize, no em dashes, semicolons, markdown or banned phrases, facts only from the ad and CV, then a facts list.
Inputs: fictional CV `services/tailor/tests/fixtures/jake.tex` (Alex Example); 3 fictional ads in `cerebras-bakeoff/ads/` (Lumen Ledger AI engineer, Marrow Health data engineer, Brightloom AI forward deployed engineer). Letters in `cerebras-bakeoff/letters/<model>-<ad>.txt`.

## Deviations (read first)
- Gemini 2.5 Flash on europe-west1 returned 404 (also on every other region and the `eu` endpoint, plus 2.0 Flash and the 3.x ids I tried on europe-west1/global). Baseline is therefore **gemini-3.1-flash-lite on the `eu` multi-region endpoint**, the model production uses. It is a lite model, so it is a weaker baseline than 2.5 Flash would have been. No thinking config set.
- Max output was 1200 tokens (not 900) so the letter plus facts list fit. All three models finished naturally.
- qwen-3.8-27b ran with `reasoning_effort: "none"` (API accepted it; 0 reasoning chars returned). gpt-oss-120b used `reasoning_effort: low` and spent roughly 300-465 characters on reasoning.
- Model ids confirmed via GET /v1/models: `gpt-oss-120b`, `qwen-3.8-27b`. Temperature 0.7, streamed, one run per cell (n=3 per contender).
- tokens/s = completion tokens / (total time - time to first streamed chunk). TTFT is first content token. All timings are from my Mac to each API, one run each, so network noise is included. Cerebras tokens/s is dominated by very short generation windows (about 0.4 s), so treat it as order of magnitude.
- Cost: well under USD 0.05 in total.

## Per-contender results (averages over 3 ads)

| Metric | gpt-oss-120b (low) | qwen-3.8-27b (no reasoning) | gemini-3.1-flash-lite (eu) |
|---|---|---|---|
| TTFT | 0.42 s | 0.43 s | 0.51 s |
| Total time | 0.86 s | 0.80 s | 2.66 s |
| Tokens/s | ~1730 | ~1880 | ~290 |
| Output tokens | 828 | 696 | 625 |
| Body words (per ad) | 434 / 425 / 398 | 433 / 497 / 397 | 426 / 419 / 422 |
| In 400-500? | 2 of 3 (398 just under) | 2 of 3 (397 just under) | 3 of 3 |
| Per-paragraph range, P1 (60-90) | 67-76 ok | 65-80 ok | 77-84 ok |
| P2 (140-180) | 101-109 (all short) | 112-129 (all short) | 104-113 (all short) |
| P3 (60-80) | 48-77 (1 short) | 60-86 (1 over) | 76-79 ok |
| P4 (110-150) | 102-166 (1 short, 1 long) | 108-141 (1 short) | 105-108 (all slightly short) |
| P5 (40-60) | 43-46 ok | 38-61 (1 short, 1 over) | 48-52 ok |
| Em dashes | 2 (ads 1 and 3) | 0 | 0 |
| Semicolons in letter | 0 | 0 | 0 |
| American spellings | 0 | 0 | 0 |
| Banned phrases | 2 "not only X but also" (ads 1, 3, close to the banned pattern); "leveraged" in ad 3 | 0 | 0 |
| Header complete (name, contact, date, Hiring Manager, company, location, subject) | 3 of 3 | 3 of 3 | 3 of 3 |
| Salutation present | 3 of 3 | 3 of 3 | 2 of 3 (ad 1 has none) |
| Markdown/formatting artefacts | trailing double-space line breaks and "Subject:" label in 2 of 3; non-breaking hyphens (U+2011) and curly quotes throughout, which will paste oddly into Docs | none | none |
| Invented facts (my count, details below) | ~15 | ~5 | ~7 |

Everyone under-wrote P2 (the company paragraph with the signature project in depth), which is the hardest one to hit with only 2-3 company facts given. That is partly a property of my short ads.

## Invented or unsupported claims (judged by me)
gpt-oss-120b
- Ad 1: "first-class BSc" (CV has no grade); "machine-learning pipelines"; "daily use of Docker, Kubernetes and cloud deployment" (cloud and daily use not in CV); company "actionable insights ... manage cash flow", "crowded fintech market", "uniquely provides" (not in ad).
- Ad 2: "GDPR compliance" standard stated as met, "deepen my knowledge of Airflow" (honest but fine); facts list dumps candidate facts into the company list. About 2 claims.
- Ad 3: Loomkit "on-premise agents", "tighter data governance", scale "exceeds" competitors, descriptions of what UiPath and Hyperscience do (outside the ad), "TypeScript front-ends in academic projects", "containerised Redis cache implementation", Tiny Search "leveraged language models for relevance ranking" (it was BM25), "presenting project outcomes to university faculty", "collaboration with product owners". About 8, the worst letter of the nine.

qwen-3.8-27b
- Ad 1: essentially none (only fluff such as "painful problem").
- Ad 2: "comfortable with Docker and Kubernetes from my work with the Exampleton Robotics Society" (the CV does not link them); "founded 2019 and 140 staff shows rapid adoption" (inference); "academic projects".
- Ad 3: "Linux" claimed (not in CV); "prioritises tangible results over abstract development" (company flourish).

gemini-3.1-flash-lite
- Ad 1: "growing user base"; "extensive experience building APIs with FastAPI" (overstated); no salutation.
- Ad 2: "extensive experience with PostgreSQL" from one small project (overstated); "improving NHS efficiency", "fill a necessary gap" (fluff).
- Ad 3: "Linux" claimed; "prioritises tangible results"; "search engines" plural.
All three models claim Linux in ad 3 and none of them flagged unverifiable facts in a note, as the spec asks.

## Blind ranking (done before unblinding; letters shuffled A/B/C per ad, seed stored outside the repo)
- Ad 1 ranking C > A > B. C: complete structure, accurate facts, a clear tie to SpendSense figures; slightly flat but nothing wrong. A: clean but no salutation and the opener is stock phrasing. B: reads fluently but has the invented grade, ML pipelines and daily-use claims, an em dash, "not only", markdown artefacts.
- Ad 2 ranking B > A > C. B: ties role to Airflow, data quality and privacy requirements, most specific. A: correct but bland and overclaims PostgreSQL. C: choppy short sentences ("This distinction is vital."), hyphens stripped from compounds, invented Docker/Kubernetes link, header missing blank line before date.
- Ad 3 ranking A > B > C. A: accurate, uses all facts, natural. B: accurate but generic in the fit paragraph. C: most vivid and specific but much of the specificity is invented (see above).
- Unblinded: Ad 1 A=gemini, B=oss, C=qwen. Ad 2 A=gemini, B=oss, C=qwen. Ad 3 A=qwen, B=gemini, C=oss.
- Resulting order per ad: ad 1 qwen > gemini > oss; ad 2 oss > gemini > qwen; ad 3 qwen > gemini > oss.

| Model | 1st | 2nd | 3rd |
|---|---|---|---|
| qwen-3.8-27b | 2 | 0 | 1 |
| gemini-3.1-flash-lite | 0 | 3 | 0 |
| gpt-oss-120b | 1 | 0 | 2 |

Honest read: n=3 letters per model, one rater (me, a model, with a bias toward penalising invention). Differences are within noise except two things that look real: gpt-oss-120b breaks formatting rules more (em dashes, "not only", odd characters) and invents more, and Cerebras is about 3x faster in total time and 6x in tokens/s than Vertex.

## Recommendation
(a) First draft: **qwen-3.8-27b with reasoning off** is the best candidate. It followed the rules cleanly (no em dashes, plain ASCII, salutation always), had the fewest invented facts of the Cerebras pair, and won 2 of 3 blind rankings. gemini-3.1-flash-lite is the steadier option: never worst, best word-count compliance, but slower and more generic. If a draft goes to the owner uncorrected, run a claim-check pass after either; qwen still invented a Docker/Kubernetes link in one letter. Do not use gpt-oss-120b for the full draft: it was the most prone to invented claims and rule breaks.
(b) Live knob rewrites where speed matters: **qwen-3.8-27b** (0.8 s total for a full letter, 1.9k tokens/s, clean text). gpt-oss-120b is as fast but its outputs need sanitising (non-breaking hyphens, trailing spaces, em dashes), so it is not worth it. Rewrites of a single paragraph would be well under 0.5 s on Cerebras.
Caveats: this tested only 3 ads and one run each at temperature 0.7, baseline was Flash-Lite rather than Flash, and the P2 length shortfall appears across all models, so prompt tuning (give P2 a minimum of 150 words and more company facts) matters more than model choice. Residency note from the earlier research still applies: Cerebras processes in the US, so only the owner's own CV, redacted, should be sent.
